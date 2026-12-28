package main

import (
	"bytes"
	"crypto/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// cage is a cgroup that holds a process and all that it starts, also in groups and sessions of their own. It is nil
// where the session may not make one.
type cage struct {
	path   string
	folder *os.File
}

func newCage() *cage {
	data, err := os.ReadFile("/proc/self/cgroup")
	if err != nil {
		return nil
	}
	for line := range strings.Lines(string(data)) {
		own, ok := strings.CutPrefix(strings.TrimSpace(line), "0::")
		if !ok {
			continue
		}
		path := filepath.Join("/sys/fs/cgroup", own, "einherjar-"+rand.Text())
		if os.Mkdir(path, 0o755) != nil {
			return nil
		}
		folder, err := os.Open(path)
		if err != nil {
			os.Remove(path)
			return nil
		}
		return &cage{path, folder}
	}
	return nil
}

// start starts the process in the cage, or without it when the system refuses that.
func (c *cage) start(program string, command []string, attributes *syscall.ProcAttr) (int, error) {
	if c != nil {
		attributes.Sys.UseCgroupFD, attributes.Sys.CgroupFD = true, int(c.folder.Fd())
		if id, err := syscall.ForkExec(program, command, attributes); err == nil {
			return id, nil
		}
		attributes.Sys.UseCgroupFD = false
	}
	return syscall.ForkExec(program, command, attributes)
}

func (c *cage) processes() []int {
	if c == nil {
		return nil
	}
	data, _ := os.ReadFile(filepath.Join(c.path, "cgroup.procs"))
	var found []int
	for _, word := range strings.Fields(string(data)) {
		if id, err := strconv.Atoi(word); err == nil && id > 0 {
			found = append(found, id)
		}
	}
	return found
}

// kill ends everything in the cage at once, also what starts in this moment.
func (c *cage) kill() {
	if c != nil {
		os.WriteFile(filepath.Join(c.path, "cgroup.kill"), []byte("1"), 0)
	}
}

// close removes the cage if it is empty. The system needs a moment after the last process.
func (c *cage) close() {
	if c == nil {
		return
	}
	c.folder.Close()
	for range 50 {
		if os.Remove(c.path) == nil || len(c.processes()) > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// adoptOrphans makes this command the parent of each process whose own parent ended, so that none gets out of sight.
func adoptOrphans() {
	unix.Prctl(unix.PR_SET_CHILD_SUBREAPER, 1, 0, 0, 0)
}

// isOrphan says whether a process came to this command. It starts nothing itself but the harness.
func isOrphan(p process) bool { return p.parent == os.Getpid() }

// carries is false, since isOrphan finds every process here.
func carries(int, string) bool { return false }

func processes() []process {
	folders, _ := filepath.Glob("/proc/[0-9]*/stat")
	var found []process
	for _, path := range folders {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		// The name stands in brackets and can hold brackets itself.
		open, last := bytes.IndexByte(data, '('), bytes.LastIndexByte(data, ')')
		if open < 0 || last < open {
			continue
		}
		fields := strings.Fields(string(data[last+1:]))
		if len(fields) < 20 {
			continue
		}
		number := func(s string) int { n, _ := strconv.Atoi(strings.TrimSpace(s)); return n }
		found = append(found, process{id: number(string(data[:open])), parent: number(fields[1]), group: number(fields[2]),
			start: int64(number(fields[19])), name: string(data[open+1 : last]), dead: fields[0] == "Z" || fields[0] == "X"})
	}
	return found
}
