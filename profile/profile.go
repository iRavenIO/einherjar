// Package profile reads one layer of an agent's definition from a folder and refuses everything that the form
// does not allow. It imports the standard library only.
package profile

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The files of a layer. The last one may be missing.
const (
	HeadFile         = "profile.json"
	InstructionsFile = "instructions.md"
	CasesFile        = "cases.json"
)

// The bounds in bytes. A base has the bound of a profile; all bases together have a smaller one, which the merge
// checks.
const (
	MaxInstructions       = 16 << 10
	MaxPersonInstructions = 4 << 10
	maxJSON               = 64 << 10
)

// Kind says whose layer a folder holds.
type Kind string

const (
	KindProfile Kind = "profile"
	KindBase    Kind = "base"
	KindPerson  Kind = "person"
)

// The keys that Open can hold.
const (
	OpenModel  = "model"
	OpenEffort = "model.effort"
	OpenLimits = "limits"
)

// Layer is one folder that has no fault. A key that the folder does not give has its zero value.
type Layer struct {
	Kind         Kind
	Name         string
	For          string
	Description  string
	Model        Model
	Limits       Limits
	Open         []string
	Skills       []Part
	Plugins      []Part
	Apps         []Part
	Default      string
	Instructions string
	Cases        []Case
}

// Part is a skill, a plugin or an app that the agent brings. This package checks its shape only.
type Part struct {
	Name   string `json:"name"`
	Digest string `json:"digest"`
}

type Model struct {
	Name    string
	Effort  string
	ByAgent map[string]AgentModel
}

// AgentModel is the model for one harness.
type AgentModel struct {
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}

type Limits struct {
	Turns      int
	Minutes    int
	ModelCalls int
}

// The codes of the faults.
const (
	CodeInvalid      = "profile_invalid"
	CodeNotUTF8      = "not_utf8"
	CodeNotNFC       = "not_nfc"
	CodeLineEnd      = "line_end"
	CodeTooLong      = "text_too_long"
	CodeHidden       = "hidden_character"
	CodeImport       = "import_found"
	CodeFenceOpen    = "fence_open"
	CodeForgedHeader = "forged_header"
	CodeKey          = "key_found"
	CodeReserved     = "reserved_key"
)

// Fault is one reason to refuse a folder. File is empty for a fault of the folder, Line is 0 when there is none.
type Fault struct {
	Code    string
	File    string
	Line    int
	Message string
}

// quote makes a name from the folder safe to print: it hides a key of Odin and writes other characters as escapes.
func quote(name string) string {
	return strconv.QuoteToASCII(keyForm.ReplaceAllString(name, "odk_..."))
}

func (f *Fault) Error() string {
	place := f.File
	if f.Line > 0 {
		place += ":" + strconv.Itoa(f.Line)
	}
	if place != "" {
		place += ": "
	}
	return f.Code + ": " + place + f.Message
}

// Read returns the layer in folder, or its first fault as a *Fault.
func Read(folder string) (*Layer, error) {
	layer, faults := load(folder)
	if len(faults) > 0 {
		return nil, faults[0]
	}
	return layer, nil
}

// Check returns every fault of folder.
func Check(folder string) []*Fault {
	_, faults := load(folder)
	return faults
}

func load(folder string) (*Layer, []*Fault) {
	fail := func(format string, args ...any) []*Fault {
		return []*Fault{{Code: CodeInvalid, Message: fmt.Sprintf(format, args...)}}
	}
	path, err := filepath.Abs(folder)
	if err != nil {
		return nil, fail("the folder cannot be read")
	}
	info, err := os.Lstat(path)
	switch {
	case err != nil:
		return nil, fail("the folder cannot be read")
	case info.Mode()&fs.ModeSymlink != 0:
		return nil, fail("the folder is a link")
	case !info.IsDir():
		return nil, fail("this is not a folder")
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, fail("the folder cannot be read")
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, fail("the folder cannot be read")
	}

	var faults []*Fault
	files := map[string]bool{}
	for _, entry := range entries {
		name := entry.Name()
		ours := name == HeadFile || name == InstructionsFile || name == CasesFile
		if ours {
			files[name] = true
		}
		switch {
		case entry.Type()&fs.ModeSymlink != 0:
			faults = append(faults, fail("%s is a link", quote(name))...)
		case entry.IsDir() && (name == "knowledge" || name == "memory"):
			faults = append(faults, &Fault{Code: CodeReserved, Message: fmt.Sprintf("the folder %q is kept for later", name)})
		case !ours:
			faults = append(faults, fail("%s does not belong here: a layer has the files %s, %s and %s only",
				quote(name), HeadFile, InstructionsFile, CasesFile)...)
		case !entry.Type().IsRegular():
			faults = append(faults, fail("%s is not a file", name)...)
		}
	}
	if len(faults) > 0 {
		return nil, faults
	}

	layer := &Layer{}
	if !files[HeadFile] {
		faults = append(faults, fail("%s is missing", HeadFile)...)
	} else if data, err := readFile(root, HeadFile, maxJSON); err != nil {
		faults = append(faults, fail("%s cannot be read", HeadFile)...)
	} else {
		var found []*Fault
		layer, found = parseHead(data, filepath.Base(path))
		faults = append(faults, found...)
	}

	bound := MaxInstructions
	if layer.Kind == KindPerson {
		bound = MaxPersonInstructions
	}
	if !files[InstructionsFile] {
		if layer.Kind != KindPerson {
			faults = append(faults, fail("%s is missing", InstructionsFile)...)
		}
	} else if data, err := readFile(root, InstructionsFile, bound); err != nil {
		faults = append(faults, fail("%s cannot be read", InstructionsFile)...)
	} else {
		faults = append(faults, checkInstructions(data, bound)...)
		layer.Instructions = string(data)
		if layer.Kind != KindPerson && strings.TrimSpace(layer.Instructions) == "" {
			faults = append(faults, &Fault{Code: CodeInvalid, File: InstructionsFile, Message: "the file holds no text"})
		}
	}

	if !files[CasesFile] {
		return layer, faults
	}
	if layer.Kind == KindPerson {
		faults = append(faults, fail(`%s is not allowed in a layer of the kind "person"`, CasesFile)...)
	} else if data, err := readFile(root, CasesFile, maxJSON); err != nil {
		faults = append(faults, fail("%s cannot be read", CasesFile)...)
	} else {
		var found []*Fault
		layer.Cases, found = parseCases(data)
		faults = append(faults, found...)
	}
	return layer, faults
}

