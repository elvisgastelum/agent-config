// Package private makes folders that only their owner can open, and locks files between processes.
package private

import (
	"errors"
	"time"
)

// ErrLocked is returned by Lock while another holder has the lock.
var ErrLocked = errors.New("locked by another process")

// LockWithin is Lock that waits up to atMost for the other holder before it fails with ErrLocked.
func LockWithin(path string, atMost time.Duration) (release func(), err error) {
	deadline := time.Now().Add(atMost)
	for {
		release, err := Lock(path)
		if !errors.Is(err, ErrLocked) || !time.Now().Before(deadline) {
			return release, err
		}
		time.Sleep(20 * time.Millisecond)
	}
}
