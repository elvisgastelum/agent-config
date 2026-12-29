package planstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/gitroot"
)

// testInfo builds the checkout layout by hand: with worktree, Root differs from MainCheckout.
func testInfo(t *testing.T, worktree bool) gitroot.Info {
	t.Helper()
	main := t.TempDir()
	if !worktree {
		return gitroot.Info{Root: main, MainCheckout: main}
	}
	return gitroot.Info{Root: t.TempDir(), MainCheckout: main}
}

// legacyPlan creates main/.plans/12-2026/<slug>/plan.sqlite from seedPlan (and extra) and returns
// the plan as ListPlans reports it from main.
func legacyPlan(t *testing.T, main, slug string, extra ...func(*sql.DB)) Plan {
	t.Helper()
	dir := filepath.Join(main, content.PlansDir, "12-2026", slug)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := Open(filepath.Join(dir, content.PlanDB))
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	seedPlan(t, db)
	for _, f := range extra {
		f(db)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	return findPlan(t, gitroot.Info{Root: main, MainCheckout: main}, slug)
}

// findPlan returns the plan with slug as ListPlans reports it for info.
func findPlan(t *testing.T, info gitroot.Info, slug string) Plan {
	t.Helper()
	plans, err := ListPlans(info)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range plans {
		if p.Slug == slug {
			return p
		}
	}
	t.Fatalf("no plan %s in %v", slug, plans)
	return Plan{}
}

// importedPlan makes a legacy plan, imports it into info.Root and returns the JSON plan.
func importedPlan(t *testing.T, info gitroot.Info, slug string, extra ...func(*sql.DB)) Plan {
	t.Helper()
	legacy := legacyPlan(t, info.MainCheckout, slug, extra...)
	if _, err := ImportPlan(context.Background(), info.Root, legacy); err != nil {
		t.Fatal(err)
	}
	p := findPlan(t, info, slug)
	if p.Format != FormatText {
		t.Fatalf("imported plan format = %s", p.Format)
	}
	return p
}

// changedJSON is changedFiles without the sqlite files (an engine can live in the plan folder).
func changedJSON(before, after map[string]fileState) []string {
	var out []string
	for _, name := range changedFiles(before, after) {
		if !strings.Contains(name, ".sqlite") {
			out = append(out, name)
		}
	}
	return out
}

func eventCount(t *testing.T, dir string) int {
	t.Helper()
	ev, err := eventFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	return len(ev)
}

// sqlRows renders the rows of a query on a store as text.
func sqlRows(t *testing.T, db *sql.DB, query string) string {
	t.Helper()
	rows, err := db.Query(query)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	var out [][]any
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		out = append(out, vals)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprint(out)
}

var progressQueries = []string{
	"SELECT id, status, coalesce(pr_url, '') FROM tickets ORDER BY id",
	"SELECT id, coalesce(pr_url, ''), coalesce(merged_at, '') FROM epics ORDER BY id",
	"SELECT ticket_id, session_id FROM ticket_sessions ORDER BY ticket_id, session_id",
}

func TestImportPlanLegacy(t *testing.T) {
	t.Parallel()
	for _, worktree := range []bool{false, true} {
		name := "same checkout"
		if worktree {
			name = "worktree"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			info := testInfo(t, worktree)
			legacy := legacyPlan(t, info.MainCheckout, "alpha")
			if legacy.Format != FormatSQLite {
				t.Fatalf("legacy format = %s", legacy.Format)
			}

			// What the legacy store holds, and the files it renders.
			ldb, err := Open(legacy.DB)
			if err != nil {
				t.Fatal(err)
			}
			want := make([]string, len(progressQueries))
			for i, q := range progressQueries {
				want[i] = sqlRows(t, ldb, q)
			}
			refDir := t.TempDir()
			if _, err := WriteRecordDir(ctx, ldb, refDir); err != nil {
				t.Fatal(err)
			}
			ldb.Close()
			ref := readTree(t, refDir)

			rep, err := ImportPlan(ctx, info.Root, legacy)
			if err != nil {
				t.Fatal(err)
			}
			dir := filepath.Join(info.Root, content.PlansDir, "12-2026", "alpha")
			if rep.Dir != dir {
				t.Errorf("Dir = %s, want %s", rep.Dir, dir)
			}
			if rep.Records != len(ref) || rep.Written != len(ref) || rep.Events != 7 || rep.Removed != 0 || rep.InSync {
				t.Errorf("report = %+v, want %d records and 7 events", rep, len(ref))
			}
			got := readTree(t, dir)
			for rel, body := range ref {
				if got[rel] != body {
					t.Errorf("%s differs from the exported render", rel)
				}
			}
			if n := eventCount(t, dir); n != 7 {
				t.Errorf("event files = %d, want 7", n)
			}
			for rel := range got {
				if _, ok := ref[rel]; !ok && !strings.HasPrefix(rel, "progress/events/") && !strings.Contains(rel, ".sqlite") {
					t.Errorf("unexpected file %s", rel)
				}
			}
			if cache, err := IsCache(legacy.DB); err != nil || !cache {
				t.Errorf("IsCache(engine) = %v, %v", cache, err)
			}
			ignore := readFile(t, filepath.Join(info.Root, content.PlansDir, ".gitignore"))
			if !strings.Contains(ignore, "*.sqlite*") {
				t.Errorf(".gitignore = %q", ignore)
			}
			p := findPlan(t, info, "alpha")
			if p.Format != FormatText {
				t.Fatalf("format after import = %s", p.Format)
			}
			noTempFiles(t, dir)

			// Importing again finds nothing to do.
			before := snapshot(t, dir)
			rep, err = ImportPlan(ctx, info.Root, p)
			if err != nil {
				t.Fatal(err)
			}
			if !rep.InSync || rep.Written != 0 || rep.Events != 0 || rep.Removed != 0 {
				t.Errorf("second import = %+v", rep)
			}
			if c := changedJSON(before, snapshot(t, dir)); len(c) != 0 {
				t.Errorf("second import changed %v", c)
			}

			// No progress is lost: the JSON plan alone holds the legacy values.
			for _, suffix := range []string{"", "-journal"} {
				_ = os.Remove(p.DB + suffix)
			}
			for i, q := range progressQueries {
				res := mustQuery(t, p, q)
				if g := fmt.Sprint(res.Rows); g != want[i] {
					t.Errorf("%s\n got %s\nwant %s", q, g, want[i])
				}
			}
		})
	}
}

