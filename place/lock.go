//go:build linux || darwin

package place

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// lockWait is how long a call waits for another one that writes with the same list.
var lockWait = 10 * time.Second

// lock keeps every other call out that uses the same list, until free. The lock is the one of the system on the file, not
// the file itself: the file stays, and the system frees the lock when the process ends in any way.
func lock(state string) (free func(), err error) {
	if err := os.MkdirAll(filepath.Dir(state), 0o700); err != nil {
		return nil, err
	}
	path := state + ".lock"
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	for end := time.Now().Add(lockWait); ; time.Sleep(20 * time.Millisecond) {
		err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		switch {
		case err == nil:
			return func() { file.Close() }, nil
		case errors.Is(err, syscall.EINTR):
		case !errors.Is(err, syscall.EWOULDBLOCK):
			file.Close()
			return nil, &os.PathError{Op: "lock", Path: path, Err: err}
		case time.Now().After(end):
			file.Close()
			return nil, &Fault{CodeInUse, path, fmt.Sprintf(
				"another call still writes with this list, after a wait of %s; nothing was written, so try again", lockWait)}
		}
	}
}
