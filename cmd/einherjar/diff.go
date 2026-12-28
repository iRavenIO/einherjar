package main

import (
	"flag"
	"fmt"
	"slices"
	"strings"

	"github.com/iRavenIO/einherjar/layers"
	"github.com/iRavenIO/einherjar/profile"
)

func diffCommand(c *call, flags *flag.FlagSet) func() error {
	against := flags.String("against", "", "")
	flags.BoolVar(&c.noPerson, "no-person", false, "")
	return func() error {
		name, err := c.profile()
		if err != nil {
			return err
		}
		if *against == "" {
			return wrong{"give the folder of the other profile with --against"}
		}
		var both [2]*layers.Merged
		for i, read := range []func() (*profile.Layer, error){
			func() (*profile.Layer, error) { return c.readProfile(name) },
			func() (*profile.Layer, error) { return readLayer(*against, profile.KindProfile) },
		} {
			agent, err := read()
			if err != nil {
				return err
			}
			agent.Name = name // the other profile takes the place of this one
			if both[i], err = c.merge(agent); err != nil {
				return err
			}
		}
		if c.json {
			return c.printJSON(struct {
				Before        *layers.Merged  `json:"before"`
				After         *layers.Merged  `json:"after"`
				PersonLeftOut bool            `json:"person_left_out"`
				Default       *layers.Default `json:"default,omitempty"`
			}{both[0], both[1], c.noPerson, c.chosen})
		}
		if how := c.how(); how != "" {
			c.printf("%s\n", how)
		}
		if c.noPerson {
			c.printf("%s\n", leftOut)
		}
		changed := difference(lines(both[0]), lines(both[1]))
		if len(changed) == 0 {
			c.printf("Nothing changes.\n")
		}
		for _, line := range changed {
			c.printf("%s\n", line)
		}
		return nil
	}
}

// lines returns the values and the text of a merged profile, one in a line.
func lines(m *layers.Merged) []string {
	var out []string
	for _, v := range values(m) {
		out = append(out, v.Key+" "+v.Value+" ("+v.Source+")")
	}
	for _, b := range m.Brings {
		for _, one := range b.Cases {
			out = append(out, fmt.Sprintf("case %s: prompt %q, must %q, must not %q, runs %d",
				one.Name, one.Prompt, one.Must, one.MustNot, one.Runs))
		}
	}
	return append(out, strings.Split(strings.TrimSuffix(m.Text, "\n"), "\n")...)
}

// maxCompared bounds the work for two long texts. Beyond it all lines between the first and the last change count as
// changed.
const maxCompared = 4 << 20

// difference returns the lines that go, with "- ", and those that come, with "+ ".
func difference(before, after []string) []string {
	for len(before) > 0 && len(after) > 0 && before[0] == after[0] {
		before, after = before[1:], after[1:]
	}
	for len(before) > 0 && len(after) > 0 && before[len(before)-1] == after[len(after)-1] {
		before, after = before[:len(before)-1], after[:len(after)-1]
	}
	var out []string
	gone := func(line string) { out = append(out, "- "+line) }
	come := func(line string) { out = append(out, "+ "+line) }
	if len(before)*len(after) <= maxCompared {
		// same[i][j] is the length of the longest common part of before[i:] and after[j:].
		same := make([][]int, len(before)+1)
		for i := range same {
			same[i] = make([]int, len(after)+1)
		}
		for i, b := range slices.Backward(before) {
			for j, a := range slices.Backward(after) {
				if a == b {
					same[i][j] = same[i+1][j+1] + 1
				} else {
					same[i][j] = max(same[i+1][j], same[i][j+1])
				}
			}
		}
		for i, j := 0, 0; len(before) > 0 && len(after) > 0; {
			switch {
			case before[0] == after[0]:
				before, after, i, j = before[1:], after[1:], i+1, j+1
			case same[i+1][j] >= same[i][j+1]:
				gone(before[0])
				before, i = before[1:], i+1
			default:
				come(after[0])
				after, j = after[1:], j+1
			}
		}
	}
	for _, line := range before {
		gone(line)
	}
	for _, line := range after {
		come(line)
	}
	return out
}
