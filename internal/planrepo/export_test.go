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

// SetGitWait changes how long a stopped git may take, for one test.
func SetGitWait(t *testing.T, d time.Duration) {
	old := gitWait
	gitWait = d
	t.Cleanup(func() { gitWait = old })
}

// Locate is locate.
var Locate = locate
