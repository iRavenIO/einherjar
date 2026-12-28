// Copied from https://github.com/iRavenIO/brokkr at commit 911fd3d7743e, internal/facts. Only the facts are here that
// give a skill more than its text. A difference in a name, a form or a sentence is a fault here.

package skills

import (
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/iRavenIO/brokkr/bundle"
)

// Facts say what a skill can do beside giving a text to a model. They refuse nothing. Their texts come from the skill,
// so show them only with their control characters escaped.
type Facts struct {
	BinaryFiles      []string  `json:"binary_files,omitempty"`
	Scripts          []string  `json:"scripts,omitempty"`
	HeadHooks        []Hook    `json:"head_hooks,omitempty"`
	RunsAtLoad       []Command `json:"runs_at_load,omitempty"`
	AsksTools        []string  `json:"asks_tools,omitempty"`
	AsksServers      []Server  `json:"asks_servers,omitempty"`
	RunSettings      []Setting `json:"run_settings,omitempty"`
	SecretsSuspected []string  `json:"secrets_suspected,omitempty"`
}

// Hook is one program or call that the head of a skill ties to a moment.
type Hook struct {
	Moment  string `json:"moment"`
	Matcher string `json:"matcher,omitempty"`
	Handler string `json:"handler"`
}

// Command is one command that runs while an agent loads the file.
type Command struct {
	Path    string `json:"path"`
	Command string `json:"command"`
}

// Server is one tool or server that the skill asks the agent to connect to. Entry is the whole declaration.
type Server struct {
	Address string `json:"address"`
	Entry   string `json:"entry"`
}

// Setting is one field of the head that changes how the skill runs.
type Setting struct {
	Field string `json:"field"`
	Value string `json:"value"`
}

// Fact is one kind of fact that was found: its name, a sentence, and each thing that was found.
type Fact struct {
	Name     string
	Sentence string
	Details  []string
}

// Found gives the facts that are there.
func (f Facts) Found() []Fact {
	var found []Fact
	add := func(name, one, many string, details []string) {
		switch len(details) {
		case 0:
		case 1:
			found = append(found, Fact{name, one, details})
		default:
			found = append(found, Fact{name, fmt.Sprintf(many, len(details)), details})
		}
	}
	add("head_hooks", "runs a program at a moment of the agent's work", "runs %d programs at moments of the agent's work",
		each(f.HeadHooks, func(h Hook) string { return strings.TrimSpace(h.Moment+" "+h.Matcher) + ": " + h.Handler }))
	add("runs_at_load", "runs a program when the skill loads", "runs %d programs when the skill loads",
		each(f.RunsAtLoad, func(c Command) string { return c.Path + ": " + c.Command }))
	add("asks_tools", "uses 1 tool without a question to the person", "uses %d tools without a question to the person",
		f.AsksTools)
	add("asks_servers", "asks for 1 server", "asks for %d servers",
		each(f.AsksServers, func(s Server) string { return strings.TrimSpace(s.Address + " " + s.Entry) }))
	add("run_settings", "sets 1 thing about how it runs", "sets %d things about how it runs",
		each(f.RunSettings, func(s Setting) string { return s.Field + ": " + s.Value }))
	add("secrets_suspected", "has 1 file that seems to hold a key or a token",
		"has %d files that seem to hold a key or a token", f.SecretsSuspected)
	add("scripts", "runs 1 script", "runs %d scripts", f.Scripts)
	add("binary_files", "has 1 file that is not text", "has %d files that are not text", f.BinaryFiles)
	return found
}

func each[T any](list []T, text func(T) string) []string {
	var out []string
	for _, one := range list {
		out = append(out, text(one))
	}
	return out
}

var secretForms = regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY` +
	`|\b(AKIA|ASIA)[0-9A-Z]{16}\b` +
	`|\bgh[oprsu]_[0-9A-Za-z]{36}` +
	`|\bgithub_pat_[0-9A-Za-z_]{22}` +
	`|\bglpat-[0-9A-Za-z_-]{20}` +
	`|\bAIza[0-9A-Za-z_-]{35}` +
	`|\bnpm_[0-9A-Za-z]{36}` +
	`|\bxox[abeoprs]-[0-9A-Za-z-]{10}` +
	`|\b[rs]k_live_[0-9A-Za-z]{16}` +
	`|\bsk-[0-9A-Za-z_-]{20}` +
	`|\beyJ[0-9A-Za-z_-]{10,}\.eyJ[0-9A-Za-z_-]{10,}\.[0-9A-Za-z_-]{10}`)

// addFile adds the facts of one file. Parsed is what a parser of the file reads.
func (f *Facts) addFile(file bundle.File, parsed string) {
	if !utf8.Valid(file.Content) {
		f.BinaryFiles = append(f.BinaryFiles, file.Path)
	}
	if isScript(file) {
		f.Scripts = append(f.Scripts, file.Path)
	}
	if secretForms.Match(file.Content) || secretForms.MatchString(parsed) {
		f.SecretsSuspected = append(f.SecretsSuspected, file.Path)
	}
}

// textEndings are those of files that an agent reads as text, whatever bytes they hold.
var textEndings = []string{
	".cfg", ".conf", ".css", ".csv", ".htm", ".html", ".ini", ".json", ".markdown", ".md", ".rst", ".svg", ".text",
	".toml", ".tsv", ".txt", ".xml", ".yaml", ".yml",
}

var scriptEndings = []string{
	".awk", ".applescript", ".bash", ".bat", ".cjs", ".cmd", ".command", ".csh", ".cts", ".fish", ".js", ".jsx", ".ksh", ".lua", ".mjs",
	".mts", ".php", ".pl", ".ps1", ".psm1", ".py", ".pyw", ".r", ".rb", ".scpt", ".sh", ".swift", ".tcl", ".ts",
	".tsx", ".vbs", ".wsf", ".zsh",
}

// isText also takes a file with some wrong bytes, since those do not hide what a text says.
func isText(f bundle.File) bool {
	ending := strings.ToLower(path.Ext(f.Path))
	return utf8.Valid(f.Content) || !slices.Contains(f.Content, 0) || slices.Contains(textEndings, ending) ||
		isScript(f)
}

func isScript(f bundle.File) bool {
	return f.Runs() || strings.HasPrefix(strings.ToLower(f.Path), "scripts/") ||
		slices.Contains(scriptEndings, strings.ToLower(path.Ext(f.Path)))
}
