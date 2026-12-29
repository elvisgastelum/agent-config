package planstore

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/gitroot"
)

// addBlockedTodo adds T3 (todo) blocked by T4 (in progress) to the seeded plan.
func addBlockedTodo(db *sql.DB) {
	for _, tk := range [][2]string{{"T3", "todo"}, {"T4", "in_progress"}} {
		if _, err := db.Exec("INSERT INTO tickets (id, epic_id, title, outcome, done_when, size, touches, status) VALUES (?, 'E1', 't', 'o', 'd', 'P2', 'x', ?)", tk[0], tk[1]); err != nil {
			panic(err)
		}
	}
	if _, err := db.Exec("INSERT INTO blocks (blocker, blocked) VALUES ('T4', 'T3')"); err != nil {
		panic(err)
	}
}

func TestSummaries(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	info := testInfo(t, true)
	legacyPlan(t, info.MainCheckout, "a-sqlite", addBlockedTodo)
	importedPlan(t, info, "b-both", addBlockedTodo)
	c := importedPlan(t, info, "c-json", addBlockedTodo)
	for _, suffix := range []string{"", "-journal"} {
		_ = os.Remove(c.DB + suffix)
	}
	broken := filepath.Join(info.Root, content.PlansDir, "12-2026", "d-broken")
	writeFile(t, filepath.Join(broken, PlanJSON), "{not json")

	sums, err := Summaries(ctx, info)
	if err != nil {
		t.Fatal(err)
	}
	if len(sums) != 4 {
		t.Fatalf("summaries = %d, want 4", len(sums))
	}
	bySlug := map[string]Summary{}
	for _, s := range sums {
		bySlug[s.Slug] = s
	}
	for slug, badge := range map[string]string{"a-sqlite": "[SQLite]", "b-both": "[JSON + SQLite]", "c-json": "[JSON]"} {
		s := bySlug[slug]
		if s.Err != nil {
			t.Errorf("%s: %v", slug, s.Err)
			continue
		}
		if s.Badge() != badge {
			t.Errorf("%s badge = %s, want %s", slug, s.Badge(), badge)
		}
		if s.Done != 2 || s.InProgress != 1 || s.Todo != 1 || s.Blocked != 1 || s.Percent() != 50 || s.EpicCount != 1 || s.TicketCount != 4 {
			t.Errorf("%s counts = %+v", slug, s)
		}
		if s.Updated.IsZero() {
			t.Errorf("%s: Updated is zero", slug)
		}
		if s.Title != "P <&>" || s.Kind != "feat" || s.State != "active" {
			t.Errorf("%s: title %q kind %q state %q", slug, s.Title, s.Kind, s.State)
		}
	}
	if got := bySlug["a-sqlite"].Import; got != ImportNeeded {
		t.Errorf("sqlite plan Import = %v", got)
	}
	if bySlug["a-sqlite"].Records != 0 || bySlug["a-sqlite"].Events != 0 {
		t.Errorf("sqlite plan counts = %d, %d", bySlug["a-sqlite"].Records, bySlug["a-sqlite"].Events)
	}
	for _, slug := range []string{"b-both", "c-json"} {
		s := bySlug[slug]
		if s.Import != ImportInSync {
			t.Errorf("%s Import = %v", slug, s.Import)
		}
		files, err := recordFiles(s.Dir)
		if err != nil {
			t.Fatal(err)
		}
		if s.Records != len(files)-1 || s.Records != 10 {
			t.Errorf("%s Records = %d (files %d)", slug, s.Records, len(files))
		}
		if s.Events != eventCount(t, s.Dir) || s.Events < 7 {
			t.Errorf("%s Events = %d", slug, s.Events)
		}
		if s.Export != ExportNone {
			t.Errorf("%s Export = %v", slug, s.Export)
		}
	}
	d := bySlug["d-broken"]
	if d.Err == nil {
		t.Error("the broken plan has no Err")
	}
	if d.Slug != "d-broken" {
		t.Errorf("broken summary slug = %q", d.Slug)
	}
}

