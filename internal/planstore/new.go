package planstore

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/gitroot"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/private"
)

// PlanKinds are the values of plan.kind (the planning schema's CHECK).
var PlanKinds = []string{"fix", "ticket", "feat", "epic", "project"}

// PlanTrackers are the values of plan.tracker.
var PlanTrackers = []string{"store", "kaneo"}

// ErrInvalidNew means a kind, name, request or tracker given to NewPlan is refused.
var ErrInvalidNew = errors.New("invalid new plan")

// maxNameLen is the longest plan name NewPlan accepts, in bytes.
const maxNameLen = 64

var newNamePattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// NewOptions describes the plan NewPlan starts.
type NewOptions struct {
	Kind    string // one of PlanKinds
	Name    string // kebab-case slug of the plan directory
	Request string // the user's request, stored as given
	Tracker string // one of PlanTrackers
	Prefix  string // the letters of its ids; "" to make them from the name
	// Now picks the month directory as given (callers pass local time); created_at is Now.UTC().
	Now time.Time
}

// NewReport is what NewPlan created.
type NewReport struct {
	Plan      Plan // the new plan: FormatText, Dir in the current checkout
	Prefix    string
	Gitignore bool   // EnsureGitignore wrote .plans/.gitignore
	Hint      string // what the team should do about the plan, "" for nothing
}

// ExistsError means a plan with that name exists already.
type ExistsError struct {
	Name string
	ID   string
	Repo *planrepo.Clone // where the plan is, nil for the .plans of the code repo
}

// Error names the plan in the way and asks for another name.
func (e *ExistsError) Error() string {
	if e.Repo != nil {
		return fmt.Sprintf("plan %q already exists: %s in the plan repo %s; pick another name", e.Name, e.ID, e.Repo.Key)
	}
	return fmt.Sprintf("plan %q already exists: %s/%s; pick another name", e.Name, content.PlansDir, e.ID)
}

// NewPlan starts a JSON plan: it writes <Root>/.plans/<MM-yyyy>/<name>/plan.json and the engine of
// the plan, and makes sure .plans/.gitignore holds GitignoreLines. It touches nothing when an option
// is invalid, and makes no plan when the name is taken. On any failure after the plan directory is
// made it removes that directory, and the month directory when NewPlan created it and it is empty.
func NewPlan(ctx context.Context, info gitroot.Info, o NewOptions) (NewReport, error) {
	if err := validateNew(o); err != nil {
		return NewReport{}, err
	}
	// prefix is the letters of the new plan. It refuses a name or letters that another plan has.
	prefix := func() (string, error) {
		plans, orphans, err := listPlans(info)
		if err != nil {
			return "", err
		}
		for _, p := range append(plans, orphans...) {
			if p.Slug == o.Name {
				return "", &ExistsError{Name: o.Name, ID: p.ID}
			}
		}
		return newPrefix(ctx, o, append(plans, orphans...))
	}
	if _, err := prefix(); err != nil { // before the lock, which leaves a file
		return NewReport{}, err
	}
	unlock, err := lockNew(filepath.Join(info.MainCheckout, content.PlansDir))
	if err != nil {
		return NewReport{}, err
	}
	defer unlock()
	if o.Prefix, err = prefix(); err != nil {
		return NewReport{}, err
	}
	month := o.Now.Format("01-2006")
	id := month + "/" + o.Name
	planDir := filepath.Join(info.Root, content.PlansDir, month, o.Name)
	for _, dir := range []string{planDir, filepath.Join(info.MainCheckout, content.PlansDir, month, o.Name)} {
		if _, err := os.Lstat(dir); err == nil {
			return NewReport{}, &ExistsError{Name: o.Name, ID: id}
		}
	}

	files, err := renderNew(ctx, o)
	if err != nil {
		return NewReport{}, err
	}

	plansDir := filepath.Join(info.Root, content.PlansDir)
	p := Plan{ID: id, Month: month, Slug: o.Name, Format: FormatText, Dir: planDir,
		DB: filepath.Join(info.MainCheckout, content.PlansDir, month, o.Name, content.PlanDB)}
	undo, err := createPlanDir(plansDir, p, files)
	if err != nil {
		return NewReport{}, err
	}
	wrote, err := EnsureGitignore(plansDir)
	if err != nil {
		undo()
		return NewReport{}, err
	}
	// Other checkouts see the plan, and that its letters are taken, by its engine. The first query makes it too, so a main
	// checkout that cannot be written does not stop a new plan.
	_, _ = Query(ctx, p, "SELECT 1", Options{})
	return NewReport{Plan: p, Prefix: o.Prefix, Gitignore: wrote}, nil
}

// lockWait is how long lockNew waits for the other agi, each of which may need some seconds on a slow disk. The system
// frees the lock of one that ended.
const lockWait = time.Minute

// newLock is the file in the .plans of the main checkout that lockNew locks. It stays there, and .gitignore has its name.
const newLock = "new.sqlite.lock"

