package place

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// machine is a root with a home below it, and the list beside it.
type machine struct {
	t           *testing.T
	root, state string
}

func newMachine(t *testing.T) machine {
	t.Helper()
	t.Setenv("HOME", "/home/kim")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return machine{t, root, filepath.Join(t.TempDir(), "einherjar", "placed.json")}
}

// files returns each file and link below the root with what it holds.
func (m machine) files() map[string]string {
	m.t.Helper()
	found := map[string]string{}
	err := filepath.WalkDir(m.root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		inside, _ := filepath.Rel(m.root, path)
		if entry.Type()&fs.ModeSymlink != 0 {
			found[inside], err = os.Readlink(path)
			return err
		}
		data, err := os.ReadFile(path)
		found[inside] = string(data)
		return err
	})
	if err != nil {
		m.t.Fatal(err)
	}
	return found
}

func (m machine) write(profile, path, text string) error {
	return Write(&Planned{Profile: profile, GuidePath: path, Text: text}, m.root, m.state)
}

func (m machine) must(profile, path, text string) {
	m.t.Helper()
	if err := m.write(profile, path, text); err != nil {
		m.t.Fatal(err)
	}
}

func (m machine) holds(want map[string]string) {
	m.t.Helper()
	if have := m.files(); !maps.Equal(have, want) {
		m.t.Errorf("have %q, want %q", have, want)
	}
}

func (m machine) list() []written {
	m.t.Helper()
	known, err := readList(m.state)
	if err != nil {
		m.t.Fatal(err)
	}
	return known.Files
}

func TestWriteAndSwitch(t *testing.T) {
	m := newMachine(t)
	put(t, filepath.Join(m.root, "etc/other"), "other")
	m.must("a", "/etc/h/GUIDE.md", "a1")
	m.must("a", "~/.h/GUIDE.md", "a2")
	m.holds(map[string]string{"etc/other": "other", "etc/h/GUIDE.md": "a1", "home/kim/.h/GUIDE.md": "a2"})
	m.must("a", "/etc/h/GUIDE.md", "a3")
	m.must("a", "/etc/h/GUIDE.md", "a3")
	want := []written{
		{Path: filepath.Join(m.root, "home/kim/.h/GUIDE.md"), SHA256: digest([]byte("a2")), Profile: "a"},
		{Path: filepath.Join(m.root, "etc/h/GUIDE.md"), SHA256: digest([]byte("a3")), Profile: "a"},
	}
	if have := m.list(); !slices.Equal(have, want) {
		t.Errorf("have %+v", have)
	}
	m.must("b", "/etc/h/GUIDE.md", "b")
	m.holds(map[string]string{"etc/other": "other", "etc/h/GUIDE.md": "b"})
	m.must("c", "/opt/GUIDE.md", "c")
	m.holds(map[string]string{"etc/other": "other", "opt/GUIDE.md": "c"})
	if have := m.list(); len(have) != 1 || have[0].Profile != "c" {
		t.Errorf("have %+v", have)
	}
	if err := os.Remove(filepath.Join(m.root, "opt/GUIDE.md")); err != nil {
		t.Fatal(err)
	}
	m.must("d", "/etc/h/GUIDE.md", "d")
}

