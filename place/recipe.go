// Package place says what must be written where so that a harness reads a merged profile, and writes it on a person's
// own machine. A harness is described by a recipe; this package knows none by name.
package place

import (
	"encoding/json/v2"
	"errors"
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
)

// The codes of the faults.
const (
	CodeRecipe      = "recipe_invalid"
	CodeCannotApply = "cannot_apply"
	CodeExists      = "target_exists"
	CodeChanged     = "target_changed"
	CodeLink        = "target_is_link"
	CodeOverride    = "override_present"
	CodeOutside     = "outside_root"
	CodeList        = "list_invalid"
	CodeNoRoom      = "no_room"
	CodeInUse       = "in_use"
)

// Fault is a reason not to place a profile.
type Fault struct {
	Code    string `json:"code"`
	Path    string `json:"path,omitempty"`
	Message string `json:"message"`
}

func (f *Fault) Error() string {
	if f.Path == "" {
		return f.Code + ": " + f.Message
	}
	return f.Code + ": " + strconv.Quote(f.Path) + ": " + f.Message
}

// Recipe is the part of Aviary's definition of a harness that this package uses.
type Recipe struct {
	ID      string `json:"id"`
	Command string `json:"command"`
	Install struct {
		Version string `json:"version"`
	} `json:"install"`
	GuidePath string `json:"guidePath"`
	Files     struct {
		Skill string `json:"skill"` // <folder>/{name}/SKILL.md
	} `json:"files"`
	Launch struct {
		ModelArgs    []string `json:"modelArgs"`
		EffortArgs   []string `json:"effortArgs"`
		EffortLevels []string `json:"effortLevels"`
	} `json:"launch"`
}

// Extra is the small file <id>.place.json that may lie beside a recipe.
type Extra struct {
	// GuideOverrides are files, and GuideOverrideEnv variables, that make the harness skip its guide.
	GuideOverrides   []string `json:"guide_overrides"`
	GuideOverrideEnv []string `json:"guide_override_env"`
	// InstructionsArgs give the harness a file of instructions. {file} stands for its path.
	InstructionsArgs []string `json:"instructions_args"`
	// RunArgs start the harness without a person. {prompt} stands for the prompt.
	RunArgs []string `json:"run_args"`
	// TurnsArgs limit the turns, and {turns} stands for the number. They count only beside TurnsNeeds, the arguments of
	// RunArgs without which the harness does not hold the limit.
	TurnsArgs  []string `json:"turns_args"`
	TurnsNeeds []string `json:"turns_needs"`
	// SkillsPath is the folder with the skills of the harness. It holds before the one of the recipe.
	SkillsPath string `json:"skills_path"`
}

const maxRecipe = 1 << 20

var idForm = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

// ReadRecipe reads a recipe and the small file beside it. Without a small file the Extra is empty.
func ReadRecipe(path string) (*Recipe, *Extra, error) {
	recipe, extra := &Recipe{}, &Extra{}
	if err := readJSON(path, recipe); err != nil {
		return nil, nil, err
	}
	if !idForm.MatchString(recipe.ID) {
		return nil, nil, &Fault{CodeRecipe, path, `the key "id" must be 1 to 64 of a-z, 0-9 and hyphens`}
	}
	texts := append([]string{recipe.Install.Version, recipe.GuidePath, recipe.Files.Skill}, recipe.Launch.EffortLevels...)
	if slices.ContainsFunc(texts, hasControl) {
		return nil, nil, &Fault{CodeRecipe, path, "a text holds a character that cannot be printed"}
	}
	beside := filepath.Join(filepath.Dir(path), recipe.ID+".place.json")
	if _, err := os.Lstat(beside); !errors.Is(err, fs.ErrNotExist) {
		if err := readJSON(beside, extra, json.RejectUnknownMembers(true)); err != nil {
			return nil, nil, err
		}
	}
	if slices.ContainsFunc(slices.Concat(extra.GuideOverrides, extra.GuideOverrideEnv, []string{extra.SkillsPath}), hasControl) {
		return nil, nil, &Fault{CodeRecipe, beside, "a text holds a character that cannot be printed"}
	}
	if err := checkArguments(recipe, extra); err != nil {
		return nil, nil, err
	}
	return recipe, extra, nil
}

func hasControl(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) })
}

// plainError keeps characters that cannot be printed out of the messages of the system, which hold paths.
type plainError struct{ error }

func (e plainError) Unwrap() error { return e.error }

func (e plainError) Error() string {
	var out strings.Builder
	for _, r := range e.error.Error() {
		if unicode.IsPrint(r) {
			out.WriteRune(r)
		} else {
			out.WriteString(strings.Trim(strconv.QuoteRuneToASCII(r), "'"))
		}
	}
	return out.String()
}

func plain(err error) error {
	var fault *Fault
	if err == nil || errors.As(err, &fault) {
		return err
	}
	return plainError{err}
}

func readJSON(path string, into any, options ...json.Options) error {
	file, err := os.Open(path)
	if err != nil {
		return &Fault{CodeRecipe, path, "the file cannot be read"}
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxRecipe+1))
	if err != nil || len(data) > maxRecipe {
		return &Fault{CodeRecipe, path, fmt.Sprintf("the file cannot be read or is over %d bytes", maxRecipe)}
	}
	if err := json.Unmarshal(data, into, options...); err != nil {
		return &Fault{CodeRecipe, path, strconv.Quote(err.Error())}
	}
	return nil
}
