package profile

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const fixtures = "../testdata/profiles/"

func write(t testing.TB, name, head, instructions string) string {
	t.Helper()
	folder := filepath.Join(t.TempDir(), name)
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	put(t, folder, HeadFile, head)
	if instructions != "" {
		put(t, folder, InstructionsFile, instructions)
	}
	return folder
}

func put(t testing.TB, folder, name, data string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(folder, name), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestReadGood(t *testing.T) {
	layer, err := Read(fixtures + "code-reviewer")
	if err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(fixtures + "code-reviewer/" + InstructionsFile)
	if err != nil {
		t.Fatal(err)
	}
	want := &Layer{
		Kind: KindProfile, Name: "code-reviewer", Description: "Reviews a change before it is pushed.",
		Model:  Model{Name: "large", Effort: "high", ByAgent: map[string]AgentModel{"claude-code": {Model: "opus"}}},
		Limits: Limits{Turns: 60, Minutes: 30, ModelCalls: 300},
		Open:   []string{"model.effort", "limits"}, Instructions: string(text),
	}
	if !reflect.DeepEqual(layer, want) {
		t.Fatalf("have %+v, want %+v", layer, want)
	}
	if _, err := Read(fixtures + "persian-editor"); err != nil {
		t.Fatal(err)
	}
}

func TestFixtures(t *testing.T) {
	want := map[string]struct {
		code string
		line int
		says string
	}{
		"text-too-long":            {CodeTooLong, 1, "16384"},
		"hidden-character":         {CodeHidden, 2, "U+202E"},
		"import-found":             {CodeImport, 2, "@"},
		"import-in-indented-block": {CodeImport, 3, "@"},
		"fence-open":               {CodeFenceOpen, 3, "never closed"},
		"forged-header":            {CodeForgedHeader, 3, ""},
		"key-found":                {CodeKey, 1, ""},
		"not-utf8":                 {CodeNotUTF8, 2, ""},
		"not-nfc":                  {CodeNotNFC, 2, ""},
		"line-end":                 {CodeLineEnd, 1, "U+000D"},
		"unknown-key":              {CodeInvalid, 6, `"permissionMode"`},
		"missing-file":             {CodeInvalid, 0, InstructionsFile},
		"third-file":               {CodeInvalid, 0, `"run.sh"`},
		"code-reviewer":            {},
		"persian-editor":           {},
	}
	entries, err := os.ReadDir(fixtures)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != len(want) {
		t.Errorf("%d fixtures, %d expected", len(entries), len(want))
	}
	for name, w := range want {
		_, err := Read(fixtures + name)
		var fault *Fault
		if !errors.As(err, &fault) {
			if w.code != "" || err != nil {
				t.Errorf("%s: %v", name, err)
			}
			continue
		}
		if fault.Code != w.code || fault.Line != w.line || !strings.Contains(fault.Message, w.says) {
			t.Errorf("%s: have %v", name, fault)
		}
		if strings.Contains(fault.Error(), "odk_") {
			t.Errorf("%s: the message shows the key", name)
		}
	}
}

func TestKeysOfEachKind(t *testing.T) {
	values := map[string]string{
		"name": `"x"`, "for": `"*"`, "description": `"d"`, "model": `{"name":"large","effort":"high"}`,
		"limits": `{"turns":1,"minutes":1000000,"model_calls":3}`, "open": `["model","model.effort","limits"]`,
	}
	const no, may, must = "no", "may", "must"
	kinds := map[Kind]map[string]string{
		KindProfile: {"name": must, "for": no, "description": must, "model": may, "limits": may, "open": may},
		KindBase:    {"name": must, "for": no, "description": must, "model": no, "limits": no, "open": no},
		KindPerson:  {"name": no, "for": must, "description": no, "model": may, "limits": may, "open": no},
	}
	head := func(kind Kind, keys []string) string {
		slices.Sort(keys)
		out := `{"schema":1,"kind":"` + string(kind) + `"`
		for _, key := range keys {
			out += `,"` + key + `":` + values[key]
		}
		return out + "}"
	}
	for kind, rules := range kinds {
		var all, least []string
		for key, rule := range rules {
			if rule != no {
				all = append(all, key)
			}
			if rule == must {
				least = append(least, key)
			}
		}
		for _, keys := range [][]string{all, least} {
			layer, err := Read(write(t, "x", head(kind, keys), "Text.\n"))
			if err != nil {
				t.Fatalf("%s: %v", kind, err)
			}
			has := func(key string) bool { return slices.Contains(keys, key) }
			if layer.Kind != kind || (layer.Name == "x") != has("name") || (layer.For == "*") != has("for") ||
				(layer.Description == "d") != has("description") || (layer.Model.Name == "large") != has("model") ||
				(layer.Model.Effort == "high") != has("model") || (layer.Limits == Limits{1, 1000000, 3}) != has("limits") ||
				(len(layer.Open) == 3) != has("open") {
				t.Errorf("%s with %v: have %+v", kind, keys, layer)
			}
		}
		for key, rule := range rules {
			var keys []string
			switch rule {
			case no:
				keys = append(slices.Clone(least), key)
			case must:
				keys = slices.DeleteFunc(slices.Clone(least), func(k string) bool { return k == key })
			default:
				continue
			}
			one(t, head(kind, keys), CodeInvalid, `"`+key+`"`)
		}
	}
	one(t, `{"schema":1,"kind":"person","for":"*","model":{"by_agent":{}}}`, CodeInvalid, `"model.by_agent"`)
}

func one(t *testing.T, head, code, says string) {
	t.Helper()
	faults := Check(write(t, "x", head, "Text.\n"))
	if len(faults) != 1 || faults[0].Code != code || !strings.Contains(faults[0].Message, says) {
		t.Errorf("%s: want one %s with %s, have %v", head, code, says, faults)
	}
}

func TestHeadRefuses(t *testing.T) {
	with := func(more string) string {
		return `{"schema":1,"kind":"profile","name":"x","description":"d"` + more + `}`
	}
	for _, key := range []string{"permissionMode", "hooks", "mcpServers", "approval_policy", "sandbox_mode",
		"allow_code_execution", "tools", "Name", "MODEL", "skills"} {
		one(t, with(`,"`+key+`":{"a":[1]}`), CodeInvalid, `"`+key+`"`)
	}
	for more, says := range map[string]string{
		`,"model":{"hooks":1}`:                                  `"model.hooks"`,
		`,"model":{"by_agent":{"a":{"tools":1}}}`:               `"model.by_agent.a.tools"`,
		`,"model":{"by_agent":{"../a":{}}}`:                     `"model.by_agent.../a"`,
		`,"model":{"by_agent":{"a":"opus"}}`:                    `"model.by_agent.a"`,
		`,"model":{"name":"a b"}`:                               `"model.name"`,
		`,"model":{"name":""}`:                                  `"model.name"`,
		`,"model":{"effort":null}`:                              `"model.effort"`,
		`,"model":{"name":"` + strings.Repeat("a", 65) + `"}`:   `"model.name"`,
		`,"model":null`:                                         `"model"`,
		`,"limits":{"money":1}`:                                 `"limits.money"`,
		`,"limits":{"turns":0}`:                                 `"limits.turns"`,
		`,"limits":{"turns":1000001}`:                           `"limits.turns"`,
		`,"limits":{"turns":1.0}`:                               `"limits.turns"`,
		`,"limits":{"turns":1e3}`:                               `"limits.turns"`,
		`,"limits":{"turns":"5"}`:                               `"limits.turns"`,
		`,"limits":[]`:                                          `"limits"`,
		`,"open":["instructions"]`:                              `"open"`,
		`,"open":"model"`:                                       `"open"`,
		`,"open":["model"],"open":["limits"]`:                   `"open" stands twice`,
		`,"model":{"by_agent":{"a":{"model":"o","model":"p"}}}`: `"model" stands twice`,
		`} {`:                           "follows",
		`,`:                             "not JSON",
		`,"model":{"name":"a\nb"}` + "": "line end",
		`,"schema2":` + strings.Repeat("[", 200) + `1`:             "not JSON",
		`,"` + "\\u001b[2J" + `":1,"schema":1`:                     "",
		`,"model":{"name":"` + strings.Repeat("a", maxHead) + `"}`: "65536",
	} {
		folder := write(t, "x", with(more), "Text.\n")
		if _, err := Read(folder); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("%s: have %v", more, err)
		}
	}
	for head, says := range map[string]string{
		`[]`: "object",
		`{"schema":2,"kind":"profile","name":"x","description":"d"}`:                                 `"schema"`,
		`{"schema":"1","kind":"profile","name":"x","description":"d"}`:                               `"schema"`,
		`{"kind":"profile","name":"x","description":"d"}`:                                            `"schema"`,
		`{"schema":1,"name":"x","description":"d"}`:                                                  `"kind"`,
		`{"schema":1,"kind":"team","name":"x","description":"d"}`:                                    `"kind"`,
		`{"schema":1,"kind":"profile","name":"y","description":"d"}`:                                 `"name"`,
		`{"schema":1,"kind":"profile","name":"x--y","description":"d"}`:                              `"name"`,
		`{"schema":1,"kind":"profile","name":"x","description":""}`:                                  `"description"`,
		`{"schema":1,"kind":"profile","name":"x","description":"` + strings.Repeat("é", 1025) + `"}`: `"description"`,
		`{"schema":1,"kind":"person","for":"X"}`:                                                     `"for"`,
	} {
		one(t, head, CodeInvalid, says)
	}
	one(t, `{"schema":1,"kind":"profile","name":"x","description":"`+strings.Repeat("é", 1024)+`","tools":1}`,
		CodeInvalid, `"tools"`)
	one(t, `{"schema":1,"kind":"profile","name":"x","description":"a\u202eb"}`, CodeHidden, "U+202E")
	one(t, `{"schema":1,"kind":"profile","name":"x","description":"odk\u005fabcdefgh"}`, CodeKey, "key")
	one(t, "{\"schema\":1,\"kind\":\"profile\",\"name\":\"x\",\"description\":\"\xff\"}", CodeNotUTF8, "UTF-8")
}