// readFile reads at most one byte more than bound, so that the caller sees that a file is too long.
func readFile(root *os.Root, name string, bound int) ([]byte, error) {
	before, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, fs.ErrInvalid
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if opened, err := file.Stat(); err != nil || !os.SameFile(before, opened) {
		return nil, fs.ErrInvalid
	}
	return io.ReadAll(io.LimitReader(file, int64(bound)+1))
}

func parseHead(data []byte, folder string) (*Layer, []*Fault) {
	h := &document{file: HeadFile, data: data}
	layer := &Layer{}
	if top, ok := h.parse(); ok {
		h.layer(top, layer, folder)
	}
	return layer, h.faults
}

type need int

const (
	refused need = iota
	optional
	required
)

// needs names each key at the top, and what it is in a profile, a base and a person's layer.
var needs = []struct {
	key                   string
	profile, base, person need
}{
	{"schema", required, required, required},
	{"kind", required, required, required},
	{"name", required, required, refused},
	{"for", refused, refused, required},
	{"description", required, required, refused},
	{"model", optional, refused, optional},
	{"limits", optional, refused, optional},
	{"open", optional, refused, refused},
	{"skills", optional, optional, refused},
	{"plugins", optional, optional, refused},
	{"apps", optional, optional, refused},
	{"default", refused, optional, refused},
}

func needOf(key string, kind Kind) (need, bool) {
	for _, n := range needs {
		if n.key != key {
			continue
		}
		switch kind {
		case KindProfile:
			return n.profile, true
		case KindBase:
			return n.base, true
		case KindPerson:
			return n.person, true
		}
		return optional, true
	}
	return refused, false
}

func (h *document) layer(top node, layer *Layer, folder string) {
	if !h.isObject(top, top.line, "the file") {
		return
	}
	given := map[string]bool{}
	for _, m := range top.members {
		given[m.name] = true
		if m.name == "kind" {
			switch kind := Kind(m.value.text); {
			case m.value.kind == '"' && (kind == KindProfile || kind == KindBase || kind == KindPerson):
				layer.Kind = kind
			default:
				h.fault(m.line, CodeInvalid, `the key "kind" must be "profile", "base" or "person"`)
			}
		}
	}
	for _, m := range top.members {
		if m.name == "knowledge" || m.name == "memory" || m.name == "role" {
			h.fault(m.line, CodeReserved, "the key %q is kept for later", m.name)
			continue
		}
		need, known := needOf(m.name, layer.Kind)
		if !known {
			h.unknown(m, "")
			continue
		}
		if need == refused {
			h.fault(m.line, CodeInvalid, "the key %q is not allowed in a layer of the kind %q", m.name, layer.Kind)
			continue
		}
		switch m.name {
		case "schema":
			h.schema(m)
		case "name":
			layer.Name = h.name(m, "name")
			if layer.Name != "" && layer.Name != folder {
				h.fault(m.line, CodeInvalid, `the key "name" must be the name of the folder`)
			}
		case "for":
			if m.value.kind == '"' && m.value.text == "*" {
				layer.For = "*"
			} else {
				layer.For = h.name(m, "for")
			}
		case "description":
			layer.Description = m.value.text
			length := utf8.RuneCountInString(m.value.text)
			if m.value.kind != '"' || strings.TrimSpace(m.value.text) == "" || length > 1024 {
				h.fault(m.line, CodeInvalid, `the key "description" must be a text of 1 to 1024 characters`)
			}
		case "model":
			h.model(m, layer)
		case "limits":
			h.limits(m, layer)
		case "open":
			h.open(m, layer)
		case "skills":
			layer.Skills = h.parts(m, 32)
		case "plugins":
			layer.Plugins = h.parts(m, 16)
		case "apps":
			layer.Apps = h.parts(m, 16)
		case "default":
			layer.Default = h.name(m, "default")
		}
	}
	for _, n := range needs {
		if need, _ := needOf(n.key, layer.Kind); need == required && !given[n.key] ||
			layer.Kind == "" && n.key == "kind" && !given[n.key] {
			h.missing(top.line, n.key)
		}
	}
}

