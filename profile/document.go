package profile

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
)

// document reads one JSON file of a layer strictly and collects its faults.
type document struct {
	file   string
	data   []byte
	lines  bool // whether a string may have more than one line
	faults []*Fault
}

// node is one value with the line it stands on. text is the decoded string or the number as written.
type node struct {
	kind    jsontext.Kind
	line    int
	text    string
	members []member
	items   []node
}

type member struct {
	name  string
	line  int
	value node
}

func (h *document) fault(line int, code, format string, args ...any) {
	h.faults = append(h.faults, &Fault{Code: code, File: h.file, Line: line, Message: fmt.Sprintf(format, args...)})
}

func (h *document) line(offset int64) int {
	return 1 + bytes.Count(h.data[:min(offset, int64(len(h.data)))], []byte("\n"))
}

func (h *document) parse() (node, bool) {
	if len(h.data) > maxJSON {
		h.fault(0, CodeInvalid, "the file is over %d bytes", maxJSON)
		return node{}, false
	}
	if at := invalidUTF8(h.data); at >= 0 {
		h.fault(h.line(int64(at)), CodeNotUTF8, "the file is not UTF-8")
		return node{}, false
	}
	decoder := jsontext.NewDecoder(bytes.NewReader(h.data))
	top, err := h.value(decoder)
	if err != nil {
		message := "the file is not JSON"
		if syntax, ok := errors.AsType[*jsontext.SyntacticError](err); ok && errors.Is(err, jsontext.ErrDuplicateName) {
			message = fmt.Sprintf("the key %s stands twice", quote(syntax.JSONPointer.LastToken()))
		}
		h.fault(h.line(decoder.InputOffset()), CodeInvalid, "%s", message)
		return node{}, false
	}
	if _, err := decoder.ReadToken(); err != io.EOF {
		h.fault(h.line(decoder.InputOffset()), CodeInvalid, "something follows the first value")
	}
	return top, true
}

func (h *document) value(decoder *jsontext.Decoder) (node, error) {
	token, err := decoder.ReadToken()
	if err != nil {
		return node{}, err
	}
	n := node{kind: token.Kind(), line: h.line(decoder.InputOffset())}
	switch n.kind {
	case '"':
		n.text = token.String()
		h.text(n.text, n.line)
	case '0':
		n.text = token.String()
	case '{':
		for decoder.PeekKind() != '}' {
			key, err := decoder.ReadToken()
			if err != nil {
				return n, err
			}
			m := member{name: key.String(), line: h.line(decoder.InputOffset())}
			h.text(m.name, m.line)
			if m.value, err = h.value(decoder); err != nil {
				return n, err
			}
			n.members = append(n.members, m)
		}
		_, err = decoder.ReadToken()
	case '[':
		for decoder.PeekKind() != ']' {
			item, err := h.value(decoder)
			if err != nil {
				return n, err
			}
			n.items = append(n.items, item)
		}
		_, err = decoder.ReadToken()
	}
	return n, err
}

// text holds each string to the rules for characters, at most one fault of each code.
func (h *document) text(s string, line int) {
	if !h.lines && (strings.ContainsFunc(s, isLineEnd) || strings.ContainsAny(s, "\n\t")) {
		h.fault(line, CodeInvalid, "a string holds a line end or a tab")
	}
	parts := []string{s}
	if h.lines {
		parts = strings.Split(s, "\n")
	}
	seen := map[string]bool{}
	for _, part := range parts {
		for _, f := range checkCharacters([]rune(part), line) {
			if seen[f.Code] || f.Code == CodeLineEnd && !h.lines {
				continue
			}
			seen[f.Code] = true
			f.File = h.file
			h.faults = append(h.faults, f)
		}
	}
}

func (h *document) schema(m member) {
	if m.value.kind != '0' || m.value.text != "1" {
		h.fault(m.line, CodeInvalid, `the key "schema" must be 1`)
	}
}

func (h *document) unknown(m member, path string) {
	h.fault(m.line, CodeInvalid, "the key %s is not known", quote(path+m.name))
}

func (h *document) missing(line int, path string) {
	h.fault(line, CodeInvalid, "the key %q is missing", path)
}

func (h *document) isObject(n node, line int, what string) bool {
	if n.kind != '{' {
		h.fault(line, CodeInvalid, "%s must be an object", what)
		return false
	}
	return true
}

// list returns the entries of a list of at most most, or none after a fault.
func (h *document) list(m member, path string, most int) []node {
	if m.value.kind != '[' || len(m.value.items) > most {
		h.fault(m.line, CodeInvalid, "the key %q must be a list of at most %d", path, most)
		return nil
	}
	return m.value.items
}

var nameForm = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func isName(s string) bool {
	return len(s) <= 64 && nameForm.MatchString(s)
}

func (h *document) name(m member, path string) string {
	if m.value.kind != '"' || !isName(m.value.text) {
		h.fault(m.line, CodeInvalid, "the key %q must be 1 to 64 of a-z, 0-9 and single hyphens", path)
		return ""
	}
	return m.value.text
}

// uniqueName reads a name that stands once in its list.
func (h *document) uniqueName(m member, path string, seen map[string]bool) string {
	name := h.name(m, path)
	if name != "" && seen[name] {
		h.fault(m.line, CodeInvalid, "the name %q stands twice in %q", name, path)
	}
	seen[name] = true
	return name
}
