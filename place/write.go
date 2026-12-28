package place

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// written is one file of the list that Write keeps.
type written struct {
	Path    string `json:"path"`
	SHA256  string `json:"sha256"`
	Before  string `json:"before,omitzero"` // what the file held, while it is being replaced
	Profile string `json:"profile"`
}

type list struct {
	Schema int       `json:"schema"`
	Files  []written `json:"files"`
}

const (
	listSchema = 1
	maxList    = 1 << 20
	maxTarget  = 1 << 20
)

// Write writes the plan on a person's own machine. The paths of the plan are resolved below root, and ~ is the
// person's home below root. state is the file with the list of what Write wrote. Files that the list names for
// another profile are removed first. A *Fault means that nothing was written or removed.
func Write(plan *Planned, root, state string) error {
	return plain(write(plan, root, state))
}

func write(plan *Planned, root, state string) (err error) {
	base, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	if base, err = filepath.EvalSymlinks(base); err != nil {
		return err
	}
	data := []byte(plan.Text)
	if len(data) > maxTarget {
		return &Fault{Code: CodeCannotApply, Message: fmt.Sprintf("the text is over %d bytes", maxTarget)}
	}
	known, err := readList(state)
	if err != nil {
		return err
	}
	for _, override := range plan.GuideOverrides {
		path, err := below(override)
		if err != nil {
			return err
		}
		_, err = os.Lstat(filepath.Join(base, path))
		if !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
			return &Fault{CodeOverride, filepath.Join(base, path), "with this file the harness does not read the instructions"}
		}
	}
	guide, err := below(plan.GuidePath)
	if err != nil {
		return err
	}

	// Look at everything before the first change.
	target := filepath.Join(base, guide)
	have, err := digestOf(base, guide)
	if err != nil {
		return err
	}
	place := slices.IndexFunc(known.Files, func(f written) bool { return f.Path == target })
	switch {
	case have != "" && place < 0:
		return &Fault{CodeExists, target, "the file is not one that this command wrote"}
	case have != "" && !known.Files[place].holds(have):
		return changedFault(target)
	}
	var keep, remove []written
	for _, f := range known.Files {
		inside, err := filepath.Rel(base, f.Path)
		if f.Path == target {
			continue
		}
		if err != nil || !filepath.IsLocal(inside) || f.Profile == plan.Profile {
			keep = append(keep, f)
			continue
		}
		digest, err := digestOf(base, inside)
		if err != nil {
			return err
		}
		if digest == "" {
			continue
		}
		if !f.holds(digest) {
			return changedFault(f.Path)
		}
		remove = append(remove, f)
	}

	var made []string
	defer func() {
		if err != nil {
			removeFolders(base, made)
		}
	}()
	folder, err := descend(base, filepath.Dir(guide), &made)
	if err != nil {
		return err
	}
	defer folder.Close()
	temporary, err := writeBeside(folder, data, 0o644)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			folder.Remove(temporary)
		}
	}()
	if now, err := digestOf(base, guide); err != nil {
		return err
	} else if now != have {
		return changedFault(target)
	}
	// From here on the list names every file that this command wrote or is about to write, with the old bytes and the
	// new ones. So a stop at any place leaves files that the next call knows as its own.
	entry := written{Path: target, SHA256: digest(data), Before: have, Profile: plan.Profile}
	if err := writeList(state, append(slices.Concat(keep, remove), entry)); err != nil {
		return err
	}
	for _, f := range remove {
		if err := removeFile(base, f); err != nil {
			return err
		}
	}
	if now, err := digestOf(base, guide); err != nil {
		return stopped(err)
	} else if now != have {
		return stopped(changedFault(target))
	}
	if err := folder.Rename(temporary, filepath.Base(guide)); err != nil {
		return err
	}
	made = nil
	entry.Before = ""
	return writeList(state, append(keep, entry))
}

func changedFault(path string) error {
	return &Fault{CodeChanged, path, "the file was changed after this command wrote it"}
}

func (f written) holds(digest string) bool {
	return digest == f.SHA256 || digest == f.Before
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// below turns a path of a plan into one relative to the root.
func below(path string) (string, error) {
	outside := &Fault{CodeOutside, path, "the path must be absolute or begin with ~/, and may not leave the root"}
	full := path
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		full = home + "/" + rest
	}
	if !strings.HasPrefix(full, "/") || slices.Contains(strings.Split(full, "/"), "..") {
		return "", outside
	}
	inside := filepath.Clean(strings.TrimLeft(full, "/"))
	if inside == "." || strings.HasSuffix(path, "/") || !filepath.IsLocal(inside) {
		return "", outside
	}
	return inside, nil
}

// descend opens the folder inside base one part at a time and follows no link. With made it makes folders that are
// missing and adds them to it; without, a missing one is fs.ErrNotExist.
func descend(base, inside string, made *[]string) (*os.Root, error) {
	at, err := os.OpenRoot(base)
	if err != nil || inside == "." {
		return at, err
	}
	path := base
	for part := range strings.SplitSeq(filepath.ToSlash(inside), "/") {
		path = filepath.Join(path, part)
		next, err := step(at, part, path, made)
		at.Close()
		if err != nil {
			return nil, err
		}
		at = next
	}
	return at, nil
}

