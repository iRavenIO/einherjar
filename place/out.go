package place

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	"github.com/iRavenIO/einherjar/profile"
)

// Out writes the text of the plan to instructions.md in folder and returns its path, with the command that starts
// the harness with it. The command is nil when nothing says how the harness takes a file of instructions.
//
// Out replaces a file of an earlier call, which begins with the header of a layer. Any other file is left alone, so the
// instructions of a layer, which cannot begin so, are never lost.
func Out(plan *Planned, folder string) (path string, command []string, err error) {
	path, command, err = out(plan, folder)
	return path, command, plain(err)
}

func out(plan *Planned, folder string) (path string, command []string, err error) {
	if len(plan.Skills) > 0 {
		return "", nil, &Fault{Code: CodeCannotApply, Path: folder,
			Message: "a file of instructions cannot carry the skills of the profile"}
	}
	if folder, err = filepath.Abs(folder); err != nil {
		return "", nil, err
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return "", nil, err
	}
	root, err := os.OpenRoot(folder)
	if err != nil {
		return "", nil, err
	}
	defer root.Close()
	path = filepath.Join(folder, profile.InstructionsFile)
	if err := isOurs(root, path); err != nil {
		return "", nil, err
	}
	if err := replace(root, profile.InstructionsFile, []byte(plan.Text), 0o644); err != nil {
		return "", nil, err
	}
	if len(plan.InstructionsArgs) == 0 {
		return path, nil, nil
	}
	command = append([]string{plan.Command}, plan.Args...)
	return path, append(command, fill(plan.InstructionsArgs, "{file}", path)...), nil
}

// header is the first line that the merge writes, with the empty line after it.
var header = regexp.MustCompile(`^===== (?:(?:base|profile) [a-z0-9]+(?:-[a-z0-9]+)*|person) =====\n\n`)

func isOurs(root *os.Root, path string) error {
	info, err := root.Lstat(profile.InstructionsFile)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return linkFault(path)
	}
	foreign := &Fault{CodeExists, path, "the file is not one that this command wrote"}
	if !info.Mode().IsRegular() {
		return foreign
	}
	file, err := root.Open(profile.InstructionsFile)
	if err != nil {
		return err
	}
	defer file.Close()
	begin, err := io.ReadAll(io.LimitReader(file, 128))
	if err != nil {
		return err
	}
	if !header.Match(begin) {
		return foreign
	}
	return nil
}
