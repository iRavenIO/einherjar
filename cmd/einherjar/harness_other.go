//go:build !linux && !darwin

package main

import (
	"errors"
	"os"
	"time"
)

type harness struct {
	command      []string
	over         <-chan time.Time
	grace        time.Duration
	in, out, err *os.File
}

type ending struct {
	status int
	byTime bool
	alive  []process
}

type process struct {
	id   int
	name string
}

func (h harness) run() (ending, error) {
	return ending{}, errors.New("this command starts a harness on Linux and on a Mac only")
}
