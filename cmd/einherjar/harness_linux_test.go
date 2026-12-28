package main

import (
	"os"
	"testing"
)

func TestTheCage(t *testing.T) {
	if !hasCage(t) {
		t.Skip("no cgroup here that this user may use")
	}
	cage := newCage()
	cage.close()
	if _, err := os.Stat(cage.path); err == nil {
		t.Error("an empty cgroup is left")
	}
}