func TestImportPlanBringsEngineChanges(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	info := testInfo(t, true)
	p := importedPlan(t, info, "alpha")
	dir := p.Dir
	cacheSQL(t, p, "UPDATE tickets SET title = 'x' WHERE id = 'T1'")
	cacheSQL(t, p, "UPDATE tickets SET status = 'in_progress' WHERE id = 'T2'")

	var state *CacheStateError
	if _, err := Query(ctx, p, "SELECT 1", Options{}); !errors.As(err, &state) {
		t.Fatalf("Query err = %v, want *CacheStateError", err)
	}
	v, err := LoadView(ctx, info, p)
	if err != nil {
		t.Fatal(err)
	}
	if v.Import != ImportNewer {
		t.Errorf("Import before = %v, want ImportNewer", v.Import)
	}

	ageFiles(t, dir)
	before := snapshot(t, dir)
	rep, err := ImportPlan(ctx, info.Root, p)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Written != 1 || rep.Events != 1 || rep.Removed != 0 {
		t.Errorf("report = %+v", rep)
	}
	changed := changedJSON(before, snapshot(t, dir))
	if len(changed) != 2 || changed[1] != "tickets/T1.json" || !strings.HasPrefix(changed[0], "progress/events/") {
		// sorted: "progress/..." < "tickets/..."
		t.Errorf("changed = %v, want tickets/T1.json and one event", changed)
	}
	if v, err = LoadView(ctx, info, p); err != nil {
		t.Fatal(err)
	} else if v.Import != ImportInSync {
		t.Errorf("Import after = %v, want ImportInSync", v.Import)
	}
	res := mustQuery(t, p, "SELECT id, title, status FROM tickets ORDER BY id")
	if g := fmt.Sprint(res.Rows); g != "[[T1 x done] [T2 t in_progress]]" {
		t.Errorf("tickets = %s", g)
	}
}

