package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/iRavenIO/brokkr/bundle"
	xhtml "golang.org/x/net/html"

	"github.com/iRavenIO/einherjar/layers"
	"github.com/iRavenIO/einherjar/profile"
	"github.com/iRavenIO/einherjar/skills"
)

var program string

func TestMain(m *testing.M) {
	if part := os.Getenv("STAND_IN"); part != "" {
		os.Exit(standIn(part))
	}
	folder, err := os.MkdirTemp("", "einherjar")
	if err != nil {
		panic(err)
	}
	program = filepath.Join(folder, "einherjar")
	if out, err := exec.Command("go", "build", "-o", program, ".").CombinedOutput(); err != nil {
		panic(fmt.Sprintf("%v: %s", err, out))
	}
	status := m.Run()
	os.RemoveAll(folder)
	os.Exit(status)
}

const (
	baseText   = "Never paste customer data.\n"
	agentText  = "Review the diff.\n"
	personText = "Answer in German.\n"
)

// desk is a repository of a team, a person's home and a root to write below.
type desk struct {
	t                *testing.T
	repo, own, root  string
	recipes, outside string
}

func newDesk(t *testing.T) desk {
	t.Helper()
	recipes, err := filepath.Abs("../../testdata/recipes")
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	own, err := ownFolder()
	if err != nil {
		t.Fatal(err)
	}
	return desk{t, t.TempDir(), own, t.TempDir(), recipes, t.TempDir()}
}

// team is a desk with a base, two profiles and a person's layer.
func team(t *testing.T) desk {
	d := newDesk(t)
	d.layer(filepath.Join(d.repo, "bases/acme"), `"kind":"base","name":"acme","description":"d"`, baseText)
	for _, name := range []string{"reviewer", "writer"} {
		d.layer(filepath.Join(d.repo, "profiles", name), `"kind":"profile","name":"`+name+`","description":"d",
			"model":{"name":"large","effort":"high","by_agent":{"claude-code":{"model":"opus"}}},
			"limits":{"turns":60},"open":["model.effort"]`, agentText)
	}
	d.person("mine", `"for":"*","model":{"effort":"low"}`, personText)
	return d
}

func (d desk) put(path, data string) {
	d.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		d.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		d.t.Fatal(err)
	}
}

func (d desk) layer(folder, head, text string) {
	d.t.Helper()
	d.put(filepath.Join(folder, profile.HeadFile), `{"schema":1,`+head+`}`)
	d.put(filepath.Join(folder, profile.InstructionsFile), text)
}

func (d desk) person(name, head, text string) {
	d.t.Helper()
	d.layer(filepath.Join(d.own, "person", name), `"kind":"person",`+head, text)
}

// run starts the built command in the repository.
func (d desk) run(args ...string) (status int, stdout, stderr string) {
	d.t.Helper()
	command := exec.Command(program, args...)
	command.Dir = d.repo
	var out, err strings.Builder
	command.Stdout, command.Stderr = &out, &err
	if problem := command.Run(); problem != nil {
		var exit *exec.ExitError
		if !errors.As(problem, &exit) {
			d.t.Fatal(problem)
		}
	}
	return command.ProcessState.ExitCode(), out.String(), err.String()
}

// want runs the command and looks for texts in what it prints, on either way out.
func (d desk) want(status int, texts []string, args ...string) string {
	d.t.Helper()
	have, stdout, stderr := d.run(args...)
	if have != status {
		d.t.Errorf("%q: the status is %d, not %d: %s%s", args, have, status, stdout, stderr)
	}
	for _, text := range texts {
		if !strings.Contains(stdout+stderr, text) {
			d.t.Errorf("%q does not print %q: %s%s", args, text, stdout, stderr)
		}
	}
	return stdout
}

func (d desk) recipe(name string) string { return filepath.Join(d.recipes, name+".json") }

// files returns the files below the root.
func (d desk) files() []string {
	d.t.Helper()
	var found []string
	err := filepath.WalkDir(d.root, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			inside, _ := filepath.Rel(d.root, path)
			found = append(found, inside)
		}
		return err
	})
	if err != nil {
		d.t.Fatal(err)
	}
	return found
}

func TestFromAnEmptyFolder(t *testing.T) {
	d := newDesk(t)
	d.want(good, []string{"profiles/reader"}, "init", "reader")
	d.want(good, []string{"No fault in 1 folders."}, "check")
	d.want(good, []string{"===== profile reader =====", "limits.turns"}, "show", "reader")
	out := filepath.Join(d.outside, "with space")
	d.want(good, []string{"claude --effort high --append-system-prompt-file '" + out + "/instructions.md'", "not_applied"},
		"place", "reader", "--recipe", d.recipe("claude-code"), "--out", out)
	data, err := os.ReadFile(filepath.Join(out, "instructions.md"))
	if err != nil || !strings.HasPrefix(string(data), "===== profile reader =====\n") {
		t.Errorf("have %q, %v", data, err)
	}
	d.want(good, []string{"does not say how"}, "place", "reader", "--recipe", d.recipe("codex"), "--out", out)
}