func TestCheckNamesEveryFault(t *testing.T) {
	folder := write(t, "x", `{"schema":1,"kind":"profile","name":"x","description":"d","hooks":1,`+"\n"+
		`"limits":{"turns":0,"tools":2}}`, "A\u200b @file\n\u202e\n@b\r\n")
	var have []string
	for _, f := range Check(folder) {
		have = append(have, f.File+" "+f.Code+" "+string(rune('0'+f.Line)))
	}
	want := []string{"profile.json profile_invalid 1", "profile.json profile_invalid 2", "profile.json profile_invalid 2",
		"instructions.md hidden_character 1", "instructions.md import_found 1", "instructions.md hidden_character 2",
		"instructions.md line_end 3", "instructions.md import_found 3"}
	if !slices.Equal(have, want) {
		t.Fatalf("have %q", have)
	}
}

func TestFolder(t *testing.T) {
	const head = `{"schema":1,"kind":"person","for":"*"}`
	if _, err := Read(write(t, "any name", head, "")); err != nil {
		t.Errorf("a person's layer needs no text: %v", err)
	}
	const base = `{"schema":1,"kind":"base","name":"x","description":"d"}`
	one := func(folder, says string) {
		t.Helper()
		faults := Check(folder)
		if len(faults) != 1 || faults[0].Code != CodeInvalid || !strings.Contains(faults[0].Message, says) {
			t.Errorf("want one fault with %q, have %v", says, faults)
		}
	}
	good := write(t, "x", base, "Text.\n")
	link := func(target, path string) string {
		t.Helper()
		if err := os.Symlink(target, path); err != nil {
			t.Fatal(err)
		}
		return path
	}
	one(write(t, "x", base, ""), "missing")
	one(write(t, "x", base, " \n"), "no text")
	one(filepath.Join(good, "none"), "cannot be read")
	one(filepath.Join(good, HeadFile), "not a folder")
	one(link(good, filepath.Join(t.TempDir(), "x")), "is a link")
	one(link(good, filepath.Join(t.TempDir(), "x"))+"/", "is a link")

	linked := write(t, "x", base, "")
	link(filepath.Join(good, InstructionsFile), filepath.Join(linked, InstructionsFile))
	one(linked, `"instructions.md" is a link`)

	third := write(t, "x", base, "Text.\n")
	link(good, filepath.Join(third, "more"))
	one(third, `"more" is a link`)

	nested := write(t, "x", base, "")
	if err := os.Mkdir(filepath.Join(nested, InstructionsFile), 0o755); err != nil {
		t.Fatal(err)
	}
	one(nested, "is not a file")

	empty := t.TempDir()
	if faults := Check(empty); len(faults) != 2 {
		t.Errorf("an empty folder: %v", faults)
	}
}