func TestImportPlanRefusesConflict(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	info := testInfo(t, true)
	p := importedPlan(t, info, "alpha")
	cacheSQL(t, p, "UPDATE tickets SET title = 'x' WHERE id = 'T1'")
	t2 := filepath.Join(p.Dir, "tickets", "T2.json")
	body := readFile(t, t2)
	edited := strings.Replace(body, `"t"`, `"edited"`, 1)
	if edited == body {
		t.Fatalf("could not edit %s", body)
	}
	writeFile(t, t2, edited)

	before := snapshot(t, p.Dir)
	engine := hashFile(t, p.DB)
	_, err := ImportPlan(ctx, info.Root, p)
	var conflict *ImportConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("err = %v, want *ImportConflictError", err)
	}
	if c := changedFiles(before, snapshot(t, p.Dir)); len(c) != 0 {
		t.Errorf("files changed: %v", c)
	}
	if hashFile(t, p.DB) != engine {
		t.Error("the engine changed")
	}
	noTempFiles(t, p.Dir)
	v, err := LoadView(ctx, info, p)
	if err != nil {
		t.Fatal(err)
	}
	if v.Import != ImportConflict {
		t.Errorf("Import = %v, want ImportConflict", v.Import)
	}
}

func TestImportPlanRefusesForeignPlanJSON(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	info := testInfo(t, true)
	legacy := legacyPlan(t, info.MainCheckout, "alpha")
	dir := filepath.Join(info.Root, content.PlansDir, "12-2026", "alpha")
	writeFile(t, filepath.Join(dir, PlanJSON), `{"title": "foreign", "kind": "feat", "request": "r"}`+"\n")
	before := snapshot(t, dir)
	engine := hashFile(t, legacy.DB)

	_, err := ImportPlan(ctx, info.Root, legacy)
	if err == nil || !strings.Contains(err.Error(), "differs") {
		t.Fatalf("err = %v, want a refusal", err)
	}
	if c := changedFiles(before, snapshot(t, dir)); len(c) != 0 {
		t.Errorf("files changed: %v", c)
	}
	if hashFile(t, legacy.DB) != engine {
		t.Error("the engine changed")
	}
	if cache, err := IsCache(legacy.DB); err != nil || cache {
		t.Errorf("IsCache = %v, %v; the engine must stay unmarked", cache, err)
	}
	noTempFiles(t, dir)
}

func TestImportPlanFaults(t *testing.T) {
	ctx := context.Background()
	injected := errors.New("injected fault")
	for _, tc := range []struct {
		name   string
		inject func()
	}{
		{"rename fails on the second file", func() {
			calls := 0
			recordFS.rename = func(from, to string) error {
				calls++
				if calls == 2 {
					return injected
				}
				return os.Rename(from, to)
			}
		}},
		{"commit fails", func() {
			commitHook = func(func() error) error { return injected }
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			faultVars(t)
			info := testInfo(t, true)
			legacy := legacyPlan(t, info.MainCheckout, "alpha")
			dir := filepath.Join(info.Root, content.PlansDir, "12-2026", "alpha")
			tc.inject()
			_, err := ImportPlan(ctx, info.Root, legacy)
			if err == nil || !strings.Contains(err.Error(), "injected fault") {
				t.Fatalf("err = %v, want the injected fault", err)
			}
			if _, err := os.Stat(dir); err == nil {
				if files := snapshot(t, dir); len(files) != 0 {
					t.Errorf("files left in the plan folder: %v", reflect.ValueOf(files).MapKeys())
				}
			}
			if cache, err := IsCache(legacy.DB); err != nil || cache {
				t.Errorf("IsCache = %v, %v; the engine must stay unmarked", cache, err)
			}
			db, err := Open(legacy.DB)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			for _, table := range []string{eventsTable, cacheMetaTable} {
				if n := count(t, db, "SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?", table); n != 0 {
					t.Errorf("table %s exists after the failed import", table)
				}
			}
			noTempFiles(t, info.Root)
			noTempFiles(t, info.MainCheckout)
		})
	}
}

