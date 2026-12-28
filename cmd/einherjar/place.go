package main

import (
	"flag"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/iRavenIO/einherjar/layers"
	"github.com/iRavenIO/einherjar/place"
)

// placed is the result of place for programs.
type placed struct {
	Report        place.Report    `json:"report"`
	Default       *layers.Default `json:"default,omitempty"` // when the call named no profile
	PersonLeftOut bool            `json:"person_left_out"`
	Path          string          `json:"path"`
	Root          string          `json:"root,omitempty"` // the path lies below it
	Command       []string        `json:"command,omitempty"`
}

func placeCommand(c *call, flags *flag.FlagSet) func() error {
	recipePath := flags.String("recipe", "", "")
	root := flags.String("root", "", "")
	out := flags.String("out", "", "")
	flags.BoolVar(&c.noPerson, "no-person", false, "")
	return func() error {
		name, err := c.profile()
		if err != nil {
			return err
		}
		if *recipePath == "" {
			return wrong{"give the recipe of the harness with --recipe"}
		}
		if *root != "" && *out != "" {
			return wrong{"--root and --out do not go together"}
		}
		agent, err := c.readProfile(name)
		if err != nil {
			return err
		}
		merged, err := c.merge(agent)
		if err != nil {
			return err
		}
		if _, err := c.mergedSkills(merged); err != nil {
			return err
		}
		recipe, extra, err := place.ReadRecipe(*recipePath)
		if err != nil {
			return asFinding(err, "", "")
		}
		plan, err := place.Plan(merged, recipe, extra, c.read)
		if err != nil {
			return asFinding(err, "", "")
		}
		result := placed{Report: plan.Report, Default: c.chosen, PersonLeftOut: c.noPerson, Path: plan.GuidePath}
		if *out != "" {
			result.Path, result.Command, err = place.Out(plan, *out)
		} else {
			if *root == "" {
				*root = "/"
			}
			result.Root, result.Command = *root, append([]string{plan.Command}, plan.Args...)
			var own string
			if own, err = ownFolder(); err == nil {
				err = place.Write(plan, *root, filepath.Join(own, "placed.json"))
			}
		}
		if err != nil {
			return asFinding(err, "", "")
		}
		if c.json {
			return c.printJSON(result)
		}
		c.print(result, *out != "")
		return nil
	}
}

func (c *call) print(result placed, out bool) {
	path := result.Path
	if result.Root != "" && result.Root != "/" {
		path += " below " + result.Root
	}
	if how := c.how(); how != "" {
		c.printf("%s\n", how)
	}
	c.printf("Written for %s %s: %s\n", result.Report.Recipe, printable(result.Report.Version), printable(path))
	if c.noPerson {
		c.printf("%s\n", leftOut)
	}
	c.printf("\n")
	for _, line := range result.Report.Lines {
		text := strings.TrimSpace(line.Value + "  " + line.Reason)
		c.printf("%s\n", strings.TrimRight(printable(pad(line.Part, 14)+pad(string(line.Word), 14)+text), " "))
	}
	if len(result.Command) > 0 {
		c.printf("\nStart the harness with:\n\n%s\n", shell(result.Command))
	} else if out {
		c.printf("\nThe recipe does not say how the harness takes a file of instructions as an argument.\n")
	}
}

func pad(s string, width int) string {
	return s + strings.Repeat(" ", max(1, width-len(s)))
}

var plainWord = regexp.MustCompile(`^[A-Za-z0-9_./:=@%+,-]+$`)

// shell writes a command so that a shell reads the same words.
func shell(command []string) string {
	var words []string
	for _, word := range command {
		if printable(word) != word {
			word = "$'" + escaped(word) + "'"
		} else if !plainWord.MatchString(word) {
			word = "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
		}
		words = append(words, word)
	}
	return strings.Join(words, " ")
}

// escaped writes a word for $'...' of a shell. Each byte that is not part of a printable character becomes an octal
// number of three digits, so that no terminal acts on it.
func escaped(word string) string {
	var out strings.Builder
	for len(word) > 0 {
		r, size := utf8.DecodeRuneInString(word)
		switch {
		case r == '\\' || r == '\'':
			out.WriteString(`\` + word[:size])
		case unicode.IsPrint(r) && (r != utf8.RuneError || size > 1):
			out.WriteString(word[:size])
		default:
			for _, b := range []byte(word[:size]) {
				fmt.Fprintf(&out, `\%03o`, b)
			}
		}
		word = word[size:]
	}
	return out.String()
}
