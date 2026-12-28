package place

import (
	"fmt"
	"slices"
	"strings"

	"github.com/iRavenIO/einherjar/layers"
	"github.com/iRavenIO/einherjar/profile"
)

// Planned is what must be done so that one harness reads one merged profile.
type Planned struct {
	Profile string `json:"profile"`
	// GuidePath is the file that the harness reads: an absolute path, or ~/ and a path.
	GuidePath string   `json:"guide_path"`
	Text      string   `json:"text"`
	Command   string   `json:"command"`
	Args      []string `json:"args,omitempty"` // for the model and the effort
	// RunArgs start the harness without a person, after Args. {prompt} stands for the prompt.
	RunArgs          []string `json:"run_args,omitempty"`
	InstructionsArgs []string `json:"instructions_args,omitempty"`
	GuideOverrides   []string `json:"guide_overrides,omitempty"`
	GuideOverrideEnv []string `json:"guide_override_env,omitempty"`
	Report           Report   `json:"report"`
}

// Plan writes nothing. Its error is a *Fault: the instructions must be applied, or nothing is, and no
// argument may open the sandbox of the harness or skip its questions.
func Plan(merged *layers.Merged, recipe *Recipe, extra *Extra) (*Planned, error) {
	if extra == nil {
		extra = &Extra{}
	}
	if recipe.GuidePath == "" {
		return nil, &Fault{Code: CodeCannotApply,
			Message: fmt.Sprintf("the recipe %q does not say where the harness reads instructions", recipe.ID)}
	}
	if err := checkArguments(recipe, extra); err != nil {
		return nil, err
	}
	p := &Planned{
		Profile: merged.Profile, GuidePath: recipe.GuidePath, Text: merged.Text, Command: recipe.Command,
		RunArgs: extra.RunArgs, InstructionsArgs: extra.InstructionsArgs,
		GuideOverrides: extra.GuideOverrides, GuideOverrideEnv: extra.GuideOverrideEnv,
		Report: Report{Recipe: recipe.ID, Version: recipe.Install.Version},
	}
	p.Report.applied("instructions", "", "")
	var own profile.AgentModel
	if merged.Model.ByAgent != nil {
		own = merged.Model.ByAgent.Value[recipe.ID]
	}
	p.model(merged, recipe, own.Model)
	p.effort(merged, recipe, own.Effort)
	if merged.Limits == (layers.Limits{}) {
		p.Report.notApplied("limits", "the profile asks for none")
	} else {
		p.Report.notApplied("limits", "this harness takes no limits on a device")
	}
	p.brings(merged)
	if len(extra.RunArgs) == 0 {
		p.Report.notApplied("run", "nothing says how this harness starts without a person")
	}
	return p, nil
}

func (p *Planned) model(merged *layers.Merged, recipe *Recipe, model string) {
	switch {
	case model == "":
		p.Report.notApplied("model", "the harness uses its own default")
	case len(recipe.Launch.ModelArgs) == 0:
		p.Report.notApplied("model", "the harness takes no model as an argument")
	case !wordForm.MatchString(model):
		p.Report.notApplied("model", fmt.Sprintf("%q cannot be the name of a model for this harness", model))
	default:
		reason := ""
		if name := merged.Model.Name; name != nil && name.Source.Kind == profile.KindPerson {
			reason = fmt.Sprintf("the profile's model for this harness; the person's choice %q is not used", name.Value)
		}
		p.Args = append(p.Args, fill(recipe.Launch.ModelArgs, "{model}", model)...)
		p.Report.applied("model", model, reason)
	}
}

// effort takes the profile's effort for this harness before its general one. A person's effort comes before both.
func (p *Planned) effort(merged *layers.Merged, recipe *Recipe, effort string) {
	if general := merged.Model.Effort; general != nil && (effort == "" || general.Source.Kind == profile.KindPerson) {
		effort = general.Value
	}
	switch {
	case effort == "":
		p.Report.notApplied("effort", "the profile asks for none")
	case len(recipe.Launch.EffortArgs) == 0:
		p.Report.notApplied("effort", "the harness takes no effort as an argument")
	case !wordForm.MatchString(effort) || !slices.Contains(recipe.Launch.EffortLevels, effort):
		p.Report.notApplied("effort", fmt.Sprintf("the harness has no level %q; it has %q",
			effort, recipe.Launch.EffortLevels))
	default:
		p.Args = append(p.Args, fill(recipe.Launch.EffortArgs, "{effort}", effort)...)
		p.Report.applied("effort", effort, "")
	}
}

func (p *Planned) brings(merged *layers.Merged) {
	var skills, plugins, apps, first, cases bool
	for _, bring := range merged.Brings {
		skills = skills || len(bring.Skills) > 0
		plugins = plugins || len(bring.Plugins) > 0
		apps = apps || len(bring.Apps) > 0
		first = first || bring.Default != ""
		cases = cases || len(bring.Cases) > 0
	}
	const later = "this version of Einherjar does not place them"
	for _, part := range []struct {
		name   string
		given  bool
		reason string
	}{
		{"skills", skills, later}, {"plugins", plugins, later}, {"apps", apps, later},
		{"default", first, "it names the profile that people start with; no harness reads it"},
		{"cases", cases, "they try the text; no harness reads them"},
	} {
		if part.given {
			p.Report.notApplied(part.name, part.reason)
		}
	}
}

func fill(args []string, mark, value string) []string {
	filled := make([]string, len(args))
	for i, arg := range args {
		filled[i] = strings.ReplaceAll(arg, mark, value)
	}
	return filled
}