// jsonPlanWithEngine builds a JSON plan with default progress in a fresh checkout, with its engine
// in the plan folder (built by a first query), and returns the checkout and the plan.
func jsonPlanWithEngine(t *testing.T) (gitroot.Info, Plan) {
	t.Helper()
	info := testInfo(t, false)
	db := applied(t)
	seedPlan(t, db)
	dir := filepath.Join(info.Root, content.PlansDir, "12-2026", "alpha")
	if _, err := WriteRecordDir(context.Background(), db, dir); err != nil {
		t.Fatal(err)
	}
	p := findPlan(t, info, "alpha")
	if p.Format != FormatText {
		t.Fatalf("format = %s", p.Format)
	}
	mustQuery(t, p, "SELECT 1")
	return info, p
}

// downgradeEngine makes p's engine one from before progress events, as legacyFixture does.
func downgradeEngine(t *testing.T, p Plan) {
	t.Helper()
	ctx := context.Background()
	db, err := OpenCache(p.DB)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	render, _, err := renderRecords(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := legacyRecords(render)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, "DELETE FROM agi_cache WHERE key IN ('format', 'checkout')")
	mustExec(t, db, "DROP TABLE agi_events")
	mustExec(t, db, "UPDATE agi_cache SET value = ? WHERE key = 'knowledge'", hashFiles(legacy))
}

func TestImportPlanLegacyEngineAfterPull(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	info, p := jsonPlanWithEngine(t)
	downgradeEngine(t, p)
	cacheSQL(t, p, "UPDATE tickets SET status = 'done', pr_url = 'http://pr' WHERE id = 'T1'")

	// A pull changes another ticket's record on disk.
	t2 := filepath.Join(p.Dir, "tickets", "T2.json")
	body := readFile(t, t2)
	edited := strings.Replace(body, `"title": "t"`, `"title": "edited"`, 1)
	if edited == body {
		t.Fatalf("could not edit %s", body)
	}
	writeFile(t, t2, edited)

	var state *CacheStateError
	if _, err := Query(ctx, p, "SELECT 1", Options{}); !errors.As(err, &state) || state.Reason != CacheLegacyProgress {
		t.Fatalf("Query err = %v, want CacheLegacyProgress", err)
	}
	sums, err := Summaries(ctx, info)
	if err != nil {
		t.Fatal(err)
	}
	if len(sums) != 1 || sums[0].Err != nil || sums[0].Import != ImportNewer {
		t.Fatalf("summaries = %+v, want ImportNewer", sums)
	}

	rep, err := ImportPlan(ctx, info.Root, p)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Events != 2 {
		t.Errorf("report = %+v, want 2 events (status and pr_url)", rep)
	}
	if n := eventCount(t, p.Dir); n != 2 {
		t.Errorf("event files = %d, want 2", n)
	}
	if got := readFile(t, t2); got != edited {
		t.Errorf("the edited ticket file was overwritten:\n%s", got)
	}
	const q = "SELECT id, title, status, coalesce(pr_url, '') FROM tickets ORDER BY id"
	want := "[[T1 t done http://pr] [T2 edited todo ]]"
	if got := fmt.Sprint(mustQuery(t, p, q).Rows); got != want {
		t.Errorf("tickets = %s, want %s", got, want)
	}
	removeEngine(t, p)
	if got := fmt.Sprint(mustQuery(t, p, q).Rows); got != want {
		t.Errorf("tickets after a rebuild = %s, want %s", got, want)
	}
}

