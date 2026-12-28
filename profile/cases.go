package profile

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// Case is one trial of a layer's text: a prompt, and what the answer must hold or must not hold. This package only
// reads it. A case is text from a stranger like any other: nothing in it is run or used as a path.
type Case struct {
	Name    string   `json:"name"`
	Prompt  string   `json:"prompt"`
	Must    []string `json:"must,omitempty"`
	MustNot []string `json:"must_not,omitempty"`
	Runs    int      `json:"runs"`
}

const (
	maxCases    = 32
	maxPrompt   = 4096
	defaultRuns = 3
)

func parseCases(data []byte) ([]Case, []*Fault) {
	h := &document{file: CasesFile, data: data, lines: true}
	top, ok := h.parse()
	if !ok || !h.isObject(top, top.line, "the file") {
		return nil, h.faults
	}
	var cases []Case
	names := map[string]bool{}
	given := map[string]bool{}
	for _, m := range top.members {
		given[m.name] = true
		switch m.name {
		case "schema":
			h.schema(m)
		case "cases":
			for _, item := range h.list(m, "cases", maxCases) {
				if h.isObject(item, item.line, `an entry of "cases"`) {
					cases = append(cases, h.oneCase(item, names))
				}
			}
		default:
			h.unknown(m, "")
		}
	}
	for _, key := range []string{"schema", "cases"} {
		if !given[key] {
			h.missing(top.line, key)
		}
	}
	return cases, h.faults
}

func (h *document) oneCase(item node, names map[string]bool) Case {
	c := Case{Runs: defaultRuns}
	given := map[string]bool{}
	tries := 0
	for _, m := range item.members {
		given[m.name] = true
		switch m.name {
		case "name":
			c.Name = h.uniqueName(m, "cases.name", names)
		case "prompt":
			c.Prompt = h.prompt(m)
		case "must":
			c.Must = h.answers(m)
			tries += len(m.value.items)
		case "must_not":
			c.MustNot = h.answers(m)
			tries += len(m.value.items)
		case "runs":
			runs, err := strconv.Atoi(m.value.text)
			if m.value.kind != '0' || err != nil || runs < 1 || runs > 10 {
				h.fault(m.line, CodeInvalid, `the key "cases.runs" must be a whole number from 1 to 10`)
				continue
			}
			c.Runs = runs
		default:
			h.unknown(m, "cases.")
		}
	}
	for _, key := range []string{"name", "prompt"} {
		if !given[key] {
			h.missing(item.line, "cases."+key)
		}
	}
	if tries == 0 {
		h.fault(item.line, CodeInvalid, `one of the keys "cases.must" and "cases.must_not" must hold a text`)
	}
	return c
}

// prompt holds a prompt to the rules of the instructions, except the one for imports: it goes to a model as the words
// of a person, and no harness reads it.
func (h *document) prompt(m member) string {
	text := m.value.text
	if m.value.kind != '"' || strings.TrimSpace(text) == "" || len(text) > maxPrompt {
		h.fault(m.line, CodeInvalid, `the key "cases.prompt" must be a text of 1 to %d bytes`, maxPrompt)
		return ""
	}
	seen := map[string]bool{}
	for _, f := range checkBlocks(text) {
		if f.Code == CodeImport || seen[f.Code] {
			continue
		}
		seen[f.Code] = true
		h.fault(m.line, f.Code, "line %d of the prompt: %s", f.Line, f.Message)
	}
	return text
}

func (h *document) answers(m member) []string {
	var texts []string
	for _, item := range h.list(m, "cases."+m.name, 8) {
		length := utf8.RuneCountInString(item.text)
		if item.kind != '"' || length < 1 || length > 256 {
			h.fault(item.line, CodeInvalid, "an entry of %q must be a text of 1 to 256 characters", "cases."+m.name)
			continue
		}
		texts = append(texts, item.text)
	}
	return texts
}
