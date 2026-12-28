package place

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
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
	Folder  string `json:"folder,omitzero"` // of the skill that the file belongs to
	// Temporary is for a file or a folder with a name of temporaryForm that a call uses until it is done. With Folder
	// it is the old folder of that skill, moved aside.
	Temporary bool `json:"temporary,omitzero"`
}

type list struct {
	Schema int       `json:"schema"`
	Files  []written `json:"files"`
}

const (
	listSchema = 1
	maxText    = 1 << 20
	maxFile    = 16 << 20 // as large as a whole skill can be
	maxList    = 16 << 20
)

// Write writes the plan on a person's own machine. The paths of the plan are resolved below root, and ~ is the
// person's home below root. state is the file with the list of what Write wrote. Files that the list names for
// another profile are removed, and so are the files of an earlier skill of this one. A *Fault means that no file of
// the plan was written and none was removed. While another call writes with the same list, Write waits up to 10 seconds.
func Write(plan *Planned, root, state string) error {
	return plain(write(plan, root, state, func(string) {}))
}

// writer is one call of Write.
type writer struct {
	base, state string
	profile     string
	guide       string // relative to the root
	text        []byte
	have        string    // the digest of the instructions that are there now
	known       []written // the entry of those instructions
	temporary   string    // the path of the new instructions, beside the old ones
	folders     []folder

	listed  []written // every entry before the call
	keep    []written // of other harnesses and other roots
	remove  []written // of another profile, and of skills that the plan does not name
	present []written // those of remove that are still there
	old     []written // in the folders of the plan's skills
	stale   []written // the temporary ones of a call that was stopped
	made    []string
	// committed says that the list holds every file of this call.
	committed bool
}

// write calls at before each step. A test stops there, as a machine does that goes off.
func write(plan *Planned, root, state string, at func(step string)) error {
	free, err := lock(state)
	if err != nil {
		return err
	}
	defer free()
	w := &writer{state: state, profile: plan.Profile, text: []byte(plan.Text)}
	if err := w.check(plan, root); err != nil {
		return err
	}
	if err := w.run(at); err != nil {
		w.undo()
		if w.committed {
			return stopped(err)
		}
		return err
	}
	return nil
}

// check looks at everything before the first change.
func (w *writer) check(plan *Planned, root string) error {
	base, err := filepath.Abs(root)
	if err != nil {
		return err
	}
	if w.base, err = filepath.EvalSymlinks(base); err != nil {
		return err
	}
	base = w.base
	if len(plan.Text) > maxText {
		return &Fault{Code: CodeCannotApply, Message: fmt.Sprintf("the text is over %d bytes", maxText)}
	}
	known, err := readList(w.state)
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
	if w.guide, err = below(plan.GuidePath); err != nil {
		return err
	}
	w.temporary = filepath.Join(filepath.Dir(w.guide), temporaryName())
	skillsAt := ""
	if plan.SkillsPath != "" {
		if skillsAt, err = below(plan.SkillsPath); err != nil {
			return err
		}
	}
	if w.folders, err = foldersOf(plan, w.guide, skillsAt); err != nil {
		return err
	}

	w.listed = known.Files
	listed := map[string]written{}
	digests := map[string][]string{}
	for _, f := range known.Files {
		listed[f.Path] = f
		lower := strings.ToLower(f.Path)
		digests[lower] = append(digests[lower], f.SHA256, f.Before)
	}
	guide := filepath.Join(base, w.guide)
	if w.have, err = digestOf(base, w.guide); err != nil {
		return err
	}
	f, isListed := listed[guide]
	switch {
	case w.have != "" && !isListed:
		return &Fault{CodeExists, guide, "the file is not one that this command wrote"}
	case w.have != "" && !f.holds(w.have):
		return changedFault(guide)
	}
	for i := range w.folders {
		f := &w.folders[i]
		if f.have, f.exists, err = look(base, f.path, listed); err != nil {
			return err
		}
	}
	for _, f := range known.Files {
		inside, err := filepath.Rel(base, f.Path)
		ours := err == nil && filepath.IsLocal(inside)
		switch {
		case f.Path == guide:
			w.known = []written{f}
			continue
		case ours && f.Temporary:
			if f.Folder != "" {
				if err := onlyListed(base, inside, f.Folder, listed); err != nil {
					return err
				}
			}
			w.stale = append(w.stale, f)
			continue
		case ours && slices.ContainsFunc(w.folders, func(at folder) bool { return within(at.path, inside) }):
			w.old = append(w.old, f)
			continue
		case !ours, f.Temporary, f.Profile == w.profile &&
			(f.Folder == "" || skillsAt == "" || filepath.Dir(f.Folder) != filepath.Join(base, skillsAt)):
			w.keep = append(w.keep, f)
			continue
		}
		now, err := digestOf(base, inside)
		if fault, ok := errors.AsType[*Fault](err); ok && fault.Code == CodeExists && f.Folder != "" {
			// A call that was stopped can leave a folder where the skill had a file before, and the reverse.
			now, err = "", nil
		}
		if err != nil {
			return err
		}
		if now != "" {
			if !f.holds(now) {
				// After such a call the file can also have the name of the list in other letters.
				if f.Folder == "" || !slices.Contains(digests[strings.ToLower(f.Path)], now) {
					return changedFault(f.Path)
				}
				f.Before = now
			}
			w.present = append(w.present, f)
		}
		w.remove = append(w.remove, f)
	}
	return nil
}

