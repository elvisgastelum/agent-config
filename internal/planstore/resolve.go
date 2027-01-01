package planstore

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/gitroot"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

// PlanJSON is the file name of a JSON ("text") plan inside its plan directory.
const PlanJSON = "plan.json"

// Format is how a plan is stored.
type Format string

const (
	// FormatText is a JSON plan (plan.json); its plan.sqlite is only a cache.
	FormatText Format = "text"
	// FormatSQLite is a plan whose store is plan.sqlite.
	FormatSQLite Format = "sqlite"
)

// Plan is one resolved plan directory.
type Plan struct {
	ID     string // "<MM-yyyy>/<slug>", always forward slashes
	Month  string
	Slug   string
	Format Format
	Dir    string // plan directory: text -> <Root>/.plans/<id>; sqlite -> where its plan.sqlite is
	DB     string // <MainCheckout>/.plans/<id>/plan.sqlite, or a worktree's legacy store; may not exist yet for a text plan
	// Engine is where the engine of the plan belongs once it is a JSON plan: set only for a
	// legacy SQLite store found in a linked worktree's own .plans (DB) rather than the main
	// checkout's, so ImportPlan moves it to <MainCheckout>/.plans/<id>/plan.sqlite.
	Engine string
	// FieldEvents makes every change of a JSON plan an event: a changed field (Kind.Mutable) and a
	// deleted record (a tombstone) each write an event file, and no record file is changed or
	// removed once it exists. Reading never needs it. agi v0.36.0 and older cannot read such
	// events, so only a Store sets it, for the plans of a plan repo, whose settings name a minimum version.
	FieldEvents bool
	// Origin is who writes to the plan and from where. With FieldEvents every new event and decision
	// records it, and a write without a valid Origin.Actor is refused. See OriginOf.
	Origin Origin
	// Repo is the managed clone that holds the plan, nil for a plan in a code repo's .plans. Only a
	// Store sets it, together with FieldEvents.
	Repo *planrepo.Clone
	// others is the folder of the other plans that a Store knows, whose readable ids are not made again here: .plans
	// for a plan of the plan repo and the other way round. "" without one.
	others string
}

// ErrInvalidName means the --plan value is refused.
var ErrInvalidName = errors.New("invalid plan name")

// NotInRepoError means the directory is not inside a git work tree.
type NotInRepoError struct {
	Dir string
	Err error
}

// Error tells the user how to point agi at a project.
func (e *NotInRepoError) Error() string {
	if errors.Is(e.Err, gitroot.ErrNoWorkTree) {
		return fmt.Sprintf("%s is in a git repository with no working tree; run agi from a checkout or pass --project <dir>", e.Dir)
	}
	return fmt.Sprintf("%s is not inside a git repository; run agi from a checkout or pass --project <dir>", e.Dir)
}

// Unwrap returns the underlying gitroot error.
func (e *NotInRepoError) Unwrap() error { return e.Err }

// AmbiguousError means a plan name matches more than one plan.
type AmbiguousError struct {
	Name       string
	Candidates []string
}

// Error lists the plan IDs to choose from.
func (e *AmbiguousError) Error() string {
	return fmt.Sprintf("plan %q is ambiguous; use one of: %s", e.Name, strings.Join(e.Candidates, ", "))
}

// UnknownError means a plan name matches no plan.
type UnknownError struct {
	Name  string
	Plans []string
	Repo  string // the plan repo that was searched too, "" without one
}

// Error lists the plan IDs that exist.
func (e *UnknownError) Error() string {
	if len(e.Plans) == 0 && e.Repo != "" {
		return fmt.Sprintf("no plan %q; no plans in the plan repo %s or under %s", e.Name, e.Repo, content.PlansDir)
	}
	if len(e.Plans) == 0 {
		return fmt.Sprintf("no plan %q; no plans under %s", e.Name, content.PlansDir)
	}
	return fmt.Sprintf("no plan %q; plans: %s", e.Name, strings.Join(e.Plans, ", "))
}

// ValidateName refuses a --plan value that is not "<slug>" or "<month>/<slug>".
func ValidateName(name string) error {
	bad := func(why string) error { return fmt.Errorf("%w: %q %s", ErrInvalidName, name, why) }
	if name == "" {
		return bad("is empty")
	}
	if strings.ContainsAny(name, "\x00\\:") {
		return bad("contains NUL, a backslash or a colon")
	}
	if strings.HasPrefix(name, "/") || filepath.IsAbs(name) {
		return bad("is an absolute path")
	}
	parts := strings.Split(name, "/")
	if len(parts) > 2 {
		return bad("has more than two segments")
	}
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			return bad("has an empty, . or .. segment")
		}
	}
	return nil
}

