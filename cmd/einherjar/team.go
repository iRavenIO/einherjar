package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/iRavenIO/einherjar/layers"
	"github.com/iRavenIO/einherjar/profile"
)

const (
	codeTwoLayers = "two_person_layers"
	codeLink      = "folder_is_link"
	codeNone      = "not_found"
)

func (c *call) profiles() string { return filepath.Join(c.repository, "profiles") }
func (c *call) bases() string    { return filepath.Join(c.repository, "bases") }

// ownFolder is where a person's layers and the list of written files lie.
func ownFolder() (string, error) {
	folder, err := os.UserConfigDir()
	return filepath.Join(folder, "einherjar"), err
}

// foldersIn returns each entry of folder that is not a plain file, so that a link is read as a layer and refused, not
// passed over. A folder that is missing has no entries.
func foldersIn(folder string) ([]string, error) {
	if err := notLinked(folder); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var found []string
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			found = append(found, filepath.Join(folder, entry.Name()))
		}
	}
	return found, nil
}

func notLinked(folder string) error {
	if info, err := os.Lstat(folder); err == nil && info.Mode()&fs.ModeSymlink != 0 {
		return findings{{Code: codeLink, File: folder, Message: "the folder is a link"}}
	}
	return nil
}

func readLayer(folder string, kind profile.Kind) (*profile.Layer, error) {
	layer, err := profile.Read(folder)
	if err != nil {
		return nil, inFolder(folder, profile.Check(folder)...)
	}
	if layer.Kind != kind {
		return nil, wrongKind(folder, kind, layer.Kind)
	}
	return layer, nil
}

func wrongKind(folder string, want, have profile.Kind) findings {
	return findings{{Code: profile.CodeInvalid, File: filepath.Join(folder, profile.HeadFile),
		Message: fmt.Sprintf("the layer has the kind %q; here it must be %q", have, want)}}
}

func (c *call) readBases() ([]*profile.Layer, error) {
	folders, err := foldersIn(c.bases())
	if err != nil {
		return nil, err
	}
	var bases []*profile.Layer
	for _, folder := range folders {
		base, err := readLayer(folder, profile.KindBase)
		if err != nil {
			return nil, err
		}
		bases = append(bases, base)
	}
	return bases, nil
}

func (c *call) readProfile(name string) (*profile.Layer, error) {
	if err := notLinked(c.profiles()); err != nil {
		return nil, err
	}
	folder := filepath.Join(c.profiles(), name)
	if _, err := os.Lstat(folder); errors.Is(err, fs.ErrNotExist) {
		return nil, findings{{Code: codeNone, File: folder, Message: "there is no such profile"}}
	}
	return readLayer(folder, profile.KindProfile)
}

// readPerson returns the person's layer that fits the profile and its folder, or nil. Every layer must be without a
// fault, since a broken one does not say which profile it is for.
func (c *call) readPerson(name string) (*profile.Layer, string, error) {
	if c.noPerson {
		return nil, "", nil
	}
	own, err := ownFolder()
	if err != nil {
		return nil, "", err
	}
	folders, err := foldersIn(filepath.Join(own, "person"))
	if err != nil {
		return nil, "", err
	}
	var fits *profile.Layer
	var from string
	for _, folder := range folders {
		layer, err := readLayer(folder, profile.KindPerson)
		if err != nil {
			return nil, "", err
		}
		if layer.For != "*" && layer.For != name {
			continue
		}
		if fits != nil {
			return nil, "", findings{{Code: codeTwoLayers, File: folder, Message: fmt.Sprintf(
				"this layer and %s are both for the profile %q", from, name)}}
		}
		fits, from = layer, folder
	}
	return fits, from, nil
}

// layerFrom is a layer of the merge and the folder that it was read from.
type layerFrom struct {
	source layers.Source
	folder string
	text   string
}

// readAround returns the bases, the person's layer that fits or nil, and the folder of that layer.
func (c *call) readAround(agent *profile.Layer) (bases []*profile.Layer, person *profile.Layer, folder string, err error) {
	if bases, err = c.readBases(); err != nil {
		return nil, nil, "", err
	}
	if person, folder, err = c.readPerson(agent.Name); err != nil {
		return nil, nil, "", err
	}
	return bases, person, folder, nil
}

// merge returns what the agent gets for this person.
func (c *call) merge(agent *profile.Layer) (*layers.Merged, error) {
	bases, person, folder, err := c.readAround(agent)
	if err != nil {
		return nil, err
	}
	merged, err := layers.Merge(bases, agent, person)
	if err != nil {
		return nil, asFinding(err, c.bases(), folder)
	}
	c.from = nil
	slices.SortFunc(bases, func(a, b *profile.Layer) int { return strings.Compare(a.Name, b.Name) })
	for _, base := range bases {
		c.from = append(c.from, layerFrom{layers.Source{Kind: base.Kind, Name: base.Name}, filepath.Join(c.bases(), base.Name), base.Instructions})
	}
	c.from = append(c.from, layerFrom{layers.Source{Kind: agent.Kind, Name: agent.Name}, filepath.Join(c.profiles(), agent.Name), agent.Instructions})
	if person != nil {
		c.from = append(c.from, layerFrom{layers.Source{Kind: person.Kind}, folder, person.Instructions})
	}
	return merged, nil
}