func (w *writer) run(at func(string)) error {
	at("sweep")
	for _, f := range w.stale {
		if err := w.sweep(f.Path); err != nil {
			return err
		}
	}
	// The list names each temporary file before it is made, so the next call removes what this one leaves.
	before := slices.Concat(w.keep, w.remove, w.old, w.known)
	at("list")
	if err := writeList(w.state, slices.Concat(before, w.temporaries()), at); err != nil {
		return err
	}
	at("prepare")
	for i := range w.folders {
		if f := &w.folders[i]; !f.same() {
			if err := f.prepare(w.base, &w.made); err != nil {
				return err
			}
			at("prepared " + f.path)
		}
	}
	folder, err := descend(w.base, filepath.Dir(w.guide), &w.made)
	if err != nil {
		return err
	}
	defer folder.Close()
	if err := writeNew(folder, filepath.Base(w.temporary), w.text, 0o644); err != nil {
		return err
	}
	at("look")
	if err := w.guideUnchanged(); err != nil {
		return err
	}
	for i := range w.folders {
		if err := w.folders[i].unchanged(w.base, w.folders[i].path); err != nil {
			return err
		}
	}
	// From here on the list names every file that this command wrote or is about to write, with the old bytes and the
	// new ones. So a stop at any place leaves files that the next call knows as its own.
	entries := w.entries()
	if err := writeList(w.state, slices.Concat(w.keep, w.remove, w.withoutNew(entries), entries, w.temporaries()), at); err != nil {
		return err
	}
	w.committed = true
	at("remove")
	for _, f := range w.present {
		if err := removeFile(w.base, f); err != nil {
			return err
		}
	}
	at("put")
	for i := range w.folders {
		if f := &w.folders[i]; !f.same() {
			if err := f.put(w.base, at); err != nil {
				return err
			}
			at("put " + f.path)
		}
	}
	// The instructions come last, since they can speak of the skills.
	if err := w.guideUnchanged(); err != nil {
		return err
	}
	if err := folder.Rename(filepath.Base(w.temporary), filepath.Base(w.guide)); err != nil {
		return err
	}
	at("empty")
	for _, f := range w.remove {
		if f.Folder != "" {
			removeEmpty(w.base, filepath.Dir(f.Path), f.Folder)
		}
	}
	at("last")
	for i := range entries {
		entries[i].Before = ""
	}
	return writeList(w.state, slices.Concat(w.keep, entries), at)
}

// undo removes what the call made and did not put in its place.
func (w *writer) undo() {
	clean := w.sweep(filepath.Join(w.base, w.temporary)) == nil
	for _, f := range w.folders {
		clean = w.sweep(filepath.Join(w.base, f.beside(f.temporary))) == nil && clean
	}
	removeFolders(w.base, w.made)
	if _, err := os.Lstat(w.state); err == nil && clean && !w.committed {
		writeList(w.state, w.listed, func(string) {})
	}
}

// temporaries returns an entry for each name that the call uses until it is done.
func (w *writer) temporaries() []written {
	entry := func(name, folder string) written {
		return written{Path: filepath.Join(w.base, name), Profile: w.profile, Folder: folder, Temporary: true}
	}
	entries := []written{entry(w.temporary, "")}
	for _, f := range w.folders {
		if !f.same() {
			entries = append(entries, entry(f.beside(f.temporary), ""), entry(f.beside(f.aside), filepath.Join(w.base, f.path)))
		}
	}
	return entries
}