func TestImportPlanRefusesEngineOfAPlanThisCheckoutLacks(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a := t.TempDir()
	gitCmd(t, a, "init", "-b", "main")
	gitCmd(t, a, "commit", "--allow-empty", "-m", "base")
	b := filepath.Join(t.TempDir(), "wt")
	gitCmd(t, a, "worktree", "add", "-b", "b", b)
	legacyPlan(t, a, "alpha")

	stale, err := Resolve(b, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if stale.Format != FormatSQLite {
		t.Fatalf("format in B = %s, want sqlite", stale.Format)
	}
	inA, err := Resolve(a, "alpha")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ImportPlan(ctx, a, inA); err != nil {
		t.Fatal(err)
	}

	engine := hashFile(t, stale.DB)
	_, err = ImportPlan(ctx, b, stale)
	var without *CacheWithoutPlanError
	if !errors.As(err, &without) {
		t.Fatalf("err = %v, want *CacheWithoutPlanError", err)
	}
	if without.RunFrom != a {
		t.Errorf("RunFrom = %q, want %q", without.RunFrom, a)
	}
	if _, err := os.Stat(filepath.Join(b, content.PlansDir)); err == nil {
		t.Error("the refused import wrote under B's .plans")
	}
	if hashFile(t, stale.DB) != engine {
		t.Error("the engine changed")
	}
}

// An engine from before progress events keeps its own progress: each value becomes a new event,
// newer than the event files pulled into the checkout, which stay in the log, so no value is lost.
func TestImportPlanLegacyEngineProgressBecomesNewestEvents(t *testing.T) {
	t.Parallel()
	for _, stale := range []bool{false, true} {
		name := "records unchanged"
		if stale {
			name = "records changed on disk"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			info, p := jsonPlanWithEngine(t)
			downgradeEngine(t, p)
			cacheSQL(t, p, "UPDATE tickets SET status = 'done', pr_url = 'https://example.com/pr/1' WHERE id = 'T1'")

			// A teammate's event, pulled into the checkout, sets T1's status.
			id := ids.text()
			body, err := encodeEvent(Event{ID: id, Table: "tickets", Key: map[string]any{"id": "T1"}, Field: "status", Value: "in_progress", Time: "2026-01-01T00:00:00.000Z"})
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(p.Dir, EventsDir, id+".json"), string(body))
			if stale {
				t2 := filepath.Join(p.Dir, "tickets", "T2.json")
				text := readFile(t, t2)
				edited := strings.Replace(text, `"title": "t"`, `"title": "edited"`, 1)
				if edited == text {
					t.Fatalf("could not edit %s", text)
				}
				writeFile(t, t2, edited)
			}
			before := snapshot(t, p.Dir)

			rep, err := ImportPlan(ctx, info.Root, p)
			if err != nil {
				t.Fatal(err)
			}
			if rep.InSync || rep.Events != 2 {
				t.Errorf("report = %+v, want 2 new events", rep)
			}
			var added []string
			for _, f := range changedFiles(before, snapshot(t, p.Dir)) {
				if strings.HasPrefix(f, EventsDir+"/") {
					added = append(added, f)
				}
			}
			if len(added) != 2 || eventCount(t, p.Dir) != 3 {
				t.Fatalf("new event files = %v (total %d), want two new beside the pulled one", added, eventCount(t, p.Dir))
			}
			if _, err := os.Stat(filepath.Join(p.Dir, EventsDir, id+".json")); err != nil {
				t.Errorf("the pulled event is gone: %v", err)
			}
			for _, f := range added {
				if name := strings.TrimSuffix(strings.TrimPrefix(f, EventsDir+"/"), ".json"); name <= id {
					t.Errorf("new event %s does not sort after the pulled %s", name, id)
				}
			}

			const q = "SELECT status, coalesce(pr_url, '') FROM tickets WHERE id = 'T1'"
			want := "[[done https://example.com/pr/1]]"
			if got := fmt.Sprint(mustQuery(t, p, q).Rows); got != want {
				t.Errorf("T1 = %s, want %s", got, want)
			}
			removeEngine(t, p)
			if got := fmt.Sprint(mustQuery(t, p, q).Rows); got != want {
				t.Errorf("T1 after a rebuild = %s, want %s", got, want)
			}
		})
	}
}