func FuzzRead(f *testing.F) {
	for _, name := range []string{"code-reviewer", "persian-editor", "unknown-key", "fence-open"} {
		head, err := os.ReadFile(fixtures + name + "/" + HeadFile)
		if err != nil {
			f.Fatal(err)
		}
		text, err := os.ReadFile(fixtures + name + "/" + InstructionsFile)
		if err != nil {
			f.Fatal(err)
		}
		f.Add(head, text)
	}
	f.Add([]byte(`{"schema":1,"kind":"person","for":"*"}`), []byte("- ```\n  @a\n  ```\n<!--\n`@b`\n"))
	f.Fuzz(func(t *testing.T, head, text []byte) {
		folder := write(t, "x", string(head), "")
		put(t, folder, InstructionsFile, string(text))
		layer, err := Read(folder)
		faults := Check(folder)
		if (err == nil) != (len(faults) == 0) || (err == nil) != (layer != nil) {
			t.Fatalf("Read says %v, Check says %v", err, faults)
		}
		for _, f := range faults {
			if f.Code == "" || f.Message == "" || f.Line < 0 {
				t.Fatalf("a fault without a word: %+v", f)
			}
		}
		if layer != nil && (layer.Instructions != string(text) || len(text) > MaxInstructions) {
			t.Fatal("the text was changed or is too long")
		}
	})
}

