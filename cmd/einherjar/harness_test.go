//go:build linux || darwin

package main

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// standIn plays a harness, or a process that one starts. It writes its number to a file, so that a test waits for that
// and not for a time.
func standIn(part string) int {
	folder := os.Getenv("STAND_IN_FOLDER")
	child := func(part string, attributes *syscall.SysProcAttr) {
		command := exec.Command(os.Args[0])
		command.Env = append(os.Environ(), "STAND_IN="+part)
		command.SysProcAttr = attributes
		if err := command.Start(); err != nil {
			panic(err)
		}
		waitForFile(filepath.Join(folder, part))
	}
	forever := func() int { time.Sleep(time.Hour); return 0 }
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, syscall.SIGINT)
	ends := make(chan os.Signal, 1)
	if part == "polite" {
		signal.Notify(ends, syscall.SIGTERM)
	}
	if part == "stubborn" {
		signal.Ignore(syscall.SIGTERM)
	}
	switch part {
	case "never-ends":
		child("stubborn", nil)
	case "escapes":
		child("away", &syscall.SysProcAttr{Setsid: true})
	case "leaves-one":
		child("away", &syscall.SysProcAttr{Setsid: true})
		return 3
	case "double":
		child("middle", &syscall.SysProcAttr{Setsid: true})
	case "middle":
		child("away", &syscall.SysProcAttr{Setsid: true})
	}
	number := []byte(strconv.Itoa(os.Getpid()))
	if err := os.WriteFile(filepath.Join(folder, part+".new"), number, 0o644); err != nil {
		panic(err)
	}
	if err := os.Rename(filepath.Join(folder, part+".new"), filepath.Join(folder, part)); err != nil {
		panic(err)
	}
	switch part {
	case "status":
		return 7
	case "middle":
		return 0
	case "killed":
		syscall.Kill(os.Getpid(), syscall.SIGKILL)
	case "stops":
		syscall.Kill(os.Getpid(), syscall.SIGSTOP)
		time.Sleep(20 * time.Millisecond)
		return 5
	case "stops-for-good":
		syscall.Kill(os.Getpid(), syscall.SIGSTOP)
	case "polite":
		<-ends
		os.WriteFile(filepath.Join(folder, "goodbye"), nil, 0o644)
		return 0
	case "interrupted":
		<-interrupts
		return 9
	case "gives-away":
		tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
		if err != nil {
			return 1
		}
		command := exec.Command("/bin/sh", "-c", "exit 0")
		command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Foreground: true, Ctty: int(tty.Fd())}
		if err := command.Run(); err != nil {
			return 2
		}
		return 0
	case "terminal":
		tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
		if err != nil {
			return 1
		}
		if group, err := unix.IoctlGetInt(int(tty.Fd()), unix.TIOCGPGRP); err != nil || group != syscall.Getpgrp() {
			return 2
		}
		fmt.Println("in front")
		return 0
	}
	return forever()
}

func waitForFile(path string) int {
	for range 6000 {
		if data, err := os.ReadFile(path); err == nil {
			number, _ := strconv.Atoi(string(data))
			return number
		}
		time.Sleep(10 * time.Millisecond)
	}
	panic("nobody wrote " + path)
}

// play runs a harness that plays a part, and returns the folder with the numbers of its processes. Its time is over when
// the part named in until runs; without one it has no end.
func play(t *testing.T, part, until string, grace time.Duration) (ending, string) {
	t.Helper()
	folder := t.TempDir()
	t.Setenv("STAND_IN", part)
	t.Setenv("STAND_IN_FOLDER", folder)
	t.Cleanup(func() {
		names, _ := filepath.Glob(filepath.Join(folder, "*"))
		for _, name := range names {
			data, _ := os.ReadFile(name)
			if id, _ := strconv.Atoi(string(data)); id > 1 {
				syscall.Kill(id, syscall.SIGKILL)
			}
		}
	})
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var over chan time.Time
	if until != "" {
		over = make(chan time.Time, 1)
		go func() {
			waitForFile(filepath.Join(folder, until))
			over <- time.Now()
		}()
	}
	ended, err := harness{[]string{program}, over, grace, os.Stdin, os.Stdout, os.Stderr}.run()
	if err != nil {
		t.Fatal(err)
	}
	return ended, folder
}

func runs(id int) bool {
	for _, p := range processes() {
		if p.id == id && !p.dead {
			return true
		}
	}
	return false
}

func hasCage(t *testing.T) bool {
	cage := newCage()
	defer cage.close()
	if cage == nil && os.Getenv("NEEDS_CGROUP") != "" {
		t.Fatal("this machine must have a cgroup that the test may use")
	}
	return cage != nil
}

func TestTheTimeEndsTheGroup(t *testing.T) {
	ended, folder := play(t, "never-ends", "never-ends", time.Second)
	if ended.status != statusTime || !ended.byTime || len(ended.alive) > 0 {
		t.Errorf("have %+v", ended)
	}
	for _, part := range []string{"never-ends", "stubborn"} {
		if runs(waitForFile(filepath.Join(folder, part))) {
			t.Errorf("%s still runs", part)
		}
	}
}

