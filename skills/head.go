// Copied from https://github.com/iRavenIO/brokkr at commit 911fd3d7743e, internal/kinds/head.go. A difference is a
// fault here.

package skills

import (
	"errors"
	"io"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

const mostHead = 64 << 10

var errHead = errors.New("the head does not parse")

type field struct {
	name  string
	value *yaml.Node
}

// readHead splits SKILL.md and gives the YAML head as text and as fields. Some agents end the head at any "---", also
// inside a line, so there may be none.
func readHead(text string) (string, []field, error) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	rest, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		return "", nil, errHead
	}
	end := strings.Index(rest, "---")
	if end < 1 || rest[end-1] != '\n' {
		return "", nil, errHead
	}
	if after := rest[end+3:]; after != "" && after[0] != '\n' {
		return "", nil, errHead
	}
	fields, err := readYAML(rest[:end])
	return rest[:end], fields, err
}

// readYAML takes a text that holds one map. It takes only what every YAML reader takes alike: the checker must see
// what the agent will see. So it refuses a key that stands twice, an anchor, an alias, a tag of its own, a second
// document, a tab, a line break that only some readers know, a value that goes on at the start of a line, and a comment
// directly behind a value.
func readYAML(text string) ([]field, error) {
	if len(text) > mostHead || strings.ContainsFunc(text, breaksLine) {
		return nil, errHead
	}
	top, err := parse(text)
	if err != nil || !isPlain(top) || !startsAlike(text, top) {
		return nil, errHead
	}
	// Without the comments, and with another sign where "#" stands inside a word, a text means the same.
	again, err := parse(comment.ReplaceAllString(inWord.ReplaceAllString(text, "$1"+sign), ""))
	if err != nil || !isSame(top, again) {
		return nil, errHead
	}
	var fields []field
	for i := 0; i < len(top.Content); i += 2 {
		fields = append(fields, field{name: top.Content[i].Value, value: top.Content[i+1]})
	}
	return fields, nil
}

const sign = "\uE000"

var (
	comment = regexp.MustCompile(`(?m)^#.*$`)
	inWord  = regexp.MustCompile(`([^\s#])#`)
)

func parse(text string) (*yaml.Node, error) {
	var document yaml.Node
	in := yaml.NewDecoder(strings.NewReader(text))
	if err := in.Decode(&document); err != nil {
		return nil, err
	}
	if err := in.Decode(new(yaml.Node)); err != io.EOF {
		return nil, errHead
	}
	if len(document.Content) != 1 || document.Content[0].Kind != yaml.MappingNode {
		return nil, errHead
	}
	return document.Content[0], nil
}

// startsAlike says whether each text at the start of a line is a key, or an entry of a list below a key.
func startsAlike(text string, top *yaml.Node) bool {
	starts := map[int]bool{}
	for i := 0; i < len(top.Content); i += 2 {
		starts[top.Content[i].Line] = true
		if value := top.Content[i+1]; value.Kind == yaml.SequenceNode && value.Style&yaml.FlowStyle == 0 {
			for _, entry := range value.Content {
				starts[entry.Line] = true
			}
		}
	}
	n := 0
	for line := range strings.SplitSeq(text, "\n") {
		n++
		if line != "" && line[0] != ' ' && line[0] != '#' && !starts[n] {
			return false
		}
	}
	return true
}

func isSame(a, b *yaml.Node) bool {
	word := func(n *yaml.Node) string { return strings.ReplaceAll(n.Value, sign, "#") }
	return a.Kind == b.Kind && a.ShortTag() == b.ShortTag() && word(a) == word(b) &&
		slices.EqualFunc(a.Content, b.Content, isSame)
}

// textsOf gives every key and value as the parser reads them.
func textsOf(fields []field) string {
	var out strings.Builder
	var add func(n *yaml.Node)
	add = func(n *yaml.Node) {
		if n.Kind == yaml.ScalarNode {
			out.WriteString(n.Value + "\n")
		}
		for _, c := range n.Content {
			add(c)
		}
	}
	for _, f := range fields {
		out.WriteString(f.name + "\n")
		add(f.value)
	}
	return out.String()
}

func breaksLine(r rune) bool {
	return r < ' ' && r != '\n' || r >= 0x7F && r <= 0x9F || r == 0x2028 || r == 0x2029 || r == 0xFEFF
}

func isPlain(n *yaml.Node) bool {
	if n.Anchor != "" || n.Kind == yaml.AliasNode {
		return false
	}
	switch n.ShortTag() {
	case "!!str", "!!int", "!!float", "!!bool", "!!null", "!!seq", "!!map", "!!timestamp":
	default:
		return false
	}
	seen := map[string]bool{}
	for i, c := range n.Content {
		if n.Kind == yaml.MappingNode && i%2 == 0 {
			if c.Kind != yaml.ScalarNode || c.ShortTag() != "!!str" || seen[c.Value] || strings.HasSuffix(c.Value, ":") {
				return false
			}
			seen[c.Value] = true
		}
		if !isPlain(c) {
			return false
		}
	}
	return true
}

func isString(n *yaml.Node) bool {
	return n.Kind == yaml.ScalarNode && n.ShortTag() == "!!str"
}
