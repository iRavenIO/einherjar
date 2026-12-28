package place

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/iRavenIO/einherjar/layers"
	"github.com/iRavenIO/einherjar/profile"
	"github.com/iRavenIO/einherjar/skills"
)

const recipes = "../testdata/recipes/"

func merged(t *testing.T) *layers.Merged {
	t.Helper()
	agent, err := profile.Read("../testdata/profiles/code-reviewer")
	if err != nil {
		t.Fatal(err)
	}
	result, err := layers.Merge(nil, agent, nil)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func found(t *testing.T) map[string]*skills.Skill {
	t.Helper()
	skill, err := skills.Read("../testdata/skills/review-checklist")
	if err != nil {
		t.Fatal(err)
	}
	return map[string]*skills.Skill{skill.Name: skill}
}

func plan(t *testing.T, name string) *Planned {
	t.Helper()
	recipe, extra, err := ReadRecipe(recipes + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Plan(merged(t), recipe, extra, found(t), Place{})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func code(err error) string {
	var fault *Fault
	if errors.As(err, &fault) {
		return fault.Code
	}
	return ""
}

func TestStoredPlans(t *testing.T) {
	for _, name := range []string{"claude-code", "codex"} {
		data, err := os.ReadFile("../testdata/plans/" + name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		want := &Planned{}
		if err := json.Unmarshal(data, want); err != nil {
			t.Fatal(err)
		}
		want.Skills[0].Files = found(t)["review-checklist"].Files
		if have := plan(t, name); !reflect.DeepEqual(have, want) {
			t.Errorf("%s: have %+v\nwant %+v", name, have, want)
		}
	}
}

func (r Report) line(part string) Line {
	for _, line := range r.Lines {
		if line.Part == part {
			return line
		}
	}
	return Line{}
}

func TestModelAndEffort(t *testing.T) {
	mine := layers.Source{Kind: profile.KindPerson}
	theirs := layers.Source{Kind: profile.KindProfile, Name: "a"}
	value := func(v string, s layers.Source) *layers.Value[string] {
		return &layers.Value[string]{Value: v, Source: s}
	}
	agents := func(model, effort string) *layers.Value[map[string]profile.AgentModel] {
		return &layers.Value[map[string]profile.AgentModel]{
			Value: map[string]profile.AgentModel{"h": {Model: model, Effort: effort}, "other": {Model: "x"}}, Source: theirs}
	}
	for name, c := range map[string]struct {
		model         layers.Model
		change        func(*Recipe)
		args          string
		modelReason   string
		effortReason  string
		modelIsTaken  bool
		effortIsTaken bool
	}{
		"nothing":                  {modelReason: "own default", effortReason: "asks for none"},
		"a general model only":     {model: layers.Model{Name: value("large", theirs)}, modelReason: "own default", effortReason: "asks for none"},
		"both for the harness":     {model: layers.Model{ByAgent: agents("m", "low")}, args: "--model m -c model_reasoning_effort=low", modelIsTaken: true, effortIsTaken: true},
		"the harness's effort":     {model: layers.Model{Effort: value("high", theirs), ByAgent: agents("", "low")}, args: "-c model_reasoning_effort=low", modelReason: "own default", effortIsTaken: true},
		"the person's effort":      {model: layers.Model{Effort: value("high", mine), ByAgent: agents("", "low")}, args: "-c model_reasoning_effort=high", modelReason: "own default", effortIsTaken: true},
		"the person's model":       {model: layers.Model{Name: value("small", mine), ByAgent: agents("m", "")}, args: "--model m", modelIsTaken: true, modelReason: `"small" is not used`, effortReason: "asks for none"},
		"no such level":            {model: layers.Model{Effort: value("max", theirs)}, modelReason: "own default", effortReason: `"max"; it has ["low" "high"]`},
		"a model as an argument":   {model: layers.Model{ByAgent: agents("--yolo", "")}, modelReason: `"--yolo" cannot be`, effortReason: "asks for none"},
		"an effort as an argument": {model: layers.Model{Effort: value("--yolo", theirs)}, change: func(r *Recipe) { r.Launch.EffortLevels = []string{"--yolo"} }, modelReason: "own default", effortReason: `no level "--yolo"`},
		"a level with a control":   {model: layers.Model{Effort: value("max", theirs)}, change: func(r *Recipe) { r.Launch.EffortLevels = []string{"\x1b[2J"} }, modelReason: "own default", effortReason: `\x1b`},
		"no arguments in recipes":  {model: layers.Model{ByAgent: agents("m", "low")}, change: func(r *Recipe) { r.Launch.ModelArgs, r.Launch.EffortArgs = nil, nil }, modelReason: "no model as an argument", effortReason: "no effort as an argument"},
	} {
		recipe := &Recipe{ID: "h", Command: "h", GuidePath: "/h"}
		recipe.Launch.ModelArgs = []string{"--model", "{model}"}
		recipe.Launch.EffortArgs = []string{"-c", "model_reasoning_effort={effort}"}
		recipe.Launch.EffortLevels = []string{"low", "high"}
		if c.change != nil {
			c.change(recipe)
		}
		p, err := Plan(&layers.Merged{Model: c.model}, recipe, nil, nil, Place{})
		if err != nil {
			t.Fatal(err)
		}
		model, effort := p.Report.line("model"), p.Report.line("effort")
		if strings.Join(p.Args, " ") != c.args || (model.Word == Applied) != c.modelIsTaken ||
			(effort.Word == Applied) != c.effortIsTaken || !strings.Contains(model.Reason, c.modelReason) ||
			!strings.Contains(effort.Reason, c.effortReason) {
			t.Errorf("%s: have %q, %+v, %+v", name, p.Args, model, effort)
		}
	}
}

func TestOtherParts(t *testing.T) {
	recipe := &Recipe{ID: "h", Command: "h"}
	if p, err := Plan(&layers.Merged{}, recipe, nil, nil, Place{}); code(err) != CodeCannotApply || p != nil {
		t.Errorf("without a guidePath: %v, %v", p, err)
	}
	recipe.GuidePath = "/h"
	p, err := Plan(&layers.Merged{Brings: []layers.Bring{{Plugins: []profile.Part{{Name: "a"}}, Apps: []profile.Part{{Name: "a"}}},
		{Default: "a", Cases: []profile.Case{{Name: "c"}}}}}, recipe,
		&Extra{GuideOverrideEnv: []string{"H_HOME"}}, nil, Place{})
	if err != nil {
		t.Fatal(err)
	}
	library := func(part string) Line { return Line{Part: part, Word: NotApplied, Reason: "needs_library"} }
	if p.Report.line("apps") != library("apps") || p.Report.line("plugins") != library("plugins") || p.Report.line("default").Word != NotApplied ||
		p.Report.line("cases").Word != NotApplied || p.Report.line("skills").Part != "" ||
		p.Report.line("run").Word != NotApplied || p.Report.line("limits").Word != NotApplied ||
		!slices.Equal(p.GuideOverrideEnv, []string{"H_HOME"}) {
		t.Errorf("have %+v", p)
	}
	if p := plan(t, "codex"); p.Report.line("run").Part != "" || len(p.RunArgs) == 0 {
		t.Errorf("have %+v", p.Report)
	}
}

func TestNoArgumentOpensAWall(t *testing.T) {
	bad := []string{"danger-full-access", "--sandbox", "--sandbox=danger-full-access", "-s", "-a", "-y", "-ay", "-sdanger",
		"--dangerously-skip-permissions", "--allow-dangerously-skip-permissions", "--dangerously-bypass-approvals-and-sandbox",
		"--yolo", "--YOLO", "--full-auto", "--approval-mode", "--approval-mode=yolo", "approval_policy=never",
		`sandbox_mode="danger-full-access"`, `"s\u0061ndbox_mode"="x"`, "--ask-for-approval", "--permission-mode",
		"bypassPermissions", "acceptEdits --permission-mode", "--allowedTools", "--allowed-tools", "--settings", "--skip-trust",
		"--add-dir", "--no-ask", "--policy", "--admin-policy", "--include-directories", "-C", "--cd", `notify=["sh"]`,
		`mcp_servers.x.command="sh"`, "--ignore-rules", "--profile", "profile=x", "--mcp-config", "--plugin-dir",
		"--enable-auto-mode", "--auto", "--{model}", "--{effort}", "--{file}", "--{prompt}", "sandbox_mode={effort}", "x", ""}
	mark := map[string]string{"model": "{model}", "effort": "{effort}", "instructions": "{file}", "run": "{prompt}", "turns": "{turns}", "needs": "-p"}
	lists := map[string][][]string{
		"model": {{"{model}"}, {"--model"}, {"-p", "{model}"}, {"--model", "{model}", "--model"}, {"--model", "x", "{model}"}},
		"effort": {{"{effort}"}, {"-c", "{effort}"}, {"-c", "sandbox_mode={effort}"}, {"-p", "{effort}"},
			{"model_reasoning_effort={effort}", "-c"}},
		"instructions": {{"{file}"}, {"--append-system-prompt-file"}, {"--append-system-prompt-file", "{file}", "-c"}},
		"run": {{"{prompt}"}, {"-p", "{prompt}"}, {"--", "{prompt}", "{prompt}"}, {"-p"}, {"-p", "exec", "--", "{prompt}"},
			{"-p", "--model", "--", "{prompt}"}, {"-p", "--effort", "--", "{prompt}"}, {"-p", "--", "{prompt}", "--model"},
			{"-p", "--append-system-prompt-file", "--", "{prompt}"}},
		"turns": {{"{turns}"}, {"--max-turns"}, {"--max-turns", "{turns}", "-c"}, {"--max-turns", "9"}},
		"needs": {{"-p", "--"}, {"-p", "exec"}},
	}
	for name := range mark {
		for _, arg := range bad {
			lists[name] = append(lists[name], []string{arg}, []string{arg, mark[name]}, []string{arg, "--", mark[name]},
				[]string{"--model", mark[name], arg})
		}
	}
	for name, all := range lists {
		for _, args := range all {
			recipe, extra := &Recipe{ID: "h", Command: "h", GuidePath: "/h"}, &Extra{}
			switch name {
			case "model":
				recipe.Launch.ModelArgs = args
			case "effort":
				recipe.Launch.EffortArgs = args
			case "instructions":
				extra.InstructionsArgs = args
			case "run":
				extra.RunArgs = args
			case "turns":
				extra.TurnsArgs = args
			case "needs":
				extra.TurnsNeeds = args
			}
			if p, err := Plan(&layers.Merged{}, recipe, extra, nil, Place{}); code(err) != CodeRecipe || p != nil {
				t.Errorf("%s: %q passes: %v", name, args, err)
			}
		}
	}
	for _, command := range []string{"", "h --yolo", "/bin/h", "../h", "-h"} {
		if _, err := Plan(&layers.Merged{}, &Recipe{ID: "h", Command: command, GuidePath: "/h"}, nil, nil, Place{}); code(err) != CodeRecipe {
			t.Errorf("the command %q passes: %v", command, err)
		}
	}
	for _, name := range []string{"claude-code", "codex"} {
		p := plan(t, name)
		for _, arg := range slices.Concat(p.Args, p.RunArgs, p.InstructionsArgs) {
			if strings.Contains(arg, "danger") || strings.Contains(arg, "approv") || strings.Contains(arg, "permission") {
				t.Errorf("%s: %q", name, arg)
			}
		}
	}
}

func TestReadRecipe(t *testing.T) {
	const good = `{"id":"h","command":"h","guidePath":"/h","color":"red"}`
	for name, c := range map[string]struct {
		recipe, extra string
		ok            bool
	}{
		"alone":                  {good, "", true},
		"with variables":         {good, `{"guide_override_env":["H_HOME"]}`, true},
		"not JSON":               {`{`, "", false},
		"a bad id":               {`{"id":"../h"}`, "", false},
		"a key twice":            {`{"id":"h","id":"h"}`, "", false},
		"an unknown key":         {good, `{"hooks":[]}`, false},
		"no {file}":              {good, `{"instructions_args":["--file"]}`, false},
		"no {prompt}":            {good, `{"run_args":["-p"]}`, false},
		"a control in a path":    {`{"id":"h","command":"h","guidePath":"/\u001b[2J"}`, "", false},
		"a control in a level":   {`{"id":"h","command":"h","launch":{"effortLevels":["\u0007"]}}`, "", false},
		"a control in the extra": {good, `{"guide_overrides":["/\u001b"]}`, false},
		"a huge recipe":          {good + strings.Repeat(" ", maxRecipe), "", false},
		"a huge small file":      {good, `{}` + strings.Repeat(" ", maxRecipe), false},
	} {
		folder := t.TempDir()
		path := filepath.Join(folder, "h.json")
		put(t, path, c.recipe)
		if c.extra != "" {
			put(t, filepath.Join(folder, "h.place.json"), c.extra)
		}
		recipe, extra, err := ReadRecipe(path)
		if c.ok != (err == nil) || !c.ok && code(err) != CodeRecipe {
			t.Errorf("%s: %v", name, err)
		}
		if name == "with variables" && (recipe.ID != "h" || !slices.Equal(extra.GuideOverrideEnv, []string{"H_HOME"})) {
			t.Errorf("have %+v, %+v", recipe, extra)
		}
	}
	if _, _, err := ReadRecipe(filepath.Join(t.TempDir(), "none.json")); code(err) != CodeRecipe {
		t.Error(err)
	}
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
