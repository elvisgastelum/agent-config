package planrepo

import (
	"testing"
	"time"
)

// SetLockWait changes how long Lock waits, for one test.
func SetLockWait(t *testing.T, d time.Duration) {
	old := lockWait
	lockWait = d
	t.Cleanup(func() { lockWait = old })
}

// Locate is locate.
var Locate = locate
