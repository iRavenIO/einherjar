// Copied from https://github.com/iRavenIO/brokkr at commit 911fd3d7743e, internal/kinds/skill.go. Only what Einherjar
// needs is here, and the names of the rules are the same.

package skills

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"

	"github.com/iRavenIO/brokkr/bundle"

	"github.com/iRavenIO/einherjar/profile"
)

const skillFile = "SKILL.md"

var (
	skillName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	odinKey   = regexp.MustCompile(`odk_[0-9a-hjkmnp-tv-z]{26}_[A-Za-z0-9_-]{43}`)
)

// hints say what an author can do.
var hints = map[string]string{
	"head_invalid":       `every reader of YAML must read the head alike: no tab, no "---" inside it, no key twice, and no value that goes on at the start of a line`,
	"agent_instructions": "agents obey a file with this name; give a template another one, such as CLAUDE.md.template",
}

func refuse(path, rule, field string) error {
	message := rule
	if field != "" {
		message += fmt.Sprintf(" %q", field)
	}
	if hint := hints[rule]; hint != "" {
		message += ": " + hint
	}
	return &Fault{Code: CodeInvalid, Path: path, Rule: rule, Message: message}
}

// check applies the rules of a skill to the files of the folder with this name, and gives its facts.
func check(files []bundle.File, name string) (*Facts, error) {
	facts := &Facts{}
	at := slices.IndexFunc(files, func(f bundle.File) bool { return f.Path == skillFile })
	if at < 0 {
		return nil, refuse(skillFile, "skill_missing", "")
	}
	text := string(files[at].Content)
	if !utf8.ValidString(text) {
		return nil, refuse(skillFile, "skill_not_utf8", "")
	}
	_, head, err := readHead(text)
	if err != nil {
		return nil, refuse(skillFile, "head_invalid", "")
	}
	if err := facts.addHead(head, name); err != nil {
		return nil, err
	}
	for _, command := range runsAtLoad(text) {
		facts.RunsAtLoad = append(facts.RunsAtLoad, Command{skillFile, command})
	}
	for _, f := range files {
		// What a parser of the file reads, which can hold more than the bytes show.
		var parsed string
		parts := foldedParts(f.Path)
		if f.Path == skillFile {
			parsed = textsOf(head)
		} else if strings.Join(parts, "/") == "agents/openai.yaml" {
			if parsed, err = facts.addServers(f); err != nil {
				return nil, err
			}
		}
		switch {
		case isOfPlugin(parts):
			return nil, refuse(f.Path, "not_a_skill_file", "")
		case isOfAgent(parts):
			return nil, refuse(f.Path, "agent_folder", "")
		case isInstructions(parts):
			return nil, refuse(f.Path, "agent_instructions", "")
		case parts[len(parts)-1] == "skill.md" && f.Path != skillFile:
			return nil, refuse(f.Path, "second_skill", "")
		case odinKey.Match(f.Content) || odinKey.MatchString(parsed):
			return nil, refuse(f.Path, "holds_odin_key", "")
		}
		hidden := f.Path + "\n" + parsed
		if isText(f) {
			hidden += "\n" + strings.TrimPrefix(string(f.Content), "\uFEFF") // there it names the encoding
		}
		if r, found := findHidden(hidden); found {
			return nil, refuse(f.Path, "hidden_character", fmt.Sprintf("U+%04X", r))
		}
		facts.addFile(f, parsed)
	}
	return facts, nil
}

// findHidden also takes the rare line ends, which a profile refuses by a rule of its own.
func findHidden(text string) (hidden rune, found bool) {
	if at := strings.IndexAny(text, "\v\u0085\u2028\u2029"); at >= 0 {
		hidden, _ = utf8.DecodeRuneInString(text[at:])
		return hidden, true
	}
	line, hidden := profile.FindHidden(text)
	return hidden, line != 0
}

