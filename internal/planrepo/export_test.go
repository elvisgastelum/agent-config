package planrepo

import (
	"context"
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

// QuietEnv is quietEnv.
func (c *Clone) QuietEnv(ctx context.Context, environ []string) ([]string, error) {
	return c.quietEnv(ctx, environ)
}

// InsteadOf is insteadOf.
var InsteadOf = insteadOf

// ReadRefs is readRefs.
func (c *Clone) ReadRefs() (map[string]string, bool) { return c.readRefs() }

// SetTreeLimits changes how many files and folders, and bytes, a commit can have, for one test.
func SetTreeLimits(t *testing.T, names int, size int64) {
	oldNames, oldSize := maxTreeNames, maxTreeSize
	maxTreeNames, maxTreeSize = names, size
	t.Cleanup(func() { maxTreeNames, maxTreeSize = oldNames, oldSize })
}
