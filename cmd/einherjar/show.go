package main

import (
	"flag"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/iRavenIO/einherjar/layers"
)

const leftOut = "The person's layer was left out."

// shown is the merged profile for programs.
type shown struct {
	*layers.Merged `json:",inline"`
	PersonLeftOut  bool            `json:"person_left_out"`
	SkillFacts     []skillFacts    `json:"skill_facts,omitempty"`
	Default        *layers.Default `json:"default,omitempty"` // when the call named no profile
}

// how says how the profile was found when the call named none.
func (c *call) how() string {
	if c.chosen == nil {
		return ""
	}
	text := fmt.Sprintf("You chose the profile %s.", c.chosen.Profile)
	if !c.chosen.Own {
		var names []string
		for _, source := range c.chosen.Sources {
			names = append(names, source.String())
		}
		text = fmt.Sprintf("The profile %s is the default of the %s.", c.chosen.Profile, strings.Join(names, " and the "))
	}
	for _, d := range c.chosen.Dropped {
		text += fmt.Sprintf(" The %s names %s, which is not here, so that default does not count.", d.Source, d.Profile)
	}
	return text
}

func showCommand(c *call, flags *flag.FlagSet) func() error {
	flags.BoolVar(&c.noPerson, "no-person", false, "")
	html := flags.String("html", "", "")
	return func() error {
		if *html != "" && c.json {
			return wrong{"--html and --json do not go together"}
		}
		name, err := c.profile()
		if err != nil {
			return err
		}
		agent, err := c.readProfile(name)
		if err != nil {
			return err
		}
		merged, err := c.merge(agent)
		if err != nil {
			return err
		}
		facts, err := c.mergedSkills(merged)
		if err != nil {
			return err
		}
		if c.json {
			return c.printJSON(shown{merged, c.noPerson, facts, c.chosen})
		}
		if *html != "" {
			if err := c.writePage(*html, merged, facts); err != nil {
				return err
			}
			c.printf("Written: %s\n", printable(*html))
			return nil
		}
		if how := c.how(); how != "" {
			c.printf("%s\n\n", how)
		}
		list, err := c.values(merged)
		if err != nil {
			return err
		}
		for _, v := range list {
			c.printf("%-20s %s  (%s)\n", v.Key, v.Value, v.Source)
		}
		c.printf("%-20s %d bytes\n", "size", merged.Bytes)
		if c.noPerson {
			c.printf("%s\n", leftOut)
		}
		for _, one := range facts {
			c.printFacts(one)
		}
		c.printf("\n%s", merged.Text)
		return nil
	}
}

// values marks each default that names a profile which is not in the repository.
func (c *call) values(m *layers.Merged) ([]value, error) {
	names, err := c.names()
	list := values(m)
	for i, v := range list {
		if v.Key == "default" && !slices.Contains(names, v.Value) {
			list[i].Source += "; this profile is not here, so the default does not count"
		}
	}
	return list, err
}

// value is one part of the merged profile beside its text, for people.
type value struct{ Key, Value, Source string }

func values(m *layers.Merged) []value {
	list := []value{{"profile", m.Profile, "profile " + m.Profile}}
	add := func(key string, text any, source layers.Source) {
		list = append(list, value{key, fmt.Sprint(text), source.String()})
	}
	if v := m.Model.Name; v != nil {
		add("model.name", v.Value, v.Source)
	}
	if v := m.Model.Effort; v != nil {
		add("model.effort", v.Value, v.Source)
	}
	if v := m.Model.ByAgent; v != nil {
		for _, id := range slices.Sorted(maps.Keys(v.Value)) {
			agent := v.Value[id]
			if agent.Model != "" {
				add(id+" model", agent.Model, v.Source)
			}
			if agent.Effort != "" {
				add(id+" effort", agent.Effort, v.Source)
			}
		}
	}
	if v := m.Limits.Turns; v != nil {
		add("limits.turns", v.Value, v.Source)
	}
	if v := m.Limits.Minutes; v != nil {
		add("limits.minutes", v.Value, v.Source)
	}
	if v := m.Limits.ModelCalls; v != nil {
		add("limits.model_calls", v.Value, v.Source)
	}
	for _, s := range m.Skills {
		add("skill", s.Name+" "+s.Digest, s.Source)
		for _, other := range s.PutAway {
			add("skill put away", s.Name+" "+other.Digest, other.Source)
		}
	}
	for _, b := range m.Brings {
		for _, part := range b.Plugins {
			add("plugin", part.Name+" "+part.Digest, b.Source)
		}
		for _, part := range b.Apps {
			add("app", part.Name+" "+part.Digest, b.Source)
		}
		if b.Default != "" {
			add("default", b.Default, b.Source)
		}
		for _, one := range b.Cases {
			add("case", one.Name, b.Source)
		}
	}
	return list
}
