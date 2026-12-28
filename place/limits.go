package place

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/iRavenIO/einherjar/layers"
)

// Place is what a place does itself. The zero value is a person's machine on which a person starts the harness.
type Place struct {
	// WithoutPerson says that the harness is started with RunArgs.
	WithoutPerson bool
	// Turns, Minutes and ModelCalls are the limits that the place holds itself; nil is one that it does not hold.
	Turns, Minutes, ModelCalls *Holder
	// Room is how many bytes the file of instructions may have. Zero is no bound but the one of Write.
	Room int
}

// Holder is a place that holds a limit.
type Holder struct {
	// Most is the place's own limit, whatever a profile asks for. Zero is none.
	Most int
}

// Limits are numbers of a plan. Zero is no limit.
type Limits struct {
	Turns      int `json:"turns,omitzero"`
	Minutes    int `json:"minutes,omitzero"`
	ModelCalls int `json:"model_calls,omitzero"`
}

func (p *Planned) limits(merged *layers.Merged, extra *Extra, at Place) {
	if merged.Limits == (layers.Limits{}) {
		p.Report.notApplied("limits", "the profile asks for none")
	}
	p.Limits.Minutes = p.held("limits.minutes", merged.Limits.Minutes, at.Minutes,
		"no harness holds time; `einherjar run` does")
	p.Limits.ModelCalls = p.held("limits.model_calls", merged.Limits.ModelCalls, at.ModelCalls, "no_holder")
	if at.Turns != nil || merged.Limits.Turns == nil {
		p.Limits.Turns = p.held("limits.turns", merged.Limits.Turns, at.Turns, "")
		return
	}
	turns := merged.Limits.Turns.Value
	switch {
	case len(extra.TurnsArgs) == 0:
		p.Report.notApplied("limits.turns", "the harness takes no limit of turns as an argument")
	case len(extra.RunArgs) == 0:
		p.Report.notApplied("limits.turns", "nothing says how this harness starts without a person")
	case !startsWith(extra.RunArgs, extra.TurnsNeeds):
		p.Report.notApplied("limits.turns", fmt.Sprintf("the harness holds it only with %q, which does not start it here", extra.TurnsNeeds))
	case !at.WithoutPerson:
		p.Report.notApplied("limits.turns", "the harness holds it only without a person; `einherjar run` starts it so")
	default:
		// The limit stands first, since an argument behind the prompt would be a part of it.
		p.RunArgs = slices.Concat(fill(extra.TurnsArgs, "{turns}", strconv.Itoa(turns)), p.RunArgs)
		p.Limits.Turns = turns
		p.Report.applied("limits.turns", strconv.Itoa(turns), "")
	}
}

// held reports a limit that only a place can hold, and returns the lower of the profile's and the place's own.
func (p *Planned) held(part string, asked *layers.Value[int], holder *Holder, reason string) int {
	switch {
	case holder == nil && asked == nil:
		return 0
	case holder == nil:
		p.Report.notApplied(part, reason)
		return 0
	case asked == nil && holder.Most == 0:
		return 0
	case asked == nil || holder.Most > 0 && holder.Most < asked.Value:
		p.Report.heldByPlace(part, strconv.Itoa(holder.Most), "the place's own limit")
		return holder.Most
	}
	p.Report.heldByPlace(part, strconv.Itoa(asked.Value), "")
	return asked.Value
}

func startsWith(args, first []string) bool {
	return len(args) >= len(first) && slices.Equal(args[:len(first)], first)
}
