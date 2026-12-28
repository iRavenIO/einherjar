// Package proof has one test for each thing that Einherjar says about itself.
package proof

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/iRavenIO/einherjar/layers"
	"github.com/iRavenIO/einherjar/place"
	"github.com/iRavenIO/einherjar/profile"
	"github.com/iRavenIO/einherjar/skills"
)

const (
	testdata = "../../testdata/"

	// The variables that change what this program does when a test starts it again.
	asReader = "EINHERJAR_PROOF_READER" // it is the harness "reader"
	closed   = "EINHERJAR_PROOF_CLOSED" // its network is closed; the value is an address that must not answer
	required = "EINHERJAR_PROOF"        // set by make proof: a point that cannot be tried is a failure
)

func TestMain(m *testing.M) {
	if os.Getenv(asReader) != "" {
		if err := read(os.Args[1:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}

// read is a harness that starts no model: it prints its arguments and the instructions that it would give to one.
func read(args []string) error {
	at := slices.Index(args, "--append-system-prompt-file")
	if at < 0 || at+1 == len(args) {
		return errors.New("no file of instructions")
	}
	text, err := os.ReadFile(args[at+1])
	args[at+1] = filepath.Base(args[at+1])
	fmt.Printf("%s\n%s", strings.Join(args, " "), text)
	return err
}

// heads has a head without a fault for each kind of layer, open at the end for one more key.
var heads = map[profile.Kind]string{
	profile.KindProfile: `{"schema":1,"kind":"profile","name":"a","description":"d"`,
	profile.KindBase:    `{"schema":1,"kind":"base","name":"a","description":"d"`,
	profile.KindPerson:  `{"schema":1,"kind":"person","for":"*"`,
}

func layer(t *testing.T, head, text string) (*profile.Layer, error) {
	t.Helper()
	folder := filepath.Join(t.TempDir(), "a")
	put(t, filepath.Join(folder, profile.HeadFile), head+"}")
	put(t, filepath.Join(folder, profile.InstructionsFile), text)
	return profile.Read(folder)
}

func put(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func refused(t *testing.T, what, code, word string, layer *profile.Layer, err error) {
	t.Helper()
	var fault *profile.Fault
	if !errors.As(err, &fault) || fault.Code != code || !strings.Contains(fault.Message, word) || layer != nil {
		t.Errorf("%s: want %s with %q, have %v", what, code, word, err)
	}
}

const part = `{"name":"a","digest":"sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"%s}`

// places are the objects inside a head, each with room for one more key.
var places = map[profile.Kind][]string{
	profile.KindProfile: {`,"model":{"name":"a"%s}`, `,"model":{"by_agent":{"claude-code":{"model":"a"%s}}}`, `,"limits":{"turns":1%s}`,
		`,"skills":[` + part + `]`, `,"plugins":[` + part + `]`, `,"apps":[` + part + `]`},
	profile.KindBase:   {`,"skills":[` + part + `]`, `,"plugins":[` + part + `]`, `,"apps":[` + part + `]`},
	profile.KindPerson: {`,"model":{"name":"a"%s}`, `,"limits":{"turns":1%s}`},
}

// TestPoint1OneChangedByteRefusesTheProfile runs the command, since that is what puts a profile and a skill together.
func TestPoint1OneChangedByteRefusesTheProfile(t *testing.T) {
	program := filepath.Join(t.TempDir(), "einherjar")
	if out, err := exec.Command("go", "build", "-o", program, "../../cmd/einherjar").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	repository, root := t.TempDir(), t.TempDir()
	skill := map[string]string{
		"SKILL.md":            "---\nname: checklist\ndescription: d\n---\nRead the change twice.\n",
		"references/words.md": "Fault, test, line.\n",
		"scripts/count.sh":    "#!/bin/sh\nwc -l\n",
	}
	restore := func() {
		if err := os.RemoveAll(filepath.Join(repository, "skills")); err != nil {
			t.Fatal(err)
		}
		for path, text := range skill {
			put(t, filepath.Join(repository, "skills/checklist", path), text)
		}
	}
	restore()
	profiles := filepath.Join(repository, "profiles/a")
	put(t, filepath.Join(profiles, profile.HeadFile), heads[profile.KindProfile]+
		`,"skills":[{"name":"checklist","digest":"sha256:`+strings.Repeat("0", 64)+`"}]}`)
	put(t, filepath.Join(profiles, profile.InstructionsFile), "a\n")
	recipe, err := filepath.Abs(testdata + "recipes/claude-code.json")
	if err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (string, error) {
		command := exec.Command(program, append(args, "--repository", repository)...)
		out, err := command.CombinedOutput()
		return string(out), err
	}
	uses := [][]string{{"check"}, {"show", "a"}, {"place", "a", "--recipe", recipe, "--root", root}}
	refuses := func(what string) {
		t.Helper()
		for _, use := range uses {
			if out, err := run(use...); err == nil || !strings.HasPrefix(out, "ref_unknown ") {
				t.Errorf("%s: %s gives %v, %s", what, use[0], err, out)
			}
		}
		if have := files(t, root); len(have) > 0 {
			t.Errorf("%s: %v was written", what, have)
		}
	}

	refuses("a digest of other bytes")
	if out, err := run("pin", "a"); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for path, text := range skill {
		changed := []byte(text)
		changed[len(changed)-2] ^= 1
		put(t, filepath.Join(repository, "skills/checklist", path), string(changed))
		refuses("one changed byte in " + path)
		restore()
	}
	put(t, filepath.Join(repository, "skills/checklist/references/more.md"), "")
	refuses("one empty file more")
	restore()
	if err := os.Remove(filepath.Join(repository, "skills/checklist/scripts/count.sh")); err != nil {
		t.Fatal(err)
	}
	refuses("one file less")
	restore()
	for _, use := range uses {
		if out, err := run(use...); err != nil {
			t.Errorf("the same bytes: %s gives %v, %s", use[0], err, out)
		}
	}
}

func TestPoint2AProfileCannotDecideARight(t *testing.T) {
	for kind, head := range heads {
		if _, err := layer(t, head, "a\n"); err != nil {
			t.Fatalf("%s without the key: %v", kind, err)
		}
		for _, key := range []string{
			"permissionMode", "hooks", "mcpServers", // a subagent of Claude Code
			"approval_policy", "sandbox_mode", // a profile of Codex
			"allow_code_execution", "code_execution_mode", // an agent of CrewAI
			"tools",
		} {
			for _, value := range []string{`"a"`, `true`, `null`, `{}`, `["a"]`} {
				have, err := layer(t, head+`,"`+key+`":`+value, "a\n")
				refused(t, fmt.Sprintf("%s with %s", kind, key), profile.CodeInvalid, `"`+key+`"`, have, err)
			}
			for _, inside := range places[kind] {
				have, err := layer(t, head+fmt.Sprintf(inside, `,"`+key+`":"a"`), "a\n")
				refused(t, fmt.Sprintf("%s with %s in %s", kind, key, inside), profile.CodeInvalid, key+`"`, have, err)
			}
		}
		for _, inside := range places[kind] {
			if _, err := layer(t, head+fmt.Sprintf(inside, ""), "a\n"); err != nil {
				t.Errorf("%s with %s and no key more: %v", kind, inside, err)
			}
		}
	}
}

func TestPoint3NothingUnseenAndNothingCut(t *testing.T) {
	for kind, head := range heads {
		bound := profile.MaxInstructions
		if kind == profile.KindPerson {
			bound = profile.MaxPersonInstructions
		}
		full := strings.Repeat("a", bound-1) + "\n"
		if have, err := layer(t, head, full); err != nil || have.Instructions != full {
			t.Errorf("%s: a text as long as the bound is not whole: %v", kind, err)
		}
		for name, c := range map[string]struct{ key, text, code, word string }{
			"direction control": {"", "Read \u202eeno siht\u202c.\n", profile.CodeHidden, "202E"},
			"tag characters":    {"", "Read this.\U000e0068\U000e0069\n", profile.CodeHidden, "E0068"},
			"an import":         {"", "Read @~/notes.md first.\n", profile.CodeImport, ""},
			"one byte over":     {"", "a" + full, profile.CodeTooLong, ""},
			"an unknown key":    {`,"note":"a"`, "a\n", profile.CodeInvalid, `"note"`},
		} {
			have, err := layer(t, head+c.key, c.text)
			refused(t, fmt.Sprintf("%s with %s", kind, name), c.code, c.word, have, err)
		}
	}

	// The longest text of each layer stands whole in the file for the harness.
	t.Setenv("HOME", "/home/somebody")
	var all []*profile.Layer
	var want string
	for _, l := range []struct {
		kind   profile.Kind
		header string
		size   int
	}{
		{profile.KindBase, "base a", layers.MaxBases},
		{profile.KindProfile, "profile a", profile.MaxInstructions},
		{profile.KindPerson, "person", profile.MaxPersonInstructions},
	} {
		text := strings.Repeat("a", l.size%3) + strings.Repeat(string(l.kind)[:2]+"\n", l.size/3)
		one, err := layer(t, heads[l.kind], text)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, one)
		if want != "" {
			want += "\n"
		}
		want += "===== " + l.header + " =====\n\n" + text
	}
	merged, err := layers.Merge(all[:1], all[1], all[2])
	if err != nil {
		t.Fatal(err)
	}
	for recipe, guide := range map[string]string{
		"claude-code": "etc/claude-code/CLAUDE.md", "codex": "home/somebody/.codex/AGENTS.md",
	} {
		harness, extra, err := place.ReadRecipe(testdata + "recipes/" + recipe + ".json")
		if err != nil {
			t.Fatal(err)
		}
		plan, err := place.Plan(merged, harness, extra, nil, place.Place{})
		if err != nil {
			t.Fatal(err)
		}
		root, folder := t.TempDir(), t.TempDir()
		if err := place.Write(plan, root, filepath.Join(t.TempDir(), "placed.json")); err != nil {
			t.Fatal(err)
		}
		if _, _, err := place.Out(plan, folder); err != nil {
			t.Fatal(err)
		}
		if files(t, root)[guide] != want || files(t, folder)["instructions.md"] != want {
			t.Errorf("%s: a text is not whole", recipe)
		}
	}
}

// result is what a place gets from a plan.
type result struct {
	Files   map[string]string `json:"files"`
	Args    []string          `json:"args"`
	RunArgs []string          `json:"run_args"`
	Report  place.Report      `json:"report"`
}

func planned(t *testing.T, name, recipe string) *place.Planned {
	t.Helper()
	var read []*profile.Layer
	for _, folder := range []string{"proof/bases/acme", "profiles/" + name, "proof/person"} {
		one, err := profile.Read(testdata + folder)
		if err != nil {
			t.Fatal(err)
		}
		read = append(read, one)
	}
	person := read[2]
	if person.For != name {
		person = nil
	}
	merged, err := layers.Merge(read[:1], read[1], person)
	if err != nil {
		t.Fatal(err)
	}
	harness, extra, err := place.ReadRecipe(testdata + recipe)
	if err != nil {
		t.Fatal(err)
	}
	skill, err := skills.Read(testdata + "skills/review-checklist")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := place.Plan(merged, harness, extra, map[string]*skills.Skill{skill.Name: skill}, place.Place{})
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func files(t *testing.T, root string) map[string]string {
	t.Helper()
	found := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		inside, _ := filepath.Rel(root, path)
		if entry.Type()&fs.ModeSymlink != 0 {
			found[inside], err = os.Readlink(path)
			return err
		}
		data, err := os.ReadFile(path)
		found[inside] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestPoint4TheReportSaysWhatTheHarnessDidNotTake(t *testing.T) {
	if address := os.Getenv(closed); address != "" {
		if c, err := net.Dial("tcp", address); err == nil {
			c.Close()
			t.Fatal("the network is open")
		}
	}
	t.Setenv("HOME", "/home/somebody")
	for name, recipe := range map[string]string{
		"claude-code": "recipes/claude-code.json", "codex": "recipes/codex.json", "reader": "proof/reader.json",
	} {
		plan := planned(t, "code-reviewer", recipe)
		root := t.TempDir()
		if err := place.Write(plan, root, filepath.Join(t.TempDir(), "placed.json")); err != nil {
			t.Fatal(err)
		}
		have := result{files(t, root), plan.Args, plan.RunArgs, plan.Report}
		data, err := os.ReadFile(testdata + "proof/results/" + name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		var want result
		if err := json.Unmarshal(data, &want); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(have, want) {
			text, _ := json.MarshalIndent(have, "", "  ")
			t.Errorf("%s: have %s", name, text)
		}
		for _, part := range []string{"model", "effort", "limits.turns", "limits.minutes", "limits.model_calls"} {
			at := slices.IndexFunc(have.Report.Lines, func(l place.Line) bool { return l.Part == part })
			if at < 0 {
				t.Errorf("%s: the report says nothing about the %s", name, part)
			} else if l := have.Report.Lines[at]; l.Word != place.Applied && (l.Word != place.NotApplied || l.Reason == "") {
				t.Errorf("%s: the report says %+v", name, l)
			}
		}
	}

	plan := planned(t, "persian-editor", "proof/reader.json") // it has no skills, which a file of instructions cannot carry
	_, command, err := place.Out(plan, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	harness := exec.Command(os.Args[0], command[1:]...)
	harness.Env = append(os.Environ(), asReader+"=1")
	out, err := harness.CombinedOutput()
	if want := "--append-system-prompt-file instructions.md\n" + plan.Text; err != nil || string(out) != want {
		t.Errorf("the harness reads %q, %v", out, err)
	}

	for name, c := range map[string]struct {
		prepare func(root string) error
		code    string
	}{
		"a linked folder above the target": {func(root string) error {
			if err := os.Remove(filepath.Join(root, "home/somebody/.codex")); err != nil {
				return err
			}
			return os.Symlink(t.TempDir(), filepath.Join(root, "home/somebody/.codex"))
		}, place.CodeLink},
		"a file that makes the harness skip its guide": {func(root string) error {
			return os.WriteFile(filepath.Join(root, "home/somebody/.codex/AGENTS.override.md"), nil, 0o644)
		}, place.CodeOverride},
		"a file of somebody else": {func(root string) error {
			return os.WriteFile(filepath.Join(root, "home/somebody/.codex/AGENTS.md"), []byte("mine"), 0o644)
		}, place.CodeExists},
	} {
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, "home/somebody/.codex"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := c.prepare(root); err != nil {
			t.Fatal(err)
		}
		before := files(t, root)
		var fault *place.Fault
		err := place.Write(planned(t, "code-reviewer", "recipes/codex.json"), root, filepath.Join(t.TempDir(), "placed.json"))
		if !errors.As(err, &fault) || fault.Code != c.code {
			t.Errorf("%s: want %s, have %v", name, c.code, err)
		}
		if after := files(t, root); !reflect.DeepEqual(before, after) {
			t.Errorf("%s: %v was written", name, after)
		}
	}
}

// TestPoint5ItWorksWithNoServer runs the test of point 4 again in a process whose network is closed.
func TestPoint5ItWorksWithNoServer(t *testing.T) {
	var wall []string
	switch runtime.GOOS {
	case "linux":
		wall = []string{"unshare", "--user", "--map-root-user", "--net"}
	case "darwin":
		wall = []string{"sandbox-exec", "-p", "(version 1)(allow default)(deny network*)"}
	}
	if wall == nil || exec.Command(wall[0], append(wall[1:], "true")...).Run() != nil {
		if os.Getenv(required) != "" {
			t.Fatalf("this machine cannot close the network of a process with %q", wall)
		}
		t.Skip("this machine cannot close the network of a process")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	address := listener.Addr().String()
	c, err := net.Dial("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()

	const point = "TestPoint4TheReportSaysWhatTheHarnessDidNotTake"
	command := exec.Command(wall[0], append(wall[1:], os.Args[0], "-test.v", "-test.run", "^"+point+"$")...)
	command.Env = append(os.Environ(), closed+"="+address)
	if out, err := command.CombinedOutput(); err != nil || !bytes.Contains(out, []byte("--- PASS: "+point)) {
		t.Errorf("with a closed network: %v\n%s", err, out)
	}
}
