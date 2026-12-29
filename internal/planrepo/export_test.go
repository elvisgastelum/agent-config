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

// SetAt calls f at the points of a sync, for one test.
func SetAt(t *testing.T, f func(point, file string) error) {
	old := at
	at = f
	t.Cleanup(func() { at = old })
}

// OnlySteps removes every registered step and lets the test register others.
func OnlySteps(t *testing.T) {
	before, after := beforeCommit, afterFetch
	beforeCommit, afterFetch = nil, nil
	t.Cleanup(func() { beforeCommit, afterFetch = before, after })
}

// QuietEnv is quietEnv.
func (c *Clone) QuietEnv(ctx context.Context, environ []string) ([]string, error) {
	return c.quietEnv(ctx, environ)
}

// InsteadOf is insteadOf.
var InsteadOf = insteadOf

// PushTries is pushTries.
const PushTries = pushTries

// OnlySSH undoes AllowFileRemotes until the test ends.
func OnlySSH(t *testing.T) {
	old := fileRemotes
	fileRemotes = false
	t.Cleanup(func() { fileRemotes = old })
}
