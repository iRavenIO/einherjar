package main

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/iRavenIO/einherjar/profile"
)

// pinned is what pin did for one skill.
type pinned struct {
	Name  string      `json:"name"`
	Old   string      `json:"old"`
	New   string      `json:"new"`
	Notes []skillNote `json:"notes"`
}

func pinCommand(c *call, _ *flag.FlagSet) func() error {
	return func() error {
		name, err := c.name()
		if err != nil {
			return err
		}
		agent, err := c.readProfile(name)
		if err != nil {
			return err
		}
		folder := filepath.Join(c.profiles(), name)
		var found findings
		done := []pinned{}
		for _, part := range agent.Skills {
			skill, err := c.skill(part.Name, filepath.Join(folder, profile.HeadFile))
			if faults, ok := errors.AsType[findings](err); ok {
				found = append(found, faults...)
				continue
			} else if err != nil {
				return err
			}
			done = append(done, pinned{part.Name, part.Digest, skill.Digest, append([]skillNote{}, notesOf(skill)...)})
		}
		if len(found) > 0 {
			return found
		}
		if slices.ContainsFunc(done, func(p pinned) bool { return p.Old != p.New }) {
			if err := pin(folder, done); err != nil {
				return err
			}
		}
		if c.json {
			return c.printJSON(done)
		}
		if len(done) == 0 {
			c.printf("The profile names no skill.\n")
		}
		for _, p := range done {
			if p.Old == p.New {
				c.printf("%s: %s, as before\n", p.Name, p.New)
			} else {
				c.printf("%s: %s, before %s\n", p.Name, p.New, p.Old)
			}
			for _, note := range p.Notes {
				c.printf("%s\n", note)
			}
		}
		return nil
	}
}

// pin writes the digests into the head of the profile, and puts the new file in its place at once.
func pin(folder string, skills []pinned) error {
	path := filepath.Join(folder, profile.HeadFile)
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	head, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	changed, err := setDigests(head, skills)
	if err != nil {
		return err
	}
	// Beside the folder of the profile, since a file more inside it would be a fault for everybody who reads it.
	file, err := os.CreateTemp(filepath.Dir(filepath.Dir(folder)), ".einherjar-*")
	if err != nil {
		return err
	}
	_, err = file.Write(changed)
	err = errors.Join(err, file.Chmod(info.Mode().Perm()), file.Sync(), file.Close())
	if err == nil {
		err = os.Rename(file.Name(), path)
	}
	if err != nil {
		return errors.Join(err, os.Remove(file.Name()))
	}
	return nil
}

// setDigests changes the digest of each skill and leaves every other byte as it is. The old digests must
// stand in the head in the order of skills.
func setDigests(head []byte, skills []pinned) ([]byte, error) {
	differs := fmt.Errorf("%s was changed by somebody else; nothing is written", profile.HeadFile)
	var out []byte
	written, count := 0, 0
	decoder := jsontext.NewDecoder(bytes.NewReader(head))
	for {
		token, err := decoder.ReadToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, differs
		}
		if count == len(skills) || token.Kind() != '"' ||
			decoder.StackPointer() != jsontext.Pointer(fmt.Sprintf("/skills/%d/digest", count)) {
			continue
		}
		value, err := decoder.ReadValue()
		if err != nil {
			return nil, differs
		}
		if text, err := jsontext.AppendUnquote(nil, value); err != nil || string(text) != skills[count].Old {
			return nil, differs
		}
		end := int(decoder.InputOffset())
		out = append(out, head[written:end-len(value)]...)
		out = append(out, `"`+skills[count].New+`"`...)
		written = end
		count++
	}
	if count != len(skills) {
		return nil, differs
	}
	return append(out, head[written:]...), nil
}
