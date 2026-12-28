package place

import (
	"fmt"
	"regexp"
	"slices"
)

// The only lists of arguments that a plan may hold on a person's machine, each as a whole. Any other could open the
// sandbox of a harness, widen its rights, skip its questions or start a program, whatever a recipe or a small file
// says. An argument that is harmless alone can take its neighbour as a value, so none is allowed by itself.
var (
	modelLists  = [][]string{{"-m", "{model}"}, {"--model", "{model}"}}
	effortLists = [][]string{
		{"--effort", "{effort}"}, {"--variant", "{effort}"},
		{"-c", "model_reasoning_effort={effort}"}, {"--config", "model_reasoning_effort={effort}"},
	}
	instructionsLists = [][]string{
		{"--append-system-prompt-file", "{file}"},
		{"-c", "model_instructions_file={file}"}, {"--config", "model_instructions_file={file}"},
	}
	// The prompt stands behind -- or in one argument with its option, so that it is never read as an option.
	runLists = [][]string{
		{"-p", "--", "{prompt}"}, {"--print", "--", "{prompt}"}, {"exec", "--", "{prompt}"}, {"run", "--", "{prompt}"},
		{"--prompt={prompt}"},
	}
	turnsLists = [][]string{{"--max-turns", "{turns}"}}
	needsLists = [][]string{{"-p"}, {"--print"}, {"exec"}, {"run"}}
)

var (
	commandForm = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	// wordForm keeps a model or an effort from being read as another argument of the harness.
	wordForm = regexp.MustCompile(`^[A-Za-z0-9._\[\]][A-Za-z0-9._\[\]:/@-]{0,63}$`)
)

func checkArguments(recipe *Recipe, extra *Extra) error {
	if !commandForm.MatchString(recipe.Command) {
		return &Fault{Code: CodeRecipe, Message: fmt.Sprintf("the command %q of the recipe %q is not a plain name",
			recipe.Command, recipe.ID)}
	}
	for _, key := range []struct {
		name    string
		args    []string
		allowed [][]string
	}{
		{"launch.modelArgs", recipe.Launch.ModelArgs, modelLists},
		{"launch.effortArgs", recipe.Launch.EffortArgs, effortLists},
		{"instructions_args", extra.InstructionsArgs, instructionsLists},
		{"run_args", extra.RunArgs, runLists},
		{"turns_args", extra.TurnsArgs, turnsLists},
		{"turns_needs", extra.TurnsNeeds, needsLists},
	} {
		if len(key.args) == 0 {
			continue
		}
		if !slices.ContainsFunc(key.allowed, func(list []string) bool { return slices.Equal(list, key.args) }) {
			return &Fault{Code: CodeRecipe, Message: fmt.Sprintf(
				"the key %q for the harness %q holds %q, which is none of the lists that are known to be harmless: %q",
				key.name, recipe.ID, key.args, key.allowed)}
		}
	}
	if len(extra.TurnsArgs) > 0 && len(extra.TurnsNeeds) == 0 {
		return &Fault{Code: CodeRecipe, Message: fmt.Sprintf(
			`the harness %q has "turns_args" without "turns_needs", which says when it holds the limit`, recipe.ID)}
	}
	return nil
}
