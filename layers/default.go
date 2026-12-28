package layers

import (
	"fmt"
	"slices"
	"strings"

	"github.com/iRavenIO/einherjar/profile"
)

// BaseFor is a base that holds for one person.
type BaseFor struct {
	Name string
	// Group is the group of the person that the base is for. It is empty for a base that is for everybody.
	Group string
	// Layer is nil when the base is missing.
	Layer *profile.Layer
}

// Default is the profile that a person starts with.
type Default struct {
	// Profile is empty when nobody names one.
	Profile string `json:"profile,omitempty"`
	// Own says that the person chose it, and Sources are the bases that name it otherwise.
	Own     bool     `json:"own,omitzero"`
	Sources []Source `json:"sources,omitempty"`
	// Dropped are the defaults that name a profile which the person may not use. They never count.
	Dropped []Dropped `json:"dropped,omitempty"`
}

// Dropped is a default that does not count.
type Dropped struct {
	Profile string `json:"profile"`
	Source  Source `json:"source"`
}

// ChooseDefault says which profile a person starts with: the person's own choice, else the one that the bases of the
// person's groups name, else the one that the bases for everybody name. No rank between groups decides. When two groups
// name different ones, ask gets their names in order and returns one of them; it is nil when nobody can answer. may says
// whether the person may use a profile. An error is a *Fault, or the one of ask. Dropped is there with an error too.
func ChooseDefault(own string, bases []BaseFor, may func(name string) bool, ask func(names []string) (string, error)) (Default, error) {
	var chosen Default
	for _, base := range bases {
		if base.Layer == nil {
			return chosen, &Fault{Code: CodeBaseMissing, Message: fmt.Sprintf("the base %q is missing", base.Name)}
		}
		if base.Layer.Kind != profile.KindBase {
			return chosen, wrongKind("each base", profile.KindBase)
		}
	}
	bases = slices.Clone(bases)
	slices.SortFunc(bases, func(a, b BaseFor) int { return strings.Compare(a.Layer.Name, b.Layer.Name) })
	ofGroups, ofAll := map[string][]Source{}, map[string][]Source{}
	for _, base := range bases {
		name, source := base.Layer.Default, Source{base.Layer.Kind, base.Layer.Name}
		switch {
		case name == "":
		case !may(name):
			chosen.Dropped = append(chosen.Dropped, Dropped{name, source})
		case base.Group != "":
			ofGroups[name] = append(ofGroups[name], source)
		default:
			ofAll[name] = append(ofAll[name], source)
		}
	}
	if own != "" {
		if !may(own) {
			return chosen, &Fault{Code: CodeDefaultUnclear, Message: fmt.Sprintf(
				"the person's own choice is %q, which is not here for this person", own)}
		}
		chosen.Profile, chosen.Own = own, true
		return chosen, nil
	}
	named := ofGroups
	if len(ofGroups) == 0 {
		named, ask = ofAll, nil
	}
	names := make([]string, 0, len(named))
	for name := range named {
		names = append(names, name)
	}
	slices.Sort(names)
	switch {
	case len(names) == 0:
		return chosen, nil
	case len(names) == 1:
		chosen.Profile, chosen.Sources = names[0], named[names[0]]
		return chosen, nil
	case ask == nil:
		return chosen, unclear(names, named)
	}
	answer, err := ask(slices.Clone(names))
	if err != nil {
		return chosen, err
	}
	if !slices.Contains(names, answer) {
		return chosen, unclear(names, named)
	}
	chosen.Profile, chosen.Sources = answer, named[answer]
	return chosen, nil
}

func unclear(names []string, named map[string][]Source) *Fault {
	var parts []string
	for _, name := range names {
		for _, source := range named[name] {
			parts = append(parts, fmt.Sprintf("the %s names %q", source, name))
		}
	}
	return &Fault{Code: CodeDefaultUnclear, Message: strings.Join(parts, ", ")}
}
