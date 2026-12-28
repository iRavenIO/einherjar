package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/iRavenIO/einherjar/layers"
	"github.com/iRavenIO/einherjar/trial"
)

// tried is what the command test prints.
type tried struct {
	Profile       string          `json:"profile"`
	Default       *layers.Default `json:"default,omitempty"` // when the call named no profile
	PersonLeftOut bool            `json:"person_left_out"`
	Host          string          `json:"host"`
	Model         string          `json:"model"`
	Rounds        []trial.Round   `json:"rounds"`
	Results       []trial.Result  `json:"results"`
	Note          string          `json:"note"`
}

func testCommand(c *call, flags *flag.FlagSet) func() error {
	address := flags.String("address", "", "")
	name := flags.String("model", "", "")
	variable := flags.String("key-from", "", "")
	most := flags.Int("max-calls", trial.MaxCalls, "")
	timeout := flags.Duration("timeout", trial.Timeout, "")
	flags.BoolVar(&c.noPerson, "no-person", false, "")
	return func() error {
		if *address == "" || *name == "" {
			return wrong{"give the address of a model with --address and its name with --model"}
		}
		if *most < 1 || *timeout <= 0 {
			return wrong{"--max-calls and --timeout must be more than zero"}
		}
		key := ""
		if *variable != "" {
			if key = strings.TrimSpace(os.Getenv(*variable)); key == "" {
				return wrong{"the variable that --key-from names is empty or not set; give its name, not the key"}
			}
		}
		model, err := trial.NewChat(*address, *name, key)
		if err != nil {
			return wrong{err.Error()}
		}
		profile, err := c.profile()
		if err != nil {
			return err
		}
		agent, err := c.readProfile(profile)
		if err != nil {
			return err
		}
		bases, person, folder, err := c.readAround(agent)
		if err != nil {
			return err
		}
		t, err := trial.New(bases, agent, person, *most)
		if err != nil {
			return asFinding(err, c.bases(), folder)
		}
		fmt.Fprintf(c.err, "%d calls to %s, and you pay for them.\n", t.Calls, model.Host())
		result := tried{t.Profile, c.chosen, c.noPerson, model.Host(), *name, t.Rounds, t.Run(context.Background(), model, *timeout, key), trial.Note}
		for _, r := range result.Results {
			if !r.Held() {
				c.status = faulty
			}
		}
		if c.json {
			return c.printJSON(result)
		}
		c.printTried(result)
		return nil
	}
}

func (c *call) printTried(result tried) {
	if how := c.how(); how != "" {
		c.printf("%s\n", how)
	}
	c.printf("The profile %s with the model %s at %s\n", result.Profile, printable(result.Model), printable(result.Host))
	if result.PersonLeftOut {
		c.printf("Your own layer is left out.\n")
	}
	for _, round := range result.Rounds {
		c.printf("round %-8s  text %s\n", round.Name, round.Digest)
	}
	c.printf("\n")
	for _, r := range result.Results {
		word := "failed"
		if r.Held() {
			word = "held these strings"
		}
		c.printf("%s (%s), round %s: %s, %d of %d\n", r.Case, r.Source, r.Round, word, r.Passes, r.Runs)
		for _, f := range r.Failures {
			c.printf("  run %d", f.Run)
			if f.Reason != "" {
				c.printf(": %s", printable(f.Reason))
			}
			c.printf("\n")
			for _, text := range f.Missing {
				c.printf("    missing: %s\n", printable(text))
			}
			for _, text := range f.Found {
				c.printf("    found: %s\n", printable(text))
			}
			// Each line of the answer has a mark, so that none of them looks like a line of this report.
			for line := range strings.Lines(f.Answer) {
				c.printf("    > %s\n", printable(strings.TrimSuffix(line, "\n")))
			}
		}
	}
	c.printf("\n%s\n", result.Note)
}