func TestInit(t *testing.T) {
	d := team(t)
	d.put(filepath.Join(d.repo, "profiles/reviewer", profile.CasesFile),
		`{"schema":1,"cases":[{"name":"a","prompt":"p","must":["m"]}]}`)
	d.want(good, nil, "init", "second", "--from", "profiles/reviewer")
	first, err := os.ReadFile(filepath.Join(d.repo, "profiles/reviewer", profile.HeadFile))
	if err != nil {
		t.Fatal(err)
	}
	second, err := os.ReadFile(filepath.Join(d.repo, "profiles/second", profile.HeadFile))
	if err != nil || string(second) != strings.Replace(string(first), `"name":"reviewer"`, `"name":"second"`, 1) {
		t.Errorf("have %s, %v", second, err)
	}
	layer, err := profile.Read(filepath.Join(d.repo, "profiles/second"))
	if err != nil || len(layer.Cases) != 1 || layer.Instructions != agentText {
		t.Errorf("have %+v, %v", layer, err)
	}
	d.want(faulty, []string{"target_exists"}, "init", "second")
	d.want(faulty, []string{"profile_invalid", `"base"`}, "init", "third", "--from", "bases/acme")
	empty := newDesk(t)
	for _, name := range []string{"Bad", strings.Repeat("a", 300)} {
		empty.want(faulty, nil, "init", name)
		if entries, err := os.ReadDir(empty.repo); err != nil || len(entries) > 0 {
			t.Errorf("a refused profile left %v, %v", entries, err)
		}
	}
	d.want(faulty, []string{"profile_invalid", `"name"`}, "init", "Third")
	if _, err := os.Lstat(filepath.Join(d.repo, "profiles/Third")); err == nil {
		t.Error("a refused profile was left behind")
	}
}

func TestCheck(t *testing.T) {
	d := team(t)
	d.want(good, []string{"No fault in 3 folders."}, "check")
	d.want(good, nil, "check", "bases/acme")
	d.want(good, []string{"[]"}, "check", "--json")
	d.put(filepath.Join(d.repo, "bases/README.md"), "About the bases.\n")
	d.want(good, nil, "check")

	d.layer(filepath.Join(d.repo, "profiles/broken"), `"kind":"profile","name":"broken","hooks":1`, "a\n@b\n")
	texts := []string{"profile_invalid profiles/broken/profile.json:1: ", `"hooks"`, `"description"`,
		"import_found profiles/broken/instructions.md:2: "}
	d.want(faulty, texts, "check")
	d.want(faulty, texts, "check", "profiles/broken")
	var found []finding
	if err := json.Unmarshal([]byte(d.want(faulty, nil, "check", "--json")), &found); err != nil || len(found) != 3 ||
		found[2] != (finding{"import_found", "profiles/broken/instructions.md", 2, found[2].Message}) {
		t.Errorf("have %+v, %v", found, err)
	}

	d = team(t)
	d.layer(filepath.Join(d.repo, "bases/long"), `"kind":"base","name":"long","description":"d"`, strings.Repeat("a", 8192))
	d.want(faulty, []string{"bases_too_long bases: ", "acme 27, long 8192"}, "check")

	d = team(t)
	d.layer(filepath.Join(d.repo, "bases/other"), `"kind":"profile","name":"other","description":"d"`, agentText)
	d.want(faulty, []string{"profile_invalid bases/other/profile.json: ", `"base"`}, "check")
}

func TestShow(t *testing.T) {
	d := team(t)
	size := len("===== base acme =====\n\n\n===== profile reviewer =====\n\n\n===== person =====\n\n") +
		len(baseText+agentText+personText)
	d.want(good, []string{
		"model.name           large  (profile reviewer)\n", "model.effort         low  (person)\n",
		"claude-code model    opus  (profile reviewer)\n", "limits.turns         60  (profile reviewer)\n",
		fmt.Sprintf("size                 %d bytes\n", size),
		"===== base acme =====\n\n" + baseText + "\n===== profile reviewer =====\n\n" + agentText + "\n===== person =====\n\n" + personText,
	}, "show", "reviewer")
	var have shownJSON
	if err := json.Unmarshal([]byte(d.want(good, nil, "show", "--json", "reviewer")), &have); err != nil {
		t.Fatal(err)
	}
	if have.Profile != "reviewer" || have.Bytes != size || have.Model.Effort.Source.Kind != "person" || have.PersonLeftOut {
		t.Errorf("have %+v", have)
	}
	out := d.want(good, []string{leftOut, "model.effort         high"}, "show", "reviewer", "--no-person")
	if strings.Contains(out, personText) {
		t.Error("the person's text is still there")
	}
	d.want(good, []string{`"person_left_out": true`}, "show", "reviewer", "--no-person", "--json")
	d.want(faulty, []string{"not_found profiles/none: "}, "show", "none")
}

type shownJSON struct {
	Profile string
	Bytes   int
	Model   struct {
		Effort struct{ Source struct{ Kind string } }
	}

	PersonLeftOut bool `json:"person_left_out"`
}

