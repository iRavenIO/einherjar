package main

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/iRavenIO/einherjar/layers"
	"github.com/iRavenIO/einherjar/profile"
	"github.com/iRavenIO/einherjar/skills"
)

// skillNote is a sentence for a person about something that a skill does by itself.
type skillNote struct {
	Skill string `json:"skill"`
	skills.Note
}

func (n skillNote) String() string {
	return printable(fmt.Sprintf("Note on the skill %s, %s: %s", n.Skill, n.File, n.Text))
}

func notesOf(skill *skills.Skill) []skillNote {
	var notes []skillNote
	for _, note := range skill.Notes {
		notes = append(notes, skillNote{skill.Name, note})
	}
	return notes
}

func (c *call) skills() string { return filepath.Join(c.repository, "skills") }

// skill reads the folder of a skill, once in a call of the command. The error names the profile or the base in named.
func (c *call) skill(name, named string) (*skills.Skill, error) {
	if skill := c.read[name]; skill != nil {
		return skill, nil
	}
	if err := notLinked(c.skills()); err != nil {
		return nil, err
	}
	folder := filepath.Join(c.skills(), name)
	skill, err := skills.Read(folder)
	if fault, ok := errors.AsType[*skills.Fault](err); ok && fault.Code == skills.CodeUnknown {
		return nil, findings{{Code: fault.Code, File: named, Message: fmt.Sprintf("there is no skill %q in %s", name, c.skills())}}
	} else if ok {
		return nil, findings{{Code: fault.Code, File: filepath.Join(folder, filepath.FromSlash(fault.Path)), Message: fault.Message}}
	} else if err != nil {
		return nil, err
	}
	if c.read == nil {
		c.read = map[string]*skills.Skill{}
	}
	c.read[name] = skill
	return skill, nil
}

// checkSkills finds each skill that the layer in this folder names, with the bytes that it names.
func (c *call) checkSkills(folder string, parts []profile.Part) ([]skillNote, error) {
	head := filepath.Join(folder, profile.HeadFile)
	var found findings
	var notes []skillNote
	for _, part := range parts {
		skill, err := c.skill(part.Name, head)
		if faults, ok := errors.AsType[findings](err); ok {
			found = append(found, faults...)
			continue
		} else if err != nil {
			return nil, err
		}
		if skill.Digest != part.Digest {
			found = append(found, finding{Code: skills.CodeUnknown, File: head, Message: fmt.Sprintf(
				"the skill %q has the digest %s, and %s is named here", part.Name, skill.Digest, part.Digest)})
			continue
		}
		notes = append(notes, notesOf(skill)...)
	}
	if len(found) > 0 {
		return nil, found
	}
	return notes, nil
}

// mergedSkills checks the skills of every layer of a merged profile.
func (c *call) mergedSkills(merged *layers.Merged) ([]skillNote, error) {
	var found findings
	var notes []skillNote
	seen := map[string]bool{}
	for _, brings := range merged.Brings {
		folder := c.profiles()
		if brings.Source.Kind == profile.KindBase {
			folder = c.bases()
		}
		more, err := c.checkSkills(filepath.Join(folder, brings.Source.Name), brings.Skills)
		if faults, ok := errors.AsType[findings](err); ok {
			found = append(found, faults...)
		} else if err != nil {
			return nil, err
		}
		for _, note := range more {
			if text := note.String(); !seen[text] {
				seen[text] = true
				notes = append(notes, note)
			}
		}
	}
	if len(found) > 0 {
		return nil, found
	}
	return notes, nil
}
