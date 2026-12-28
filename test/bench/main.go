// The command bench measures a merge and a plan of the largest profile, and prints the page docs/measurements.md. The
// number is reported and never required.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/iRavenIO/einherjar/layers"
	"github.com/iRavenIO/einherjar/place"
	"github.com/iRavenIO/einherjar/profile"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	folder, err := os.MkdirTemp("", "einherjar")
	if err != nil {
		return err
	}
	defer os.RemoveAll(folder)
	recipe, extra, err := place.ReadRecipe("testdata/recipes/claude-code.json")
	if err != nil {
		return err
	}
	for _, l := range []struct {
		name, head string
		size       int
	}{
		{"acme", `"kind":"base","name":"acme","description":"d"`, layers.MaxBases},
		{"agent", `"kind":"profile","name":"agent","description":"d","model":{"effort":"high"},"open":["model.effort"]`,
			profile.MaxInstructions},
		{"person", `"kind":"person","for":"*","model":{"effort":"low"}`, profile.MaxPersonInstructions},
	} {
		if err := write(filepath.Join(folder, l.name), l.head, l.size); err != nil {
			return err
		}
	}

	read := func() (all [3]*profile.Layer, err error) {
		for i, name := range []string{"acme", "agent", "person"} {
			if all[i], err = profile.Read(filepath.Join(folder, name)); err != nil {
				return all, err
			}
		}
		return all, nil
	}
	plan := func(all [3]*profile.Layer) error {
		merged, err := layers.Merge(all[:1], all[1], all[2])
		if err == nil {
			_, err = place.Plan(merged, recipe, extra, nil, place.Place{})
		}
		return err
	}
	all, err := read()
	if err != nil {
		return err
	}
	planned, err := measure(func() error { return plan(all) })
	if err != nil {
		return err
	}
	whole, err := measure(func() error {
		all, err := read()
		if err != nil {
			return err
		}
		return plan(all)
	})
	if err != nil {
		return err
	}
	fmt.Printf(page, planned, whole, processor(), runtime.NumCPU(), runtime.GOOS, runtime.GOARCH, runtime.Version(),
		time.Now().UTC().Format("2 January 2006"))
	return nil
}

const page = `# Measurements

` + "`make bench`" + ` writes this page. No test depends on these numbers.

The largest profile that is allowed: instructions of 16 KiB, a base of 8 KiB and a person's layer of 4 KiB.

| What | Time for one |
|---|---|
| The merge and the plan, with the layers in memory | %.3f ms |
| The same, with the three folders read and checked first | %.3f ms |

- Machine: %s, %d processors, %s/%s, %s
- Date: %s
`

func write(folder, head string, size int) error {
	if err := os.Mkdir(folder, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(folder, profile.HeadFile), []byte(`{"schema":1,`+head+`}`), 0o644); err != nil {
		return err
	}
	const line = "- Read the whole change, then `the code` around it, and name the file and the line of each fault.\n"
	text := strings.Repeat(line, size/len(line))
	text += strings.Repeat("a", size-len(text)-1) + "\n"
	return os.WriteFile(filepath.Join(folder, profile.InstructionsFile), []byte(text), 0o644)
}

// measure returns the milliseconds of one call.
func measure(call func() error) (float64, error) {
	var problem error
	r := testing.Benchmark(func(b *testing.B) {
		for b.Loop() {
			if err := call(); err != nil {
				problem = err
				b.FailNow()
			}
		}
	})
	return float64(r.NsPerOp()) / 1e6, problem
}

func processor() string {
	if out, err := exec.Command("sysctl", "-n", "machdep.cpu.brand_string").Output(); err == nil {
		return strings.TrimSpace(string(out))
	}
	data, _ := os.ReadFile("/proc/cpuinfo")
	for line := range strings.Lines(string(data)) {
		if key, name, _ := strings.Cut(line, ":"); strings.TrimSpace(key) == "model name" {
			return strings.TrimSpace(name)
		}
	}
	return "unknown processor"
}