func TestWriteRefuses(t *testing.T) {
	const guide = "/etc/h/GUIDE.md"
	link := func(m machine, target, path string) {
		m.t.Helper()
		if err := os.Symlink(target, filepath.Join(m.root, path)); err != nil {
			m.t.Fatal(err)
		}
	}
	plain := &Planned{Profile: "b", GuidePath: guide, Text: "b", GuideOverrides: []string{"~/.h/OVERRIDE.md"}}
	for name, c := range map[string]struct {
		prepare func(machine)
		path    string
		code    string
	}{
		"a foreign file":     {func(m machine) { put(m.t, filepath.Join(m.root, guide), "mine") }, "", CodeExists},
		"a foreign folder":   {func(m machine) { put(m.t, filepath.Join(m.root, guide, "x"), "mine") }, "", CodeExists},
		"a file as a folder": {func(m machine) { put(m.t, filepath.Join(m.root, "etc/h"), "mine") }, "", CodeExists},
		"a changed file": {func(m machine) {
			m.must("b", guide, "b0")
			put(m.t, filepath.Join(m.root, guide), "mine")
		}, "", CodeChanged},
		"a changed file of the profile before": {func(m machine) {
			m.must("a", "/opt/one", "a")
			m.must("a", "/opt/two", "a")
			put(m.t, filepath.Join(m.root, "opt/two"), "mine")
		}, "", CodeChanged},
		"a linked folder above": {func(m machine) {
			put(m.t, filepath.Join(m.root, "real/h/x"), "x")
			link(m, "real", "etc")
		}, "", CodeLink},
		"a linked folder": {func(m machine) {
			put(m.t, filepath.Join(m.root, "etc/x"), "x")
			link(m, t.TempDir(), "etc/h")
		}, "", CodeLink},
		"a linked target": {func(m machine) {
			put(m.t, filepath.Join(m.root, "etc/h/x"), "x")
			link(m, "x", guide)
		}, "", CodeLink},
		"a link to nothing": {func(m machine) {
			put(m.t, filepath.Join(m.root, "etc/h/x"), "x")
			link(m, "none", guide)
		}, "", CodeLink},
		"a target that became a link": {func(m machine) {
			m.must("a", "/opt/one", "a")
			put(m.t, filepath.Join(m.root, "opt/x"), "a")
			if err := os.Remove(filepath.Join(m.root, "opt/one")); err != nil {
				m.t.Fatal(err)
			}
			link(m, "x", "opt/one")
		}, "", CodeLink},
		"an override": {func(m machine) { put(m.t, filepath.Join(m.root, "home/kim/.h/OVERRIDE.md"), "") }, "", CodeOverride},
		"a linked override": {func(m machine) {
			put(m.t, filepath.Join(m.root, "home/kim/.h/x"), "")
			link(m, "none", "home/kim/.h/OVERRIDE.md")
		}, "", CodeOverride},
		"a way out":              {nil, "/../../out", CodeOutside},
		"a way out of the home":  {nil, "~/../../../out", CodeOutside},
		"a way out and in again": {nil, "/etc/../GUIDE.md", CodeOutside},
		"a relative path":        {nil, "GUIDE.md", CodeOutside},
		"another home":           {nil, "~lee/GUIDE.md", CodeOutside},
		"the root":               {nil, "/", CodeOutside},
		"a folder":               {nil, "/etc/h/", CodeOutside},
		"no path":                {nil, "", CodeOutside},
		"a list with a path twice": {func(m machine) {
			m.must("a", guide, "a")
			files := m.list()
			files = append(files, written{Path: m.root + "/etc/./h/GUIDE.md", SHA256: files[0].SHA256, Profile: "a"})
			if err := writeList(m.state, files, func(string) {}); err != nil {
				m.t.Fatal(err)
			}
		}, "", CodeList},
		"a list with the same path twice": {func(m machine) {
			m.must("a", guide, "a")
			if err := writeList(m.state, append(m.list(), m.list()...), func(string) {}); err != nil {
				m.t.Fatal(err)
			}
		}, "", CodeList},
		"a broken list": {func(m machine) { put(m.t, m.state, "{}") }, "", CodeList},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			if c.prepare != nil {
				c.prepare(m)
			}
			before := m.files()
			state, _ := os.ReadFile(m.state)
			p := *plain
			if c.prepare == nil {
				p.GuidePath = c.path
			}
			if err := Write(&p, m.root, m.state); code(err) != c.code {
				t.Errorf("have %v, want %s", err, c.code)
			}
			m.holds(before)
			if after, _ := os.ReadFile(m.state); string(after) != string(state) {
				t.Errorf("the list changed: %s", after)
			}
		})
	}
	m := newMachine(t)
	p := *plain
	p.GuideOverrides = []string{"~/../x"}
	if err := Write(&p, m.root, m.state); code(err) != CodeOutside {
		t.Error(err)
	}
}

func TestListOfAnotherRoot(t *testing.T) {
	one := newMachine(t)
	two := newMachine(t)
	two.state = one.state
	one.must("a", "/GUIDE.md", "a")
	two.must("b", "/GUIDE.md", "b")
	one.holds(map[string]string{"GUIDE.md": "a"})
	if len(one.list()) != 2 {
		t.Errorf("have %+v", one.list())
	}
}

func TestStopInBetween(t *testing.T) {
	m := newMachine(t)
	m.must("a", "/GUIDE.md", "old")
	files := m.list()
	files[0].Before, files[0].SHA256 = files[0].SHA256, digest([]byte("new"))
	if err := writeList(m.state, files, func(string) {}); err != nil {
		t.Fatal(err)
	}
	m.must("b", "/GUIDE.md", "later")
	m.holds(map[string]string{"GUIDE.md": "later"})
	if have := m.list(); len(have) != 1 || have[0].Before != "" {
		t.Errorf("have %+v", have)
	}
}

