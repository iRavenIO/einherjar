package place

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"path/filepath"
	"strings"

	"github.com/iRavenIO/brokkr/bundle"
)

// folder is a skill to write. A new folder takes the place of the old one as a whole, so that a file can become a
// folder and a name can change between capital and small letters.
type folder struct {
	path  string // relative to the root
	files []bundle.File
	want  map[string]held
	// have holds the files that are there now, and exists says that the folder is.
	have   map[string]held
	exists bool
	// temporary and aside are the names beside the folder for the new one and for the old one.
	temporary, aside string
}

// held is what a file holds.
type held struct {
	digest string
	runs   bool
}

func foldersOf(plan *Planned, guide, skillsAt string) ([]folder, error) {
	var folders []folder
	for _, skill := range plan.Skills {
		if skillsAt == "" || skill.Name == "." || !filepath.IsLocal(skill.Name) || filepath.Base(skill.Name) != skill.Name {
			return nil, &Fault{Code: CodeOutside, Path: skill.Name, Message: "this is not a folder for a skill"}
		}
		if list, err := bundle.ListOf(skill.Files); err != nil || bundle.Digest(list) != skill.Digest {
			return nil, &Fault{Code: CodeCannotApply, Message: fmt.Sprintf(
				"the plan does not hold the bytes of the skill %q", skill.Name)}
		}
		f := folder{path: filepath.Join(skillsAt, skill.Name), files: skill.Files, want: map[string]held{},
			temporary: temporaryName(), aside: temporaryName()}
		// Many file systems do not tell capital letters from small ones.
		if within(strings.ToLower(f.path), strings.ToLower(guide)) {
			return nil, &Fault{Code: CodeCannotApply, Path: plan.GuidePath, Message: "the instructions would stand in a skill"}
		}
		for _, file := range skill.Files {
			f.want[file.Path] = held{digest(file.Content), file.Runs()}
		}
		folders = append(folders, f)
	}
	return folders, nil
}

func within(folder, path string) bool {
	inside, err := filepath.Rel(folder, path)
	return err == nil && filepath.IsLocal(inside)
}

// beside returns the path of a name beside the folder.
func (f *folder) beside(name string) string {
	return filepath.Join(filepath.Dir(f.path), name)
}

func (f *folder) same() bool {
	return f.exists && maps.Equal(f.have, f.want)
}

// look returns what the files of a folder hold, by the names that they have on the disk. A link is refused, and with
// listed so is every file that this command did not write or that was changed: the harness would read it as a part of
// the skill. Folders without a file are nobody's.
func look(base, inside string, listed map[string]written) (files map[string]held, exists bool, err error) {
	root, err := descend(base, inside, nil)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	defer root.Close()
	files = map[string]held{}
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		at := filepath.Join(inside, filepath.FromSlash(name))
		full := filepath.Join(base, at)
		f, ok := listed[full]
		if f.Temporary {
			return nil
		}
		now, err := digestOf(base, at)
		if err != nil {
			return err
		}
		if listed != nil && !ok {
			return &Fault{CodeExists, full, "the file is not one that this command wrote"}
		}
		if listed != nil && !f.holds(now) {
			return changedFault(full)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		files[name] = held{now, info.Mode()&0o100 != 0}
		return nil
	})
	return files, true, err
}

// unchanged says whether the folder at a path still holds what it held at the first look.
func (f *folder) unchanged(base, inside string) error {
	now, exists, err := look(base, inside, nil)
	if err != nil {
		return err
	}
	if exists != f.exists || !maps.Equal(now, f.have) {
		return changedFault(filepath.Join(base, f.path))
	}
	return nil
}

// onlyListed looks at a folder that a call moved aside before it was stopped. Somebody can have changed it before the
// call looked at it again, and then it is not removed.
func onlyListed(base, aside, skill string, listed map[string]written) error {
	files, _, err := look(base, aside, nil)
	for name, now := range files {
		if !listed[filepath.Join(skill, filepath.FromSlash(name))].holds(now.digest) {
			return &Fault{CodeChanged, filepath.Join(base, aside, filepath.FromSlash(name)),
				"somebody wrote this file into a skill while it was replaced; move it to another place"}
		}
	}
	return err
}

// prepare writes the new folder beside the old one.
func (f *folder) prepare(base string, made *[]string) error {
	parent, err := descend(base, filepath.Dir(f.path), made)
	if err != nil {
		return err
	}
	defer parent.Close()
	if err := parent.Mkdir(f.temporary, 0o755); err != nil {
		return err
	}
	root, err := parent.OpenRoot(f.temporary)
	if err != nil {
		return err
	}
	defer root.Close()
	clash := &Fault{CodeCannotApply, filepath.Join(base, f.path), "this file system does not keep the names of the skill's files apart"}
	for _, file := range f.files {
		if err := root.MkdirAll(path.Dir(file.Path), 0o755); err != nil {
			return err
		}
		mode := fs.FileMode(0o644)
		if file.Runs() {
			mode = 0o755
		}
		if err := writeNew(root, file.Path, file.Content, mode); errors.Is(err, fs.ErrExist) {
			return clash
		} else if err != nil {
			return err
		}
	}
	now, _, err := look(base, f.beside(f.temporary), nil)
	if err == nil && !maps.Equal(now, f.want) {
		return clash
	}
	return err
}

// put moves the old folder aside, looks at it once more, and gives the new one its name.
func (f *folder) put(base string, at func(string)) error {
	parent, err := descend(base, filepath.Dir(f.path), nil)
	if err != nil {
		return err
	}
	defer parent.Close()
	name := filepath.Base(f.path)
	if f.exists {
		if err := parent.Rename(name, f.aside); err != nil {
			return err
		}
		at("aside " + f.path)
		if err := f.unchanged(base, f.beside(f.aside)); err != nil {
			return errors.Join(err, parent.Rename(f.aside, name))
		}
	}
	if err := parent.Rename(f.temporary, name); err != nil {
		return err
	}
	if f.exists {
		return parent.RemoveAll(f.aside)
	}
	return nil
}

func temporaryName() string {
	return ".einherjar-" + rand.Text()
}
