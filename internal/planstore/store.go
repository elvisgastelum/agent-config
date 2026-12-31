package planstore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/gitroot"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// Store is where the plans of a checkout are: in .plans of the checkout, and in the managed clone of
// the plan repo when the committed settings of the checkout name one. A connected repo keeps the plans
// it has in .plans, and they work as before; new plans start in the plan repo.
type Store struct {
	Info gitroot.Info
	Repo *planrepo.Clone // nil when the checkout names no plan repo
	// Settings are those of the plan repo, zero without one. Notice, when not empty, must be shown to
	// the user (see planrepo.Load).
	Settings planrepo.Settings
	Notice   string

	origin Origin
}

// OpenStore finds the Store of the checkout that dir is in. dataDir is paths.DataDir. It fails when
// the checkout names a plan repo that this machine has no clone of or that this agi may not use.
func OpenStore(ctx context.Context, dataDir, dir string) (Store, error) {
	info, err := gitroot.Resolve(dir)
	if err != nil {
		if errors.Is(err, gitroot.ErrNotInRepo) || errors.Is(err, gitroot.ErrNoWorkTree) {
			err = &NotInRepoError{Dir: dir, Err: err}
		}
		return Store{Info: info}, err
	}
	s := Store{Info: info}
	if err := NotManaged(dataDir, info.Root); err != nil {
		return s, err
	}
	if s.Repo, err = planrepo.Find(dataDir, info.Root); err != nil || s.Repo == nil {
		return s, err
	}
	_, leave, err := s.Repo.Enter(ctx)
	if err != nil {
		return s, err
	}
	defer leave()
	if s.Settings, s.Notice, err = planrepo.Load(s.Repo.Root); err != nil {
		return s, err
	}
	s.origin, err = OriginOf(ctx, info.Root)
	return s, err
}

// NotManaged fails when the checkout at root is agi's clone of a plan repo, which is no place to run agi in.
func NotManaged(dataDir, root string) error {
	if _, inside := relInside(planrepo.ReposDir(dataDir), root); inside {
		return fmt.Errorf("%s is the clone of a plan repo that agi manages; run agi from a repository that is connected to the plan repo, or pass --project <dir>", root)
	}
	return nil
}

// Plans lists the plans of the checkout, newest month first, then by slug. When the plan repo and
// .plans hold a plan with the same id, the one in the plan repo is listed and hidden names the id.
func (s Store) Plans(ctx context.Context) (plans []Plan, hidden []string, err error) {
	plans, _, hidden, err = s.list(ctx)
	return plans, hidden, err
}

