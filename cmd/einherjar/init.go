package main

import (
	"bytes"
	"embed"
	"encoding/json/jsontext"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/iRavenIO/einherjar/profile"
)

//go:embed examples
var examples embed.FS

func initCommand(c *call, flags *flag.FlagSet) func() error {
	from := flags.String("from", "", "")
	return func() error {
		name, err := c.name()
		if err != nil {
			return err
		}
		source, err := fs.Sub(examples, "examples/reviewer")
		if err != nil {
			return err
		}
		if *from != "" {
			if _, err := readLayer(*from, profile.KindProfile); err != nil {
				return err
			}
			root, err := os.OpenRoot(*from)
			if err != nil {
				return err
			}
			defer root.Close()
			source = root.FS()
		}
		if err := notLinked(c.profiles()); err != nil {
			return err
		}
		done := false
		if err := os.Mkdir(c.profiles(), 0o755); err == nil {
			defer func() {
				if !done {
					os.Remove(c.profiles()) // removes an empty folder only
				}
			}()
		} else if !errors.Is(err, fs.ErrExist) {
			return err
		}
		folder := filepath.Join(c.profiles(), name)
		if err := os.Mkdir(folder, 0o755); errors.Is(err, fs.ErrExist) {
			return findings{{Code: "target_exists", File: folder, Message: "there is something with this name"}}
		} else if err != nil {
			return err
		}
		if err := fill(folder, source, name); err != nil {
			return errors.Join(err, os.RemoveAll(folder))
		}
		done = true
		if c.json {
			return c.printJSON(struct {
				Folder string `json:"folder"`
			}{folder})
		}
		c.printf("Written: %s\n", printable(folder))
		return nil
	}
}

// fill copies the files of a layer with a new name, and reads the copy to be sure that it has no fault.
func fill(folder string, source fs.FS, name string) error {
	for _, file := range []string{profile.HeadFile, profile.InstructionsFile, profile.CasesFile} {
		data, err := fs.ReadFile(source, file)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if file == profile.HeadFile {
			if data, err = rename(data, name); err != nil {
				return err
			}
		}
		if err := os.WriteFile(filepath.Join(folder, file), data, 0o644); err != nil {
			return err
		}
	}
	_, err := readLayer(folder, profile.KindProfile)
	return err
}

// rename changes the value of the key "name" at the top and leaves every other byte as it is.
func rename(head []byte, name string) ([]byte, error) {
	decoder := jsontext.NewDecoder(bytes.NewReader(head))
	if _, err := decoder.ReadToken(); err != nil {
		return nil, err
	}
	for decoder.PeekKind() != '}' {
		key, err := decoder.ReadToken()
		if err != nil {
			return nil, err
		}
		found := key.String() == "name"
		old, err := decoder.ReadValue()
		if err != nil {
			return nil, err
		}
		if found {
			end := int(decoder.InputOffset())
			return slices.Concat(head[:end-len(old)], []byte(strconv.Quote(name)), head[end:]), nil
		}
	}
	return nil, fmt.Errorf("%s has no name", profile.HeadFile)
}
