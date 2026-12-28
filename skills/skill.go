// Package skills reads a skill from a folder, with the digest and the rules of the library Brokkr, so that a skill has
// the same digest in a folder and in the library.
package skills

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/iRavenIO/brokkr/bundle"
)

const (
	CodeInvalid = "skill_invalid"
	// CodeUnknown is for a skill that is not there, or that has another digest than the one a profile names.
	CodeUnknown = "ref_unknown"
)

// The bounds of a bundle in the library.
const (
	maxFiles = 512
	maxBytes = 16 << 20
)

// Skill is a folder that has no fault. Files holds the bytes that were checked; nobody needs to read the folder again.
type Skill struct {
	Name   string
	Digest string
	Files  []bundle.File
	Notes  []Note
}

// Note is a sentence for a person about something that the skill does by itself. It is no fault. Its text comes from
// the skill, so show it only with its control characters escaped.
type Note struct {
	File string `json:"file"`
	Text string `json:"text"`
}

// Fault is the reason why a folder is not taken. Path is below the folder, and is empty for the folder itself. Rule
// is the name that Brokkr gives to the rule.
type Fault struct {
	Code    string
	Path    string
	Rule    string
	Message string
}

func (f *Fault) Error() string {
	if f.Path == "" {
		return fmt.Sprintf("%s: %s", f.Code, f.Message)
	}
	return fmt.Sprintf("%s: %q: %s", f.Code, f.Path, f.Message)
}

// Read opens each file of the folder once, follows no link, and checks the bytes that it read.
func Read(folder string) (*Skill, error) {
	folder, err := filepath.Abs(folder)
	if err != nil {
		return nil, unreadable("")
	}
	files, err := readFiles(folder)
	if err != nil {
		return nil, err
	}
	list, err := bundle.ListOf(files)
	if refusal, ok := errors.AsType[*bundle.Refusal](err); ok {
		return nil, refuse(refusal.Path, string(refusal.Rule), "")
	} else if err != nil {
		return nil, err
	}
	name := filepath.Base(folder)
	notes, err := check(files, name)
	if err != nil {
		return nil, err
	}
	return &Skill{name, bundle.Digest(list), files, notes}, nil
}

func unreadable(path string) error {
	return &Fault{Code: CodeInvalid, Path: path, Rule: "not_readable", Message: "it cannot be read"}
}

func readFiles(folder string) ([]bundle.File, error) {
	info, err := os.Lstat(folder)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, &Fault{Code: CodeUnknown, Message: "there is no such folder"}
	case err != nil:
		return nil, unreadable("")
	case !info.IsDir():
		return nil, refuse("", string(bundle.NotPlainFile), "")
	}
	root, err := os.OpenRoot(folder)
	if err != nil {
		return nil, unreadable("")
	}
	defer root.Close()
	if opened, err := root.Stat("."); err != nil || !os.SameFile(info, opened) {
		return nil, unreadable("")
	}
	var files []bundle.File
	left := int64(maxBytes)
	err = fs.WalkDir(root.FS(), ".", func(path string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return unreadable(path)
		case entry.IsDir():
			return nil
		case !entry.Type().IsRegular():
			return refuse(path, string(bundle.NotPlainFile), "")
		case len(files) == maxFiles:
			return refuse("", string(bundle.TooManyFiles), "")
		}
		content, err := readFile(root, path, left)
		if err != nil {
			return err
		}
		if left -= int64(len(content)); left < 0 {
			return refuse("", string(bundle.TooManyBytes), "")
		}
		files = append(files, bundle.File{Path: path, Content: content})
		return nil
	})
	return files, err
}

// readFile reads at most one byte more than bound. The file that it opens must be the one that it looked at, so that a
// link put there in between is not read.
func readFile(root *os.Root, path string, bound int64) ([]byte, error) {
	name := filepath.FromSlash(path)
	before, err := root.Lstat(name)
	if err != nil {
		return nil, unreadable(path)
	}
	if !before.Mode().IsRegular() {
		return nil, refuse(path, string(bundle.NotPlainFile), "")
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, unreadable(path)
	}
	defer file.Close()
	if opened, err := file.Stat(); err != nil || !os.SameFile(before, opened) {
		return nil, refuse(path, string(bundle.NotPlainFile), "")
	}
	content, err := io.ReadAll(io.LimitReader(file, bound+1))
	if err != nil {
		return nil, unreadable(path)
	}
	return content, nil
}
