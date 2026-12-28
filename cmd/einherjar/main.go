// The command einherjar works on the profiles of a team, kept as folders, without a server and without a network.
package main

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/iRavenIO/einherjar/layers"
	"github.com/iRavenIO/einherjar/skills"
)

// release is set when a release is built.
var release = "0.0.0"

const usage = `Usage:
  einherjar init <name> [--from <folder>]
  einherjar check [<folder>]
  einherjar pin <name>
  einherjar show [<name>] [--html <file>]
  einherjar run [<name>] --recipe <file> [--out <folder>] -- <prompt>
  einherjar test [<name>] --address <url> --model <model> [--key-from <variable>] [--max-calls <number>] [--timeout <time>]
  einherjar use <name> | --clear
  einherjar diff [<name>] --against <folder>
  einherjar place [<name>] --recipe <file> [--root <folder> | --out <folder>]
  einherjar version

show, diff, place, run and test without a name take the profile that you chose with use, or else the default of the bases.

Every command takes:
  --repository <folder>  where profiles/, bases/ and skills/ lie (default: the current folder)
  --json                 print for programs
show, diff, place, run and test take:
  --no-person            leave the person's own layer out

The exit status is 0, 1 for a fault or a case that did not hold, 2 for a wrong call. run returns the status of the harness, 124 when the limit of
minutes ended it, and 125 when something that it started still runs then.
`

// The exit statuses.
const (
	good      = 0
	faulty    = 1
	wrongCall = 2
)

// call is one call of the command: its flags, its arguments and where it prints.
type call struct {
	repository string
	json       bool
	noPerson   bool
	args       []string
	behind     []string // those of args that stood behind --
	status     int      // the exit status of a call without an error
	out, err   io.Writer
	read       map[string]*skills.Skill // the skills that were read, by name
	chosen     *layers.Default          // how the profile was found, when the call named none
	from       []layerFrom              // the layers of the last merge
}

// wrong is an error of the caller, not of a profile.
type wrong struct{ message string }

func (w wrong) Error() string { return w.message }

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, out, err io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(err, usage)
		return wrongCall
	}
	name, rest := args[0], args[1:]
	command, known := map[string]func(*call, *flag.FlagSet) func() error{
		"init": initCommand, "check": checkCommand, "show": showCommand, "diff": diffCommand, "place": placeCommand, "test": testCommand,
		"pin": pinCommand, "use": useCommand, "run": runCommand,
	}[name]
	if !known {
		if name == "help" || name == "-h" || name == "--help" {
			fmt.Fprint(out, usage)
			return good
		}
		if name == "version" && len(rest) == 0 {
			fmt.Fprintln(out, release)
			return good
		}
		fmt.Fprintf(err, "%q is not a command.\n\n%s", name, usage)
		return wrongCall
	}
	c := &call{out: out, err: err}
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&c.repository, "repository", ".", "")
	flags.BoolVar(&c.json, "json", false, "")
	do := command(c, flags)
	switch problem := c.parse(flags, rest); {
	case errors.Is(problem, flag.ErrHelp):
		fmt.Fprint(out, usage)
		return good
	case problem != nil:
		return c.finish(wrong{problem.Error()})
	}
	return c.finish(do())
}

// parse takes flags before, between and after the arguments.
func (c *call) parse(flags *flag.FlagSet, args []string) error {
	for {
		if err := flags.Parse(args); err != nil {
			return err
		}
		// An empty value is most often a variable of the shell that is not set, and must not mean the default.
		var empty error
		flags.Visit(func(f *flag.Flag) {
			if f.Value.String() == "" {
				empty = fmt.Errorf("the value of --%s is empty", f.Name)
			}
		})
		if empty != nil {
			return empty
		}
		rest := flags.Args()
		if len(rest) == 0 {
			return nil
		}
		if len(rest) < len(args) && args[len(args)-len(rest)-1] == "--" {
			c.args, c.behind = append(c.args, rest...), rest
			return nil
		}
		c.args, args = append(c.args, rest[0]), rest[1:]
	}
}

// name returns the only argument, the name of a profile.
func (c *call) name() (string, error) {
	if len(c.args) != 1 {
		return "", wrong{"give the name of one profile"}
	}
	if name := c.args[0]; isName(name) {
		return name, nil
	}
	return "", wrong{fmt.Sprintf("%q is not the name of a profile", c.args[0])}
}

func isName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, `/\`)
}

func (c *call) finish(err error) int {
	var call wrong
	var found findings
	switch {
	case err == nil:
		return c.status
	case errors.As(err, &call):
		fmt.Fprintf(c.err, "%s\n\n%s", printable(call.message), usage)
		return wrongCall
	case !errors.As(err, &found):
		found = findings{{Code: "failed", Message: err.Error()}}
	}
	if c.json {
		if err := c.printJSON(found); err != nil {
			fmt.Fprintln(c.err, err)
		}
		return faulty
	}
	for _, f := range found {
		fmt.Fprintln(c.err, f)
	}
	return faulty
}

func (c *call) printJSON(value any) error {
	data, err := json.Marshal(value, jsontext.WithIndent("  "), jsontext.AllowInvalidUTF8(true))
	if err != nil {
		return err
	}
	// A name of a file can hold bytes that are not UTF-8; they come out as U+FFFD.
	// Beside line feeds between the values, such characters stand in texts only, where JSON can escape them.
	var out strings.Builder
	for _, r := range string(data) {
		if r == '\n' || unicode.IsPrint(r) {
			out.WriteRune(r)
			continue
		}
		for _, unit := range utf16.Encode([]rune{r}) {
			fmt.Fprintf(&out, `\u%04x`, unit)
		}
	}
	_, err = fmt.Fprintln(c.out, out.String())
	return err
}

func (c *call) printf(format string, args ...any) {
	fmt.Fprintf(c.out, format, args...)
}

// printable writes characters that a terminal would act on as escapes.
func printable(s string) string {
	var out strings.Builder
	for _, r := range s {
		if unicode.IsPrint(r) {
			out.WriteRune(r)
		} else {
			out.WriteString(strings.Trim(strconv.QuoteRuneToASCII(r), "'"))
		}
	}
	return out.String()
}