// Resolve resolves name to one plan for the checkout that contains dir.
func Resolve(dir, name string) (Plan, error) { return ResolveWith(nil, dir, name) }

// ResolveWith is Resolve with an injected git runner (nil runs git).
func ResolveWith(run gitroot.Runner, dir, name string) (Plan, error) {
	if err := ValidateName(name); err != nil {
		return Plan{}, err
	}
	info, err := gitroot.ResolveWith(run, dir)
	if err != nil {
		if errors.Is(err, gitroot.ErrNotInRepo) || errors.Is(err, gitroot.ErrNoWorkTree) {
			return Plan{}, &NotInRepoError{Dir: dir, Err: err}
		}
		return Plan{}, fmt.Errorf("resolve plan %q: %w", name, err)
	}
	plans, orphans, err := listPlans(info)
	if err != nil {
		return Plan{}, err
	}
	return pickPlan(info, plans, orphans, name)
}

// pickPlan is the one plan of plans that name refers to. orphans only explain why there is none.
func pickPlan(info gitroot.Info, plans, orphans []Plan, name string) (Plan, error) {
	found := matchPlans(plans, name)
	switch len(found) {
	case 0:
		switch cached := matchPlans(orphans, name); len(cached) {
		case 0:
		case 1:
			p := cached[0]
			runFrom := ""
			if info.MainCheckout != info.Root {
				st, err := os.Lstat(filepath.Join(info.MainCheckout, content.PlansDir, p.Month, p.Slug, PlanJSON))
				if err == nil && st.Mode().IsRegular() {
					runFrom = info.MainCheckout
				}
			}
			return Plan{}, &CacheWithoutPlanError{ID: p.ID, Cache: p.DB, Checkout: info.Root, RunFrom: runFrom}
		default:
			return Plan{}, &AmbiguousError{Name: name, Candidates: planIDs(cached)}
		}
		return Plan{}, &UnknownError{Name: name, Plans: planIDs(plans)}
	case 1:
		return found[0], nil
	}
	return Plan{}, &AmbiguousError{Name: name, Candidates: planIDs(found)}
}

// matchPlans picks the plans a --plan name refers to: an id when it has a slash, else a slug.
func matchPlans(plans []Plan, name string) []Plan {
	var found []Plan
	for _, p := range plans {
		if (strings.Contains(name, "/") && p.ID == name) || (!strings.Contains(name, "/") && p.Slug == name) {
			found = append(found, p)
		}
	}
	return found
}

func planIDs(plans []Plan) []string {
	ids := make([]string, 0, len(plans))
	for _, p := range plans {
		ids = append(ids, p.ID)
	}
	return ids
}

// ListPlans lists every plan visible from info: JSON plans in the current checkout, sqlite plans
// in the main checkout and legacy sqlite plans in the current worktree's own .plans, newest month
// first, then by slug. A plan.sqlite marked as a cache (IsCache) without a plan.json in the
// current checkout is not listed.
func ListPlans(info gitroot.Info) ([]Plan, error) {
	plans, _, err := listPlans(info)
	return plans, err
}

