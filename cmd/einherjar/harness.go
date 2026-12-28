//go:build linux || darwin

package main

import (
	"cmp"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// markName is a variable that the harness hands on to what it starts, so that its processes are found again.
const markName = "EINHERJAR_RUN"

// harness is a program that runs without a person, in a process group of its own.
type harness struct {
	command []string
	over    <-chan time.Time // the end of its time; nil is none
	grace   time.Duration    // between the polite signal and the hard one
	in      *os.File
	out     *os.File
	err     *os.File
}

// ending is how a harness ended.
type ending struct {
	status int
	// byTime says that the limit ended it.
	byTime bool
	// alive are the processes that it started and that still run.
	alive []process
}

// process is a line of the system's table of processes. A number is used again, so the start belongs to the name.
type process struct {
	id, parent, group int
	start             int64
	name              string
	dead              bool // it ended, and nobody has asked for its status yet
}

// run starts the harness and waits for its end.
func (h harness) run() (ending, error) {
	program, err := exec.LookPath(h.command[0])
	if err != nil {
		return ending{}, err
	}
	signals := make(chan os.Signal, 8)
	for _, s := range []os.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT} {
		// One that is ignored, as below nohup, stays so here and in the harness.
		if !signal.Ignored(s) {
			signal.Notify(signals, s)
		}
	}
	defer signal.Stop(signals)

	terminal := openTerminal()
	defer terminal.close()
	cage := newCage()
	defer cage.close()
	adoptOrphans()

	attributes := &syscall.SysProcAttr{Setpgid: true}
	if terminal != nil {
		attributes.Foreground, attributes.Ctty = true, int(terminal.file.Fd())
	}
	files := []uintptr{h.in.Fd(), h.out.Fd(), h.err.Fd()}
	mark := markName + "=" + rand.Text()
	id, err := cage.start(program, h.command, &syscall.ProcAttr{Env: append(os.Environ(), mark), Files: files, Sys: attributes})
	if err != nil {
		terminal.give(syscall.Getpgrp())
		return ending{}, fmt.Errorf("%s does not start: %w", program, err)
	}
	started := &family{leader: id, mark: mark, seen: map[int]process{}}
	defer terminal.take(started)
	started.look(false)

	states := make(chan syscall.WaitStatus)
	go waitFor(id, states)
	look := time.NewTicker(time.Second / 2)
	defer look.Stop()
	for {
		select {
		case state := <-states:
			if !ended(state) {
				terminal.stop(started, state.StopSignal())
				continue
			}
			return ending{status: statusOf(state), alive: started.alive(cage)}, nil
		case s := <-signals:
			started.signal(s.(syscall.Signal))
		case <-look.C:
			started.look(false)
		case <-h.over:
			started.look(true)
			started.end(cage, h.grace, states)
			return ending{status: statusTime, byTime: true, alive: started.alive(cage)}, nil
		}
	}
}

// waitFor sends each state of a process, the last one when it ended.
func waitFor(id int, states chan<- syscall.WaitStatus) {
	for {
		var state syscall.WaitStatus
		_, err := syscall.Wait4(id, &state, syscall.WUNTRACED, nil)
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		states <- state
		if err != nil || ended(state) {
			return
		}
	}
}

// ended is not the opposite of state.Stopped, which leaves out some signals on a Mac.
func ended(state syscall.WaitStatus) bool { return state.Exited() || state.Signaled() }

func statusOf(state syscall.WaitStatus) int {
	if state.Signaled() {
		return 128 + int(state.Signal())
	}
	return state.ExitStatus()
}

// family is what the harness started, as far as it was seen.
type family struct {
	leader int
	mark   string
	seen   map[int]process
}

// look adds the processes whose parent is known, and those of the group. With marks it also asks each other process for
// the mark, and returns all that live.
func (f *family) look(marks bool) []process { return f.add(processes(), marks) }

func (f *family) add(table []process, marks bool) []process {
	now := map[int]process{}
	for _, p := range table {
		now[p.id] = p
		if p.dead && p.id != f.leader && isOrphan(p) {
			syscall.Wait4(p.id, nil, syscall.WNOHANG, nil)
		}
	}
	var living []process
	for again := true; again; {
		again = false
		for _, p := range table {
			if old, ok := f.seen[p.id]; ok && old.start == p.start {
				continue
			}
			// The number of a parent that ended can belong to a stranger by now.
			parent, known := f.seen[p.parent]
			known = known && parent.start == now[p.parent].start
			if p.id != f.leader && p.group != f.leader && !known && !isOrphan(p) &&
				!(marks && carries(p.id, f.mark)) {
				continue
			}
			f.seen[p.id] = p
			again = true
		}
	}
	for _, p := range table {
		if old, ok := f.seen[p.id]; ok && old.start == p.start && !p.dead {
			living = append(living, p)
		}
	}
	return living
}

