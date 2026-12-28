package main

import (
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/iRavenIO/einherjar/layers"
)

// choiceFile holds the profile that a person chose, in the person's configuration folder.
const choiceFile = "choice.json"

const codeChoice = "choice_invalid"

type choice struct {
	Schema  int    `json:"schema"`
	Profile string `json:"profile"`
}

func useCommand(c *call, flags *flag.FlagSet) func() error {
	clear := flags.Bool("clear", false, "")
	return func() error {
		own, err := ownFolder()
		if err != nil {
			return err
		}
		path := filepath.Join(own, choiceFile)
		if *clear {
			if len(c.args) > 0 {
				return wrong{"--clear takes no name"}
			}
			if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			if c.json {
				return c.printJSON(choice{Schema: 1})
			}
			c.printf("Your own choice is forgotten.\n")
			return nil
		}
		name, err := c.name()
		if err != nil {
			return err
		}
		if _, err := c.readProfile(name); err != nil {
			return err
		}
		chosen := choice{1, name}
		data, err := json.Marshal(chosen)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(own, 0o700); err != nil {
			return err
		}
		if err := writeOwn(path, append(data, '\n')); err != nil {
			return err
		}
		if c.json {
			return c.printJSON(chosen)
		}
		c.printf("%s is your profile when you name none.\n", name)
		return nil
	}
}

// writeOwn writes a file that only the person may read. It replaces what stands at path, and follows no link there.
func writeOwn(path string, data []byte) (err error) {
	file, err := os.CreateTemp(filepath.Dir(path), ".einherjar-*") // with the mode 0600
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			os.Remove(file.Name())
		}
	}()
	_, err = file.Write(data)
	if err = errors.Join(err, file.Sync(), file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func ownChoice() (string, error) {
	own, err := ownFolder()
	if err != nil {
		return "", err
	}
	path := filepath.Join(own, choiceFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var chosen choice
	if err := json.Unmarshal(data, &chosen, json.RejectUnknownMembers(true)); err != nil || chosen.Schema != 1 || !isName(chosen.Profile) {
		return "", findings{{Code: codeChoice, File: path, Message: "this is not a choice that `einherjar use` wrote; `einherjar use --clear` removes it"}}
	}
	return chosen.Profile, nil
}

// names returns the names of the profiles that are here.
func (c *call) names() ([]string, error) {
	names, err := foldersIn(c.profiles())
	for i := range names {
		names[i] = filepath.Base(names[i])
	}
	return names, err
}

// choose says which profile the person starts with. In a repository every base is for everybody.
func (c *call) choose() (layers.Default, error) {
	read, err := c.readBases()
	if err != nil {
		return layers.Default{}, err
	}
	var bases []layers.BaseFor
	for _, base := range read {
		bases = append(bases, layers.BaseFor{Name: base.Name, Layer: base})
	}
	names, err := c.names()
	if err != nil {
		return layers.Default{}, err
	}
	own, err := ownChoice()
	if err != nil {
		return layers.Default{}, err
	}
	chosen, err := layers.ChooseDefault(own, bases, func(name string) bool {
		return slices.Contains(names, name)
	}, nil)
	if fault, ok := errors.AsType[*layers.Fault](err); ok {
		return chosen, findings{{Code: fault.Code, Message: fault.Message + "; name a profile, or choose one with `einherjar use <name>`"}}
	}
	return chosen, err
}

// profile returns the name of the profile that the call is about: its only argument, or the default without one.
func (c *call) profile() (string, error) {
	if len(c.args) > 0 {
		return c.name()
	}
	chosen, err := c.choose()
	if err != nil {
		return "", err
	}
	if chosen.Profile == "" {
		message := "give the name of a profile; you chose none, and no base names one that is here"
		for _, d := range chosen.Dropped {
			message += fmt.Sprintf("; the %s names %q", d.Source, d.Profile)
		}
		return "", wrong{message}
	}
	c.chosen = &chosen
	return chosen.Profile, nil
}
