//go:build !windows

package selfupdate

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// mkdirPrivate creates a folder that only its owner can open.
func mkdirPrivate(dir string) error { return os.Mkdir(dir, 0o700) }

// lockFile takes an exclusive lock on path without waiting. The system drops it when agi ends, so a
// crash leaves none behind.
func lockFile(path string) (release func(), err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errUpdateRunning
		}
		return nil, fmt.Errorf("could not lock %s: %w", path, err)
	}
	return func() { _ = f.Close() }, nil
}
