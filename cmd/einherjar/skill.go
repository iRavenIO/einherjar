package main

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/iRavenIO/einherjar/layers"
	"github.com/iRavenIO/einherjar/profile"
	"github.com/iRavenIO/einherjar/skills"
)

// skillFacts is what a skill can do beside giving a text to a model.
type skillFacts struct {
	Skill string       `json:"skill"`
	Facts skills.Facts `json:"facts"`
}

// notRead stands behind the facts whose files Einherjar only names.
const notRead = "; Einherjar does not say what this does"

func (c *call) printFacts(s skillFacts) {
	for _, fact := range s.Facts.Found() {
		sentence := fact.Sentence
		if fact.Name == "scripts" || fact.Name == "binary_files" {
			sentence += notRead
		}
		c.printf("The skill %s %s (%s):\n", s.Skill, sentence, fact.Name)
		for _, detail := range fact.Details {
			c.printf("  %s\n", printable(detail))
		}
	}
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
func (c *call) checkSkills(folder string, parts []profile.Part) ([]skillFacts, error) {
	head := filepath.Join(folder, profile.HeadFile)
	var found findings
	var facts []skillFacts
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
		facts = append(facts, skillFacts{skill.Name, skill.Facts})
	}
	if len(found) > 0 {
		return nil, found
	}
	return facts, nil
}

// mergedSkills checks the skills of every layer of a merged profile.
func (c *call) mergedSkills(merged *layers.Merged) ([]skillFacts, error) {
	var found findings
	var facts []skillFacts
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
		for _, one := range more {
			if !seen[one.Skill] {
				seen[one.Skill] = true
				facts = append(facts, one)
			}
		}
	}
	if len(found) > 0 {
		return nil, found
	}
	return facts, nil
}
