package place

import (
	"fmt"
	"slices"
	"strings"

	"github.com/iRavenIO/brokkr/bundle"

	"github.com/iRavenIO/einherjar/layers"
	"github.com/iRavenIO/einherjar/profile"
	"github.com/iRavenIO/einherjar/skills"
)

// Planned is what must be done so that one harness reads one merged profile.
type Planned struct {
	Profile string `json:"profile"`
	// GuidePath is the file that the harness reads: an absolute path, or ~/ and a path.
	GuidePath string   `json:"guide_path"`
	Text      string   `json:"text"`
	Command   string   `json:"command"`
	Args      []string `json:"args,omitempty"` // for the model and the effort
	// RunArgs start the harness without a person, after Args. {prompt} stands for the prompt. They hold the limit of
	// turns if the harness takes one.
	RunArgs          []string `json:"run_args,omitempty"`
	InstructionsArgs []string `json:"instructions_args,omitempty"`
	GuideOverrides   []string `json:"guide_overrides,omitempty"`
	GuideOverrideEnv []string `json:"guide_override_env,omitempty"`
	// SkillsPath is the folder where the harness reads skills, in the form of GuidePath.
	SkillsPath string         `json:"skills_path,omitempty"`
	Skills     []PlannedSkill `json:"skills,omitempty"`
	// Limits are those that count: the lower of the profile's and the place's own. Report says who holds each.
	Limits Limits `json:"limits,omitzero"`
	Report Report `json:"report"`
}

// PlannedSkill is a skill with the bytes that Write writes.
type PlannedSkill struct {
	Name   string        `json:"name"`
	Digest string        `json:"digest"`
	Files  []bundle.File `json:"-"`
}

// Plan writes nothing. Its error is a *Fault: the instructions and the skills must be applied, or nothing is, and no
// argument may open the sandbox of the harness or skip its questions. found holds the skills of the profile by name, and
// at says what the place does itself.
func Plan(merged *layers.Merged, recipe *Recipe, extra *Extra, found map[string]*skills.Skill, at Place) (*Planned, error) {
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
	if at.Room > 0 && len(merged.Text) > at.Room {
		return nil, &Fault{Code: CodeNoRoom, Path: recipe.GuidePath, Message: fmt.Sprintf(
			"the text has %d bytes, and this place has room for %d; it is never cut", len(merged.Text), at.Room)}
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
	p.limits(merged, extra, at)
	if err := p.skills(merged, recipe, extra, found); err != nil {
		return nil, err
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
	var plugins, apps, first, cases bool
	for _, bring := range merged.Brings {
		plugins = plugins || len(bring.Plugins) > 0
		apps = apps || len(bring.Apps) > 0
		first = first || bring.Default != ""
		cases = cases || len(bring.Cases) > 0
	}
	const library = "needs_library"
	for _, part := range []struct {
		name   string
		given  bool
		reason string
	}{
		{"plugins", plugins, library}, {"apps", apps, library},
		{"default", first, "it names the profile that people start with; no harness reads it"},
		{"cases", cases, "they try the text; no harness reads them"},
	} {
		if part.given {
			p.Report.notApplied(part.name, part.reason)
		}
	}
}

// skillsPath returns the folder for the skills, or nothing when the recipe names none.
func skillsPath(recipe *Recipe, extra *Extra) (string, error) {
	if extra.SkillsPath != "" || recipe.Files.Skill == "" {
		return extra.SkillsPath, nil
	}
	folder, ok := strings.CutSuffix(recipe.Files.Skill, "/{name}/SKILL.md")
	if !ok || folder == "" {
		return "", &Fault{Code: CodeRecipe, Message: fmt.Sprintf(
			`the path of a skill in the recipe %q must end in "/{name}/SKILL.md"`, recipe.ID)}
	}
	return folder, nil
}

func (p *Planned) skills(merged *layers.Merged, recipe *Recipe, extra *Extra, found map[string]*skills.Skill) error {
	var err error
	if p.SkillsPath, err = skillsPath(recipe, extra); err != nil || len(merged.Skills) == 0 {
		return err
	}
	cannot := func(format string, args ...any) error {
		return &Fault{Code: CodeCannotApply, Message: fmt.Sprintf(format, args...)}
	}
	if p.SkillsPath == "" {
		return cannot("the recipe %q does not say where the harness reads skills, and the profile has some", recipe.ID)
	}
	var names []string
	for _, named := range merged.Skills {
		skill := found[named.Name]
		if skill == nil {
			return cannot("the bytes of the skill %q are not here", named.Name)
		}
		// The bytes to write are the ones that the profile names, whatever happened to them since they were read.
		if list, err := bundle.ListOf(skill.Files); err != nil || bundle.Digest(list) != named.Digest {
			return cannot("the skill %q has other bytes than the profile names", named.Name)
		}
		p.Skills = append(p.Skills, PlannedSkill{named.Name, named.Digest, skill.Files})
		names = append(names, named.Name)
	}
	p.Report.applied("skills", strings.Join(names, ", "), "")
	for _, named := range merged.Skills {
		for _, other := range named.PutAway {
			p.Report.notApplied("skill "+named.Name, fmt.Sprintf("%s from the %s was put away: the %s names another one first",
				other.Digest, other.Source, named.Source))
		}
	}
	return nil
}

func fill(args []string, mark, value string) []string {
	filled := make([]string, len(args))
	for i, arg := range args {
		filled[i] = strings.ReplaceAll(arg, mark, value)
	}
	return filled
}
