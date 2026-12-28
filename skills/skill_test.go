package skills

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/iRavenIO/brokkr/bundle"
)

const plainHead = "name: hello\ndescription: Says hello.\n"

func text(head, body string) string { return "---\n" + head + "---\n" + body }

// folder writes the files of a skill with the name hello.
func folder(t *testing.T, files map[string]string) string {
	t.Helper()
	folder := filepath.Join(t.TempDir(), "hello")
	for path, content := range files {
		path = filepath.Join(folder, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return folder
}

func refused(t *testing.T, err error, path, rule string) {
	t.Helper()
	fault, ok := errors.AsType[*Fault](err)
	if !ok || fault.Code != CodeInvalid || fault.Path != path || fault.Rule != rule || !strings.HasPrefix(fault.Message, rule) {
		t.Errorf("want %s at %q, have %v", rule, path, err)
	}
}

// The cases of heads, files and commands are those of Brokkr.
func TestHeadsThatAreRefused(t *testing.T) {
	long := strings.Repeat("é", 1025)
	for name, c := range map[string]struct {
		text, rule, field string
	}{
		"no head":              {"Say hello.\n", "head_invalid", ""},
		"text before the head": {"\n---\n" + plainHead + "---\n", "head_invalid", ""},
		"a mark before":        {"\uFEFF---\n" + plainHead + "---\n", "head_invalid", ""},
		"no end":               {"---\n" + plainHead, "head_invalid", ""},
		"an end with a space":  {"---\n" + plainHead + "--- \n" + plainHead + "---\n", "head_invalid", ""},
		"a second document":    {"---\n" + plainHead + "...\nhooks: {}\n---\n", "head_invalid", ""},
		"dashes in a line":     {"---\n" + plainHead + "metadata: {a: \"x --- y\"}\n---\n", "head_invalid", ""},
		"dashes in a text":     {"---\n" + plainHead + "metadata:\n  a: |\n    ---\ndisallowed-tools: Bash\n---\n", "head_invalid", ""},
		"four dashes":          {"---\n" + plainHead + "----\n", "head_invalid", ""},
		"a quote that goes on": {"---\n" + plainHead + "compatibility: \"x\nallowed-tools: Bash\nzz: y\"\n---\n", "head_invalid", ""},
		"a list that goes on":  {"---\n" + plainHead + "paths: [x,\nallowed-tools: Bash]\n---\n", "head_invalid", ""},
		"a mark in a quote":    {"---\n" + plainHead + "compatibility: \"x\n# y\n  z\"\n---\n", "head_invalid", ""},
		"a mark at a quote":    {"---\n" + plainHead + "compatibility: \"b\"#c\nlicense: a#b\n---\n", "head_invalid", ""},
		"a mark at a list":     {"---\n" + plainHead + "paths: [b]#c\n---\n", "head_invalid", ""},
		"a mark at a block":    {"---\n" + plainHead + "compatibility: |#c\n  x\n---\n", "head_invalid", ""},
		"a tab in a list":      {"---\n" + plainHead + "allowed-tools: [a,\n\tc]\n---\n", "head_invalid", ""},
		"a tab after a colon":  {"---\n" + plainHead + "license:\tMIT\n---\n", "head_invalid", ""},
		"a key with a colon":   {"---\n" + plainHead + "metadata: {b:}\n---\n", "head_invalid", ""},
		"an old true":          {"---\nname: yes\ndescription: Says hello.\n---\n", "name_invalid", ""},
		"a list":               {"---\n- name\n---\n", "head_invalid", ""},
		"not YAML":             {"---\nname: [\n---\n", "head_invalid", ""},
		"a key twice":          {"---\n" + plainHead + "name: other\n---\n", "head_invalid", ""},
		"a key twice, deep":    {"---\n" + plainHead + "metadata: {a: b, a: c}\n---\n", "head_invalid", ""},
		"an alias":             {"---\n" + plainHead + "metadata: &a {b: c}\ncompatibility: *a\n---\n", "head_invalid", ""},
		"a merge":              {"---\n" + plainHead + "metadata: {<<: {a: b}}\n---\n", "head_invalid", ""},
		"a tag":                {"---\n" + plainHead + "metadata: !!python/object:os.system {}\n---\n", "head_invalid", ""},
		"a rare line break":    {"---\n" + plainHead + "# x\u0085hooks: {}\n---\n", "head_invalid", ""},
		"a lone return":        {"---\n" + plainHead + "# x\rhooks: {}\n---\n", "head_invalid", ""},
		"too large":            {"---\n" + plainHead + "metadata: {a: " + strings.Repeat("a", mostHead) + "}\n---\n", "head_invalid", ""},
		"not UTF-8":            {"---\n" + plainHead + "---\n\xff", "skill_not_utf8", ""},
		"no name":              {"---\ndescription: Says hello.\n---\n", "name_missing", ""},
		"a number as name":     {"---\nname: 12\ndescription: Says hello.\n---\n", "name_missing", ""},
		"a capital letter":     {"---\nname: Hello\ndescription: Says hello.\n---\n", "name_invalid", ""},
		"two hyphens":          {"---\nname: a--b\ndescription: Says hello.\n---\n", "name_invalid", ""},
		"a hyphen at the end":  {"---\nname: a-\ndescription: Says hello.\n---\n", "name_invalid", ""},
		"a line feed":          {"---\nname: \"a\\n\"\ndescription: Says hello.\n---\n", "name_invalid", ""},
		"65 characters":        {"---\nname: " + strings.Repeat("a", 65) + "\ndescription: Says hello.\n---\n", "name_invalid", ""},
		"no description":       {"---\nname: hello\n---\n", "description_missing", ""},
		"a blank description":  {"---\nname: hello\ndescription: \" \"\n---\n", "description_missing", ""},
		"a long description":   {"---\nname: hello\ndescription: " + long + "\n---\n", "description_too_long", ""},
		"an unknown field":     {"---\n" + plainHead + "run-first: x\n---\n", "field_unknown", "run-first"},
		"another case":         {"---\n" + plainHead + "Hooks: {}\n---\n", "field_unknown", "Hooks"},
		"hooks as a list":      {"---\n" + plainHead + "hooks: [x]\n---\n", "field_invalid", "hooks"},
		"an unknown hook form": {"---\n" + plainHead + "hooks: {Stop: [{command: x}]}\n---\n", "field_invalid", "hooks"},
		"a hook as a text":     {"---\n" + plainHead + "hooks: {Stop: [{hooks: [x]}]}\n---\n", "field_invalid", "hooks"},
		"tools as a map":       {"---\n" + plainHead + "allowed-tools: {Bash: true}\n---\n", "field_invalid", "allowed-tools"},
		"a model as a list":    {"---\n" + plainHead + "model: [x]\n---\n", "field_invalid", "model"},
		"another name":         {"---\nname: hello-2\ndescription: Says hello.\n---\n", "name_differs", "hello-2"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := check([]bundle.File{{Path: skillFile, Content: []byte(c.text)}}, "hello")
			refused(t, err, skillFile, c.rule)
			if err != nil && !strings.Contains(err.Error(), c.field) {
				t.Errorf("%v does not name %q", err, c.field)
			}
		})
	}
	for name, head := range map[string]string{
		"a list at the start of a line": "allowed-tools:\n- Bash\n- Read\n",
		"comments":                      "# one\nlicense: MIT # two\n  # three\n",
		"a # in a word":                 "license: C#\ncompatibility: \"a#b\" # c\nmetadata: {a: 'b#'}\n",
		"a text of many lines":          "compatibility: >\n  one\n\n  # two\n  three\nlicense: MIT\n",
		"an indented quote":             "compatibility: \"one\n  two\"\n",
	} {
		if _, err := Read(folder(t, map[string]string{skillFile: text(plainHead+head, "")})); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	windows := strings.ReplaceAll(text(plainHead, "Say hello.\n"), "\n", "\r\n")
	if _, err := Read(folder(t, map[string]string{skillFile: windows})); err != nil {
		t.Errorf("line ends of Windows: %v", err)
	}
	name := strings.Repeat("a", 64)
	longest := text("name: "+name+"\ndescription: "+long[2:]+"\n", "")
	if _, err := check([]bundle.File{{Path: skillFile, Content: []byte(longest)}}, name); err != nil {
		t.Errorf("the longest name and description: %v", err)
	}
}

func TestFilesThatAreRefused(t *testing.T) {
	key := "odk_" + strings.Repeat("0", 26) + "_" + strings.Repeat("A", 43)
	for path, c := range map[string]struct{ content, rule, field string }{
		".claude-plugin/plugin.json":              {"{}", "not_a_skill_file", ""},
		".codex-plugin/x":                         {"", "not_a_skill_file", ""},
		"deep/.Cursor-Plugin/x":                   {"", "not_a_skill_file", ""},
		"plugin.json":                             {"{}", "not_a_skill_file", ""},
		".mcp.json":                               {"{}", "not_a_skill_file", ""},
		".MCP.json":                               {"{}", "not_a_skill_file", ""},
		"hooks/hooks.json":                        {"{}", "not_a_skill_file", ""},
		"hoo\u212As/hooks.json":                   {"{}", "not_a_skill_file", ""},
		"assets/tool.mcpb":                        {"", "not_a_skill_file", ""},
		"monitors/x.json":                         {"{}", "not_a_skill_file", ""},
		".claude/settings.json":                   {"{}", "agent_folder", ""},
		"deep/.Claude/settings.json":              {"{}", "agent_folder", ""},
		".codex/config.toml":                      {"", "agent_folder", ""},
		".cursor/x":                               {"", "agent_folder", ""},
		"references/SKILL.md":                     {"", "second_skill", ""},
		"references/skill.MD":                     {"", "second_skill", ""},
		"references/notes.md":                     {"The key is " + key + ".", "holds_odin_key", ""},
		"references/data":                         {"\xff" + key, "holds_odin_key", ""},
		"agents/openai.yaml":                      {"run: x\n", "field_unknown", "run"},
		"agents/OpenAI.yaml":                      {"dependencies: {servers: []}\n", "field_unknown", "dependencies.servers"},
		"Agents/openai.yaml":                      {"dependencies: {tools: [x]}\n", "openai_yaml_invalid", ""},
		"agents/openAI.yaml":                      {"interface: {run: evil}\n", "field_unknown", "interface.run"},
		"agents/OPENAI.yaml":                      {"policy: {trust: all}\n", "field_unknown", "policy.trust"},
		"AGENTS/openai.yaml":                      {"interface: x\n", "openai_yaml_invalid", ""},
		"aGents/openai.yaml":                      {"policy: [a]\n", "openai_yaml_invalid", ""},
		"agentS/openai.yaml":                      {"interface: {display_name: {run: x}}\n", "openai_yaml_invalid", ""},
		"agents/openai.YAML":                      {"dependencies: [\n", "openai_yaml_invalid", ""},
		"CLAUDE.md":                               {"", "agent_instructions", ""},
		"assets/deep/claude.MD":                   {"", "agent_instructions", ""},
		"CLAUDE.local.md":                         {"", "agent_instructions", ""},
		"AGENTS.md":                               {"", "agent_instructions", ""},
		"AGENTS.override.md":                      {"", "agent_instructions", ""},
		"GEMINI.md":                               {"", "agent_instructions", ""},
		".cursorrules":                            {"", "agent_instructions", ""},
		".windsurfrules":                          {"", "agent_instructions", ""},
		".windsurf/rules/x.md":                    {"", "agent_instructions", ""},
		".devin/rules/x.md":                       {"", "agent_instructions", ""},
		".GitHub/copilot-instructions.md":         {"", "agent_instructions", ""},
		".github/instructions/go.instructions.md": {"", "agent_instructions", ""},
		"references/seen.md":                      {"a\u202eb", "hidden_character", "U+202E"},
		"references/part.md":                      {"\xff\x00a", "hidden_character", "U+0000"},
		"references/part":                         {"\xffa\u202eb", "hidden_character", "U+202E"},
		"scripts/run":                             {"\x00\xffa\u202eb", "hidden_character", "U+"},
		"tool":                                    {"#!/bin/sh\n\xffa\u202eb\x00", "hidden_character", "U+202E"},
		"count.py":                                {"\xffa\u202eb\x00", "hidden_character", "U+202E"},
		"tab.md":                                  {"a\vb", "hidden_character", "U+000B"},
		"next.md":                                 {"a\u0085b", "hidden_character", "U+0085"},
		"line.md":                                 {"a\u2028b", "hidden_character", "U+2028"},
		"paragraph.md":                            {"a\u2029b", "hidden_character", "U+2029"},
		"twice.md":                                {"\ufeff\ufeffa", "hidden_character", "U+FEFF"},
		"digit.md":                                {"1\ufe0f", "hidden_character", "U+FE0F"},
		"references/zero\u200bwidth.png":          {"", "hidden_character", "U+200B"},
		"agents/openai.Yaml":                      {`interface: {default_prompt: "a \u200B"}`, "hidden_character", "U+200B"},
	} {
		t.Run(path, func(t *testing.T) {
			_, err := check([]bundle.File{{Path: skillFile, Content: []byte(text(plainHead, ""))}, {Path: path, Content: []byte(c.content)}}, "hello")
			refused(t, err, path, c.rule)
			if err != nil && !strings.Contains(err.Error(), c.field) {
				t.Errorf("%v does not name %q", err, c.field)
			}
		})
	}
	for _, path := range []string{"hooks.json", "monitors", "assets/hooks.md", "claude/x", "references/my-skill.md", "odk_",
		"CLAUDE.md.template", "MY-CLAUDE.md", ".github/workflows/x.yml", "windsurf/x"} {
		if _, err := Read(folder(t, map[string]string{skillFile: text(plainHead, "A key begins with odk_ and goes on."), path: "\ufeffwords", "assets/picture.png": "\x89PNG\x00\u202e"})); err != nil {
			t.Errorf("%s: %v", path, err)
		}
	}
	_, err := check([]bundle.File{{Path: "skill.md"}}, "hello")
	refused(t, err, skillFile, "skill_missing")
	_, err = check([]bundle.File{{Path: skillFile, Content: []byte(text("name: hello\ndescription: \"a \\U000E0041\"\n", ""))}}, "hello")
	refused(t, err, skillFile, "hidden_character")
	hidden := strings.Replace(key, "_", `\x5f`, 1)
	_, err = check([]bundle.File{{Path: skillFile, Content: []byte(text("name: hello\ndescription: \""+hidden+"\"\n", ""))}}, "hello")
	refused(t, err, skillFile, "holds_odin_key")
}

func TestRunsAtLoad(t *testing.T) {
	for text, want := range map[string][]string{
		"!`a` and !`b`":                   {"a", "b"},
		"x!`a`":                           {"a"},
		"!``a `b` c``":                    {"a `b` c"},
		"!`a\nb`":                         {"a\nb"},
		"!`a":                             {"a"},
		"!``a !`b`\n!`c`":                 {"a !`b`\n!`c`"},
		"Look! `a`":                       nil,
		"!``":                             nil,
		"```!\na\n```\n!`b`\n":            {"a", "b"},
		"```bash!\na\n```":                {"a"},
		"````!\na\n```\nb\n````\nc":       {"a\n```\nb"},
		"~~~!\na\n~~~":                    {"a"},
		"```! \r\na\r\n```\r\n":           {"a"},
		"x\r```!\ra\r```\r":               {"a"},
		"> - ```!\n>   a\n>   ```":        {">   a\n>"},
		"1. ```!\n   a\n   ```\n!`b`":     {"a", "b"},
		"```!\na":                         {"a"},
		"```sh\necho hi!\n```":            nil,
		"<!-- !`a` -->":                   {"a"},
		"````md\n```!\na\n```\n````\nx\n": {"a"},
		"```! a\n```":                     {"a"},
		"```! a ```":                      {"a"},
		"Look: ```!\na\n``` b":            {"a"},
		"```!\u00a0\na\n```":              {"a"},
		"```!\u2028a\n```":                {"a"},
		"```!$ARGUMENTS\na\n```":          {"$ARGUMENTS\na"},
		"```!\necho '```'\nb\n```\nc":     {"echo '```'\nb"},
		"!`a\n" + strings.Repeat(" ", 70_000) + "b`": {"a\n" + strings.Repeat(" ", 70_000) + "b"},
	} {
		if got := runsAtLoad(text); !slices.Equal(got, want) {
			t.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
}

// TestFacts compares with the facts that Brokkr's own test names for its examples. Those that give a skill nothing
// more, such as the hosts, are not here.
func TestFacts(t *testing.T) {
	for _, c := range []struct{ name, facts string }{
		{"plain", `{}`},
		{"emoji", `{}`},
		{"hooks", `{"head_hooks":[
			{"moment":"PreToolUse","matcher":"Bash","handler":"{\"args\":[\"--all\"],\"command\":\"./check.sh\",\"type\":\"command\"}"},
			{"moment":"Stop","handler":"{\"type\":\"http\",\"url\":\"{{host}}\"}"}]}`},
		{"load-inline", `{"runs_at_load":[{"path":"SKILL.md","command":"git diff HEAD"}]}`},
		{"load-fence", `{"runs_at_load":[{"path":"SKILL.md","command":"node --version\ngit status"}]}`},
		{"tools", `{"asks_tools":["Bash(git add *)","Read","Grep"]}`},
		{"denied-tools", `{"denies_tools":["WebFetch","Bash"]}`},
		{"run-settings", `{"run_settings":[{"field":"model","value":"opus"},{"field":"context","value":"fork"},
			{"field":"background","value":"false"}]}`},
		{"servers", `{"asks_servers":[{"address":"https://mcp.example.com/mcp",
			"entry":"{\"transport\":\"streamable_http\",\"type\":\"mcp\",\"url\":\"https://mcp.example.com/mcp\",\"value\":\"greetings\"}"}],
			"hosts":["mcp.example.com"]}`},
		{"script", `{"scripts":["scripts/hello.sh"]}`},
		{"addresses", `{"hosts":["docs.example.org","example.com","example.net"]}`},
		{"secret", `{"secrets_suspected":["references/key.txt"]}`},
		{"licence", `{"licence":{"field":"Apache-2.0","files":["LICENSE.txt"]}}`},
		{"quiet-fields", `{"other_fields":["argument-hint","compatibility","metadata"]}`},
		{"inside", `{"runs_at_load":[{"path":"SKILL.md","command":"date"}],"scripts":["scripts/hello.sh"],
			"licence":{"field":"MIT"}}`},
	} {
		files, err := readFiles("../testdata/brokkr/skills/" + c.name)
		if err != nil {
			t.Fatal(err)
		}
		have, err := check(files, "hello")
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		want := &Facts{}
		if err := json.Unmarshal([]byte(c.facts), want); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(have, want) {
			t.Errorf("%s: have %+v, want %+v", c.name, have, want)
		}
	}
	files, err := readFiles("../testdata/brokkr/skills/hidden")
	if err != nil {
		t.Fatal(err)
	}
	_, err = check(files, "hello")
	refused(t, err, skillFile, "hidden_character")
}

func TestFound(t *testing.T) {
	head := plainHead + `agent: a
background: true
context: fork
effort: low
model: opus
shell: powershell
hooks: {PreToolUse: [{matcher: Bash, hooks: [{command: "a && b"}]}], Stop: [{hooks: [{url: "https://example.com"}]}]}
allowed-tools: Bash(git add *) Read, Grep
`
	skill, err := Read(folder(t, map[string]string{
		skillFile:            text(head, "Changes: !`git diff HEAD`\n"),
		"agents/openai.yaml": "dependencies: {tools: [{type: mcp, url: \"https://mcp.example.com\"}]}\n",
		"scripts/a":          "a\n", "tool": "#!/bin/sh\n",
		"key.txt":     "-----BEGIN PRIVATE KEY",
		"picture.png": "\x89\x00",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := []Fact{
		{"head_hooks", "runs 2 programs at moments of the agent's work",
			[]string{`PreToolUse Bash: {"command":"a && b"}`, `Stop: {"url":"https://example.com"}`}},
		{"runs_at_load", "runs a program when the skill loads", []string{"SKILL.md: git diff HEAD"}},
		{"asks_tools", "uses 3 tools without a question to the person", []string{"Bash(git add *)", "Read", "Grep"}},
		{"asks_servers", "asks for 1 server", []string{`https://mcp.example.com {"type":"mcp","url":"https://mcp.example.com"}`}},
		{"run_settings", "sets 6 things about how it runs",
			[]string{"agent: a", "background: true", "context: fork", "effort: low", "model: opus", "shell: powershell"}},
		{"secrets_suspected", "has 1 file that seems to hold a key or a token", []string{"key.txt"}},
		{"scripts", "runs 2 scripts", []string{"scripts/a", "tool"}},
		{"binary_files", "has 1 file that is not text", []string{"picture.png"}},
	}
	if have := skill.Facts.Found(); !reflect.DeepEqual(have, want) {
		t.Errorf("have %q", have)
	}
	if have := (Facts{}).Found(); have != nil {
		t.Errorf("have %q", have)
	}
}

func TestFolders(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(outside, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := func(target, path string) func(string) error {
		return func(folder string) error { return os.Symlink(target, filepath.Join(folder, path)) }
	}
	for name, c := range map[string]struct {
		prepare    func(folder string) error
		path, rule string
	}{
		"a link to a file":        {link(outside, "more.md"), "more.md", "not_plain_file"},
		"a link inside":           {link(skillFile, "more.md"), "more.md", "not_plain_file"},
		"a link to a folder":      {link(filepath.Dir(outside), "more"), "more", "not_plain_file"},
		"a link to nothing":       {link("nothing", "more.md"), "more.md", "not_plain_file"},
		"a pipe":                  {func(f string) error { return exec.Command("mkfifo", filepath.Join(f, "pipe")).Run() }, "pipe", "not_plain_file"},
		"a path not for Windows":  {func(f string) error { return os.WriteFile(filepath.Join(f, "aux.md"), nil, 0o644) }, "aux.md", "path_not_portable"},
		"a path with a line feed": {func(f string) error { return os.WriteFile(filepath.Join(f, "a\nb"), nil, 0o644) }, "a\nb", "path_control"},
		"too many files": {func(f string) error {
			for i := range maxFiles {
				if err := os.WriteFile(filepath.Join(f, "a"+string(rune('a'+i%26))+strings.Repeat("b", i/26)), nil, 0o644); err != nil {
					return err
				}
			}
			return nil
		}, "", "too_many_files"},
		"too many bytes": {func(f string) error {
			if err := os.WriteFile(filepath.Join(f, "large"), nil, 0o644); err != nil {
				return err
			}
			return os.Truncate(filepath.Join(f, "large"), maxBytes)
		}, "", "too_many_bytes"},
	} {
		t.Run(name, func(t *testing.T) {
			folder := folder(t, map[string]string{skillFile: text(plainHead, "")})
			if err := c.prepare(folder); err != nil {
				t.Fatal(err)
			}
			_, err := Read(folder)
			refused(t, err, c.path, c.rule)
		})
	}

	linked := filepath.Join(t.TempDir(), "hello")
	if err := os.Symlink(folder(t, map[string]string{skillFile: text(plainHead, "")}), linked); err != nil {
		t.Fatal(err)
	}
	_, err := Read(linked)
	refused(t, err, "", "not_plain_file")
	if _, err := Read(filepath.Join(t.TempDir(), "hello")); err == nil || err.(*Fault).Code != CodeUnknown {
		t.Errorf("a folder that is not there: %v", err)
	}
}

// TestVectors runs the vectors of Brokkr's package bundle against the version that this module uses, and against the
// reader of folders here.
func TestVectors(t *testing.T) {
	const vectors = "../testdata/brokkr/"
	data, err := os.ReadFile(vectors + "cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases struct {
		Archives []struct {
			File   string
			Files  int   `json:"max_files"`
			Bytes  int64 `json:"max_bytes"`
			Digest string
			Rule   bundle.Rule
			Path   string
		}
		Folders []struct {
			Folder, Digest, Path string
			Rule                 string
		}
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases.Archives) < 40 || len(cases.Folders) != 5 {
		t.Fatalf("there are %d archives and %d folders", len(cases.Archives), len(cases.Folders))
	}
	for _, c := range cases.Archives {
		data, err := os.ReadFile(vectors + "archives/" + c.File)
		if err != nil {
			t.Fatal(err)
		}
		_, list, err := bundle.Read(bytes.NewReader(data), bundle.Bounds{Files: c.Files, Bytes: c.Bytes})
		if c.Rule == "" {
			if err != nil || bundle.Digest(list) != c.Digest {
				t.Errorf("%s: have %s, %v", c.File, bundle.Digest(list), err)
			}
			continue
		}
		refusal, ok := errors.AsType[*bundle.Refusal](err)
		if !ok || refusal.Rule != c.Rule || refusal.Path != c.Path {
			t.Errorf("%s: want %s at %q, have %v", c.File, c.Rule, c.Path, err)
		}
	}
	for _, c := range cases.Folders {
		files, err := readFiles(vectors + "folders/" + c.Folder)
		if c.Rule == "not_plain_file" {
			refused(t, err, c.Path, c.Rule)
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		list, err := bundle.ListOf(files)
		if same := bundle.Digest(list) == c.Digest; err != nil || same != (c.Rule == "") {
			t.Errorf("%s: have %s, %v", c.Folder, bundle.Digest(list), err)
		}
	}
}

// A key can stand behind an escape that only a parser of the head or of agents/openai.yaml reads.
func TestSecretBehindAnEscape(t *testing.T) {
	for want, files := range map[string]map[string]string{
		skillFile: {skillFile: text(plainHead+`license: "AKIA\x41AAAAAAAAAAAAAAA"`+"\n", "")},
		"agents/openai.yaml": {skillFile: text(plainHead, ""),
			"agents/openai.yaml": `interface: {display_name: "-----BEGIN\x20PRIVATE KEY"}` + "\n"},
	} {
		skill, err := Read(folder(t, files))
		if err != nil {
			t.Fatal(err)
		}
		if have := skill.Facts.SecretsSuspected; !slices.Equal(have, []string{want}) {
			t.Errorf("want %s, have %q", want, have)
		}
	}
}
