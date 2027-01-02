package planstore_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planrepotest"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

var december = time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

func openStore(t *testing.T, code *planrepotest.Code, dir string) planstore.Store {
	t.Helper()
	s, err := planstore.OpenStore(context.Background(), code.DataDir, dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func newPlan(t *testing.T, s planstore.Store, name string) planstore.Plan {
	t.Helper()
	rep, err := s.New(context.Background(), planstore.NewOptions{Kind: "epic", Name: name, Request: "why", Tracker: "store", Now: december})
	if err != nil {
		t.Fatal(err)
	}
	return rep.Plan
}

func run(t *testing.T, p planstore.Plan, sql string) planstore.Result {
	t.Helper()
	res, err := planstore.Query(context.Background(), p, sql, planstore.Options{})
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return res
}

const addEpic = "INSERT INTO epics (title, goal, done_when, position) VALUES ('One', 'goal', 'done', 1) RETURNING id"

func TestStoreInPlanRepo(t *testing.T) {
	ctx := context.Background()
	r := planrepotest.New(t)
	code := r.A.Connect(r)
	s := openStore(t, code, code.Dir)
	if s.Repo == nil || s.Repo.Root != code.Clone.Root || s.Settings.Hosts["git.example.com"] != planrepo.ProviderGit {
		t.Fatalf("store = %+v", s)
	}
	p := newPlan(t, s, "slice")
	if p.Dir != filepath.Join(code.Clone.Root, "plans", "12-2026", "slice") || !p.FieldEvents || p.Origin.Actor != "ana" {
		t.Errorf("plan = %+v", p)
	}
	epic := run(t, p, addEpic).Rows[0][0].(string)
	run(t, p, "UPDATE epics SET title = 'Two' WHERE id = '"+epic+"'")
	if text, err := os.ReadFile(filepath.Join(p.Dir, "epics", epic+".json")); err != nil || !strings.Contains(string(text), `"One"`) {
		t.Errorf("a change did not become an event: %s, %v", text, err)
	}

	// A worktree sees the same plan, and what it writes shows in the main checkout.
	tree := filepath.Join(filepath.Dir(code.Dir), "tree")
	r.A.Git("-C", code.Dir, "worktree", "add", "-q", "-b", "work", tree)
	q, _, err := openStore(t, code, tree).Find(ctx, "slice")
	if err != nil || q.Dir != p.Dir || q.DB != p.DB {
		t.Fatalf("from the worktree: %+v, %v", q, err)
	}
	run(t, q, "UPDATE epics SET goal = 'from the worktree' WHERE id = '"+epic+"'")
	if res := run(t, p, "SELECT title, goal FROM epics"); fmt.Sprint(res.Rows) != "[[Two from the worktree]]" {
		t.Errorf("rows = %v", res.Rows)
	}

	// An export and the engine stay out of the clone, where only the files of the plan are new.
	rep, err := planstore.ExportPlan(ctx, p, "")
	if err != nil || filepath.Dir(rep.Path) != filepath.Dir(p.DB) {
		t.Errorf("export: %+v, %v", rep, err)
	}
	if _, err := planstore.ExportPlan(ctx, p, filepath.Join(code.Clone.Root, ".git", "x.sqlite")); err == nil {
		t.Error("an export went into the clone")
	}
	if _, err := planstore.ExportPlan(ctx, p, filepath.Join(code.Clone.Root, "x.sqlite")); err == nil {
		t.Error("an export went into the root of the clone")
	}
	for _, file := range strings.Fields(r.A.Git("-C", code.Clone.Root, "ls-files", "--others")) {
		if !strings.HasPrefix(file, "plans/12-2026/slice/") || !strings.HasSuffix(file, ".json") {
			t.Errorf("%s is new in the clone", file)
		}
	}
	if out := r.A.Git("-C", code.Dir, "status", "--porcelain", "--ignored"); out != "" {
		t.Errorf("the code repo changed:\n%s", out)
	}
	sums, err := s.Summaries(ctx)
	if err != nil || len(sums) != 1 || sums[0].Err != nil || sums[0].Export != planstore.ExportCurrent {
		t.Errorf("summaries = %+v, %v", sums, err)
	}
	if rep, err := planstore.ImportPlan(ctx, code.Dir, p); err != nil || !rep.InSync || rep.Dir != p.Dir {
		t.Errorf("import: %+v, %v", rep, err)
	}
	if _, err := planstore.DeletePlan(ctx, code.Dir, p, p.Slug); err == nil {
		t.Error("a plan of the plan repo was deleted")
	}
	if _, err := planstore.Publish(ctx, code.Dir, p, planstore.PublishOptions{}); err == nil {
		t.Error("a plan of the plan repo was published")
	}
	if _, err := s.New(ctx, planstore.NewOptions{Kind: "epic", Name: "slice", Request: "x", Tracker: "store", Now: december.AddDate(0, 1, 0)}); err == nil || !strings.Contains(err.Error(), "plan repo") {
		t.Errorf("a second plan with the name: %v", err)
	}
}

// TestStoreFromTheClone: the managed clone itself is not a repo with plans of its own.
func TestStoreFromTheClone(t *testing.T) {
	r := planrepotest.New(t)
	code := r.A.Connect(r)
	if _, err := planstore.OpenStore(context.Background(), code.DataDir, code.Clone.Root); err == nil || !strings.Contains(err.Error(), "that agi manages") {
		t.Errorf("err = %v", err)
	}
}

// TestStoreWithoutHandle: reading needs no handle, every write does.
func TestStoreWithoutHandle(t *testing.T) {
	ctx := context.Background()
	r := planrepotest.New(t)
	code := r.A.Connect(r)
	p := newPlan(t, openStore(t, code, code.Dir), "slice")
	r.A.Git("config", "--global", "user.name", "ana@example.com")
	s := openStore(t, code, code.Dir)
	p, _, err := s.Find(ctx, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	run(t, p, "SELECT * FROM plan")
	if _, err := planstore.Query(ctx, p, addEpic, planstore.Options{}); !errors.Is(err, planstore.ErrNoActor) {
		t.Errorf("a write: %v", err)
	}
	if _, err := s.New(ctx, planstore.NewOptions{Kind: "epic", Name: "other", Request: "x", Tracker: "store", Now: december}); !errors.Is(err, planstore.ErrNoActor) {
		t.Errorf("a new plan: %v", err)
	}
}

// TestStoreWithLocalPlans: the plans of a connected repo's own .plans stay in use, and one that the
// plan repo has too gives way to it and is named.
func TestStoreWithLocalPlans(t *testing.T) {
	ctx := context.Background()
	r := planrepotest.New(t)
	code := r.A.Connect(r)
	s := openStore(t, code, code.Dir)
	local := func(name string) planstore.Plan {
		t.Helper()
		rep, err := planstore.NewPlan(ctx, s.Info, planstore.NewOptions{Kind: "epic", Name: name, Request: "local", Tracker: "store", Now: december})
		if err != nil {
			t.Fatal(err)
		}
		return rep.Plan
	}
	shared := newPlan(t, s, "both")
	both, own := local("both"), local("own")
	plans, hidden, err := s.Plans(ctx)
	if err != nil || len(plans) != 2 || plans[0].Dir != shared.Dir || plans[1].Dir != own.Dir || !slices.Equal(hidden, []string{both.ID}) {
		t.Fatalf("plans = %+v, hidden %v, %v", plans, hidden, err)
	}
	p, _, err := s.Find(ctx, "own")
	if err != nil || p.Repo != nil || p.FieldEvents {
		t.Fatalf("own = %+v, %v", p, err)
	}
	epic := run(t, p, addEpic).Rows[0][0].(string)
	if _, err := os.Stat(filepath.Join(own.Dir, "epics", epic+".json")); err != nil {
		t.Error(err)
	}
	if _, err := s.New(ctx, planstore.NewOptions{Kind: "epic", Name: "own", Request: "x", Tracker: "store", Now: december}); err == nil {
		t.Error("a plan took the name of a local one")
	}
	if _, _, err := s.Find(ctx, "none"); err == nil || !strings.Contains(err.Error(), "own") {
		t.Errorf("an unknown plan: %v", err)
	}
	// Without the clone nothing may look as if the plan repo had no plans.
	if err := os.RemoveAll(code.Clone.Root); err != nil {
		t.Fatal(err)
	}
	var none *planrepo.NoCloneError
	if _, err := planstore.OpenStore(ctx, code.DataDir, code.Dir); !errors.As(err, &none) {
		t.Errorf("without the clone: %v", err)
	}
}

// TestReadableIDsOfALocalPlan: a plan in .plans and one in the plan repo do not get the same letters. Two that did not
// know of each other can have them, and move unless they have an equal id.
func TestReadableIDsOfALocalPlan(t *testing.T) {
	ctx := context.Background()
	r := planrepotest.New(t)
	code := r.A.Connect(r)
	s := openStore(t, code, code.Dir)
	alone := s
	alone.Repo = nil // before the repo was connected
	before := newPlan(t, alone, "slice")
	mine := run(t, before, addEpic).Rows[0][0].(string)
	if rep, err := s.New(ctx, planstore.NewOptions{Kind: "epic", Name: "slicer", Request: "x", Tracker: "store", Now: december}); err != nil || rep.Prefix != "SLC" {
		t.Errorf("letters %s, %v", rep.Prefix, err)
	}
	var taken *planstore.PrefixTakenError
	if _, err := s.New(ctx, planstore.NewOptions{Kind: "epic", Name: "x", Prefix: "sli", Request: "x", Tracker: "store", Now: december}); !errors.As(err, &taken) || taken.Plan != before.ID {
		t.Errorf("letters of a local plan: %v", err)
	}

	shared := newPlan(t, s, "sling")
	path := filepath.Join(shared.Dir, "plan.json")
	planrepotest.WriteText(t, path, strings.Replace(planrepotest.ReadText(t, path), `"SLN"`, `"SLI"`, 1), 0o644) // from another machine
	theirs := run(t, shared, addEpic).Rows[0][0].(string)
	if mine == theirs || !strings.HasPrefix(theirs, "SLI-") {
		t.Fatalf("ids %s and %s", mine, theirs)
	}
	file := func(p planstore.Plan, id string) string { return filepath.Join(p.Dir, "epics", id+".json") }
	text := planrepotest.ReadText(t, file(before, mine))
	local, _, err := s.Find(ctx, "slice")
	if err != nil {
		t.Fatal(err)
	}
	for id, p := range map[string][2]planstore.Plan{"SLI-0THER": {local, shared}, "SLI-0GQNE": {shared, local}} {
		planrepotest.WriteText(t, file(p[0], id), strings.Replace(text, mine, id, 1), 0o644)
		run(t, p[1], addEpic)
		if !planstore.KnownID(id) {
			t.Errorf("%s of %s could be made again in %s", id, p[0].Dir, p[1].Dir)
		}
	}
	planrepotest.WriteText(t, file(before, theirs), strings.Replace(text, mine, theirs, 1), 0o644)
	moved, err := s.Move(ctx, planstore.MoveOptions{Name: "slice"})
	if err != nil || moved[0].State != planstore.MoveFailed || !strings.Contains(moved[0].Why.Error(), theirs+" is also in plan "+shared.ID) {
		t.Errorf("a taken id: %+v, %v", moved, err)
	}
	if err := os.Remove(file(before, theirs)); err != nil {
		t.Fatal(err)
	}
	if moved, err := s.Move(ctx, planstore.MoveOptions{Name: "slice"}); err != nil || moved[0].State != planstore.MoveCopied {
		t.Fatalf("%+v, %v", moved, err)
	}
	p, _, err := s.Find(ctx, "slice")
	if err != nil || p.Repo == nil || planrepotest.ReadText(t, file(p, mine)) != text {
		t.Errorf("the moved plan: %+v, %v", p, err)
	}
}

// TestReadableOrder: what Go code reads of a plan is in the order the records were made in, which their ids do not say.
func TestReadableOrder(t *testing.T) {
	ctx := context.Background()
	r := planrepotest.New(t)
	code := r.A.Connect(r)
	s := openStore(t, code, code.Dir)
	p := newPlan(t, s, "slice")
	id := func(sql string) string { t.Helper(); return run(t, p, sql).Rows[0][0].(string) }
	var epics, tickets, decisions []string
	for range 6 {
		epics = append(epics, id(addEpic))
		tickets = append(tickets, id("INSERT INTO tickets (epic_id, title, outcome, done_when, size, touches) VALUES ('"+epics[0]+"', 't', 'o', 'd', 'P1', 'x') RETURNING id"))
		decisions = append(decisions, id("INSERT INTO decisions (topic, question, answer, decided_by) VALUES ('t', 'q', 'a', 'user') RETURNING id"))
	}
	blocked := id("INSERT INTO tickets (epic_id, title, outcome, done_when, size, touches) VALUES ('" + epics[0] + "', 't', 'o', 'd', 'P1', 'x') RETURNING id")
	run(t, p, "INSERT INTO blocks (blocker, blocked) SELECT id, '"+blocked+"' FROM tickets WHERE id <> '"+blocked+"'")
	tickets = append(tickets, blocked)
	loop := []string{id("INSERT INTO tickets (title, outcome, done_when, size, touches) VALUES ('t', 'o', 'd', 'P1', 'x') RETURNING id"),
		id("INSERT INTO tickets (title, outcome, done_when, size, touches) VALUES ('t', 'o', 'd', 'P1', 'x') RETURNING id")}
	run(t, p, fmt.Sprintf("INSERT INTO blocks (blocker, blocked) VALUES ('%s', '%s'), ('%[2]s', '%[1]s')", loop[0], loop[1]))
	check := func(what string, got, want []string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", what, got, want)
		}
	}

	v, err := planstore.LoadView(ctx, s.Info, p)
	if err != nil || len(v.Waves) != 2 {
		t.Fatalf("%+v, %v", v, err)
	}
	var got []string
	for _, e := range v.Epics {
		got = append(got, e.ID)
	}
	check("epics", got, epics)
	got = nil
	for _, t := range v.Tickets {
		got = append(got, t.ID)
	}
	check("tickets", got, append(slices.Clone(tickets), loop...))
	check("wave 1", v.Waves[0], tickets[:6])
	check("cycle", v.Cycle, loop)
	check("blockers", v.Tickets[6].Blockers, tickets[:6])
	check("open blockers", v.Tickets[6].OpenBlockers, tickets[:6])
	refs, err := p.TicketRefs(ctx)
	if err != nil {
		t.Fatal(err)
	}
	got = nil
	for _, t := range refs {
		got = append(got, t.ID)
	}
	check("refs", got, append(slices.Clone(tickets), loop...))

	team, err := s.Team(ctx, nil)
	if err != nil || len(team) != 1 {
		t.Fatalf("%+v, %v", team, err)
	}
	got = nil
	for _, t := range slices.SortedFunc(maps.Values(team[0].Tickets), planstore.TeamTicket.Compare) {
		got = append(got, t.ID)
	}
	check("team", got, append(slices.Clone(tickets), loop...))
	got = nil
	last := time.Now().Add(-time.Hour).UnixMilli() << 19 // as an old plan makes an id
	for _, d := range team[0].Decisions {
		if got = append(got, d.ID); d.Made <= last {
			t.Errorf("decision %s: made %d after %d", d.ID, d.Made, last)
		}
		last = d.Made
	}
	check("decisions", got, decisions)
}

// TestStoreOneLock: writers of two plans, each with its own engine, take turns on the lock of the
// clone, and a command that holds it can still write.
func TestStoreOneLock(t *testing.T) {
	ctx := context.Background()
	r := planrepotest.New(t)
	code := r.A.Connect(r)
	s := openStore(t, code, code.Dir)
	plans := []planstore.Plan{newPlan(t, s, "one"), newPlan(t, s, "two")}

	held, unlock, err := s.Repo.Lock(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := planstore.Query(held, plans[0], addEpic, planstore.Options{}); err != nil {
		t.Errorf("a write of the holder: %v", err)
	}
	for _, p := range plans {
		short, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
		if _, err := planstore.Query(short, p, "SELECT 1", planstore.Options{}); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s while the lock is held: %v", p.ID, err)
		}
		cancel()
	}
	unlock()

	var wg sync.WaitGroup
	for w := range 4 {
		wg.Go(func() {
			for i := range 3 {
				sql := fmt.Sprintf("INSERT INTO facts (topic, fact, source) VALUES ('t', 'w%d-%d', 's')", w, i)
				if _, err := planstore.Query(ctx, plans[w%2], sql, planstore.Options{}); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	for _, p := range plans {
		if res := run(t, p, "SELECT count(*) FROM facts"); fmt.Sprint(res.Rows) != "[[6]]" {
			t.Errorf("%s: %v facts", p.ID, res.Rows)
		}
	}
}

// TestBodyRecordMatchesKinds: the guard allows writes to exactly the body files the plans have.
func TestBodyRecordMatchesKinds(t *testing.T) {
	for _, k := range planstore.Kinds() {
		rel := k.File
		if rel == "" {
			rel = k.Table + "/X.json"
		}
		rel = "12-2026/x/" + rel
		record, ok := planrepo.BodyRecord(strings.TrimSuffix(rel, ".json") + ".md")
		if ok != k.Body || ok && record != rel {
			t.Errorf("%s: %q, %v", rel, record, ok)
		}
	}
}

// TestHintOfAnOldMinimum: agi before 0.38.0 cannot read a new plan, and the plan repo may let it in.
func TestHintOfAnOldMinimum(t *testing.T) {
	r := planrepotest.New(t)
	code := r.A.Connect(r)
	s := openStore(t, code, code.Dir)
	for name, tc := range map[string]struct {
		minimum string
		hint    bool
	}{"one": {"0.37.1", true}, "two": {"0.38.0-exp.2", false}, "three": {"0.38.0", false}, "four": {"0.39.0", false}} {
		s.Settings.MinAgiVersion = tc.minimum
		rep, err := s.New(context.Background(), planstore.NewOptions{Kind: "epic", Name: name, Request: "x", Tracker: "store", Now: december})
		if err != nil || strings.Contains(rep.Hint, "lets in agi "+tc.minimum) != tc.hint || (rep.Hint != "") != tc.hint {
			t.Errorf("%s: hint %q, %v", tc.minimum, rep.Hint, err)
		}
	}
}
