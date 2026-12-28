package place

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/iRavenIO/brokkr/bundle"

	"github.com/iRavenIO/einherjar/layers"
	"github.com/iRavenIO/einherjar/profile"
	"github.com/iRavenIO/einherjar/skills"
)

const skillsAt = "home/kim/.h/skills/"

// source writes the folder of a skill and reads it.
func source(t *testing.T, name string, files map[string]string) (string, *skills.Skill) {
	t.Helper()
	folder := filepath.Join(t.TempDir(), name)
	put(t, filepath.Join(folder, "SKILL.md"), "---\nname: "+name+"\ndescription: d\n---\n")
	for path, text := range files {
		put(t, filepath.Join(folder, path), text)
	}
	skill, err := skills.Read(folder)
	if err != nil {
		t.Fatal(err)
	}
	return folder, skill
}

func planOf(t *testing.T, name string, all ...*skills.Skill) *Planned {
	t.Helper()
	merged := &layers.Merged{Profile: name, Text: name}
	found := map[string]*skills.Skill{}
	for _, skill := range all {
		merged.Skills = append(merged.Skills, layers.Skill{Name: skill.Name, Digest: skill.Digest})
		found[skill.Name] = skill
	}
	p, err := Plan(merged, &Recipe{ID: "h", Command: "h", GuidePath: "/h/GUIDE.md"}, &Extra{SkillsPath: "~/.h/skills"}, found, Place{})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (m machine) place(p *Planned) {
	m.t.Helper()
	if err := Write(p, m.root, m.state); err != nil {
		m.t.Fatal(err)
	}
}

func TestSkillIsPlaced(t *testing.T) {
	m := newMachine(t)
	folder, skill := source(t, "one", map[string]string{"scripts/run": "#!/bin/sh\n", "scripts/plain": "a\n"})
	if err := os.Chmod(filepath.Join(folder, "scripts/plain"), 0o755); err != nil {
		t.Fatal(err)
	}
	p := planOf(t, "a", skill)
	put(t, filepath.Join(folder, "scripts/plain"), "changed after the reading\n")
	put(t, filepath.Join(folder, "more"), "")
	m.place(p)
	m.place(p)
	if err := bundle.Check(filepath.Join(m.root, skillsAt, "one"), skill.Digest); err != nil {
		t.Error(err)
	}
	for path, want := range map[string]bool{"scripts/run": true, "scripts/plain": false, "SKILL.md": false} {
		if info, err := os.Stat(filepath.Join(m.root, skillsAt, "one", path)); err != nil || (info.Mode()&0o111 != 0) != want {
			t.Errorf("%s: have %v, %v", path, info.Mode(), err)
		}
	}
	if list := m.list(); len(list) != 4 || slices.ContainsFunc(list, func(f written) bool { return f.Profile != "a" }) {
		t.Errorf("have %+v", list)
	}
}

func TestSkillsOfAnotherProfileGo(t *testing.T) {
	m := newMachine(t)
	put(t, filepath.Join(m.root, skillsAt, "mine/SKILL.md"), "mine")
	_, one := source(t, "one", map[string]string{"scripts/deep/run": "a"})
	_, two := source(t, "two", nil)
	m.place(planOf(t, "a", one, two))
	m.place(planOf(t, "b", two))
	head := func(name string) string { return "---\nname: " + name + "\ndescription: d\n---\n" }
	m.holds(map[string]string{"h/GUIDE.md": "b", skillsAt + "mine/SKILL.md": "mine", skillsAt + "two/SKILL.md": head("two")})
	m.place(planOf(t, "c"))
	m.holds(map[string]string{"h/GUIDE.md": "c", skillsAt + "mine/SKILL.md": "mine"})
	if entries, err := os.ReadDir(filepath.Join(m.root, skillsAt)); err != nil || len(entries) != 1 {
		t.Errorf("folders are left: %v, %v", entries, err)
	}
}

func TestNewVersionOfASkill(t *testing.T) {
	m := newMachine(t)
	_, before := source(t, "one", map[string]string{"a/old": "old", "same": "same", "text": "1"})
	_, after := source(t, "one", map[string]string{"a/new": "new", "same": "same", "text": "2"})
	_, dropped := source(t, "two", nil)
	m.place(planOf(t, "a", before, dropped))

	// Another harness keeps the skills in another folder, and the same profile keeps both.
	other := planOf(t, "a", before)
	other.GuidePath, other.SkillsPath = "/other/GUIDE.md", "/other/skills"
	m.place(other)
	m.place(planOf(t, "a", after))
	if err := bundle.Check(filepath.Join(m.root, skillsAt, "one"), after.Digest); err != nil {
		t.Error(err)
	}
	if err := bundle.Check(filepath.Join(m.root, "other/skills/one"), before.Digest); err != nil {
		t.Error(err)
	}
	if _, err := os.Lstat(filepath.Join(m.root, skillsAt, "two")); err == nil {
		t.Error("the skill that the profile dropped is still there")
	}
}

func TestSkillsThatAreNotWritten(t *testing.T) {
	for name, c := range map[string]struct {
		prepare func(m machine, folder string)
		code    string
	}{
		"a folder of somebody else": {func(m machine, folder string) {
			put(m.t, filepath.Join(folder, "notes.md"), "mine")
		}, CodeExists},
		"the same bytes of somebody else": {func(m machine, folder string) {
			put(m.t, filepath.Join(folder, "SKILL.md"), "---\nname: one\ndescription: d\n---\n")
		}, CodeExists},
		"a file more in ours": {func(m machine, folder string) {
			_, skill := source(m.t, "one", nil)
			m.place(planOf(m.t, "a", skill))
			put(m.t, filepath.Join(folder, "deep/more.md"), "mine")
		}, CodeExists},
		"a changed file in ours": {func(m machine, folder string) {
			_, skill := source(m.t, "one", nil)
			m.place(planOf(m.t, "a", skill))
			put(m.t, filepath.Join(folder, "SKILL.md"), "mine")
		}, CodeChanged},
		"a link in the place of the folder": {func(m machine, folder string) {
			put(m.t, filepath.Join(m.root, skillsAt, "x"), "")
			if err := os.Symlink(m.t.TempDir(), folder); err != nil {
				m.t.Fatal(err)
			}
		}, CodeLink},
		"a link in ours": {func(m machine, folder string) {
			_, skill := source(m.t, "one", nil)
			m.place(planOf(m.t, "a", skill))
			if err := os.Symlink("SKILL.md", filepath.Join(folder, "more.md")); err != nil {
				m.t.Fatal(err)
			}
		}, CodeLink},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			c.prepare(m, filepath.Join(m.root, skillsAt, "one"))
			before := m.files()
			_, one := source(t, "one", map[string]string{"new": "new"})
			_, first := source(t, "a-first", nil)
			for _, profile := range []string{"a", "b"} {
				if err := Write(planOf(t, profile, first, one), m.root, m.state); code(err) != c.code {
					t.Errorf("want %s, have %v", c.code, err)
				}
			}
			if after := m.files(); !maps.Equal(before, after) {
				t.Errorf("have %q, before %q", after, before)
			}
		})
	}
}