// alive returns what still runs, by number.
func (f *family) alive(cage *cage) []process {
	living := f.look(true)
	inside := cage.processes()
	for _, p := range processes() {
		if slices.Contains(inside, p.id) && !p.dead && !slices.ContainsFunc(living, func(q process) bool { return q.id == p.id }) {
			living = append(living, p)
		}
	}
	slices.SortFunc(living, func(a, b process) int { return cmp.Compare(a.id, b.id) })
	return living
}

// signal sends a signal to the group of the harness. One that is stopped goes on first: a Mac can leave a signal that
// came during the stop unheard.
func (f *family) signal(s syscall.Signal) {
	syscall.Kill(-f.leader, syscall.SIGCONT)
	syscall.Kill(-f.leader, s)
	syscall.Kill(-f.leader, syscall.SIGCONT) // it can stop between the two
}

// end ends the group of the harness, and everything in the cage if there is one: first politely, then hard.
func (f *family) end(cage *cage, grace time.Duration, states <-chan syscall.WaitStatus) {
	signalAll := func(s syscall.Signal) {
		f.signal(s)
		for _, id := range cage.processes() {
			syscall.Kill(id, syscall.SIGCONT)
			syscall.Kill(id, s)
		}
	}
	gone := func(within time.Duration) bool {
		for limit := time.Now().Add(within); ; time.Sleep(20 * time.Millisecond) {
			select {
			case <-states:
			default:
			}
			inside := cage.processes()
			if !slices.ContainsFunc(f.look(false), func(p process) bool { return p.group == f.leader || slices.Contains(inside, p.id) }) {
				return true
			}
			if time.Now().After(limit) {
				return false
			}
		}
	}
	signalAll(syscall.SIGTERM)
	if gone(grace) {
		return
	}
	cage.kill()
	signalAll(syscall.SIGKILL)
	gone(5 * time.Second)
}

// terminal is the one that this command stands in the foreground of. It is nil when there is none.
type terminal struct{ file *os.File }

func openTerminal() *terminal {
	file, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		return nil
	}
	if group, err := unix.IoctlGetInt(int(file.Fd()), unix.TIOCGPGRP); err != nil || group != syscall.Getpgrp() {
		file.Close()
		return nil
	}
	return &terminal{file}
}

func (t *terminal) close() {
	if t != nil {
		t.file.Close()
	}
}

// front returns the process group in the foreground.
func (t *terminal) front() int {
	group, err := unix.IoctlGetInt(int(t.file.Fd()), unix.TIOCGPGRP)
	if err != nil {
		return 0
	}
	return group
}

// give makes a process group the one in the foreground. The system would stop a command in the background that does so.
func (t *terminal) give(group int) {
	if t != nil {
		signal.Ignore(syscall.SIGTTOU)
		unix.IoctlSetPointerInt(int(t.file.Fd()), unix.TIOCSPGRP, group)
		signal.Reset(syscall.SIGTTOU)
	}
}

// take takes the foreground back from the harness and from what it started, also when these ended there, but from nobody
// else: a shell may have it by now.
func (t *terminal) take(f *family) {
	if t == nil {
		return
	}
	front := t.front()
	if front == 0 || slices.ContainsFunc(processes(), func(p process) bool {
		old, known := f.seen[p.id]
		return p.group == front && front != f.leader && !p.dead && !(known && old.start == p.start)
	}) {
		return
	}
	t.give(syscall.Getpgrp())
}

// stop follows a harness that was stopped, by a key or since it reads in the background, and goes on with it when the
// shell goes on. Where no shell could do that, the system does not stop this command, and both go on at once.
func (t *terminal) stop(f *family, reason syscall.Signal) {
	if t == nil {
		return
	}
	own := syscall.Getpgrp()
	if t.front() != own || reason != syscall.SIGTTIN && reason != syscall.SIGTTOU {
		t.take(f)
		syscall.Kill(0, syscall.SIGTSTP)
		time.Sleep(20 * time.Millisecond) // the signal can arrive a moment later
	}
	if t.front() == own {
		t.give(f.leader)
	}
	syscall.Kill(-f.leader, syscall.SIGCONT)
}
