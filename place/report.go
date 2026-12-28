package place

// Word says what became of one part of a profile.
type Word string

const (
	Applied    Word = "applied"
	NotApplied Word = "not_applied"
	// HeldByPlace is for a limit that the place holds itself.
	HeldByPlace Word = "held_by_place"
	// Untried is for a harness that nobody has seen read the files. Nothing writes it yet.
	Untried Word = "untried"
)

// Report says for each part of a profile whether the harness takes it.
type Report struct {
	Recipe  string `json:"recipe"`
	Version string `json:"version"`
	Lines   []Line `json:"lines"`
}

// Line is the word for one part. Reason is a sentence for people, and may stand beside an applied part too.
type Line struct {
	Part   string `json:"part"`
	Word   Word   `json:"word"`
	Value  string `json:"value,omitempty"`
	Reason string `json:"reason,omitempty"`
}

func (r *Report) applied(part, value, reason string) {
	r.Lines = append(r.Lines, Line{part, Applied, value, reason})
}

func (r *Report) heldByPlace(part, value, reason string) {
	r.Lines = append(r.Lines, Line{part, HeldByPlace, value, reason})
}

func (r *Report) notApplied(part, reason string) {
	r.Lines = append(r.Lines, Line{part, NotApplied, "", reason})
}
