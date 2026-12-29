// Package private makes folders that only their owner can open, and locks files between processes.
package private

import "errors"

// ErrLocked is returned by Lock while another holder has the lock.
var ErrLocked = errors.New("locked by another process")