// entries returns an entry for each file of the plan.
func (w *writer) entries() []written {
	entries := []written{{Path: filepath.Join(w.base, w.guide), SHA256: digest(w.text), Before: w.have, Profile: w.profile}}
	for _, f := range w.folders {
		at := filepath.Join(w.base, f.path)
		for _, name := range slices.Sorted(maps.Keys(f.want)) {
			entries = append(entries, written{Path: filepath.Join(at, filepath.FromSlash(name)), SHA256: f.want[name].digest,
				Before: f.have[name].digest, Profile: w.profile, Folder: at})
		}
	}
	return entries
}

// withoutNew returns the old entries whose path is not one of the new ones.
func (w *writer) withoutNew(entries []written) []written {
	paths := map[string]bool{}
	for _, f := range entries {
		paths[f.Path] = true
	}
	return slices.DeleteFunc(slices.Clone(w.old), func(f written) bool { return paths[f.Path] })
}

func (w *writer) guideUnchanged() error {
	now, err := digestOf(w.base, w.guide)
	if err == nil && now != w.have {
		return changedFault(filepath.Join(w.base, w.guide))
	}
	return err
}

// sweep removes a temporary file or folder of this command.
func (w *writer) sweep(path string) error {
	inside, err := filepath.Rel(w.base, path)
	if err != nil {
		return err
	}
	folder, err := descend(w.base, filepath.Dir(inside), nil)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer folder.Close()
	return folder.RemoveAll(filepath.Base(inside))
}

// removeEmpty removes the folder at path and those above it up to top, as long as they are empty.
func removeEmpty(base, path, top string) {
	for {
		inside, err := filepath.Rel(top, path)
		if err != nil || !filepath.IsLocal(inside) {
			return
		}
		if inside, err = filepath.Rel(base, path); err != nil {
			return
		}
		if err := removeAt(base, inside); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return
		}
		path = filepath.Dir(path)
	}
}

// removeAt removes a file or an empty folder and follows no link.
func removeAt(base, inside string) error {
	folder, err := descend(base, filepath.Dir(inside), nil)
	if err != nil {
		return err
	}
	defer folder.Close()
	return folder.Remove(filepath.Base(inside))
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
	if _, err := io.Copy(hash, io.LimitReader(file, maxFile+1)); err != nil {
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
	if err != nil || now == "" {
		return err
	}
	if !f.holds(now) {
		return changedFault(f.Path)
	}
	return removeAt(base, inside)
}

// stopped turns a fault into another error, since files may be gone by now.
func stopped(err error) error {
	return fmt.Errorf("stopped before every new file was in its place; files of the profile before may be gone: %s", err)
}

// removeFolders removes the folders that a call made, the deepest first, if they are empty.
func removeFolders(base string, made []string) {
	for _, path := range slices.Backward(made) {
		if inside, err := filepath.Rel(base, path); err == nil {
			removeAt(base, inside)
		}
	}
}

// temporaryForm is the form of the names of temporaryName.
var temporaryForm = regexp.MustCompile(`^\.einherjar-[A-Z2-7]{26}$`)

// writeNew writes data to a new file in folder.
func writeNew(folder *os.Root, name string, data []byte, mode fs.FileMode) error {
	file, err := folder.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	if err = errors.Join(err, file.Sync(), file.Close()); err != nil {
		folder.Remove(name)
	}
	return err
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
		if f.Temporary && !temporaryForm.MatchString(filepath.Base(f.Path)) {
			return nil, &Fault{CodeList, state, fmt.Sprintf("the path %q is not one of a temporary file", f.Path)}
		}
	}
	return known, nil
}

func writeList(state string, files []written, at func(step string)) error {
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
	// The name is always the same, so that the next call removes what a killed one left. The lock keeps others out.
	name := filepath.Base(state)
	temporary := name + ".new"
	if err := folder.Remove(temporary); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := writeNew(folder, temporary, append(data, '\n'), 0o600); err != nil {
		return err
	}
	at("renames the list")
	return folder.Rename(temporary, name)
}

func replace(folder *os.Root, name string, data []byte, mode fs.FileMode) error {
	temporary := temporaryName()
	if err := writeNew(folder, temporary, data, mode); err != nil {
		return err
	}
	if err := folder.Rename(temporary, name); err != nil {
		folder.Remove(temporary)
		return err
	}
	return nil
}