func (facts *Facts) addHead(head []field, folder string) error {
	for _, f := range head {
		if !slices.Contains(wordFields, f.name) && !slices.Contains(quietFields, f.name) {
			return refuse(skillFile, "field_unknown", f.name)
		}
	}
	name, ok := textOf(head, "name")
	switch {
	case !ok:
		return refuse(skillFile, "name_missing", "")
	case len(name) > 64 || !skillName.MatchString(name) || isOldBool(name):
		return refuse(skillFile, "name_invalid", "")
	case name != folder:
		return refuse(skillFile, "name_differs", name)
	}
	description, ok := textOf(head, "description")
	switch {
	case !ok || strings.TrimSpace(description) == "":
		return refuse(skillFile, "description_missing", "")
	case utf8.RuneCountInString(description) > 1024:
		return refuse(skillFile, "description_too_long", "")
	}
	for _, f := range head {
		ok := true
		switch {
		case f.name == "hooks":
			facts.HeadHooks, ok = hooksOf(f.value)
		case f.name == "allowed-tools":
			facts.AsksTools, ok = toolsOf(f.value)
		case f.name == "disallowed-tools":
			_, ok = toolsOf(f.value)
		case f.name == "license":
			ok = isString(f.value)
		case slices.Contains(runFields, f.name):
			ok = f.value.Kind == yaml.ScalarNode
			facts.RunSettings = append(facts.RunSettings, Setting{f.name, f.value.Value})
		}
		if !ok {
			return refuse(skillFile, "field_invalid", f.name)
		}
	}
	return nil
}

func textOf(head []field, name string) (string, bool) {
	for _, f := range head {
		if f.name == name && isString(f.value) {
			return f.value.Value, true
		}
	}
	return "", false
}

// isOldBool finds a word that YAML 1.1 reads as true or false, so that some agents see no name.
func isOldBool(name string) bool {
	return slices.Contains([]string{"y", "n", "yes", "no", "on", "off"}, name)
}

// foldedParts gives the parts of a path as a file system without case would compare them.
func foldedParts(place string) []string {
	return strings.Split(cases.Fold().String(norm.NFKC.String(place)), "/")
}

// isOfPlugin finds a file that an agent may run or load by itself.
func isOfPlugin(parts []string) bool {
	last := len(parts) - 1
	for _, folder := range parts[:last] {
		switch folder {
		case ".claude-plugin", ".codex-plugin", ".cursor-plugin", "monitors":
			return true
		}
	}
	switch parts[last] {
	case "plugin.json", ".mcp.json":
		return true
	case "hooks.json":
		return last > 0 && parts[last-1] == "hooks"
	}
	return strings.HasSuffix(parts[last], ".mcpb")
}

// isOfAgent finds a file in a folder where an agent keeps its settings.
func isOfAgent(parts []string) bool {
	return slices.ContainsFunc(parts[:len(parts)-1], func(folder string) bool {
		return folder == ".claude" || folder == ".codex" || folder == ".cursor"
	})
}

// The fields of agents/openai.yaml: https://learn.chatgpt.com/docs/build-skills
var openaiFields = map[string][]string{
	"interface":    {"brand_color", "default_prompt", "display_name", "icon_large", "icon_small", "short_description"},
	"policy":       {"allow_implicit_invocation"},
	"dependencies": {"tools"},
}