func TestDiff(t *testing.T) {
	d := team(t)
	other := filepath.Join(d.outside, "reviewer")
	d.layer(other, `"kind":"profile","name":"reviewer","description":"d","model":{"name":"small"},
		"open":["model.effort"]`, "Read the diff.\n")
	out := d.want(good, nil, "diff", "reviewer", "--against", other)
	want := []string{"- model.name large (profile reviewer)", "+ model.name small (profile reviewer)",
		"- claude-code model opus (profile reviewer)", "- limits.turns 60 (profile reviewer)",
		"- Review the diff.", "+ Read the diff."}
	have := strings.Split(strings.TrimSpace(out), "\n")
	slices.Sort(want)
	slices.Sort(have)
	if !slices.Equal(have, want) {
		t.Errorf("have %q", have)
	}
	d.want(good, []string{"Nothing changes."}, "diff", "reviewer", "--against", "profiles/reviewer")
	d.want(good, []string{`"before"`, `"after"`}, "diff", "reviewer", "--against", other, "--json")
	d.want(faulty, []string{"profile_invalid"}, "diff", "reviewer", "--against", d.outside)

	for _, more := range [][]string{nil, {"--json"}} {
		text := leftOut
		if more != nil {
			text = `"person_left_out": true`
		}
		d.want(good, []string{text}, append([]string{"diff", "reviewer", "--against", other, "--no-person"}, more...)...)
	}

	d.person("mine", `"for":"reviewer","model":{"effort":"low"}`, personText)
	out = d.want(good, nil, "diff", "reviewer", "--against", "profiles/writer")
	if strings.Contains(out, "Answer") || strings.Contains(out, "effort") {
		t.Errorf("the person's layer for the profile went: %s", out)
	}
}

func TestDifference(t *testing.T) {
	long := make([]string, 3000)
	for i := range long {
		long[i] = fmt.Sprint(i)
	}
	turned := slices.Clone(long)
	slices.Reverse(turned)
	if have := difference(long, turned); len(have) != 6000 {
		t.Errorf("have %d lines", len(have))
	}
	have := difference(strings.Split("abcde", ""), strings.Split("axcye", ""))
	if want := []string{"- b", "+ x", "- d", "+ y"}; !slices.Equal(have, want) {
		t.Errorf("have %q", have)
	}
}

func TestPlace(t *testing.T) {
	d := team(t)
	place := func(name string, more ...string) []string {
		return append([]string{"place", name, "--recipe", d.recipe("claude-code"), "--root", d.root}, more...)
	}
	const guide = "etc/claude-code/CLAUDE.md"
	d.want(good, []string{"claude-code 2.1.358", "/etc/claude-code/CLAUDE.md below ", "model         applied       opus",
		"limits.turns  not_applied   the harness holds it only without a person",
		"\nclaude --model opus --effort low\n"}, place("reviewer")...)
	d.want(good, nil, place("writer")...)
	if have := d.files(); !slices.Equal(have, []string{guide}) {
		t.Errorf("have %q", have)
	}
	data, err := os.ReadFile(filepath.Join(d.root, guide))
	if err != nil || !strings.Contains(string(data), "===== profile writer =====") || !strings.Contains(string(data), personText) {
		t.Errorf("have %q, %v", data, err)
	}
	d.want(good, []string{leftOut}, place("writer", "--no-person")...)
	d.want(good, []string{`"person_left_out": true`, `"word": "applied"`}, place("writer", "--no-person", "--json")...)
	d.want(good, nil, "place", "reviewer", "--recipe", d.recipe("codex"), "--root", d.root)
	if have := d.files(); len(have) != 1 || !strings.HasSuffix(have[0], ".codex/AGENTS.md") {
		t.Errorf("have %q", have)
	}

	d.put(filepath.Join(d.root, guide), "mine")
	d.want(faulty, []string{"target_exists "}, place("reviewer")...)
	if data, _ := os.ReadFile(filepath.Join(d.root, guide)); string(data) != "mine" {
		t.Errorf("have %q", data)
	}
	d.want(faulty, []string{"recipe_invalid"}, "place", "reviewer", "--recipe", "none.json", "--root", d.root)
}

func TestPersonsLayer(t *testing.T) {
	for name, c := range map[string]struct {
		prepare func(desk)
		text    string
	}{
		"a broken text":       {func(d desk) { d.person("mine", `"for":"*"`, "@~/file\n") }, "import_found "},
		"a broken one beside": {func(d desk) { d.person("other", `"for":"writer","role":1`, "") }, "reserved_key "},
		"a closed key":        {func(d desk) { d.person("mine", `"for":"*","model":{"name":"small"}`, "") }, "not_open "},
		"two that fit":        {func(d desk) { d.person("other", `"for":"reviewer"`, "") }, "two_person_layers "},
		"another kind": {func(d desk) {
			d.layer(filepath.Join(d.own, "person/acme"), `"kind":"base","name":"acme","description":"d"`, "a")
		}, `"person"`},
		"a link": {func(d desk) {
			if err := os.Symlink(filepath.Join(d.own, "person/mine"), filepath.Join(d.own, "person/link")); err != nil {
				d.t.Fatal(err)
			}
		}, "is a link"},
	} {
		t.Run(name, func(t *testing.T) {
			d := team(t)
			c.prepare(d)
			place := []string{"place", "reviewer", "--recipe", d.recipe("claude-code"), "--root", d.root}
			d.want(faulty, []string{c.text}, "show", "reviewer")
			d.want(faulty, []string{c.text}, place...)
			if have := d.files(); len(have) > 0 {
				t.Errorf("have %q", have)
			}
			d.want(good, []string{leftOut}, "show", "reviewer", "--no-person")
			d.want(good, []string{leftOut}, append(place, "--no-person")...)
		})
	}
	d := team(t)
	d.person("other", `"for":"someone-else"`, "")
	d.want(good, []string{personText}, "show", "reviewer")
}

