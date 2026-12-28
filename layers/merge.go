// Package layers merges the layers of an agent into one result that names the layer behind each part. The merge is a
// pure function: the same layers give the same bytes on every machine.
package layers

import (
	"fmt"
	"slices"
	"strings"

	"github.com/iRavenIO/einherjar/profile"
)

// MaxBases is the bound in bytes for the texts of all bases together.
const MaxBases = 8 << 10

// Merge joins the bases, sorted by name, the profile and the person's layer, which may be nil. The layers are those
// that profile.Read returned. An error is a *Fault. A person's layer that is refused is never left out: the caller
// may merge again without it, and must then say so.
func Merge(bases []*profile.Layer, agent, person *profile.Layer) (*Merged, error) {
	bases, err := sortBases(bases)
	if err != nil {
		return nil, err
	}
	if agent == nil || agent.Kind != profile.KindProfile {
		return nil, wrongKind("the second", profile.KindProfile)
	}
	merged := &Merged{Profile: agent.Name}
	own := Source{agent.Kind, agent.Name}
	merged.Model.Name = given(agent.Model.Name, own)
	merged.Model.Effort = given(agent.Model.Effort, own)
	if len(agent.Model.ByAgent) > 0 {
		merged.Model.ByAgent = &Value[map[string]profile.AgentModel]{agent.Model.ByAgent, own}
	}
	merged.Limits.Turns = given(agent.Limits.Turns, own)
	merged.Limits.Minutes = given(agent.Limits.Minutes, own)
	merged.Limits.ModelCalls = given(agent.Limits.ModelCalls, own)

	all := append(bases, agent)
	if person != nil {
		if err := merged.person(agent, person); err != nil {
			return nil, err
		}
		all = append(all, person)
	}
	var text strings.Builder
	for _, layer := range all {
		source := Source{layer.Kind, layer.Name}
		if strings.TrimSpace(layer.Instructions) != "" {
			block := strings.Trim(layer.Instructions, "\n") + "\n"
			if text.Len() > 0 {
				text.WriteString("\n")
			}
			fmt.Fprintf(&text, "===== %s =====\n\n%s", source, block)
			merged.Blocks = append(merged.Blocks, Block{source, block})
		}
		for _, part := range layer.Skills {
			merged.skill(part, source)
		}
		if len(layer.Skills)+len(layer.Plugins)+len(layer.Apps)+len(layer.Cases) > 0 || layer.Default != "" {
			merged.Brings = append(merged.Brings,
				Bring{source, layer.Skills, layer.Plugins, layer.Apps, layer.Default, layer.Cases})
		}
	}
	merged.Text = text.String()
	merged.Bytes = len(merged.Text)
	return merged, nil
}

func (m *Merged) skill(part profile.Part, source Source) {
	at := slices.IndexFunc(m.Skills, func(s Skill) bool { return s.Name == part.Name })
	switch {
	case at < 0:
		m.Skills = append(m.Skills, Skill{Name: part.Name, Digest: part.Digest, Source: source})
	case m.Skills[at].Digest != part.Digest:
		m.Skills[at].PutAway = append(m.Skills[at].PutAway, Other{part.Digest, source})
	}
}

func sortBases(bases []*profile.Layer) ([]*profile.Layer, error) {
	sorted := slices.Clone(bases)
	if slices.ContainsFunc(sorted, func(l *profile.Layer) bool { return l == nil || l.Kind != profile.KindBase }) {
		return nil, wrongKind("each of the first", profile.KindBase)
	}
	slices.SortFunc(sorted, func(a, b *profile.Layer) int { return strings.Compare(a.Name, b.Name) })
	total := 0
	var sizes []Size
	var words []string
	for i, base := range sorted {
		if i > 0 && sorted[i-1].Name == base.Name {
			return nil, &Fault{Code: CodeBaseTwice, Message: fmt.Sprintf("two bases have the name %q", base.Name)}
		}
		size := len(base.Instructions)
		total += size
		sizes = append(sizes, Size{base.Name, size})
		words = append(words, fmt.Sprintf("%s %d", base.Name, size))
	}
	if total > MaxBases {
		return nil, &Fault{Code: CodeBasesLong, Sizes: sizes, Message: fmt.Sprintf(
			"the bases together have %d bytes, more than %d: %s", total, MaxBases, strings.Join(words, ", "))}
	}
	return sorted, nil
}

func wrongKind(which string, kind profile.Kind) *Fault {
	return &Fault{Code: CodeWrongKind, Message: fmt.Sprintf("%s must be a layer of the kind %q", which, kind)}
}

// person puts the values of the person's layer over those of the profile, as far as the profile opens them.
func (m *Merged) person(agent, person *profile.Layer) error {
	if person.Kind != profile.KindPerson {
		return wrongKind("the third", profile.KindPerson)
	}
	if person.For != "*" && person.For != agent.Name {
		return &Fault{Code: CodeNotFor, Message: fmt.Sprintf(
			"the person's layer is for %q, and the profile is %q", person.For, agent.Name)}
	}
	open := func(keys ...string) error {
		for _, key := range keys {
			if slices.Contains(agent.Open, key) {
				return nil
			}
		}
		return &Fault{Code: CodeNotOpen, Key: keys[0], Message: "the profile does not let a person change this"}
	}
	own := Source{Kind: person.Kind}
	if person.Model.Name != "" {
		if err := open(profile.OpenModel); err != nil {
			return err
		}
		m.Model.Name = given(person.Model.Name, own)
	}
	if person.Model.Effort != "" {
		if err := open(profile.OpenEffort, profile.OpenModel); err != nil {
			return err
		}
		m.Model.Effort = given(person.Model.Effort, own)
	}
	for _, limit := range []struct {
		key    string
		value  int
		merged **Value[int]
	}{
		{"limits.turns", person.Limits.Turns, &m.Limits.Turns},
		{"limits.minutes", person.Limits.Minutes, &m.Limits.Minutes},
		{"limits.model_calls", person.Limits.ModelCalls, &m.Limits.ModelCalls},
	} {
		if limit.value == 0 {
			continue
		}
		if err := open(profile.OpenLimits); err != nil {
			return err
		}
		if before := *limit.merged; before != nil && limit.value >= before.Value {
			return &Fault{Code: CodeLimitRaised, Key: limit.key, Message: fmt.Sprintf(
				"a person may only set a lower number than %d, not %d", before.Value, limit.value)}
		}
		*limit.merged = given(limit.value, own)
	}
	return nil
}

// given returns value with its source, or nil for a value that the layer does not give.
func given[T comparable](value T, source Source) *Value[T] {
	var none T
	if value == none {
		return nil
	}
	return &Value[T]{value, source}
}