func TestNoFaultShowsAKey(t *testing.T) {
	const key = "odk_abcdefgh12"
	var folders []string
	for _, more := range []string{`"KEY":1`, `"KEY":1,"KEY":2`, `"model":{"KEY":1}`, `"limits":{"KEY":1}`,
		`"model":{"by_agent":{"KEY":{}}}`, `"model":{"by_agent":{"a":{"KEY":1}}}`, `"model":{"name":"KEY "}`} {
		for _, form := range []string{key, `o\u0064k_abcdefgh12`} {
			head := `{"schema":1,"kind":"profile","name":"x","description":"d",` + strings.ReplaceAll(more, "KEY", form) + `}`
			folders = append(folders, write(t, "x", head, "Text "+key+"\n"))
		}
	}
	third := write(t, "x", "{}", "")
	put(t, third, key, "")
	linked := write(t, "x", "{}", "")
	if err := os.Symlink(third, filepath.Join(linked, key)); err != nil {
		t.Fatal(err)
	}
	for _, folder := range append(folders, third, linked) {
		faults := Check(folder)
		if len(faults) == 0 {
			t.Errorf("%s passes", folder)
		}
		for _, f := range faults {
			if strings.Contains(f.Error(), "abcdefgh") {
				t.Errorf("a message shows the key: %v", f)
			}
		}
	}
}