// lockNew keeps two agi from making a plan in one repository at the same time, for they would choose the same letters.
// Where no file can be locked, the plan is made without it.
func lockNew(plans string) (release func(), err error) {
	if err := os.MkdirAll(plans, 0o755); err != nil {
		return func() {}, nil
	}
	release, err = private.LockWithin(filepath.Join(plans, newLock), lockWait)
	switch {
	case errors.Is(err, private.ErrLocked):
		return nil, errors.New("another agi has been making a plan for a minute; run the command again")
	case err != nil:
		return func() {}, nil
	}
	return release, nil
}

// createPlanDir makes the folder of the new plan p under plansDir and writes its record files. undo
// removes it again, and the month and plans folders when this call created them and they are empty;
// a failure undoes itself.
func createPlanDir(plansDir string, p Plan, files map[string][]byte) (undo func(), err error) {
	month, planDir := p.Month, p.Dir
	if p.Repo != nil {
		if err := p.Repo.CheckWrite(planDir, files, nil); err != nil {
			return nil, err
		}
	}
	monthDir := filepath.Join(plansDir, month)
	_, plansErr := os.Lstat(plansDir)
	madePlans := errors.Is(plansErr, fs.ErrNotExist)
	_, monthErr := os.Lstat(monthDir)
	madeMonth := errors.Is(monthErr, fs.ErrNotExist)
	// undoDirs undoes the month and .plans directories only when this call created them; Remove leaves a non-empty one alone.
	undoDirs := func() {
		if madeMonth {
			_ = os.Remove(monthDir)
		}
		if madePlans {
			_ = os.Remove(plansDir)
		}
	}
	if err := os.MkdirAll(monthDir, 0o755); err != nil {
		return nil, fmt.Errorf("planstore: create %s: %w", month, err)
	}
	if err := os.Mkdir(planDir, 0o755); err != nil {
		undoDirs()
		if errors.Is(err, fs.ErrExist) {
			return nil, &ExistsError{Name: p.Slug, ID: p.ID, Repo: p.Repo}
		}
		return nil, fmt.Errorf("planstore: create %s: %w", planDir, err)
	}
	undo = func() {
		_ = os.RemoveAll(planDir)
		undoDirs()
	}
	if _, _, err := writeRecordFiles(planDir, files); err != nil {
		undo()
		return nil, err
	}
	return undo, nil
}

// validateNew refuses a kind, name, request, tracker or prefix NewPlan does not accept.
func validateNew(o NewOptions) error {
	if !contains(PlanKinds, o.Kind) {
		return fmt.Errorf("%w: kind %q is not one of %s", ErrInvalidNew, o.Kind, strings.Join(PlanKinds, ", "))
	}
	if !newNamePattern.MatchString(o.Name) || len(o.Name) > maxNameLen {
		return fmt.Errorf("%w: name %q must be lowercase kebab-case of at most %d bytes; use a short kebab-case name such as team-sync",
			ErrInvalidNew, o.Name, maxNameLen)
	}
	if isDeviceName(o.Name) {
		return fmt.Errorf("%w: name %q is reserved on Windows", ErrInvalidNew, o.Name)
	}
	if strings.TrimSpace(o.Request) == "" {
		return fmt.Errorf("%w: the request is empty; say what the plan is for", ErrInvalidNew)
	}
	if !contains(PlanTrackers, o.Tracker) {
		return fmt.Errorf("%w: tracker %q is not one of %s", ErrInvalidNew, o.Tracker, strings.Join(PlanTrackers, ", "))
	}
	if o.Prefix == "" {
		return nil
	}
	_, err := cleanPrefix(o.Prefix)
	return err
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// renderNew renders the new plan's record files through the exporter, so their bytes match
// export and import exactly.
func renderNew(ctx context.Context, o NewOptions) (map[string][]byte, error) {
	tmp, err := os.MkdirTemp("", "agi-plan-new-")
	if err != nil {
		return nil, fmt.Errorf("planstore: new plan: %w", err)
	}
	defer os.RemoveAll(tmp)
	db, err := Open(filepath.Join(tmp, "new.sqlite"))
	if err != nil {
		return nil, err
	}
	// Closed before RemoveAll runs (Windows cannot delete an open file).
	defer db.Close()
	if err := Apply(ctx, db); err != nil {
		return nil, err
	}
	if err := setReadable(ctx, db, true); err != nil {
		return nil, err
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO plan (id, title, kind, request, tracker, prefix, created_at) VALUES (1, ?, ?, ?, ?, ?, ?)`,
		o.Name, o.Kind, o.Request, o.Tracker, o.Prefix, o.Now.UTC().Format("2006-01-02 15:04:05")); err != nil {
		return nil, fmt.Errorf("planstore: new plan: %w", err)
	}
	files, _, err := renderRecords(ctx, db)
	return files, err
}
