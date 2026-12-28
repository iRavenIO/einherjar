package layers

import (
	"fmt"

	"github.com/iRavenIO/einherjar/profile"
)

// Source names the layer that a part comes from. A person's layer has no name.
type Source struct {
	Kind profile.Kind `json:"kind"`
	Name string       `json:"name,omitempty"`
}

func (s Source) String() string {
	if s.Name == "" {
		return string(s.Kind)
	}
	return string(s.Kind) + " " + s.Name
}

// Value is one part of the result with its layer.
type Value[T any] struct {
	Value  T      `json:"value"`
	Source Source `json:"source"`
}

// Merged is what one agent gets for one person. A part that no layer gives is nil.
type Merged struct {
	Profile string  `json:"profile"`
	Text    string  `json:"text"`
	Bytes   int     `json:"bytes"` // the size of Text
	Blocks  []Block `json:"blocks"`
	Model   Model   `json:"model"`
	Limits  Limits  `json:"limits"`
	Brings  []Bring `json:"brings,omitempty"`
	Skills  []Skill `json:"skills,omitempty"`
}

// Block is the text of one layer as it stands in Text, without its header.
type Block struct {
	Source Source `json:"source"`
	Text   string `json:"text"`
}

type Model struct {
	Name    *Value[string]                        `json:"name,omitempty"`
	Effort  *Value[string]                        `json:"effort,omitempty"`
	ByAgent *Value[map[string]profile.AgentModel] `json:"by_agent,omitempty"`
}

type Limits struct {
	Turns      *Value[int] `json:"turns,omitempty"`
	Minutes    *Value[int] `json:"minutes,omitempty"`
	ModelCalls *Value[int] `json:"model_calls,omitempty"`
}

// Bring holds what one layer brings beside its text, as the layer gives it.
type Bring struct {
	Source  Source         `json:"source"`
	Skills  []profile.Part `json:"skills,omitempty"`
	Plugins []profile.Part `json:"plugins,omitempty"`
	Apps    []profile.Part `json:"apps,omitempty"`
	Default string         `json:"default,omitempty"`
	Cases   []profile.Case `json:"cases,omitempty"`
}

// Skill is one skill of the merged profile. When two layers name it with two digests, the earlier layer's holds.
type Skill struct {
	Name    string  `json:"name"`
	Digest  string  `json:"digest"`
	Source  Source  `json:"source"`
	PutAway []Other `json:"put_away,omitempty"`
}

// Other is a digest that does not hold.
type Other struct {
	Digest string `json:"digest"`
	Source Source `json:"source"`
}

// The codes of the faults.
const (
	CodeNotOpen     = "not_open"
	CodeLimitRaised = "limit_raised"
	CodeNotFor      = "not_for_this_profile"
	CodeBasesLong   = "bases_too_long"
	CodeBaseTwice   = "base_twice"
	CodeWrongKind   = "wrong_kind"
	// ChooseDefault gives these two.
	CodeBaseMissing    = "base_missing"
	CodeDefaultUnclear = "default_unclear"
)

// Fault is the reason why layers do not merge.
type Fault struct {
	Code    string `json:"code"`
	Key     string `json:"key,omitempty"`   // the key of the person's layer that is refused
	Sizes   []Size `json:"sizes,omitempty"` // of each base, by name, when they are too long
	Message string `json:"-"`
}

// Size is the size of a base's text in bytes.
type Size struct {
	Name  string `json:"name"`
	Bytes int    `json:"bytes"`
}

func (f *Fault) Error() string {
	if f.Key == "" {
		return f.Code + ": " + f.Message
	}
	return fmt.Sprintf("%s: %s: %s", f.Code, f.Key, f.Message)
}