func step(at *os.Root, part, path string, made *[]string) (*os.Root, error) {
	info, err := at.Lstat(part)
	if made != nil && errors.Is(err, fs.ErrNotExist) {
		if err := at.Mkdir(part, 0o755); err != nil {
			return nil, err
		}
		*made = append(*made, path)
		info, err = at.Lstat(part)
	}
	switch {
	case err != nil:
		return nil, err
	case info.Mode()&fs.ModeSymlink != 0:
		return nil, linkFault(path)
	case !info.IsDir():
		return nil, &Fault{CodeExists, path, "this is not a folder"}
	}
	next, err := at.OpenRoot(part)
	if err != nil {
		return nil, err
	}
	if opened, err := next.Stat("."); err != nil || !os.SameFile(info, opened) {
		next.Close()
		return nil, linkFault(path)
	}
	return next, nil
}

func linkFault(path string) error {
	return &Fault{CodeLink, path, "a link stands in the path"}
}

// digestOf returns the SHA-256 of a file below base, or nothing when there is none.
func digestOf(base, inside string) (string, error) {
	folder, err := descend(base, filepath.Dir(inside), nil)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer folder.Close()
	path, name := filepath.Join(base, inside), filepath.Base(inside)
	info, err := folder.Lstat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", nil
	case err != nil:
		return "", err
	case info.Mode()&fs.ModeSymlink != 0:
		return "", linkFault(path)
	case !info.Mode().IsRegular():
		return "", &Fault{CodeExists, path, "this is not a file"}
	}
	file, err := folder.Open(name)
	if err != nil {
		return "", err
	}
	defer file.Close()
	if opened, err := file.Stat(); err != nil || !os.SameFile(info, opened) {
		return "", linkFault(path)
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, io.LimitReader(file, maxTarget+1)); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// removeFile removes a file of the list if it still holds what this command wrote.
func removeFile(base string, f written) error {
	inside, err := filepath.Rel(base, f.Path)
	if err != nil {
		return err
	}
	now, err := digestOf(base, inside)
	if err != nil {
		return stopped(err)
	}
	if now == "" {
		return nil
	}
	if !f.holds(now) {
		return stopped(changedFault(f.Path))
	}
	folder, err := descend(base, filepath.Dir(inside), nil)
	if err != nil {
		return stopped(err)
	}
	defer folder.Close()
	return folder.Remove(filepath.Base(inside))
}

// stopped turns a fault into another error, since files may be gone by now.
func stopped(err error) error {
	return fmt.Errorf("stopped before the new file was in its place; files of the profile before may be gone: %s", err)
}

// removeFolders removes the folders that a call made, the deepest first, if they are empty.
func removeFolders(base string, made []string) {
	for _, path := range slices.Backward(made) {
		inside, err := filepath.Rel(base, path)
		if err != nil {
			return
		}
		folder, err := descend(base, filepath.Dir(inside), nil)
		if err != nil {
			return
		}
		err = folder.Remove(filepath.Base(inside))
		folder.Close()
		if err != nil {
			return
		}
	}
}

// writeBeside writes data to a new file in folder and returns its name.
func writeBeside(folder *os.Root, data []byte, mode fs.FileMode) (string, error) {
	name := ".einherjar-" + rand.Text()
	file, err := folder.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return "", err
	}
	_, err = file.Write(data)
	if err = errors.Join(err, file.Sync(), file.Close()); err != nil {
		folder.Remove(name)
		return "", err
	}
	return name, nil
}

func readList(state string) (*list, error) {
	known := &list{Schema: listSchema}
	file, err := os.Open(state)
	if errors.Is(err, fs.ErrNotExist) {
		return known, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxList+1))
	if err != nil {
		return nil, err
	}
	*known = list{}
	if err := json.Unmarshal(data, known, json.RejectUnknownMembers(true)); err != nil || known.Schema != listSchema {
		return nil, &Fault{CodeList, state, "this is not the list of the files that this command wrote"}
	}
	seen := map[string]bool{}
	for _, f := range known.Files {
		if !filepath.IsAbs(f.Path) || filepath.Clean(f.Path) != f.Path || seen[f.Path] {
			return nil, &Fault{CodeList, state, fmt.Sprintf("the path %q is not a plain one or stands twice", f.Path)}
		}
		seen[f.Path] = true
	}
	return known, nil
}

func writeList(state string, files []written) error {
	data, err := json.Marshal(list{listSchema, files}, jsontext.WithIndent("  "))
	if err != nil {
		return err
	}
	if len(data) > maxList {
		return fmt.Errorf("the list of written files is over %d bytes", maxList)
	}
	if err := os.MkdirAll(filepath.Dir(state), 0o700); err != nil {
		return err
	}
	folder, err := os.OpenRoot(filepath.Dir(state))
	if err != nil {
		return err
	}
	defer folder.Close()
	return replace(folder, filepath.Base(state), append(data, '\n'), 0o600)
}

func replace(folder *os.Root, name string, data []byte, mode fs.FileMode) error {
	temporary, err := writeBeside(folder, data, mode)
	if err != nil {
		return err
	}
	if err := folder.Rename(temporary, name); err != nil {
		folder.Remove(temporary)
		return err
	}
	return nil
}