func (h *document) word(m member, path string) string {
	length := utf8.RuneCountInString(m.value.text)
	if m.value.kind != '"' || length < 1 || length > 64 || strings.ContainsFunc(m.value.text, unicode.IsSpace) {
		h.fault(m.line, CodeInvalid, "the key %q must be 1 to 64 characters without a space", path)
		return ""
	}
	return m.value.text
}

func (h *document) model(m member, layer *Layer) {
	if !h.isObject(m.value, m.line, `the key "model"`) {
		return
	}
	for _, m := range m.value.members {
		switch m.name {
		case "name":
			layer.Model.Name = h.word(m, "model.name")
		case "effort":
			layer.Model.Effort = h.word(m, "model.effort")
		case "by_agent":
			if layer.Kind == KindPerson {
				h.fault(m.line, CodeInvalid, `the key "model.by_agent" is not allowed in a layer of the kind "person"`)
				continue
			}
			h.byAgent(m, layer)
		default:
			h.unknown(m, "model.")
		}
	}
}

func (h *document) byAgent(m member, layer *Layer) {
	if !h.isObject(m.value, m.line, `the key "model.by_agent"`) {
		return
	}
	layer.Model.ByAgent = map[string]AgentModel{}
	for _, m := range m.value.members {
		if !isName(m.name) {
			h.fault(m.line, CodeInvalid, "the key %s must be the id of a harness: 1 to 64 of a-z, 0-9 and single hyphens",
				quote("model.by_agent."+m.name))
			continue
		}
		path := "model.by_agent." + m.name
		if !h.isObject(m.value, m.line, fmt.Sprintf("the key %q", path)) {
			continue
		}
		var agent AgentModel
		for _, m := range m.value.members {
			switch m.name {
			case "model":
				agent.Model = h.word(m, path+".model")
			case "effort":
				agent.Effort = h.word(m, path+".effort")
			default:
				h.unknown(m, path+".")
			}
		}
		layer.Model.ByAgent[m.name] = agent
	}
}

func (h *document) limits(m member, layer *Layer) {
	if !h.isObject(m.value, m.line, `the key "limits"`) {
		return
	}
	for _, m := range m.value.members {
		var limit *int
		switch m.name {
		case "turns":
			limit = &layer.Limits.Turns
		case "minutes":
			limit = &layer.Limits.Minutes
		case "model_calls":
			limit = &layer.Limits.ModelCalls
		default:
			h.unknown(m, "limits.")
			continue
		}
		number, err := strconv.Atoi(m.value.text)
		if m.value.kind != '0' || err != nil || number < 1 || number > 1_000_000 {
			h.fault(m.line, CodeInvalid, "the key %q must be a whole number from 1 to 1000000", "limits."+m.name)
			continue
		}
		*limit = number
	}
}

func (h *document) open(m member, layer *Layer) {
	if m.value.kind != '[' {
		h.fault(m.line, CodeInvalid, `the key "open" must be a list`)
		return
	}
	for _, item := range m.value.items {
		if item.kind != '"' || !slices.Contains([]string{OpenModel, OpenEffort, OpenLimits}, item.text) {
			h.fault(item.line, CodeInvalid, `the key "open" may hold "model", "model.effort" and "limits" only`)
			continue
		}
		layer.Open = append(layer.Open, item.text)
	}
}

var digestForm = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

func (h *document) parts(m member, most int) []Part {
	var parts []Part
	names := map[string]bool{}
	for _, item := range h.list(m, m.name, most) {
		if !h.isObject(item, item.line, fmt.Sprintf("an entry of %q", m.name)) {
			continue
		}
		var part Part
		given := map[string]bool{}
		for _, key := range item.members {
			given[key.name] = true
			switch key.name {
			case "name":
				part.Name = h.uniqueName(key, m.name+".name", names)
			case "digest":
				part.Digest = key.value.text
				if key.value.kind != '"' || !digestForm.MatchString(part.Digest) {
					h.fault(key.line, CodeInvalid, "the key %q must be sha256: and 64 of 0-9 and a-f", m.name+".digest")
				}
			default:
				h.unknown(key, m.name+".")
			}
		}
		for _, key := range []string{"name", "digest"} {
			if !given[key] {
				h.missing(item.line, m.name+"."+key)
			}
		}
		parts = append(parts, part)
	}
	return parts
}
