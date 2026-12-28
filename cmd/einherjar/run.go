package main

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/iRavenIO/einherjar/place"
)

// The exit statuses of run beside those of the harness.
const (
	statusTime  = 124 // the limit of minutes ended the harness
	statusAlive = 125 // the same, and a process that it started still runs
)

const grace = 10 * time.Second

func runCommand(c *call, flags *flag.FlagSet) func() error {
	recipePath := flags.String("recipe", "", "")
	out := flags.String("out", "", "")
	flags.BoolVar(&c.noPerson, "no-person", false, "")
	return func() error {
		if c.json {
			return wrong{"run prints what the harness prints, so --json does not go with it"}
		}
		if len(c.behind) != 1 || strings.TrimSpace(c.behind[0]) == "" {
			return wrong{"give the prompt as one argument behind --"}
		}
		c.args = c.args[:len(c.args)-1]
		name, err := c.profile()
		if err != nil {
			return err
		}
		plan, err := c.plan(name, *recipePath, place.Place{WithoutPerson: true, Minutes: &place.Holder{}})
		if err != nil {
			return err
		}
		if len(plan.RunArgs) == 0 {
			return findings{{Code: place.CodeCannotApply, Message: "nothing says how this harness starts without a person"}}
		}
		result := placed{Report: plan.Report, PersonLeftOut: c.noPerson, Path: plan.GuidePath}
		command := append([]string{plan.Command}, plan.Args...)
		if *out != "" {
			if result.Path, command, err = place.Out(plan, *out); err == nil && command == nil {
				err = &place.Fault{Code: place.CodeCannotApply, Message: "nothing says how this harness takes a file of instructions"}
			}
		} else {
			var own string
			if own, err = ownFolder(); err == nil {
				err = place.Write(plan, "/", filepath.Join(own, "placed.json"))
			}
		}
		if err != nil {
			return asFinding(err, "", "")
		}
		for _, arg := range plan.RunArgs {
			command = append(command, strings.ReplaceAll(arg, "{prompt}", c.behind[0]))
		}
		// What the harness prints goes to the output alone.
		c.out = c.err
		c.print(result, false)
		c.printf("\n")
		var over <-chan time.Time
		if plan.Limits.Minutes > 0 {
			over = time.After(time.Duration(plan.Limits.Minutes) * time.Minute)
		}
		ended, err := harness{command, over, grace, os.Stdin, os.Stdout, os.Stderr}.run()
		if err != nil {
			return err
		}
		c.status = c.ended(ended, plan.Limits.Minutes)
		return nil
	}
}

// ended says how the harness ended, and returns the exit status.
func (c *call) ended(e ending, minutes int) int {
	if e.byTime {
		c.printf("einherjar: the limit of %d minutes ended the harness.\n", minutes)
	}
	if len(e.alive) == 0 {
		return e.status
	}
	c.printf("einherjar: these processes, which the harness started, still run:\n")
	for _, p := range e.alive {
		c.printf("  %d %s\n", p.id, printable(p.name))
	}
	if e.byTime {
		return statusAlive
	}
	return e.status
}

// plan reads the profile, its layers, its skills and the recipe.
func (c *call) plan(name, recipePath string, at place.Place) (*place.Planned, error) {
	if recipePath == "" {
		return nil, wrong{"give the recipe of the harness with --recipe"}
	}
	agent, err := c.readProfile(name)
	if err != nil {
		return nil, err
	}
	merged, err := c.merge(agent)
	if err != nil {
		return nil, err
	}
	if _, err := c.mergedSkills(merged); err != nil {
		return nil, err
	}
	recipe, extra, err := place.ReadRecipe(recipePath)
	if err != nil {
		return nil, asFinding(err, "", "")
	}
	plan, err := place.Plan(merged, recipe, extra, c.read, at)
	if err != nil {
		return nil, asFinding(err, "", "")
	}
	return plan, nil
}
