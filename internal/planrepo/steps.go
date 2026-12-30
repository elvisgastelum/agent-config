package planrepo

import (
	"cmp"
	"context"
	"fmt"
	"slices"
)

// Other files of agi take part in a sync by registering a step, in an init function. The steps of a kind
// run in the order of their numbers, which are all here, and the first one that fails ends the sync.

// The order of the steps. A number is used once per kind.
const (
	OrderSecrets = 100 // before a commit: the secret scan
	OrderClaims  = 200 // after a fetch: which claims lost
	OrderPRDIDs  = 300 // after a fetch: PRD ids that two people took
)

// CommitFile is a file that a sync is about to commit. Path is a slash path in the plan repo. Data is
// exactly what the commit will hold; it is nil when the file is Deleted.
type CommitFile struct {
	Path    string
	Data    []byte
	Deleted bool
}

// BeforeCommitStep looks at the files of one commit, which are its changes and nothing else, before the
// commit is made. When it fails, nothing is committed, and so nothing of it can be pushed: the files stay
// as they are, and the next command tries again. It must not change files.
//
// It also sees the text that agi made by merging two versions of a file, and before a push everything that
// the push adds, so it runs more than once on most files.
type BeforeCommitStep func(ctx context.Context, c *Clone, files []CommitFile) error

// AfterFetchStep runs when the files of the clone hold the newest commit that was fetched, named commit,
// together with the changes of this machine; commit is "" while the remote has none. It runs after every
// fetch, and again before every push, so it must be quick and may find nothing new. It may write records
// and bodies, which the sync commits right after the last step. A step that wrote nothing calls Unchanged. When
// it fails nothing is pushed; what was fetched stays.
type AfterFetchStep func(ctx context.Context, c *Clone, commit string) error

// StepError is the failure of a step.
type StepError struct {
	Step string
	Err  error
}

func (e *StepError) Error() string { return e.Step + ": " + e.Err.Error() }
func (e *StepError) Unwrap() error { return e.Err }

type step[F any] struct {
	order int
	name  string
	run   F
}

var (
	beforeCommit []step[BeforeCommitStep]
	afterFetch   []step[AfterFetchStep]
)

// BeforeCommit registers a step that runs before every commit of a sync. name starts its errors.
func BeforeCommit(order int, name string, run BeforeCommitStep) {
	beforeCommit = addStep(beforeCommit, order, name, run)
}

// AfterFetch registers a step that runs after every fetch of a sync. name starts its errors.
func AfterFetch(order int, name string, run AfterFetchStep) {
	afterFetch = addStep(afterFetch, order, name, run)
}

func addStep[F any](steps []step[F], order int, name string, run F) []step[F] {
	for _, s := range steps {
		if s.order == order || s.name == name {
			panic(fmt.Sprintf("planrepo: the steps %s and %s of a sync have the same order or name", s.name, name))
		}
	}
	steps = append(slices.Clone(steps), step[F]{order, name, run})
	slices.SortFunc(steps, func(a, b step[F]) int { return cmp.Compare(a.order, b.order) })
	return steps
}

func (c *Clone) runBeforeCommit(ctx context.Context, files []CommitFile) error {
	for _, s := range beforeCommit {
		if err := s.run(ctx, c, files); err != nil {
			return &StepError{s.name, err}
		}
	}
	return nil
}

// runAfterFetch runs the after-fetch steps. wrote is false when every one of them said that it changed nothing.
func (c *Clone) runAfterFetch(ctx context.Context, commit string) (wrote bool, err error) {
	for _, s := range afterFetch {
		c.unchanged = false
		if err := s.run(ctx, c, commit); err != nil {
			return true, &StepError{s.name, err}
		}
		wrote = wrote || !c.unchanged
	}
	return wrote, nil
}

// Unchanged is called by an after-fetch step that wrote nothing. It saves every command the git processes that
// look for something to commit.
func (c *Clone) Unchanged() { c.unchanged = true }

// Say shows text to the user after the command, as a warning. When agi is stopped before that, the next command
// shows it, so a step says what it is going to do before it does it. Outside of a sync it does nothing.
func (c *Clone) Say(text string) error {
	if c.note == nil {
		return nil
	}
	return c.note(text)
}