// listPlans is ListPlans plus the orphan caches: marked plan.sqlite files whose plan.json is
// not in the current checkout.
func listPlans(info gitroot.Info) (plans []Plan, orphans []Plan, err error) {
	text, err := scan(info.Root, PlanJSON)
	if err != nil {
		return nil, nil, err
	}
	stores, err := scan(info.MainCheckout, content.PlanDB)
	if err != nil {
		return nil, nil, err
	}
	engine := func(month, slug string) string {
		return filepath.Join(info.MainCheckout, content.PlansDir, month, slug, content.PlanDB)
	}
	byID := map[string]Plan{}
	for _, id := range text {
		byID[id[0]+"/"+id[1]] = Plan{Format: FormatText, Month: id[0], Slug: id[1],
			Dir: filepath.Join(info.Root, content.PlansDir, id[0], id[1]), DB: engine(id[0], id[1])}
	}
	for _, id := range stores {
		key := id[0] + "/" + id[1]
		if _, ok := byID[key]; ok {
			continue
		}
		storePath := engine(id[0], id[1])
		// An unreadable, empty or corrupt plan.sqlite stays a sqlite plan.
		if cache, err := IsCache(storePath); err == nil && cache {
			orphans = append(orphans, Plan{ID: key, Month: id[0], Slug: id[1], Format: FormatText,
				Dir: filepath.Join(info.Root, content.PlansDir, id[0], id[1]), DB: storePath})
			continue
		}
		byID[key] = Plan{Format: FormatSQLite, Month: id[0], Slug: id[1],
			Dir: filepath.Dir(storePath), DB: storePath}
	}
	// A legacy SQLite store written into a linked worktree's own .plans (planning run from the
	// worktree before stores moved to the main checkout) is a sqlite plan too, unless the main
	// checkout has a store or a cache for the same plan. A marked cache here is never a plan.
	if info.Root != info.MainCheckout {
		local, err := scan(info.Root, content.PlanDB)
		if err != nil {
			return nil, nil, err
		}
		taken := map[string]bool{}
		for _, o := range orphans {
			taken[o.ID] = true
		}
		for _, id := range local {
			key := id[0] + "/" + id[1]
			if _, ok := byID[key]; ok || taken[key] {
				continue
			}
			dir := filepath.Join(info.Root, content.PlansDir, id[0], id[1])
			storePath := filepath.Join(dir, content.PlanDB)
			if cache, err := IsCache(storePath); err == nil && cache {
				continue
			}
			byID[key] = Plan{Format: FormatSQLite, Month: id[0], Slug: id[1], Dir: dir, DB: storePath,
				Engine: engine(id[0], id[1])}
		}
	}
	plans = make([]Plan, 0, len(byID))
	for key, p := range byID {
		p.ID = key
		plans = append(plans, p)
	}
	sort.Slice(plans, func(i, j int) bool { return planLess(plans[i], plans[j]) })
	sort.Slice(orphans, func(i, j int) bool { return planLess(orphans[i], orphans[j]) })
	return plans, orphans, nil
}

// scan returns [month, slug] pairs under base/.plans whose directory holds file.
// Symlinks are skipped: a .plans that is not a real directory (a symlink, a Windows
// junction or a plain file) yields nothing, and a symlinked month or slug directory,
// or a symlinked plan file, is not a plan.
func scan(base, file string) ([][2]string, error) {
	return scanDir(filepath.Join(base, content.PlansDir), file)
}

// scanDir is scan for the plans folder root itself.
func scanDir(root, file string) ([][2]string, error) {
	var out [][2]string
	if st, err := os.Lstat(root); err == nil && !st.IsDir() {
		return nil, nil
	}
	months, err := dirs(root)
	if err != nil {
		return nil, err
	}
	for _, month := range months {
		// An unreadable month folder holds no plan this scan can see; the other months still count.
		slugs, err := dirs(filepath.Join(root, month))
		if err != nil {
			continue
		}
		for _, slug := range slugs {
			st, err := os.Lstat(filepath.Join(root, month, slug, file))
			if err == nil && st.Mode().IsRegular() {
				out = append(out, [2]string{month, slug})
			}
		}
	}
	return out, nil
}

// dirs names the directory entries of dir; a missing dir is empty.
func dirs(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read %s: %w", dir, err)
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

// parseMonth reads "MM-yyyy".
func parseMonth(s string) (year, month int, ok bool) {
	m, y, found := strings.Cut(s, "-")
	if !found {
		return 0, 0, false
	}
	mi, err1 := strconv.Atoi(m)
	yi, err2 := strconv.Atoi(y)
	if err1 != nil || err2 != nil || mi < 1 || mi > 12 {
		return 0, 0, false
	}
	return yi, mi, true
}

func planLess(a, b Plan) bool {
	if a.Month != b.Month {
		ay, am, aok := parseMonth(a.Month)
		by, bm, bok := parseMonth(b.Month)
		switch {
		case aok && bok:
			if ay != by {
				return ay > by
			}
			if am != bm {
				return am > bm
			}
			// "1-2026" and "01-2026" parse to the same month; the spelling breaks the tie.
			return a.Month < b.Month
		case aok != bok:
			return aok
		}
		return a.Month < b.Month
	}
	return a.Slug < b.Slug
}