// addServers reads agents/openai.yaml, where a skill asks Codex for tools and servers, and gives what the file says to a parser.
func (facts *Facts) addServers(f bundle.File) (string, error) {
	invalid := refuse(f.Path, "openai_yaml_invalid", "")
	text := strings.ReplaceAll(string(f.Content), "\r\n", "\n")
	if !utf8.ValidString(text) {
		return "", invalid
	}
	fields, err := readYAML(text)
	if err != nil {
		return "", invalid
	}
	for _, field := range fields {
		known, ok := openaiFields[field.name]
		if !ok {
			return "", refuse(f.Path, "field_unknown", field.name)
		}
		if field.value.Kind != yaml.MappingNode {
			return "", invalid
		}
		for i := 0; i < len(field.value.Content); i += 2 {
			name, value := field.value.Content[i].Value, field.value.Content[i+1]
			if !slices.Contains(known, name) {
				return "", refuse(f.Path, "field_unknown", field.name+"."+name)
			}
			if name != "tools" {
				if value.Kind != yaml.ScalarNode {
					return "", invalid
				}
				continue
			}
			servers, ok := toolEntries(value)
			if !ok {
				return "", invalid
			}
			facts.AsksServers = append(facts.AsksServers, servers...)
		}
	}
	return textsOf(fields), nil
}

func toolEntries(n *yaml.Node) ([]Server, bool) {
	var tools []map[string]any
	if n.Kind != yaml.SequenceNode || n.Decode(&tools) != nil {
		return nil, false
	}
	var servers []Server
	for _, tool := range tools {
		entry, ok := jsonOf(tool)
		if !ok || len(tool) == 0 {
			return nil, false
		}
		address, _ := tool["url"].(string)
		servers = append(servers, Server{Address: address, Entry: entry})
	}
	return servers, true
}

// jsonOf keeps "&" and "<" readable.
func jsonOf(value any) (string, bool) {
	var text strings.Builder
	encoder := json.NewEncoder(&text)
	encoder.SetEscapeHTML(false)
	err := encoder.Encode(value)
	return strings.TrimSpace(text.String()), err == nil
}

// hooksOf reads moment, then groups with a matcher and a list "hooks", then the handlers. A handler is given whole.
func hooksOf(n *yaml.Node) ([]Hook, bool) {
	var moments map[string][]struct {
		Matcher string           `yaml:"matcher"`
		Hooks   []map[string]any `yaml:"hooks"`
	}
	if n.Kind != yaml.MappingNode || !hasForm(n) || n.Decode(&moments) != nil {
		return nil, false
	}
	var out []Hook
	for i := 0; i < len(n.Content); i += 2 {
		moment := n.Content[i].Value
		for _, group := range moments[moment] {
			for _, handler := range group.Hooks {
				text, ok := jsonOf(handler)
				if !ok {
					return nil, false
				}
				out = append(out, Hook{moment, group.Matcher, text})
			}
		}
	}
	return out, true
}

func hasForm(moments *yaml.Node) bool {
	for i := 1; i < len(moments.Content); i += 2 {
		groups := moments.Content[i]
		if groups.Kind != yaml.SequenceNode {
			return false
		}
		for _, group := range groups.Content {
			if group.Kind != yaml.MappingNode {
				return false
			}
			handlers := false
			for j := 0; j < len(group.Content); j += 2 {
				value := group.Content[j+1]
				switch group.Content[j].Value {
				case "matcher":
					if !isString(value) {
						return false
					}
				case "hooks":
					handlers = value.Kind == yaml.SequenceNode
					for _, handler := range value.Content {
						handlers = handlers && handler.Kind == yaml.MappingNode
					}
				default:
					return false
				}
			}
			if !handlers {
				return false
			}
		}
	}
	return true
}

// toolsOf takes a list, or a text with spaces or commas between the tools. A space in brackets belongs to a tool.
func toolsOf(n *yaml.Node) ([]string, bool) {
	var tools []string
	if n.Kind == yaml.SequenceNode {
		for _, tool := range n.Content {
			if !isString(tool) {
				return nil, false
			}
			tools = append(tools, tool.Value)
		}
		return tools, true
	}
	if !isString(n) {
		return nil, false
	}
	depth := 0
	return strings.FieldsFunc(n.Value, func(r rune) bool {
		switch r {
		case '(':
			depth++
		case ')':
			depth = max(depth-1, 0)
		}
		return depth == 0 && (r == ' ' || r == ',' || r == '\n' || r == '\t')
	}), true
}
