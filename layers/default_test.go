package layers

import (
	"bufio"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/iRavenIO/einherjar/profile"
)

func naming(base, group, name string) BaseFor {
	return BaseFor{Name: base, Group: group, Layer: &profile.Layer{Kind: profile.KindBase, Name: base, Default: name}}
}

func TestChooseDefault(t *testing.T) {
	all, other := naming("all", "", "reader"), naming("other", "", "writer")
	red, blue, second := naming("red", "red", "reviewer"), naming("blue", "blue", "writer"), naming("green", "green", "reviewer")
	secret, silent := naming("dark", "dark", "secret"), naming("calm", "calm", "")
	source := func(names ...string) (found []Source) {
		for _, name := range names {
			found = append(found, Source{profile.KindBase, name})
		}
		return found
	}
	dropped := []Dropped{{"secret", source("dark")[0]}}
	for name, c := range map[string]struct {
		own      string
		bases    []BaseFor
		terminal string // what the person types; none without one
		want     Default
		code     string
		asked    bool
	}{
		"own choice":                         {"writer", []BaseFor{all, red, secret}, "", Default{Profile: "writer", Own: true, Dropped: dropped}, "", false},
		"own choice before a question":       {"reader", []BaseFor{blue, red}, "writer\n", Default{Profile: "reader", Own: true}, "", false},
		"own choice that is gone":            {"secret", []BaseFor{red}, "", Default{}, CodeDefaultUnclear, false},
		"one group":                          {"", []BaseFor{all, red, silent}, "", Default{Profile: "reviewer", Sources: source("red")}, "", false},
		"two groups that agree":              {"", []BaseFor{red, second}, "", Default{Profile: "reviewer", Sources: source("green", "red")}, "", false},
		"two that differ":                    {"", []BaseFor{red, blue, all}, "", Default{}, CodeDefaultUnclear, false},
		"two that differ, with a terminal":   {"", []BaseFor{red, blue}, "writer\n", Default{Profile: "writer", Sources: source("blue")}, "", true},
		"two that differ, a wrong answer":    {"", []BaseFor{red, blue, all}, "reader\n", Default{}, CodeDefaultUnclear, true},
		"only the base for everybody":        {"", []BaseFor{all, silent}, "", Default{Profile: "reader", Sources: source("all")}, "", false},
		"two for everybody that differ":      {"", []BaseFor{all, other}, "reader\n", Default{}, CodeDefaultUnclear, false},
		"a profile that is not for them":     {"", []BaseFor{secret}, "", Default{Dropped: dropped}, "", false},
		"the same, with a base for all":      {"", []BaseFor{secret, all}, "", Default{Profile: "reader", Sources: source("all"), Dropped: dropped}, "", false},
		"the same, beside a second group":    {"", []BaseFor{secret, red}, "secret\n", Default{Profile: "reviewer", Sources: source("red"), Dropped: dropped}, "", false},
		"nobody names one":                   {"", []BaseFor{silent}, "", Default{}, "", false},
		"a missing base before the own name": {"writer", []BaseFor{all, {Name: "gone", Group: "red"}}, "", Default{}, CodeBaseMissing, false},
	} {
		t.Run(name, func(t *testing.T) {
			asked := false
			var ask func([]string) (string, error)
			if c.terminal != "" {
				typed := bufio.NewReader(strings.NewReader(c.terminal))
				ask = func(names []string) (string, error) {
					asked = true
					if !slices.Equal(names, []string{"reviewer", "writer"}) {
						t.Errorf("asked with %q", names)
					}
					line, err := typed.ReadString('\n')
					return strings.TrimSpace(line), err
				}
			}
			var saw []string
			have, err := ChooseDefault(c.own, c.bases, func(name string) bool {
				saw = append(saw, name)
				return name != "secret"
			}, ask)
			fault, _ := errors.AsType[*Fault](err)
			if c.code == "" && err != nil || c.code != "" && (fault == nil || fault.Code != c.code) {
				t.Errorf("have %v, want %q", err, c.code)
			}
			if !reflect.DeepEqual(have, c.want) || asked != c.asked {
				t.Errorf("have %+v, asked %v", have, asked)
			}
			if c.code == CodeBaseMissing && len(saw) > 0 {
				t.Errorf("the defaults %q were read", saw)
			}
		})
	}
	_, err := ChooseDefault("", []BaseFor{red, blue}, func(string) bool { return true }, nil)
	want := `default_unclear: the base red names "reviewer", the base blue names "writer"`
	if err == nil || err.Error() != want {
		t.Errorf("have %v", err)
	}
	gone := errors.New("the terminal is gone")
	if _, err := ChooseDefault("", []BaseFor{red, blue}, func(string) bool { return true },
		func([]string) (string, error) { return "", gone }); !errors.Is(err, gone) {
		t.Errorf("have %v", err)
	}
}