func TestOut(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "out")
	p := plan(t, "claude-code")
	p.Skills = nil
	path, command, err := Out(p, folder)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"claude", "--model", "opus", "--effort", "high", "--append-system-prompt-file", path}
	if data, _ := os.ReadFile(path); string(data) != p.Text || !slices.Equal(command, want) ||
		path != filepath.Join(folder, "instructions.md") {
		t.Errorf("have %q, %q", path, command)
	}
	p.InstructionsArgs = nil
	p.Text = strings.Replace(p.Text, "review", "check", 1)
	if path, command, err = Out(p, folder); err != nil || command != nil {
		t.Errorf("have %q, %q, %v", path, command, err)
	}
	if data, _ := os.ReadFile(path); string(data) != p.Text {
		t.Errorf("have %s", data)
	}

	layer := t.TempDir()
	put(t, filepath.Join(layer, "instructions.md"), "Review the diff.\n")
	if _, _, err := Out(p, layer); code(err) != CodeExists {
		t.Errorf("over the text of a layer: %v", err)
	}
	notes := t.TempDir()
	put(t, filepath.Join(notes, "instructions.md"), "===== My own notes\n\nText.\n")
	if _, _, err := Out(p, notes); code(err) != CodeExists {
		t.Errorf("over the notes of a person: %v", err)
	}
	linked := t.TempDir()
	if err := os.Symlink(path, filepath.Join(linked, "instructions.md")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Out(p, linked); code(err) != CodeLink {
		t.Errorf("over a link: %v", err)
	}
}

// folders returns each folder below the root.
func (m machine) folders() []string {
	m.t.Helper()
	var found []string
	err := filepath.WalkDir(m.root, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && entry.IsDir() {
			found = append(found, path)
		}
		return err
	})
	if err != nil {
		m.t.Fatal(err)
	}
	return found
}

func TestFailureLosesNothing(t *testing.T) {
	for name, fail := range map[string]func(machine) error{
		"a name that is too long": func(m machine) error { return m.write("b", "/two/three/"+strings.Repeat("x", 300), "b") },
		"a control in the name":   func(m machine) error { return m.write("b", "/two/\x1b"+strings.Repeat("x", 300), "b") },
		"a list that cannot be written": func(m machine) error {
			if os.Getuid() == 0 {
				m.t.Skip("root writes everywhere")
			}
			folder := filepath.Dir(m.state)
			if err := os.Chmod(folder, 0o500); err != nil {
				m.t.Fatal(err)
			}
			defer os.Chmod(folder, 0o700)
			return m.write("b", "/two/GUIDE.md", "b")
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			m.must("a", "/one/GUIDE.md", "a")
			folders := m.folders()
			err := fail(m)
			if err == nil {
				t.Fatal("no error")
			}
			if strings.ContainsFunc(err.Error(), func(r rune) bool { return r < ' ' }) {
				t.Errorf("a raw control character: %q", err.Error())
			}
			m.holds(map[string]string{"one/GUIDE.md": "a"})
			if have := m.folders(); !slices.Equal(have, folders) {
				t.Errorf("have the folders %q", have)
			}
			m.must("b", "/two/GUIDE.md", "b")
			m.holds(map[string]string{"two/GUIDE.md": "b"})
		})
	}
}

func TestLongText(t *testing.T) {
	m := newMachine(t)
	if err := m.write("a", "/GUIDE.md", strings.Repeat("a", maxText+1)); code(err) != CodeCannotApply {
		t.Error(err)
	}
	m.holds(map[string]string{})
	m.must("a", "/GUIDE.md", strings.Repeat("a", maxText))
	m.must("a", "/GUIDE.md", "b")
}

func TestRemoveLooksAgain(t *testing.T) {
	m := newMachine(t)
	m.must("a", "/one/GUIDE.md", "a")
	put(t, filepath.Join(m.root, "one/GUIDE.md"), "mine")
	if err := removeFile(m.root, m.list()[0]); code(err) != CodeChanged {
		t.Errorf("have %v", err)
	}
	m.holds(map[string]string{"one/GUIDE.md": "mine"})
}

func TestStopBeforeTheRemoval(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root removes everywhere")
	}
	m := newMachine(t)
	m.must("a", "/one/GUIDE.md", "a")
	folder := filepath.Join(m.root, "one")
	if err := os.Chmod(folder, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(folder, 0o700)
	if err := m.write("b", "/two/GUIDE.md", "b"); err == nil || code(err) != "" {
		t.Fatalf("have %v", err)
	}
	m.holds(map[string]string{"one/GUIDE.md": "a"})
	if !slices.ContainsFunc(m.list(), func(f written) bool { return f.Path == filepath.Join(folder, "GUIDE.md") }) {
		t.Errorf("the list forgot the file: %+v", m.list())
	}
	if err := os.Chmod(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	m.must("b", "/two/GUIDE.md", "b")
	m.holds(map[string]string{"two/GUIDE.md": "b"})
}