func TestLinksInTheRepository(t *testing.T) {
	for _, name := range []string{"bases", "profiles", "bases/link", "profiles/link"} {
		d := team(t)
		path := filepath.Join(d.repo, name)
		target := filepath.Join(d.outside, filepath.Base(name))
		if err := os.Rename(path, target); err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
		d.want(faulty, []string{name, "link"}, "check")
		if name != "profiles/link" {
			d.want(faulty, []string{name, "link"}, "show", "reviewer")
		}
	}
}

func TestWrongCalls(t *testing.T) {
	d := team(t)
	recipe := d.recipe("claude-code")
	for _, args := range [][]string{
		{}, {"run"}, {"show"}, {"show", "a", "b"}, {"show", "../reviewer"}, {"show", ".."}, {"show", ""},
		{"show", "reviewer", "--root", "/"}, {"init"}, {"init", "a/b"}, {"check", "a", "b"}, {"check", "--no-person"},
		{"diff", "reviewer"}, {"place", "reviewer"}, {"place", "reviewer", "--recipe", recipe, "--root", d.root, "--out", d.root},
		{"check", "--repository", d.outside}, {"check", "--repository", ""},
		{"init", "new", "--from", ""},
	} {
		d.want(wrongCall, []string{"Usage:"}, args...)
	}
	// Without a recipe nothing can be written, so these calls leave the real root alone even if they are not refused.
	none := filepath.Join(d.outside, "none.json")
	d.want(wrongCall, []string{"--out is empty"}, "place", "reviewer", "--recipe", none, "--out", "")
	d.want(wrongCall, []string{"--root is empty"}, "place", "reviewer", "--recipe", none, "--root=")
	d.want(good, []string{"Usage:"}, "help")
	d.want(good, []string{"Usage:"}, "show", "--help")
	d.want(good, []string{"profile reviewer"}, "show", "--repository", d.repo, "--", "reviewer")
}

func TestPrintable(t *testing.T) {
	if have := printable("a\x1b[2J\nb\u202eé"); have != `a\x1b[2J\nb\u202eé` {
		t.Errorf("have %q", have)
	}
	if have := shell([]string{"a", "b c", "d'e", ""}); have != `a 'b c' 'd'\''e' ''` {
		t.Errorf("have %s", have)
	}
}

func TestDiffSeesEveryPart(t *testing.T) {
	d := team(t)
	name := filepath.Join(d.repo, "profiles/reviewer")
	other := filepath.Join(d.outside, "reviewer")
	for _, folder := range []string{name, other} {
		by, must := `{"model":"high"}`, "one"
		if folder == other {
			by, must = `{"effort":"high"}`, "two"
		}
		d.layer(folder, `"kind":"profile","name":"reviewer","description":"d","open":["model.effort"],
			"model":{"by_agent":{"claude-code":`+by+`}}`, agentText)
		d.put(filepath.Join(folder, profile.CasesFile), `{"schema":1,"cases":[{"name":"a","prompt":"p","must":["`+must+`"]}]}`)
	}
	d.want(good, []string{"- claude-code model high ", "+ claude-code effort high ", `- case a: prompt "p", must ["one"]`,
		`+ case a: prompt "p", must ["two"]`}, "diff", "reviewer", "--against", other)
}

func TestNoControlCharacterReachesTheTerminal(t *testing.T) {
	d := team(t)
	out := filepath.Join(d.outside, "o'\\\x1b[31mx\n1\u202ey")
	_, stdout, _ := d.run("place", "reviewer", "--recipe", d.recipe("claude-code"), "--out", out)
	if strings.ContainsAny(stdout, "\x1b\u202e") {
		t.Errorf("have %q", stdout)
	}
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	command := strings.Replace(lines[len(lines)-1], "claude ", "printf '%s|' ", 1)
	words, err := exec.Command("bash", "-c", command).Output()
	if err != nil || !strings.HasSuffix(string(words), "|"+filepath.Join(out, "instructions.md")+"|") {
		t.Errorf("a shell reads %q from %q, %v", words, command, err)
	}

	folder := filepath.Join(d.repo, "profiles/a\x1b[31m")
	d.layer(folder, `"kind":"profile"`, agentText)
	status, stdout, stderr := d.run("check")
	if status != faulty || strings.Contains(stdout+stderr, "\x1b") || !strings.Contains(stderr, `a\x1b[31m`) {
		t.Errorf("have %d, %q", status, stdout+stderr)
	}
}

const (
	zero      = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
	skillText = "---\nname: checklist\ndescription: d\n%s---\nRead twice.\n"
)

// skilled is a desk with one skill, which a base and a profile name with a digest of zeros.
func skilled(t *testing.T, head string) desk {
	d := newDesk(t)
	d.put(filepath.Join(d.repo, "skills/checklist/SKILL.md"), fmt.Sprintf(skillText, head))
	d.put(filepath.Join(d.repo, "skills/checklist/scripts/run.sh"), "#!/bin/sh\necho one\n")
	d.layer(filepath.Join(d.repo, "profiles/reviewer"),
		`"kind":"profile", "name":"reviewer","description":"\u00e9", "skills" : [ {"digest": "`+zero+`" ,"name":"checklist"} ]`, agentText)
	return d
}

func (d desk) head() string {
	d.t.Helper()
	data, err := os.ReadFile(filepath.Join(d.repo, "profiles/reviewer", profile.HeadFile))
	if err != nil {
		d.t.Fatal(err)
	}
	return string(data)
}