func TestThePoliteSignalComesFirst(t *testing.T) {
	ended, folder := play(t, "polite", "polite", time.Hour)
	if _, err := os.Stat(filepath.Join(folder, "goodbye")); err != nil || ended.status != statusTime {
		t.Errorf("have %+v, %v", ended, err)
	}
}

func TestStatusWithSurvivors(t *testing.T) {
	alive := []process{{id: 12345, name: "server"}}
	for _, c := range []struct {
		e      ending
		status int
		says   string
	}{
		{ending{status: statusTime, byTime: true}, 124, "the limit of 30 minutes"},
		{ending{status: statusTime, byTime: true, alive: alive}, 125, "12345 server"},
		{ending{status: 3, alive: alive}, 3, "12345 server"},
		{ending{status: 3}, 3, ""},
	} {
		var out strings.Builder
		if status := (&call{out: &out}).ended(c.e, 30); status != c.status || !strings.Contains(out.String(), c.says) {
			t.Errorf("%+v: have %d, %q", c.e, status, out.String())
		}
	}
}

// TestStoppedHarness runs in a session of its own, without a terminal. So somebody else must go on with the harness, or
// end it.
func TestStoppedHarness(t *testing.T) {
	for part, status := range map[string]int{"stops": 5, "stops-for-good": 128 + 15} {
		t.Run(part, func(t *testing.T) {
			d, folder, args := runner(t, part)
			command := exec.Command(program, args...)
			command.Dir = d.repo
			command.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
			if err := command.Start(); err != nil {
				t.Fatal(err)
			}
			id := waitForFile(filepath.Join(folder, part))
			done := make(chan bool)
			go func() {
				command.Wait()
				close(done)
			}()
			if part == "stops-for-good" {
				for {
					state, err := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(id)).Output()
					if err != nil || strings.HasPrefix(string(state), "T") {
						break
					}
					time.Sleep(20 * time.Millisecond)
				}
				command.Process.Signal(syscall.SIGTERM) // the command passes it on
				<-done
			}
			for ended := false; !ended; {
				select {
				case <-done:
					ended = true
				case <-time.After(20 * time.Millisecond):
					syscall.Kill(id, syscall.SIGCONT)
				}
			}
			if have := command.ProcessState.ExitCode(); have != status {
				t.Errorf("the status is %d", have)
			}
		})
	}
}

func TestNumberThatIsUsedAgain(t *testing.T) {
	f := &family{leader: 10, seen: map[int]process{}}
	f.add([]process{{id: 10, parent: 1, group: 10, start: 1}, {id: 11, parent: 10, group: 11, start: 2}}, false)
	living := f.add([]process{{id: 11, parent: 1, group: 11, start: 50}, {id: 12, parent: 11, group: 12, start: 51}}, false)
	if len(living) > 0 {
		t.Errorf("have %+v", living)
	}
	living = f.add([]process{{id: 10, parent: 1, group: 10, start: 1}, {id: 14, parent: 13, group: 14, start: 61},
		{id: 13, parent: 10, group: 13, start: 60}, {id: 15, parent: 10, group: 15, start: 62, dead: true}}, false)
	if len(living) != 3 {
		t.Errorf("have %+v", living)
	}
}

func TestOneThatLeftTheGroup(t *testing.T) {
	for _, part := range []string{"escapes", "double"} {
		t.Run(part, func(t *testing.T) {
			caged := hasCage(t)
			ended, folder := play(t, part, "away", time.Second)
			away := waitForFile(filepath.Join(folder, "away"))
			switch {
			case ended.status != statusTime || !ended.byTime:
				t.Errorf("have %+v", ended)
			case caged:
				if len(ended.alive) > 0 || runs(away) {
					t.Errorf("%d still runs: %+v", away, ended)
				}
			case len(ended.alive) != 1 || ended.alive[0].id != away || ended.alive[0].name == "":
				t.Errorf("want %d, have %+v", away, ended)
			}
		})
	}
}

func TestOneThatEndsByItself(t *testing.T) {
	for part, status := range map[string]int{"status": 7, "killed": 128 + 9} {
		if ended, _ := play(t, part, "", time.Second); ended.status != status || ended.byTime || len(ended.alive) > 0 {
			t.Errorf("%s: have %+v", part, ended)
		}
	}
	ended, folder := play(t, "leaves-one", "", time.Second)
	away := waitForFile(filepath.Join(folder, "away"))
	if ended.status != 3 || len(ended.alive) != 1 || ended.alive[0].id != away || !runs(away) {
		t.Errorf("want %d, have %+v", away, ended)
	}
	if _, err := (harness{command: []string{"no-such-program-here"}}).run(); err == nil {
		t.Error("a program that is not there started")
	}
}

