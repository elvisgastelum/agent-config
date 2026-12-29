package planstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/content"
)

func readPlanJSON(t *testing.T, p Plan) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(p.Dir, PlanJSON))), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestEditPlan(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	info := testInfo(t, true)
	p := importedPlan(t, info, "alpha")
	ageFiles(t, p.Dir)
	before := snapshot(t, p.Dir)

	str := func(s string) *string { return &s }
	edit := PlanEdit{Title: str("New title"), Kind: str("feat"), Request: str("new request"), Outcome: str(""), Status: str("review")}
	if err := EditPlan(ctx, p, edit); err != nil {
		t.Fatal(err)
	}
	if c := changedJSON(before, snapshot(t, p.Dir)); len(c) != 1 || c[0] != PlanJSON {
		t.Errorf("changed = %v, want only plan.json", c)
	}
	m := readPlanJSON(t, p)
	if v, ok := m["outcome"]; !ok || v != nil {
		t.Errorf("outcome = %v (present %v), want null", v, ok)
	}
	if m["title"] != "New title" || m["request"] != "new request" || m["status"] != "review" {
		t.Errorf("plan.json = %v", m)
	}
	edit.Outcome = str("done well")
	if err := EditPlan(ctx, p, edit); err != nil {
		t.Fatal(err)
	}
	if m = readPlanJSON(t, p); m["outcome"] != "done well" {
		t.Errorf("outcome = %v", m["outcome"])
	}

	// Only the fields given are saved: a change made meanwhile to another field is kept.
	if _, err := Query(ctx, p, "UPDATE plan SET status = 'written', outcome = 'agent outcome' WHERE id = 1", Options{}); err != nil {
		t.Fatal(err)
	}
	if err := EditPlan(ctx, p, PlanEdit{Title: str("Only the title")}); err != nil {
		t.Fatal(err)
	}
	if m = readPlanJSON(t, p); m["title"] != "Only the title" || m["status"] != "written" || m["outcome"] != "agent outcome" || m["request"] != "new request" {
		t.Errorf("plan.json after a title-only edit = %v", m)
	}

	ageFiles(t, p.Dir)
	before = snapshot(t, p.Dir)
	if err := EditPlan(ctx, p, PlanEdit{}); err != nil {
		t.Errorf("an empty edit: %v", err)
	}
	if err := EditPlan(ctx, p, PlanEdit{Title: str("  ")}); err == nil {
		t.Error("an empty title was accepted")
	}
	if err := EditPlan(ctx, p, PlanEdit{Request: str("")}); err == nil {
		t.Error("an empty request was accepted")
	}
	if err := EditPlan(ctx, p, PlanEdit{Kind: str("bogus")}); err == nil || !strings.Contains(strings.ToLower(err.Error()), "check") {
		t.Errorf("invalid kind err = %v, want a CHECK failure", err)
	}
	if c := changedJSON(before, snapshot(t, p.Dir)); len(c) != 0 {
		t.Errorf("refused or empty edits changed %v", c)
	}
	noTempFiles(t, p.Dir)
}

func TestSetPlanState(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	info := testInfo(t, true)
	p := importedPlan(t, info, "alpha")
	if err := SetPlanState(ctx, p, "cancelled"); err != nil {
		t.Fatal(err)
	}
	if m := readPlanJSON(t, p); m["state"] != "cancelled" {
		t.Errorf("state = %v", m["state"])
	}
	before := snapshot(t, p.Dir)
	if err := SetPlanState(ctx, p, "paused"); err == nil {
		t.Error("an unknown state was accepted")
	}
	if c := changedJSON(before, snapshot(t, p.Dir)); len(c) != 0 {
		t.Errorf("changed %v", c)
	}
	legacy := legacyPlan(t, info.MainCheckout, "beta")
	if err := SetPlanState(ctx, legacy, "archived"); err == nil {
		t.Error("a SQLite-only plan was accepted")
	}
}

func TestPlanStateMigration(t *testing.T) {
	t.Parallel()
	db := openStore(t)
	mustExec(t, db, Schema())
	if n := count(t, db, "SELECT count(*) FROM pragma_table_info('plan') WHERE name = 'state'"); n != 0 {
		t.Skip("Schema() already has plan.state; nothing to migrate")
	}
	mustExec(t, db, "INSERT INTO plan (id, title, kind, request) VALUES (1, 't', 'feat', 'r')")
	if err := Apply(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, "SELECT count(*) FROM plan WHERE state = 'active'"); n != 1 {
		t.Errorf("state is not 'active' after Apply")
	}
	if err := exec(t, db, "UPDATE plan SET state = 'bogus'"); err == nil {
		t.Error("the state CHECK is missing")
	}
}

func TestSetTicketStatus(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	info := testInfo(t, true)
	p := importedPlan(t, info, "alpha")
	before := snapshot(t, p.Dir)
	if err := SetTicketStatus(ctx, p, "T1", "in_progress"); err != nil {
		t.Fatal(err)
	}
	c := changedJSON(before, snapshot(t, p.Dir))
	if len(c) != 1 || !strings.HasPrefix(c[0], "progress/events/") {
		t.Errorf("changed = %v, want one event file", c)
	}
	if n := eventCount(t, p.Dir); n != 8 {
		t.Errorf("events = %d, want 8", n)
	}
	before = snapshot(t, p.Dir)
	if err := SetTicketStatus(ctx, p, "NOPE", "done"); err == nil {
		t.Error("an unknown ticket was accepted")
	}
	if err := SetTicketStatus(ctx, p, "T1", "finished"); err == nil {
		t.Error("an unknown status was accepted")
	}
	if c := changedJSON(before, snapshot(t, p.Dir)); len(c) != 0 {
		t.Errorf("refused changes wrote %v", c)
	}
}