func TestPin(t *testing.T) {
	d := skilled(t, "allowed-tools: Bash\nhooks: {Stop: [{hooks: [{command: ./done.sh}]}]}\n")
	place := []string{"place", "reviewer", "--recipe", d.recipe("claude-code"), "--root", d.root}
	for _, args := range [][]string{{"check"}, {"check", "profiles/reviewer"}, {"show", "reviewer"}, place} {
		d.want(faulty, []string{"ref_unknown profiles/reviewer/profile.json: ", `"checklist"`, zero}, args...)
	}
	if have := d.files(); len(have) > 0 {
		t.Errorf("have %q", have)
	}

	before := d.head()
	path := filepath.Join(d.repo, "profiles/reviewer", profile.HeadFile)
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	notes := []string{"The skill checklist uses 1 tool without a question to the person (asks_tools):\n  Bash\n",
		"The skill checklist runs a program at a moment of the agent's work (head_hooks):\n  Stop: {\"command\":\"./done.sh\"}\n",
		"The skill checklist runs 1 script; Einherjar does not say what this does (scripts):\n  scripts/run.sh\n"}
	d.want(good, append(notes, "before "+zero), "pin", "reviewer")
	skill, err := skills.Read(filepath.Join(d.repo, "skills/checklist"))
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Replace(before, zero, skill.Digest, 1); d.head() != want {
		t.Errorf("have %s, want %s", d.head(), want)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o640 {
		t.Errorf("have %v, %v", info.Mode(), err)
	}
	if entries, err := os.ReadDir(d.repo); err != nil || len(entries) != 2 {
		t.Errorf("have %v, %v", entries, err)
	}
	d.want(good, append(notes, skill.Digest+", as before"), "pin", "reviewer")
	d.want(good, []string{`"old": "` + skill.Digest, `"new": "` + skill.Digest, `"asks_tools": [`}, "pin", "reviewer", "--json")
	d.want(good, nil, "check")
	d.want(good, nil, "check", "profiles/reviewer")
	d.want(good, notes, "show", "reviewer")
	d.want(good, []string{`"skill_facts"`, `"skill": "checklist"`}, "show", "reviewer", "--json")
	d.want(good, []string{"skills        applied       checklist"}, place...)
	if err := bundle.Check(filepath.Join(d.root, os.Getenv("HOME"), ".claude/skills/checklist"), skill.Digest); err != nil {
		t.Error(err)
	}
	if err := os.RemoveAll(filepath.Join(d.root, os.Getenv("HOME"))); err != nil {
		t.Fatal(err)
	}

	script := filepath.Join(d.repo, "skills/checklist/scripts/run.sh")
	d.put(script, "#!/bin/sh\necho two\n")
	for _, args := range [][]string{{"check"}, {"show", "reviewer"}, place} {
		d.want(faulty, []string{"ref_unknown", skill.Digest}, args...)
	}
	pinned := d.head()
	d.put(filepath.Join(d.repo, "skills/checklist/plugin.json"), "{}")
	d.want(faulty, []string{"skill_invalid skills/checklist/plugin.json: not_a_skill_file"}, "pin", "reviewer")
	d.want(faulty, []string{"skill_invalid skills/checklist/plugin.json: not_a_skill_file"}, "check")
	if err := os.RemoveAll(filepath.Join(d.repo, "skills")); err != nil {
		t.Fatal(err)
	}
	d.want(faulty, []string{"ref_unknown", `there is no skill "checklist"`}, "pin", "reviewer")
	if err := os.Symlink(d.outside, filepath.Join(d.repo, "skills")); err != nil {
		t.Fatal(err)
	}
	d.want(faulty, []string{"folder_is_link skills"}, "pin", "reviewer")
	if d.head() != pinned {
		t.Error("a refused skill changed the profile")
	}
}

func TestPinWritesAllOrNothing(t *testing.T) {
	d := skilled(t, "")
	d.layer(filepath.Join(d.repo, "profiles/reviewer"), `"kind":"profile","name":"reviewer","description":"d",
		"apps":[{"name":"checklist","digest":"`+zero+`"}],
		"skills":[{"name":"checklist","digest":"`+zero+`"},{"name":"second","digest":"`+zero+`"}]`, agentText)
	before := d.head()
	d.want(faulty, []string{`"second"`}, "pin", "reviewer")
	if d.head() != before {
		t.Error("half of the skills were written")
	}
	d.put(filepath.Join(d.repo, "skills/second/SKILL.md"), "---\nname: second\ndescription: d\n---\n")
	d.want(good, nil, "pin", "reviewer")
	if have := d.head(); strings.Count(have, zero) != 1 || !strings.Contains(have, `"apps":[{"name":"checklist","digest":"`+zero) {
		t.Errorf("have %s", have)
	}
	d.want(good, nil, "check")

	d.layer(filepath.Join(d.repo, "bases/acme"),
		`"kind":"base","name":"acme","description":"d","skills":[{"name":"checklist","digest":"`+zero+`"}]`, baseText)
	d.want(faulty, []string{"ref_unknown bases/acme/profile.json"}, "check")
	d.want(faulty, []string{"ref_unknown bases/acme/profile.json"}, "show", "reviewer")
	d.want(wrongCall, nil, "pin")
	d.want(faulty, []string{"not_found"}, "pin", "none")
}

func TestSkillCannotForgeALine(t *testing.T) {
	d := skilled(t, "")
	d.put(filepath.Join(d.repo, "skills/checklist/SKILL.md"), fmt.Sprintf(skillText, "")+"!`a\nchecklist: fine`\n")
	want := `  SKILL.md: a\nchecklist: fine` + "\n"
	d.want(good, []string{want}, "pin", "reviewer")
	d.want(good, []string{want}, "show", "reviewer")

	d.put(filepath.Join(d.repo, "skills/checklist/a\u009b2J\U000e0041.md"), "")
	for _, args := range [][]string{{"check"}, {"check", "--json"}} {
		_, stdout, stderr := d.run(args...)
		if strings.ContainsAny(stdout+stderr, "\u009b\U000e0041") || !strings.Contains(stdout+stderr, `\u009b`) &&
			!strings.Contains(stdout+stderr, `\x9b`) {
			t.Errorf("%q prints %q", args, stdout+stderr)
		}
	}
	var found []finding
	_, stdout, _ := d.run("check", "--json")
	if err := json.Unmarshal([]byte(stdout), &found); err != nil || len(found) != 1 || !strings.HasSuffix(found[0].File, "a\u009b2J\U000e0041.md") {
		t.Errorf("have %+v, %v", found, err)
	}
}

func TestSetDigests(t *testing.T) {
	one := []pinned{{Name: "a", Old: "x", New: "y"}}
	for head, want := range map[string]string{
		`{"skills":[{"name":"a","digest":"x"}]}`:              `{"skills":[{"name":"a","digest":"y"}]}`,
		`{"\u0073kills" : [ {"digest" : "\u0078" } ] }`:       `{"\u0073kills" : [ {"digest" : "y" } ] }`,
		`{"apps":[{"digest":"x"}],"skills":[{"digest":"x"}]}`: `{"apps":[{"digest":"x"}],"skills":[{"digest":"y"}]}`,
		`{"skills":[{"name":"a","digest":"other"}]}`:          "",
		`{"skills":[]}`:             "",
		`{"skills":[{"digest":"x"}`: "",
	} {
		have, err := setDigests([]byte(head), one)
		if string(have) != want || (err == nil) != (want != "") {
			t.Errorf("%s: have %s, %v", head, have, err)
		}
	}
}

// Only some file systems take a name that is not UTF-8.
func TestNameThatIsNotUTF8(t *testing.T) {
	d := skilled(t, "")
	if err := os.Symlink("SKILL.md", filepath.Join(d.repo, "skills/checklist/a\xff.md")); err != nil {
		if runtime.GOOS == "linux" {
			t.Fatal(err)
		}
		t.Skip(err)
	}
	var found []finding
	out := d.want(faulty, nil, "check", "--json")
	if err := json.Unmarshal([]byte(out), &found); err != nil || len(found) != 1 || found[0].Code != "skill_invalid" ||
		!strings.HasSuffix(found[0].File, "a\ufffd.md") {
		t.Errorf("have %q, %v", out, err)
	}
	d.want(faulty, []string{"skill_invalid skills/checklist/a\ufffd.md: not_plain_file"}, "check")
}

func TestTwoLayersWithOneSkill(t *testing.T) {
	d := skilled(t, "")
	d.want(good, nil, "pin", "reviewer")
	skill, err := skills.Read(filepath.Join(d.repo, "skills/checklist"))
	if err != nil {
		t.Fatal(err)
	}
	d.layer(filepath.Join(d.repo, "bases/acme"),
		`"kind":"base","name":"acme","description":"d","skills":[{"name":"checklist","digest":"`+skill.Digest+`"}]`, baseText)
	if out := d.want(good, nil, "show", "reviewer"); strings.Count(out, "The skill checklist runs 1 script") != 1 {
		t.Errorf("have %s", out)
	}
	var have struct {
		Facts []skillFacts `json:"skill_facts"`
	}
	out := d.want(good, nil, "show", "reviewer", "--json")
	if err := json.Unmarshal([]byte(out), &have); err != nil || len(have.Facts) != 1 || len(have.Facts[0].Facts.Scripts) != 1 {
		t.Errorf("have %+v, %v", have, err)
	}
}

func TestShowNamesASkillPutAway(t *testing.T) {
	d := skilled(t, "")
	d.want(good, nil, "pin", "reviewer")
	skill, err := skills.Read(filepath.Join(d.repo, "skills/checklist"))
	if err != nil {
		t.Fatal(err)
	}
	d.layer(filepath.Join(d.repo, "bases/acme"),
		`"kind":"base","name":"acme","description":"d","skills":[{"name":"checklist","digest":"`+skill.Digest+`"}]`, baseText)
	other := "sha256:" + strings.Repeat("1", 64)
	d.layer(filepath.Join(d.repo, "profiles/reviewer"),
		`"kind":"profile","name":"reviewer","description":"d","skills":[{"name":"checklist","digest":"`+other+`"}]`, agentText)
	d.want(good, []string{"skill put away", "checklist " + other}, "show", "reviewer")
}

func TestDefault(t *testing.T) {
	d := team(t)
	base := func(name, more string) {
		d.layer(filepath.Join(d.repo, "bases", name), `"kind":"base","name":"`+name+`","description":"d"`+more, baseText)
	}
	d.want(wrongCall, []string{"give the name of a profile; you chose none"}, "show")
	base("acme", `,"default":"gone"`)
	d.want(wrongCall, []string{`the base acme names "gone"`}, "show")
	d.want(good, []string{"this profile is not here, so the default does not count"}, "show", "writer")
	d.put(filepath.Join(d.repo, "profiles/gone"), "a file is no profile")
	d.want(good, []string{"this profile is not here, so the default does not count"}, "show", "writer")
	if err := os.Remove(filepath.Join(d.repo, "profiles/gone")); err != nil {
		t.Fatal(err)
	}
	base("more", `,"default":"writer"`)
	d.want(good, []string{"The profile writer is the default of the base more.", "The base acme names gone, which is not here",
		"===== profile writer ====="}, "show")
	d.want(good, []string{`"default": {`, `"profile": "writer"`, `"dropped": [`}, "show", "--json")
	d.want(good, []string{"The profile writer is the default of the base more."}, "place", "--recipe", d.recipe("codex"), "--root", d.root)
	d.want(good, []string{`"default": {`, `"profile": "writer"`}, "place", "--recipe", d.recipe("codex"), "--root", d.root, "--json")
	d.want(good, []string{"Nothing changes."}, "diff", "--against", "profiles/writer")

	base("acme", `,"default":"reviewer"`)
	d.want(faulty, []string{`default_unclear: the base acme names "reviewer", the base more names "writer"`}, "show")
	d.want(good, []string{"===== profile writer ====="}, "show", "writer")
	d.want(good, []string{"reviewer is your profile"}, "use", "reviewer")
	d.want(good, []string{"You chose the profile reviewer."}, "show")
	d.want(faulty, []string{"not_found"}, "use", "gone")
	d.want(wrongCall, nil, "use")
	d.want(wrongCall, nil, "use", "--clear", "reviewer")
	d.want(good, []string{"You chose the profile reviewer."}, "show")
	if err := os.RemoveAll(filepath.Join(d.repo, "profiles/reviewer")); err != nil {
		t.Fatal(err)
	}
	d.want(faulty, []string{"default_unclear", `the person's own choice is "reviewer"`}, "show")
	d.want(good, nil, "use", "--clear")
	d.want(good, nil, "use", "--clear")
	d.want(good, []string{"The profile writer is the default"}, "show")
	d.put(filepath.Join(d.own, choiceFile), `{"schema":1,"profile":"../writer"}`)
	d.want(faulty, []string{"choice_invalid"}, "show")
	d.want(good, nil, "show", "writer")

	link, elsewhere := filepath.Join(d.own, choiceFile), filepath.Join(d.outside, "elsewhere")
	d.want(good, nil, "use", "--clear")
	d.put(elsewhere, "mine")
	if err := os.Symlink(elsewhere, link); err != nil {
		t.Fatal(err)
	}
	d.want(good, nil, "use", "writer")
	if data, _ := os.ReadFile(elsewhere); string(data) != "mine" {
		t.Errorf("the choice went through a link: %q", data)
	}
}

func TestPage(t *testing.T) {
	d := skilled(t, "")
	d.want(good, nil, "pin", "reviewer")
	const text = "Never write <script>alert(1)</script> & </pre><img src=x>.\n"
	d.layer(filepath.Join(d.repo, "bases/acme"), `"kind":"base","name":"acme","description":"d"`, text)
	d.layer(filepath.Join(d.repo, "bases/a-first"), `"kind":"base","name":"a-first","description":"d"`, baseText)
	d.person("mine", `"for":"*"`, personText)
	path := filepath.Join(d.outside, "page.html")
	d.want(good, []string{"Written: "}, "show", "reviewer", "--html", path)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	page := string(data)
	for _, want := range []string{"Never write &lt;script&gt;alert(1)&lt;/script&gt; &amp; &lt;/pre&gt;&lt;img src=x&gt;.", "<bdi>base acme</bdi>",
		"<bdi>profile reviewer</bdi>", "<bdi>person</bdi>", "Answer in German.", "The skill <bdi>checklist</bdi> runs 1 script", "scripts/run.sh"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not hold %q", want)
		}
	}
	last := 0
	for _, layer := range []string{"base a-first", "base acme", "profile reviewer", "person"} {
		at := strings.Index(page, "<h3>===== <bdi>"+layer+"</bdi> =====</h3>")
		if at < last {
			t.Errorf("the layer %s stands at %d, behind %d", layer, at, last)
		}
		last = at
	}
	if strings.Count(page, `<p class="digest">sha256:`) != 4 {
		t.Error("a layer has no digest")
	}
	for _, bad := range []string{"<script", "<img", "<link", "<a ", "href", "src=\"", "url(", "://", "@import"} {
		if strings.Contains(page, bad) {
			t.Errorf("the page holds %q", bad)
		}
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("have %v, %v", info.Mode(), err)
	}
	d.want(good, []string{leftOut}, "show", "reviewer", "--no-person")
	d.want(good, nil, "show", "reviewer", "--no-person", "--html", path)
	if data, _ = os.ReadFile(path); !strings.Contains(html.UnescapeString(string(data)), leftOut) || strings.Contains(string(data), "Answer in German.") {
		t.Error("the page does not say that the person's layer was left out")
	}
	head := filepath.Join(d.repo, "profiles/reviewer/profile.json")
	before, _ := os.ReadFile(head)
	link := filepath.Join(d.outside, "link.html")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	for _, other := range []string{head, link, d.outside} {
		d.want(faulty, []string{"target_exists"}, "show", "reviewer", "--html", other)
	}
	if after, _ := os.ReadFile(head); string(after) != string(before) {
		t.Error("the page took the place of a profile")
	}
	d.want(wrongCall, nil, "show", "reviewer", "--html", path, "--json")
}