// runner prepares a desk with a harness on the path, which plays a part.
func runner(t *testing.T, part string) (d desk, folder string, args []string) {
	t.Helper()
	d = team(t)
	home, err := filepath.EvalSymlinks(os.Getenv("HOME"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home) // a link in the path of a file is refused
	bin := t.TempDir()
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(program, filepath.Join(bin, "stand-in")); err != nil {
		t.Fatal(err)
	}
	folder = t.TempDir()
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("STAND_IN", part)
	t.Setenv("STAND_IN_FOLDER", folder)
	recipe := filepath.Join(d.outside, "stand.json")
	d.put(recipe, `{"id":"stand","command":"stand-in","install":{"version":"1"},"guidePath":"~/.stand/GUIDE.md"}`)
	d.put(filepath.Join(d.outside, "stand.place.json"), `{"run_args":["run","--","{prompt}"],
		"instructions_args":["--append-system-prompt-file","{file}"],"turns_args":["--max-turns","{turns}"],"turns_needs":["run"]}`)
	return d, folder, []string{"run", "reviewer", "--recipe", recipe, "--", "--version"}
}

func TestRun(t *testing.T) {
	d, _, args := runner(t, "status")
	stdout := d.want(7, []string{"limits.turns  applied       60", "Written for stand 1: ~/.stand/GUIDE.md"}, args...)
	if stdout != "" {
		t.Errorf("the output holds %q", stdout)
	}
	if data, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), ".stand/GUIDE.md")); err != nil || !strings.Contains(string(data), agentText) {
		t.Errorf("have %q, %v", data, err)
	}
	out := filepath.Join(d.outside, "out")
	d.want(7, []string{"Written for stand 1: " + out}, append([]string{"run", "--out", out}, args[1:]...)...)
	d.want(wrongCall, []string{"give the prompt"}, args[:4]...)
	d.want(wrongCall, []string{"give the prompt"}, append(args, "more")...)
	d.want(wrongCall, []string{"--json"}, append([]string{"run", "--json"}, args[1:]...)...)
	d.want(wrongCall, []string{"--recipe"}, "run", "reviewer", "--", "hello")
	d.put(filepath.Join(d.outside, "stand.place.json"), `{}`)
	d.want(faulty, []string{"cannot_apply"}, args...)
}

func TestRunPassesTheArguments(t *testing.T) {
	d, folder, args := runner(t, "status")
	bin := t.TempDir()
	d.put(filepath.Join(bin, "stand-in"), "#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+folder+"/args'\n")
	if err := os.Chmod(filepath.Join(bin, "stand-in"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	d.want(good, nil, args...)
	if data, _ := os.ReadFile(filepath.Join(folder, "args")); string(data) != "--max-turns\n60\nrun\n--\n--version\n" {
		t.Errorf("have %q", data)
	}
}

func TestInterruptReachesTheHarness(t *testing.T) {
	d, folder, args := runner(t, "interrupted")
	command := exec.Command(program, args...)
	command.Dir = d.repo
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	waitForFile(filepath.Join(folder, "interrupted"))
	if err := command.Process.Signal(syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
	command.Wait()
	if status := command.ProcessState.ExitCode(); status != 9 {
		t.Errorf("the status is %d", status)
	}
}

func TestIgnoredSignalStaysIgnored(t *testing.T) {
	d, folder, args := runner(t, "interrupted")
	command := exec.Command("/bin/sh", "-c", `trap "" HUP; exec `+shell(append([]string{program}, args...)))
	command.Dir = d.repo
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	id := waitForFile(filepath.Join(folder, "interrupted"))
	command.Process.Signal(syscall.SIGHUP)
	syscall.Kill(id, syscall.SIGHUP)
	command.Process.Signal(syscall.SIGINT)
	command.Wait()
	if status := command.ProcessState.ExitCode(); status != 9 {
		t.Errorf("the status is %d", status)
	}
}

// TestTerminal starts the command in a terminal of its own, which script gives.
func TestTerminal(t *testing.T) {
	script, err := exec.LookPath("script")
	if err != nil {
		t.Skip("there is no script here")
	}
	d, _, args := runner(t, "terminal")
	broken := t.TempDir()
	d.put(filepath.Join(broken, "stand-in"), "\x00no program")
	if err := os.Chmod(filepath.Join(broken, "stand-in"), 0o755); err != nil {
		t.Fatal(err)
	}
	run := shell(append([]string{program}, args...))
	line := run + "; echo status $?; stand-in; PATH=" + broken + ":$PATH " + run + "; echo broken $?; stand-in; STAND_IN=gives-away " + run + "; echo away $?; stand-in"
	starts := []string{script, "-q", "/dev/null", "/bin/sh", "-c", line}
	if runtime.GOOS == "linux" {
		starts = []string{script, "-qec", line, "/dev/null"}
	}
	command := exec.Command(starts[0], starts[1:]...)
	command.Dir = d.repo
	out, err := command.CombinedOutput()
	// But for the first time the harness runs without the command. So it is in front only if the command took the terminal back.
	if strings.Count(string(out), "in front") != 4 || !strings.Contains(string(out), "status 0") ||
		!strings.Contains(string(out), "broken 1") || !strings.Contains(string(out), "away 0") {
		t.Errorf("have %q, %v", out, err)
	}
}