// A legacy store that planning wrote into a linked worktree's own .plans (the main checkout has
// none) is listed from that worktree, imports there, and its engine moves to the main checkout.
func TestImportWorktreeLegacyStore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	info := testInfo(t, true)
	legacyPlan(t, info.Root, "wt-legacy")
	local := filepath.Join(info.Root, content.PlansDir, "12-2026", "wt-legacy", content.PlanDB)
	engine := filepath.Join(info.MainCheckout, content.PlansDir, "12-2026", "wt-legacy", content.PlanDB)

	p := findPlan(t, info, "wt-legacy")
	if p.Format != FormatSQLite || p.DB != local || p.Dir != filepath.Dir(local) || p.Engine != engine {
		t.Fatalf("worktree legacy plan: %+v", p)
	}
	sums, err := Summaries(ctx, info)
	if err != nil {
		t.Fatal(err)
	}
	if len(sums) != 1 || sums[0].Err != nil || sums[0].Import != ImportNeeded || sums[0].TicketCount == 0 {
		t.Fatalf("summary: %+v", sums)
	}

	rep, err := ImportPlan(ctx, info.Root, p)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Engine != engine {
		t.Fatalf("engine not moved: %+v", rep)
	}
	if _, err := os.Lstat(local); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("worktree store left behind: %v", err)
	}
	if cache, err := IsCache(engine); err != nil || !cache {
		t.Fatalf("moved engine is not a marked cache: %v %v", cache, err)
	}
	got := findPlan(t, info, "wt-legacy")
	if got.Format != FormatText || got.DB != engine || got.Engine != "" {
		t.Fatalf("after import: %+v", got)
	}
	sums, err = Summaries(ctx, info)
	if err != nil {
		t.Fatal(err)
	}
	if len(sums) != 1 || sums[0].Err != nil || !sums[0].HasJSON || !sums[0].HasEngine || sums[0].Import != ImportInSync {
		t.Fatalf("summary after import: %+v", sums)
	}
	if _, err := Query(ctx, got, "SELECT id FROM tickets", Options{}); err != nil {
		t.Fatalf("query after import: %v", err)
	}
}

// The main checkout's store wins over a worktree store of the same plan, and a marked cache in the
// worktree is never listed as a plan.
func TestListPlansWorktreeLegacyStorePrecedence(t *testing.T) {
	t.Parallel()
	info := testInfo(t, true)
	legacyPlan(t, info.MainCheckout, "both")
	legacyPlan(t, info.Root, "both")
	if p := findPlan(t, info, "both"); p.DB != filepath.Join(info.MainCheckout, content.PlansDir, "12-2026", "both", content.PlanDB) || p.Engine != "" {
		t.Fatalf("main store should win: %+v", p)
	}
	makeStore(t, filepath.Join(info.Root, content.PlansDir, "12-2026", "cached", content.PlanDB), true)
	plans, err := ListPlans(info)
	if err != nil {
		t.Fatal(err)
	}
	if ids := planIDs(plans); !reflect.DeepEqual(ids, []string{"12-2026/both"}) {
		t.Fatalf("plans: %v", ids)
	}
	// Without a worktree, the checkout's own store is the main one: no Engine to move to.
	same := testInfo(t, false)
	legacyPlan(t, same.Root, "here")
	if p := findPlan(t, same, "here"); p.Engine != "" || p.Format != FormatSQLite {
		t.Fatalf("main checkout plan: %+v", p)
	}
}
