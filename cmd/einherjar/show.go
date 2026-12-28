package main

import (
	"flag"
	"fmt"
	"maps"
	"slices"

	"github.com/iRavenIO/einherjar/layers"
)

const leftOut = "The person's layer was left out."

// shown is the merged profile for programs.
type shown struct {
	*layers.Merged `json:",inline"`
	PersonLeftOut  bool         `json:"person_left_out"`
	SkillFacts     []skillFacts `json:"skill_facts,omitempty"`
}

func showCommand(c *call, flags *flag.FlagSet) func() error {
	flags.BoolVar(&c.noPerson, "no-person", false, "")
	return func() error {
		name, err := c.name()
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
			return c.printJSON(shown{merged, c.noPerson, facts})
		}
		for _, v := range values(merged) {
			c.printf("%-20s %s  (%s)\n", v.key, v.value, v.source)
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

// value is one part of the merged profile beside its text, for people.
type value struct{ key, value, source string }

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