// list is Plans plus the orphan caches of the checkout (see listPlans).
func (s Store) list(ctx context.Context) (plans, orphans []Plan, hidden []string, err error) {
	local, orphans, err := listPlans(s.Info)
	if err != nil || s.Repo == nil {
		return local, orphans, nil, err
	}
	plans, err = s.repoPlans(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	taken := map[string]bool{}
	for _, p := range plans {
		taken[p.ID] = true
	}
	for _, p := range local {
		if taken[p.ID] {
			hidden = append(hidden, p.ID)
			continue
		}
		p.others = s.Repo.Plans
		plans = append(plans, p)
	}
	sort.SliceStable(plans, func(i, j int) bool { return planLess(plans[i], plans[j]) })
	return plans, orphans, hidden, nil
}

func (s Store) repoPlans(ctx context.Context) ([]Plan, error) {
	_, leave, err := s.Repo.Enter(ctx)
	if err != nil {
		return nil, err
	}
	defer leave()
	ids, err := scanDir(s.Repo.Plans, PlanJSON)
	if err != nil {
		return nil, err
	}
	plans := make([]Plan, 0, len(ids))
	for _, id := range ids {
		plans = append(plans, s.repoPlan(id[0], id[1]))
	}
	return plans, nil
}

// repoPlan is the plan <month>/<slug> of the plan repo.
func (s Store) repoPlan(month, slug string) Plan {
	return Plan{
		ID: month + "/" + slug, Month: month, Slug: slug, Format: FormatText,
		Dir:  filepath.Join(s.Repo.Plans, month, slug),
		DB:   filepath.Join(s.Repo.Engines, month, slug, content.PlanDB),
		Repo: s.Repo, FieldEvents: true, Origin: s.origin,
		others: filepath.Join(s.Info.Root, content.PlansDir),
	}
}

// Find is Resolve for a Store: it resolves name among Plans.
func (s Store) Find(ctx context.Context, name string) (p Plan, hidden []string, err error) {
	if err := ValidateName(name); err != nil {
		return Plan{}, nil, err
	}
	plans, orphans, hidden, err := s.list(ctx)
	if err != nil {
		return Plan{}, nil, err
	}
	p, err = pickPlan(s.Info, plans, orphans, name)
	var unknown *UnknownError
	if s.Repo != nil && errors.As(err, &unknown) {
		unknown.Repo = s.Repo.Key
	}
	return p, hidden, err
}

// New is NewPlan for a Store: the plan starts in the plan repo when there is one.
func (s Store) New(ctx context.Context, o NewOptions) (NewReport, error) {
	if s.Repo == nil {
		return NewPlan(ctx, s.Info, o)
	}
	if err := validateNew(o); err != nil {
		return NewReport{}, err
	}
	if _, err := s.origin.clean(); err != nil {
		return NewReport{}, err
	}
	ctx, leave, err := s.Repo.Enter(ctx)
	if err != nil {
		return NewReport{}, err
	}
	defer leave()
	plans, orphans, _, err := s.list(ctx)
	if err != nil {
		return NewReport{}, err
	}
	for _, p := range append(plans, orphans...) {
		if p.Slug == o.Name {
			return NewReport{}, &ExistsError{Name: o.Name, ID: p.ID, Repo: p.Repo}
		}
	}
	p := s.repoPlan(o.Now.Format("01-2006"), o.Name)
	// An engine that is still there holds the events of another plan with this id.
	for _, dir := range []string{p.Dir, filepath.Dir(p.DB)} {
		if _, err := os.Lstat(dir); err == nil {
			return NewReport{}, &ExistsError{Name: o.Name, ID: p.ID, Repo: s.Repo}
		}
	}
	if o.Prefix, err = newPrefix(ctx, o, append(plans, orphans...)); err != nil {
		return NewReport{}, err
	}
	files, err := renderNew(ctx, o)
	if err != nil {
		return NewReport{}, err
	}
	if _, err := createPlanDir(s.Repo.Plans, p, files); err != nil {
		return NewReport{}, err
	}
	rep := NewReport{Plan: p, Prefix: o.Prefix}
	oldest, _, _ := strings.Cut(s.Settings.MinAgiVersion, "-") // a pre-release of readableSince can read it
	if met, _ := version.MeetsMinimum(oldest, readableSince); !met {
		rep.Hint = fmt.Sprintf("the plan repo %s lets in agi %s, but agi before %s cannot read this plan; raise minAgiVersion in %s to %s when every machine has it",
			s.Repo.Key, oldest, readableSince, planrepo.SettingsFile, readableSince)
	}
	return rep, nil
}

// Summaries is Summaries for a Store.
func (s Store) Summaries(ctx context.Context) ([]Summary, error) {
	plans, _, err := s.Plans(ctx)
	if err != nil {
		return nil, err
	}
	return summarize(ctx, s.Info, plans), nil
}

// enter lets agi into the folder of the plan: for a plan of a plan repo it takes the lock of the clone
// and checks that this agi may use it (planrepo.Clone.Enter). Every function that reads or writes the
// files or the engine of a plan calls it first.
func (p Plan) enter(ctx context.Context) (context.Context, func(), error) {
	if p.Repo == nil {
		return ctx, func() {}, nil
	}
	return p.Repo.Enter(ctx)
}

// jsonDir is the folder of the JSON plan for the checkout at root: also for a SQLite plan, whose Dir is
// the folder of its store.
func (p Plan) jsonDir(root string) string {
	if p.Repo != nil {
		return p.Dir
	}
	return filepath.Join(root, content.PlansDir, filepath.FromSlash(p.ID))
}

// ExportPath is where an export goes when the user names no file. For a plan of a plan repo it is
// beside the engine: in the clone it would be a file that git does not know.
func (p Plan) ExportPath() string {
	if p.Repo != nil {
		return filepath.Join(filepath.Dir(p.DB), ExportFile)
	}
	return filepath.Join(p.Dir, ExportFile)
}

// errInRepo refuses what works only on a plan of the code repo.
func (p Plan) errInRepo(why string) error {
	return fmt.Errorf("plan %s is in the plan repo %s: %s", p.ID, p.Repo.Key, why)
}
