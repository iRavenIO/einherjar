package place

import (
	"slices"
	"strings"
	"testing"

	"github.com/iRavenIO/einherjar/layers"
)

func asking(turns, minutes, calls int) *layers.Merged {
	value := func(n int) *layers.Value[int] {
		if n == 0 {
			return nil
		}
		return &layers.Value[int]{Value: n}
	}
	return &layers.Merged{Profile: "a", Text: "twelve bytes", Limits: layers.Limits{
		Turns: value(turns), Minutes: value(minutes), ModelCalls: value(calls)}}
}

func TestLimits(t *testing.T) {
	recipe := &Recipe{ID: "h", Command: "h", GuidePath: "/h"}
	turns := func(run ...string) *Extra {
		return &Extra{RunArgs: append(run, "--", "{prompt}"), TurnsArgs: []string{"--max-turns", "{turns}"}, TurnsNeeds: []string{"-p"}}
	}
	alone := Place{WithoutPerson: true}
	for name, c := range map[string]struct {
		asked  *layers.Merged
		extra  *Extra
		at     Place
		want   Limits
		words  [3]Word // of turns, minutes and model calls
		args   string
		reason string
	}{
		"nothing asked":       {asking(0, 0, 0), turns("-p"), alone, Limits{}, [3]Word{}, "-p -- {prompt}", "the profile asks for none"},
		"without a person":    {asking(6, 3, 9), turns("-p"), alone, Limits{Turns: 6}, [3]Word{Applied, NotApplied, NotApplied}, "--max-turns 6 -p -- {prompt}", "no_holder"},
		"with a person":       {asking(6, 0, 0), turns("-p"), Place{}, Limits{}, [3]Word{NotApplied}, "-p -- {prompt}", "only without a person"},
		"started another way": {asking(6, 0, 0), turns("exec"), alone, Limits{}, [3]Word{NotApplied}, "exec -- {prompt}", `only with ["-p"]`},
		"no argument for it":  {asking(6, 0, 0), &Extra{RunArgs: []string{"exec", "--", "{prompt}"}}, alone, Limits{}, [3]Word{NotApplied}, "exec -- {prompt}", "takes no limit of turns"},
		"held by the place": {asking(6, 3, 9), turns("-p"), Place{true, &Holder{}, &Holder{}, &Holder{}, 0}, Limits{6, 3, 9},
			[3]Word{HeldByPlace, HeldByPlace, HeldByPlace}, "-p -- {prompt}", ""},
		"the lower one counts": {asking(6, 3, 9), turns("-p"), Place{true, &Holder{5}, &Holder{4}, &Holder{9}, 0}, Limits{5, 3, 9},
			[3]Word{HeldByPlace, HeldByPlace, HeldByPlace}, "-p -- {prompt}", "the place's own limit"},
		"only the place has one": {asking(0, 0, 0), turns("-p"), Place{true, &Holder{5}, &Holder{4}, &Holder{}, 0}, Limits{5, 4, 0},
			[3]Word{HeldByPlace, HeldByPlace}, "-p -- {prompt}", "the place's own limit"},
	} {
		p, err := Plan(c.asked, recipe, c.extra, nil, c.at)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if p.Limits != c.want || strings.Join(p.RunArgs, " ") != c.args || len(p.Args) > 0 {
			t.Errorf("%s: have %+v, %q, %q", name, p.Limits, p.RunArgs, p.Args)
		}
		for i, part := range []string{"limits.turns", "limits.minutes", "limits.model_calls"} {
			if word := p.Report.line(part).Word; word != c.words[i] {
				t.Errorf("%s: %s is %q", name, part, word)
			}
		}
		if !slices.ContainsFunc(p.Report.Lines, func(l Line) bool { return strings.Contains(l.Reason, c.reason) }) {
			t.Errorf("%s: no reason %q in %+v", name, c.reason, p.Report.Lines)
		}
	}
}

func TestTurnsOfTheRecipes(t *testing.T) {
	for name, want := range map[string]Word{"claude-code": Applied, "codex": NotApplied} {
		recipe, extra, err := ReadRecipe("../testdata/recipes/" + name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		p, err := Plan(asking(6, 0, 0), recipe, extra, nil, Place{WithoutPerson: true})
		if err != nil {
			t.Fatal(err)
		}
		if p.Report.line("limits.turns").Word != want || slices.Contains(p.RunArgs, "--max-turns") != (want == Applied) ||
			slices.Contains(p.RunArgs, "-p") != (want == Applied) {
			t.Errorf("%s: have %+v, %q", name, p.Report, p.RunArgs)
		}
	}
}

func TestTurnsNeedTheOtherKeys(t *testing.T) {
	recipe := &Recipe{ID: "h", Command: "h", GuidePath: "/h"}
	extra := &Extra{TurnsArgs: []string{"--max-turns", "{turns}"}}
	if p, err := Plan(asking(6, 0, 0), recipe, extra, nil, Place{WithoutPerson: true}); code(err) != CodeRecipe || p != nil {
		t.Errorf("have %v", err)
	}
	extra.TurnsNeeds = []string{"-p"}
	p, err := Plan(asking(6, 0, 0), recipe, extra, nil, Place{WithoutPerson: true})
	if err != nil || len(p.RunArgs) > 0 || p.Report.line("limits.turns").Word != NotApplied {
		t.Errorf("have %+v, %v", p, err)
	}
}

func TestNoRoom(t *testing.T) {
	recipe := &Recipe{ID: "h", Command: "h", GuidePath: "/h"}
	if _, err := Plan(asking(0, 0, 0), recipe, nil, nil, Place{Room: 12}); err != nil {
		t.Error(err)
	}
	p, err := Plan(asking(0, 0, 0), recipe, nil, nil, Place{Room: 11})
	if code(err) != CodeNoRoom || p != nil || !strings.Contains(err.Error(), "12 bytes") || !strings.Contains(err.Error(), "room for 11") {
		t.Errorf("have %v", err)
	}
}
