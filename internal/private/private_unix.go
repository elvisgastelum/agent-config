//go:build !windows

package private

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// Mkdir creates a folder that only its owner can open.
func Mkdir(dir string) error { return os.Mkdir(dir, 0o700) }

// Lock takes an exclusive lock on the file path, which it creates when missing, without waiting. It fails with
// ErrLocked while another holder has it, also one in this process. The system drops it when agi ends, so a
// crash leaves none behind.
func Lock(path string) (release func(), err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrLocked
		}
		return nil, fmt.Errorf("could not lock %s: %w", path, err)
	}
	return func() { _ = f.Close() }, nil
}