func TestSkillsWithoutARightToWrite(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes everywhere")
	}
	m := newMachine(t)
	_, one := source(t, "one", nil)
	_, two := source(t, "two", nil)
	m.place(planOf(t, "a", two))
	before, list := m.files(), m.list()
	folder := filepath.Join(m.root, skillsAt)
	if err := os.Chmod(folder, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(folder, 0o700)
	if err := Write(planOf(t, "a", one, two), m.root, m.state); err == nil {
		t.Fatal("a folder without a right to write was written")
	}
	m.holds(before)
	if have := m.list(); !slices.Equal(have, list) {
		t.Errorf("have %+v, before %+v", have, list)
	}
	if err := os.Chmod(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	m.place(planOf(t, "a", one, two))
}

// versions returns a skill and a new version in which files become folders and names change their letters.
func versions(t *testing.T) (before, next *skills.Skill) {
	_, before = source(t, "one", map[string]string{"a": "1", "b/c": "1", "Docs/x": "1", "Readme.md": "1", "same": "1", "text": "1"})
	_, next = source(t, "one", map[string]string{"a/b": "2", "b": "2", "docs/y": "2", "README.md": "2", "same": "1", "text": "2"})
	return before, next
}

func (m machine) hasSkill(skill *skills.Skill) {
	m.t.Helper()
	if err := bundle.Check(filepath.Join(m.root, skillsAt, skill.Name), skill.Digest); err != nil {
		m.t.Error(err)
	}
}

func TestNamesChangeTheirKind(t *testing.T) {
	before, next := versions(t)
	for _, profile := range []string{"a", "b"} {
		m := newMachine(t)
		m.place(planOf(t, "a", before))
		m.place(planOf(t, profile, next))
		m.hasSkill(next)
		m.place(planOf(t, "a", before))
		m.hasSkill(before)
	}
}

// TestStopAtEachStep ends a call at each step as a machine does that goes off, so nothing is tidied up.
func TestStopAtEachStep(t *testing.T) {
	before, next := versions(t)
	_, dropped := source(t, "dropped", map[string]string{"deep/x": "x"})
	stop := func(m machine, profile, at string) (steps []string) {
		defer func() {
			if r := recover(); r != nil && r != at {
				panic(r)
			}
		}()
		err := write(planOf(t, profile, next), m.root, m.state, func(step string) {
			steps = append(steps, step)
			if step == at {
				panic(at)
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		return steps
	}
	start := func(t *testing.T) machine {
		m := newMachine(t)
		put(t, filepath.Join(m.root, skillsAt, "mine/SKILL.md"), "mine")
		m.place(planOf(t, "a", before, dropped))
		return m
	}
	steps := stop(start(t), "a", "")
	if len(steps) < 10 {
		t.Fatalf("have the steps %q", steps)
	}
	for _, at := range steps {
		for _, profile := range []string{"a", "b"} {
			t.Run(at+" "+profile, func(t *testing.T) {
				again := start(t)
				stop(again, profile, at)
				again.place(planOf(t, profile, next))
				again.hasSkill(next)

				other := start(t)
				stop(other, profile, at)
				other.place(planOf(t, "c"))
				other.holds(map[string]string{"h/GUIDE.md": "c", skillsAt + "mine/SKILL.md": "mine"})

				for m, want := range map[machine]int{again: 2, other: 1} {
					if entries, err := os.ReadDir(filepath.Join(m.root, skillsAt)); err != nil || len(entries) != want {
						t.Errorf("have %v, %v", entries, err)
					}
					for _, f := range m.list() {
						if _, err := os.Lstat(f.Path); err != nil || f.Before != "" {
							t.Errorf("the list has %+v, %v", f, err)
						}
					}
				}
			})
		}
	}
}

func TestChangeDuringTheCall(t *testing.T) {
	before, next := versions(t)
	for _, path := range []string{"h/GUIDE.md", skillsAt + "one/a", skillsAt + "one/more"} {
		for _, at := range []string{"look", "put"} {
			t.Run(path+" "+at, func(t *testing.T) {
				m := newMachine(t)
				m.place(planOf(t, "a", before))
				err := write(planOf(t, "a", next), m.root, m.state, func(step string) {
					if step == at {
						put(t, filepath.Join(m.root, path), "mine")
					}
				})
				if err == nil || at == "look" && code(err) != CodeChanged || at == "put" && code(err) != "" {
					t.Errorf("have %v", err)
				}
				files := m.files()
				if files[path] != "mine" {
					t.Errorf("the change is lost: %q", files)
				}
				for name := range files {
					if strings.Contains(name, ".einherjar-") {
						t.Errorf("%s is left", name)
					}
				}
			})
		}
	}
}

// TestStopWithAFileOfThePerson stops while the old folder is aside and holds something that is not on the list.
func TestStopWithAFileOfThePerson(t *testing.T) {
	before, next := versions(t)
	aside := func(m machine) string {
		at := slices.IndexFunc(m.list(), func(f written) bool { return f.Temporary && f.Folder != "" })
		return m.list()[at].Path
	}
	for _, name := range []string{"notes.md", "text"} {
		for _, wayBack := range []bool{true, false} {
			for _, profile := range []string{"a", "b", "c"} {
				t.Run(fmt.Sprint(name, " ", wayBack, " ", profile), func(t *testing.T) {
					m := newMachine(t)
					m.place(planOf(t, "a", before))
					var mine string
					func() {
						defer func() { recover() }()
						err := write(planOf(t, "a", next), m.root, m.state, func(step string) {
							if step != "aside "+skillsAt+"one" {
								return
							}
							mine = filepath.Join(aside(m), name)
							put(t, mine, "mine")
							if wayBack {
								panic("off")
							}
							put(t, filepath.Join(m.root, skillsAt, "one/x"), "mine too")
						})
						if err == nil || code(err) != "" {
							t.Errorf("have %v", err)
						}
					}()
					if !wayBack {
						if err := os.RemoveAll(filepath.Join(m.root, skillsAt, "one")); err != nil {
							t.Fatal(err)
						}
					}
					plan := planOf(t, profile)
					if profile != "c" {
						plan = planOf(t, profile, next)
					}
					if err := Write(plan, m.root, m.state); code(err) != CodeChanged || !strings.Contains(err.Error(), mine) {
						t.Fatalf("have %v", err)
					}
					if data, err := os.ReadFile(mine); err != nil || string(data) != "mine" {
						t.Errorf("the file is lost: %v", err)
					}
					if err := os.Remove(mine); err != nil {
						t.Fatal(err)
					}
					m.place(plan)
					if _, err := os.Lstat(filepath.Dir(mine)); err == nil {
						t.Error("the old folder is left")
					}
				})
			}
		}
	}
}

func TestFilesWithTheFormOfATemporaryName(t *testing.T) {
	m := newMachine(t)
	const name = ".einherjar-ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	_, one := source(t, "one", map[string]string{name: "a"})
	m.place(planOf(t, "a", one))
	m.place(planOf(t, "a", one))
	m.hasSkill(one)
	put(t, filepath.Join(m.root, skillsAt, "one", ".einherjar-ZZZZZZZZZZZZZZZZZZZZZZZZZZ"), "mine")
	if err := Write(planOf(t, "a", one), m.root, m.state); code(err) != CodeExists {
		t.Errorf("have %v", err)
	}
	list := append(m.list(), written{Path: filepath.Join(m.root, skillsAt, "mine"), Temporary: true})
	if err := writeList(m.state, list, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if err := Write(planOf(t, "a", one), m.root, m.state); code(err) != CodeList {
		t.Errorf("have %v", err)
	}
}

func TestPlansThatCannotBeWritten(t *testing.T) {
	_, one := source(t, "one", nil)
	made := func(name string, files ...bundle.File) *skills.Skill {
		list, _ := bundle.ListOf(files)
		return &skills.Skill{Name: name, Digest: bundle.Digest(list), Files: files}
	}
	for name, c := range map[string]struct {
		change func(p *Planned)
		code   string
	}{
		"no bytes":                       {func(p *Planned) { p.Skills[0].Files = nil }, CodeCannotApply},
		"other bytes":                    {func(p *Planned) { p.Skills[0].Files = made("one", bundle.File{Path: "a"}).Files }, CodeCannotApply},
		"instructions in a skill":        {func(p *Planned) { p.GuidePath = "~/.h/skills/one/GUIDE.md" }, CodeCannotApply},
		"instructions in a skill, large": {func(p *Planned) { p.GuidePath = "~/.H/skills/ONE/GUIDE.md" }, CodeCannotApply},
		"a name that leaves":             {func(p *Planned) { p.Skills[0].Name = "../one" }, CodeOutside},
		"a name of two parts":            {func(p *Planned) { p.Skills[0].Name = "one/two" }, CodeOutside},
		"the name of the folder":         {func(p *Planned) { p.Skills[0].Name = "." }, CodeOutside},
		"no folder for skills":           {func(p *Planned) { p.SkillsPath = "" }, CodeOutside},
		"a file that leaves": {func(p *Planned) {
			skill := made("one", bundle.File{Path: "../../x", Content: []byte("x")})
			p.Skills[0].Files, p.Skills[0].Digest = skill.Files, skill.Digest
		}, CodeCannotApply},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			m.place(planOf(t, "a", one))
			before := m.files()
			p := planOf(t, "a", one)
			c.change(p)
			if err := Write(p, m.root, m.state); code(err) != c.code {
				t.Errorf("have %v, want %s", err, c.code)
			}
			m.holds(before)
		})
	}
}

func TestPlanOfSkills(t *testing.T) {
	_, skill := source(t, "one", nil)
	other := *skill
	other.Files = []bundle.File{{Path: "SKILL.md", Content: []byte("other")}}
	merged := &layers.Merged{Profile: "a", Skills: []layers.Skill{{Name: "one", Digest: skill.Digest,
		Source:  layers.Source{Kind: profile.KindBase, Name: "acme"},
		PutAway: []layers.Other{{Digest: "sha256:x", Source: layers.Source{Kind: profile.KindProfile, Name: "a"}}}}}}
	recipe := func(path string) *Recipe {
		r := &Recipe{ID: "h", Command: "h", GuidePath: "/h"}
		r.Files.Skill = path
		return r
	}
	good := map[string]*skills.Skill{"one": skill}
	for name, c := range map[string]struct {
		path  string
		found map[string]*skills.Skill
		code  string
	}{
		"no folder for skills": {"", good, CodeCannotApply},
		"no bytes":             {"/s/{name}/SKILL.md", nil, CodeCannotApply},
		"other bytes":          {"/s/{name}/SKILL.md", map[string]*skills.Skill{"one": &other}, CodeCannotApply},
		"another path":         {"/s/{name}.md", good, CodeRecipe},
	} {
		if p, err := Plan(merged, recipe(c.path), nil, c.found, Place{}); code(err) != c.code || p != nil {
			t.Errorf("%s: want %s, have %v", name, c.code, err)
		}
	}
	p, err := Plan(merged, recipe("/s/{name}/SKILL.md"), nil, good, Place{})
	if err != nil || p.SkillsPath != "/s" {
		t.Fatalf("have %+v, %v", p, err)
	}
	if line := p.Report.line("skills"); line.Word != Applied || line.Value != "one" {
		t.Errorf("have %+v", line)
	}
	want := "sha256:x from the profile a was put away: the base acme names another one first"
	if line := p.Report.line("skill one"); line.Word != NotApplied || line.Reason != want {
		t.Errorf("have %+v", line)
	}
	if p, err = Plan(merged, recipe("/s/{name}/SKILL.md"), &Extra{SkillsPath: "/mine"}, good, Place{}); err != nil || p.SkillsPath != "/mine" {
		t.Errorf("have %+v, %v", p, err)
	}
	out := filepath.Join(t.TempDir(), "out")
	if _, _, err := Out(p, out); code(err) != CodeCannotApply {
		t.Errorf("have %v", err)
	}
	if _, err := os.Lstat(out); err == nil {
		t.Error("a refused call made a folder")
	}
	for _, path := range []string{"skills", "/a/../b", "~"} {
		p.SkillsPath = path
		if err := Write(p, t.TempDir(), filepath.Join(t.TempDir(), "list")); code(err) != CodeOutside || !strings.Contains(err.Error(), "path") {
			t.Errorf("%s: have %v", path, err)
		}
	}
}
