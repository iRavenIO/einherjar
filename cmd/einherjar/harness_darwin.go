package main

import (
	"bytes"
	"syscall"

	"golang.org/x/sys/unix"
)

// cage holds a process and all that it starts. A Mac has none.
type cage struct{}

func newCage() *cage { return nil }

func (c *cage) start(program string, command []string, attributes *syscall.ProcAttr) (int, error) {
	return syscall.ForkExec(program, command, attributes)
}

func (c *cage) processes() []int { return nil }
func (c *cage) kill()            {}
func (c *cage) close()           {}

func adoptOrphans() {}

// isOrphan is false, since the first process of a Mac takes every orphan.
func isOrphan(process) bool { return false }

// carries says whether a process was started with the mark in its environment. The system does not show the environment
// of its own programs.
func carries(id int, mark string) bool {
	data, err := unix.SysctlRaw("kern.procargs2", id)
	return err == nil && bytes.Contains(data, []byte("\x00"+mark+"\x00"))
}

func processes() []process {
	const dead = 5 // SZOMB of sys/proc.h
	table, _ := unix.SysctlKinfoProcSlice("kern.proc.all")
	var found []process
	for _, p := range table {
		start := p.Proc.P_starttime
		found = append(found, process{id: int(p.Proc.P_pid), parent: int(p.Eproc.Ppid), group: int(p.Eproc.Pgid),
			start: start.Sec*1_000_000 + int64(start.Usec), name: unix.ByteSliceToString(p.Proc.P_comm[:]), dead: p.Proc.P_stat == dead})
	}
	return found
}