// hostile is put into every place of the page that shows a name or a text.
const hostile = "\"'><script>alert(1)</script><img src=x onerror=alert(1)><a href=\"javascript:alert(1)\">\n</td></tr></pre><h1>new</h1>\u202e\u2066end"

// fillAll puts s into every text below v, and gives every list two entries.
func fillAll(v reflect.Value, s string) {
	switch v.Kind() {
	case reflect.String:
		v.SetString(s)
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 2, 2))
		for i := range v.Len() {
			fillAll(v.Index(i), s)
		}
	case reflect.Struct:
		for i := range v.NumField() {
			fillAll(v.Field(i), s)
		}
	}
}

// pageOf writes a page in which each name and each text is s.
func pageOf(t *testing.T, s string) string {
	t.Helper()
	facts := skills.Facts{}
	fillAll(reflect.ValueOf(&facts).Elem(), s)
	content := page{Name: s, Chosen: s, Size: 7, PersonLeftOut: leftOut, Values: []value{{s, s, s}}, Skills: []skillFacts{{s, facts}}, NotRead: notRead,
		Layers: []pageLayer{{layers.Source{Kind: profile.Kind(s), Name: s}, s, s}}}
	var out strings.Builder
	if err := pageForm.Execute(&out, content); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// shapeOf gives the elements of a page with their attributes, and the text of each.
func shapeOf(t *testing.T, page string) (shape, texts []string) {
	t.Helper()
	top, err := xhtml.Parse(strings.NewReader(page))
	if err != nil {
		t.Fatal(err)
	}
	for n := range top.Descendants() {
		switch n.Type {
		case xhtml.ElementNode:
			shape = append(shape, fmt.Sprint(n.Data, n.Attr))
		case xhtml.TextNode:
			texts = append(texts, n.Data)
		}
	}
	return shape, texts
}

func TestPage_NamesAndTextsAreText(t *testing.T) {
	plain, plainTexts := shapeOf(t, pageOf(t, "plain"))
	have, texts := shapeOf(t, pageOf(t, hostile))
	if !slices.Equal(have, plain) {
		t.Errorf("a hostile name changes the page:\n%q\n%q", have, plain)
	}
	shown := 0
	for _, text := range texts {
		if strings.ContainsAny(text, "\u202e\u2066") {
			t.Errorf("a character that turns the line is in the page: %q", text)
		}
		if !strings.Contains(text, "<script>") {
			continue
		}
		shown++
		if !strings.Contains(text, `\u202e\u2066end`) {
			t.Errorf("the characters are not shown by their number: %q", text)
		}
	}
	// Each place that shows a plain name shows the hostile one.
	want := 0
	for _, text := range plainTexts {
		if strings.Contains(text, "plain") {
			want++
		}
	}
	if shown != want || want < 10 {
		t.Errorf("the hostile text stands in %d places, a plain one in %d", shown, want)
	}
}

func TestPage_Policy(t *testing.T) {
	const want = `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'">`
	page := pageOf(t, "plain")
	at := strings.Index(page, want)
	if at < 0 || at > strings.Index(page, "<style>") || strings.Count(page, "Content-Security-Policy") != 1 {
		t.Error("the page has another policy than it should, or has it too late")
	}
}

func TestShownText_KeepsWhatPersianNeeds(t *testing.T) {
	const text = "می\u200cنویسد\n\tدو"
	if have := shownText(text); have != text {
		t.Errorf("have %q", have)
	}
}

func TestPartsOfThePage(t *testing.T) {
	d := team(t)
	folder := filepath.Join(d.repo, "profiles/writer")
	d.put(filepath.Join(folder, profile.CasesFile), `{"schema":1,"cases":[{"name":"a","prompt":"p","must":["m"]}]}`)
	d.want(good, nil, "use", "writer")
	path := filepath.Join(d.outside, "page.html")
	d.put(path, pageStart)
	if err := os.Chmod(path, 0o666); err != nil {
		t.Fatal(err)
	}
	d.want(good, nil, "show", "--html", path)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("have %v, %v", info.Mode(), err)
	}
	digest := regexp.MustCompile(`<h3>===== <bdi>profile writer</bdi> =====</h3>\n<p class="digest">(sha256:[0-9a-f]{64})</p>`).FindSubmatch(data)
	if digest == nil {
		t.Fatalf("the page has no digest of the profile: %s", data)
	}
	if err := bundle.Check(folder, string(digest[1])); err != nil {
		t.Error(err)
	}
	for _, want := range []string{"<p><bdi>You chose the profile writer.</bdi></p>", "<td><bdi>model.name</bdi></td><td><bdi>large</bdi></td><td><bdi>profile writer</bdi></td>",
		"<td><bdi>limits.turns</bdi></td><td><bdi>60</bdi></td><td><bdi>profile writer; nobody holds this limit yet</bdi></td>"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("the page does not hold %s", want)
		}
	}
}

func TestVersion(t *testing.T) {
	d := team(t)
	if out := d.want(good, nil, "version"); out != "0.0.0\n" {
		t.Errorf("have %q", out)
	}
	d.want(wrongCall, nil, "version", "more")
}
