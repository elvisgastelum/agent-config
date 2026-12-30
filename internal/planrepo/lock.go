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
	Err    error // the error of the context when its deadline ended the wait
}

func (e *BusyError) Unwrap() error { return e.Err }

func (e *BusyError) Error() string {
	return fmt.Sprintf("another agi has been working in the plan repo %s for %s; nothing was changed, so wait for it to end and run the command again", e.Key, e.Waited)
}

// lockKey is the context key of one lock file, whose value is a *hold.
type lockKey struct{ file string }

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
	return c.take(ctx, lockFile, lockWait)
}

// lockNetwork takes the lock under which agi reaches the remote. It is apart from the lock of the clone, so
// that commands can use the files while another agi waits for a server. Whoever needs both takes this one
// first; the other way round two processes could wait for each other, so that is an error.
func (c *Clone) lockNetwork(ctx context.Context) (held context.Context, unlock func(), err error) {
	if !c.holds(ctx, networkFile) && c.holds(ctx, lockFile) {
		return nil, nil, errors.New("planrepo: the remote must not be reached while the lock of the clone is held")
	}
	return c.take(ctx, networkFile, lockWait)
}

func (c *Clone) holds(ctx context.Context, name string) bool {
	h, ok := ctx.Value(lockKey{filepath.Join(c.Home, name)}).(*hold)
	return ok && !h.released.Load()
}

func (c *Clone) take(ctx context.Context, name string, atMost time.Duration) (held context.Context, unlock func(), err error) {
	if c.holds(ctx, name) {
		return ctx, func() {}, nil
	}
	file := filepath.Join(c.Home, name)
	release, err := c.wait(ctx, file, atMost)
	if err != nil {
		return nil, nil, err
	}
	h := &hold{}
	return context.WithValue(ctx, lockKey{file}, h), func() {
		if !h.released.Swap(true) {
			release()
		}
	}, nil
}

func (c *Clone) wait(ctx context.Context, file string, atMost time.Duration) (release func(), err error) {
	began := time.Now()
	deadline := began.Add(atMost)
	for {
		if err := ctx.Err(); errors.Is(err, context.DeadlineExceeded) && time.Since(began) > lockPoll {
			return nil, &BusyError{Key: c.Key, Waited: time.Since(began).Round(100 * time.Millisecond), Err: err} // it was this wait that took too long
		} else if err != nil {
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
			return nil, &BusyError{Key: c.Key, Waited: atMost}
		}
		select {
		case <-ctx.Done():
		case <-time.After(lockPoll):
		}
	}
}