func TestDeletePlan(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, worktree := range []bool{false, true} {
		name := "same checkout"
		if worktree {
			name = "worktree"
		}
		t.Run(name, func(t *testing.T) {
			info := testInfo(t, worktree)
			p := importedPlan(t, info, "alpha")
			sib := importedPlan(t, info, "sibling")
			if _, err := ExportPlan(ctx, p, ""); err != nil {
				t.Fatal(err)
			}
			plansRoot := filepath.Join(info.Root, content.PlansDir)
			plansMain := filepath.Join(info.MainCheckout, content.PlansDir)
			all := func() (map[string][32]byte, map[string][32]byte) {
				return hashDir(t, plansRoot), hashDir(t, plansMain)
			}

			r0, m0 := all()
			if _, err := DeletePlan(ctx, info.Root, p, "wrong"); err == nil {
				t.Error("a slug mismatch was accepted")
			}
			if r1, m1 := all(); len(changedSet(r0, r1)) != 0 || len(changedSet(m0, m1)) != 0 {
				t.Errorf("a refused delete changed %v %v", changedSet(r0, r1), changedSet(m0, m1))
			}

			sibDir, sibEngine := hashDir(t, sib.Dir), hashFile(t, sib.DB)
			stray := p.DB + "-journal"
			writeFile(t, stray, "stray")
			rep, err := DeletePlan(ctx, info.Root, p, "alpha")
			if err != nil {
				t.Fatal(err)
			}
			if rep.Dir != p.Dir || rep.Engine != p.DB {
				t.Errorf("report = %+v", rep)
			}
			for _, path := range []string{p.Dir, p.DB, stray} {
				if _, err := os.Lstat(path); err == nil {
					t.Errorf("%s still exists", path)
				}
			}
			if changed := changedSet(sibDir, hashDir(t, sib.Dir)); len(changed) != 0 {
				t.Errorf("the sibling changed: %v", changed)
			}
			if hashFile(t, sib.DB) != sibEngine {
				t.Error("the sibling engine changed")
			}

			// Deleting the last plan leaves no empty month folder.
			if _, err := DeletePlan(ctx, info.Root, sib, "sibling"); err != nil {
				t.Fatal(err)
			}
			for _, month := range []string{filepath.Join(plansRoot, "12-2026"), filepath.Join(plansMain, "12-2026")} {
				if _, err := os.Lstat(month); err == nil {
					t.Errorf("the empty month folder %s was kept", month)
				}
			}
			if _, err := os.Stat(filepath.Join(plansRoot, ".gitignore")); err != nil {
				t.Errorf(".gitignore: %v", err)
			}
		})
	}

	t.Run("SQLite-only plan", func(t *testing.T) {
		info := testInfo(t, true)
		legacy := legacyPlan(t, info.MainCheckout, "alpha")
		before := hashDir(t, info.MainCheckout)
		if _, err := DeletePlan(ctx, info.Root, legacy, "alpha"); err == nil {
			t.Error("a SQLite-only plan was deleted")
		}
		if c := changedSet(before, hashDir(t, info.MainCheckout)); len(c) != 0 {
			t.Errorf("changed %v", c)
		}
	})
}

func TestDeletePlanHoldsTheEngineLock(t *testing.T) {
	ctx := context.Background()
	for _, worktree := range []bool{false, true} {
		t.Run(fmt.Sprint("worktree=", worktree), func(t *testing.T) {
			info := testInfo(t, worktree)
			p := importedPlan(t, info, "alpha")
			called := false
			deleteLocked = func() {
				called = true
				if _, err := os.Lstat(filepath.Join(p.Dir, PlanJSON)); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("plan.json is still there under the lock: %v", err)
				}
				if _, err := os.Lstat(p.DB); err != nil {
					t.Errorf("the engine is gone before the lock is released: %v", err)
				}
				second, err := OpenCache(p.DB)
				if err != nil {
					t.Fatal(err)
				}
				defer second.Close()
				conn, err := second.Conn(ctx)
				if err != nil {
					t.Fatal(err)
				}
				defer conn.Close()
				if _, err := conn.ExecContext(ctx, "PRAGMA busy_timeout = 50"); err != nil {
					t.Fatal(err)
				}
				if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err == nil || !strings.Contains(err.Error(), "database is locked") {
					_, _ = conn.ExecContext(ctx, "ROLLBACK")
					t.Errorf("BEGIN IMMEDIATE during the delete = %v, want database is locked", err)
				}
			}
			t.Cleanup(func() { deleteLocked = func() {} })
			if _, err := DeletePlan(ctx, info.Root, p, "alpha"); err != nil {
				t.Fatal(err)
			}
			if !called {
				t.Fatal("the delete never reached its locked step")
			}
			for _, path := range []string{p.Dir, p.DB} {
				if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("%s still exists: %v", path, err)
				}
			}
		})
	}
}
