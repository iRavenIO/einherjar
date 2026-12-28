//go:build linux || darwin

package place

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/iRavenIO/brokkr/bundle"

	"github.com/iRavenIO/einherjar/skills"
)

// TestMain also plays another process that writes with the same list.
func TestMain(m *testing.M) {
	if part := os.Getenv("OTHER"); part != "" {
		if err := other(part); err != nil {
			os.Stderr.WriteString(err.Error())
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// placeOf is where a harness of these tests reads, below its own folder.
func placeOf(harness string, skill *skills.Skill) *Planned {
	return &Planned{Profile: "a", GuidePath: "/" + harness + "/GUIDE.md", Text: "for " + harness, SkillsPath: "/" + harness + "/skills",
		Skills: []PlannedSkill{{skill.Name, skill.Digest, skill.Files}}}
}

func other(part string) error {
	root, state, ready := os.Getenv("ROOT"), os.Getenv("STATE"), os.Getenv("READY")
	forever := func() error {
		if err := os.WriteFile(ready, nil, 0o600); err != nil {
			return err
		}
		time.Sleep(time.Hour)
		return nil
	}
	if part == "holds" {
		if _, err := lock(state); err != nil {
			return err
		}
		return forever()
	}
	skill, err := skills.Read(os.Getenv("SKILL"))
	if err != nil {
		return err
	}
	if step, ok := strings.CutPrefix(part, "stops at "); ok {
		return write(placeOf("one", skill), root, state, func(at string) {
			if at == step {
				forever()
			}
		})
	}
	lockWait = 5 * time.Minute // the machine may be slow
	for range 5 {
		if err := Write(placeOf(part, skill), root, state); err != nil {
			return err
		}
	}
	return nil
}

func (m machine) start(part, skill string) (command *exec.Cmd, ready string) {
	m.t.Helper()
	program, err := os.Executable()
	if err != nil {
		m.t.Fatal(err)
	}
	ready = filepath.Join(m.t.TempDir(), "ready")
	command = exec.Command(program)
	command.Env = append(os.Environ(), "OTHER="+part, "ROOT="+m.root, "STATE="+m.state, "SKILL="+skill, "READY="+ready)
	command.Stderr = &strings.Builder{}
	if err := command.Start(); err != nil {
		m.t.Fatal(err)
	}
	m.t.Cleanup(func() { command.Process.Kill(); command.Wait() })
	return command, ready
}

func (m machine) wait(path string) {
	m.t.Helper()
	for range 6000 {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	m.t.Fatal("the other process did not start")
}

// whole looks at the places of the harnesses: each file is there and listed, and nothing else is.
func (m machine) whole(skill *skills.Skill, harnesses ...string) {
	m.t.Helper()
	listed := map[string]bool{}
	for _, f := range m.list() {
		if f.Temporary || f.Before != "" {
			m.t.Errorf("the list has %+v", f)
		}
		inside, _ := filepath.Rel(m.root, f.Path)
		listed[inside] = true
	}
	files := m.files()
	for path := range files {
		if !listed[path] {
			m.t.Errorf("%s is not listed", path)
		}
	}
	if len(files) != len(listed) {
		m.t.Errorf("%d files and %d in the list", len(files), len(listed))
	}
	for _, harness := range harnesses {
		if err := bundle.Check(filepath.Join(m.root, harness, "skills", skill.Name), skill.Digest); err != nil {
			m.t.Error(err)
		}
		if files[harness+"/GUIDE.md"] != "for "+harness {
			m.t.Errorf("%s has %q", harness, files[harness+"/GUIDE.md"])
		}
	}
}

func TestTwoProcesses(t *testing.T) {
	m := newMachine(t)
	folder, skill := source(t, "s", map[string]string{"deep/a": "a", "b": "b"})
	one, _ := m.start("one", folder)
	two, _ := m.start("two", folder)
	for _, command := range []*exec.Cmd{one, two} {
		if err := command.Wait(); err != nil {
			t.Errorf("%v: %s", err, command.Stderr)
		}
	}
	m.whole(skill, "one", "two")
}

// TestLockThatIsNoFile takes a pipe, which a Mac cannot lock.
func TestLockThatIsNoFile(t *testing.T) {
	m := newMachine(t)
	path := m.state + ".lock"
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if free, err := lock(m.state); err == nil {
		free()
	} else if !strings.Contains(err.Error(), path) {
		t.Errorf("have %v", err)
	}
}

func TestListInUse(t *testing.T) {
	m := newMachine(t)
	defer func(before time.Duration) { lockWait = before }(lockWait)
	folder, skill := source(t, "s", nil)
	holder, ready := m.start("holds", folder)
	m.wait(ready)
	lockWait = time.Millisecond
	err := Write(placeOf("one", skill), m.root, m.state)
	if code(err) != CodeInUse || !strings.Contains(err.Error(), "another call still writes") {
		t.Errorf("have %v", err)
	}
	m.holds(map[string]string{})
	if err := holder.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	holder.Wait()
	if err := Write(placeOf("one", skill), m.root, m.state); err != nil {
		t.Errorf("after the end of the other process: %v", err)
	}
}

// TestKill kills a process in the middle of the writing, at each kind of step.
func TestKill(t *testing.T) {
	defer func(before time.Duration) { lockWait = before }(lockWait)
	lockWait = time.Millisecond // a killed process blocks nobody
	const at = "one/skills/s"
	for _, step := range []string{"prepare", "prepared " + at, "renames the list", "look", "remove", "aside " + at, "put " + at, "empty", "last"} {
		t.Run(step, func(t *testing.T) {
			m := newMachine(t)
			_, old := source(t, "s", map[string]string{"deep/a": "1", "gone": "1"})
			folder, next := source(t, "s", map[string]string{"deep/a": "2", "new": "2"})
			if err := Write(placeOf("one", old), m.root, m.state); err != nil {
				t.Fatal(err)
			}
			mine := filepath.Join(m.root, "one/skills/mine/SKILL.md")
			put(t, mine, "mine")
			command, ready := m.start("stops at "+step, folder)
			m.wait(ready)
			if err := command.Process.Signal(syscall.SIGKILL); err != nil {
				t.Fatal(err)
			}
			command.Wait()
			if err := Write(placeOf("one", next), m.root, m.state); err != nil {
				t.Fatal(err)
			}
			if data, err := os.ReadFile(mine); err != nil || string(data) != "mine" {
				t.Errorf("the file of the person: %q, %v", data, err)
			}
			os.RemoveAll(filepath.Dir(mine))
			if beside, err := os.ReadDir(filepath.Dir(m.state)); err != nil || len(beside) != 2 {
				t.Errorf("beside the list: %v, %v", beside, err)
			}
			m.whole(next, "one")
		})
	}
}
