package planrepo

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/elvisgastelum/agent-config/internal/private"
)

// lockWait is how long Lock waits for another agi, and lockPoll how often it looks. Tests change them.
var (
	lockWait = 30 * time.Second
	lockPoll = 20 * time.Millisecond
)

// BusyError means that another agi held the lock of a plan repo for as long as this one waits.
type BusyError struct {
	Key    string
	Waited time.Duration
}

func (e *BusyError) Error() string {
	return fmt.Sprintf("another agi has been working in the plan repo %s for %s; nothing was changed, so wait for it to end and run the command again", e.Key, e.Waited)
}

// lockKey is the context key of the lock on the clone in home, whose value is a *hold.
type lockKey struct{ home string }

type hold struct{ released atomic.Bool }

// Lock takes the one lock of the clone, which covers everything in it: records, pages and what git does
// there. It works between processes, and waits up to lockWait before it fails with a *BusyError. Home
// must exist (see Prepare); the clone need not.
//
// Whatever runs with the context it returns holds the lock already: Lock and Enter then return at
// once, so a command can hold the lock over several steps that each take it. unlock releases it, once,
// and does nothing for such an inner call. Work that must exclude each other in one process, such as
// two goroutines, must not share that context.
func (c *Clone) Lock(ctx context.Context) (held context.Context, unlock func(), err error) {
	key := lockKey{c.Home}
	if h, ok := ctx.Value(key).(*hold); ok && !h.released.Load() {
		return ctx, func() {}, nil
	}
	release, err := c.wait(ctx)
	if err != nil {
		return nil, nil, err
	}
	h := &hold{}
	return context.WithValue(ctx, key, h), func() {
		if !h.released.Swap(true) {
			release()
		}
	}, nil
}

func (c *Clone) wait(ctx context.Context) (release func(), err error) {
	file := filepath.Join(c.Home, lockFile)
	deadline := time.Now().Add(lockWait)
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		release, err := private.Lock(file)
		if err == nil {
			return release, nil
		}
		if !errors.Is(err, private.ErrLocked) {
			return nil, fmt.Errorf("plan repo %s: %w", c.Key, err)
		}
		if !time.Now().Before(deadline) {
			return nil, &BusyError{Key: c.Key, Waited: lockWait}
		}
		select {
		case <-ctx.Done():
		case <-time.After(lockPoll):
		}
	}
}