func TestLoadViewWaves(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	info := testInfo(t, true)
	p := importedPlan(t, info, "alpha", func(db *sql.DB) {
		mustExec(t, db, "DELETE FROM blocks")
		mustExec(t, db, "DELETE FROM ticket_sessions")
		mustExec(t, db, "DELETE FROM tickets")
		for _, id := range []string{"A", "B", "C", "D", "E"} {
			mustExec(t, db, "INSERT INTO tickets (id, epic_id, title, outcome, done_when, size, touches, status) VALUES (?, 'E1', 't', 'o', 'd', 'P2', 'x', 'todo')", id)
		}
		for _, b := range [][2]string{{"A", "B"}, {"B", "C"}, {"D", "E"}, {"E", "D"}} {
			mustExec(t, db, "INSERT INTO blocks (blocker, blocked) VALUES (?, ?)", b[0], b[1])
		}
	})
	v, err := LoadView(ctx, info, p)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Waves) != 3 || !slices.Equal(v.Waves[0], []string{"A"}) || !slices.Equal(v.Waves[1], []string{"B"}) || !slices.Equal(v.Waves[2], []string{"C"}) {
		t.Errorf("Waves = %v", v.Waves)
	}
	if !slices.Equal(v.Cycle, []string{"D", "E"}) {
		t.Errorf("Cycle = %v", v.Cycle)
	}
	b, ok := v.Ticket("B")
	if !ok || !slices.Equal(b.OpenBlockers, []string{"A"}) || b.Wave != 2 {
		t.Errorf("B = %+v", b)
	}
	if a, _ := v.Ticket("A"); !a.Ready() || b.Ready() {
		t.Errorf("Ready: A %v B %v", a.Ready(), b.Ready())
	}
	if err := SetTicketStatus(ctx, p, "A", "done"); err != nil {
		t.Fatal(err)
	}
	if v, err = LoadView(ctx, info, p); err != nil {
		t.Fatal(err)
	}
	if b, _ = v.Ticket("B"); len(b.OpenBlockers) != 0 || !slices.Equal(b.Blockers, []string{"A"}) || !b.Ready() {
		t.Errorf("B after A done = %+v", b)
	}
	if v.Done != 1 || v.Todo != 4 {
		t.Errorf("counts = %d done, %d todo", v.Done, v.Todo)
	}
}

func TestSummaryImportStateOfAnUnsyncedEngine(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	importState := func(t *testing.T, info gitroot.Info) ImportState {
		t.Helper()
		sums, err := Summaries(ctx, info)
		if err != nil {
			t.Fatal(err)
		}
		if len(sums) != 1 || sums[0].Err != nil {
			t.Fatalf("summaries = %+v", sums)
		}
		return sums[0].Import
	}

	t.Run("records differ", func(t *testing.T) {
		info, p := jsonPlanWithEngine(t)
		cacheSQL(t, p, "DELETE FROM agi_cache WHERE key = 'knowledge'")
		cacheSQL(t, p, "UPDATE tickets SET title = 'x' WHERE id = 'T1'")
		if got := importState(t, info); got != ImportConflict {
			t.Errorf("Import = %v, want ImportConflict", got)
		}
		before := snapshot(t, p.Dir)
		if _, err := ImportPlan(ctx, info.Root, p); err == nil || !strings.Contains(err.Error(), "differs") {
			t.Errorf("ImportPlan err = %v, want a refusal", err)
		}
		if c := changedJSON(before, snapshot(t, p.Dir)); len(c) != 0 {
			t.Errorf("files changed: %v", c)
		}
	})
	t.Run("same records, default progress", func(t *testing.T) {
		info, p := jsonPlanWithEngine(t)
		cacheSQL(t, p, "DELETE FROM agi_cache WHERE key = 'knowledge'")
		// agi run query refuses an engine without hashes, so it needs an import, which stores them.
		if got := importState(t, info); got != ImportNewer {
			t.Errorf("Import = %v, want ImportNewer", got)
		}
		if _, err := ImportPlan(ctx, info.Root, p); err != nil {
			t.Fatal(err)
		}
		if got := importState(t, info); got != ImportInSync {
			t.Errorf("Import after ImportPlan = %v, want ImportInSync", got)
		}
		if _, err := Query(ctx, p, "SELECT 1", Options{}); err != nil {
			t.Errorf("query after ImportPlan: %v", err)
		}
	})
}
