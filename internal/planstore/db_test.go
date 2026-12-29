package planstore

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func openStore(t *testing.T) *sql.DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "plan.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func applied(t *testing.T) *sql.DB {
	t.Helper()
	db := openStore(t)
	if err := Apply(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	return db
}

func exec(t *testing.T, db *sql.DB, query string, args ...any) error {
	t.Helper()
	_, err := db.Exec(query, args...)
	return err
}

func mustExec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if err := exec(t, db, query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

func count(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func wantColumns(t *testing.T, db *sql.DB, table string, columns ...string) {
	t.Helper()
	for _, c := range columns {
		if count(t, db, "SELECT count(*) FROM pragma_table_info(?) WHERE name = ?", table, c) != 1 {
			t.Errorf("%s lacks column %s", table, c)
		}
	}
}

func TestOpenPlainPath(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	sub := filepath.Join(dir, "a b#c%20d")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := Open(filepath.Join(sub, "plan.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := Apply(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "a b#c%20d", "plan.sqlite")); err != nil {
		t.Fatalf("store not at the plain path: %v", err)
	}
	if _, err := Open(filepath.Join(dir, "what?.sqlite")); err == nil {
		t.Fatal("path with ? was accepted")
	}
}

func TestApplySchema(t *testing.T) {
	t.Parallel()
	db := openStore(t)
	for i := 0; i < 2; i++ {
		if err := Apply(context.Background(), db); err != nil {
			t.Fatalf("Apply #%d: %v", i+1, err)
		}
	}
	for _, c := range []struct{ kind, name string }{
		{"table", "plan"}, {"table", "facts"}, {"table", "decisions"}, {"table", "epics"},
		{"table", "tickets"}, {"table", "ticket_sessions"}, {"table", "blocks"},
		{"table", "findings"}, {"view", "waves"},
	} {
		if count(t, db, "SELECT count(*) FROM sqlite_master WHERE type = ? AND name = ?", c.kind, c.name) != 1 {
			t.Errorf("missing %s %s", c.kind, c.name)
		}
	}
	wantColumns(t, db, "tickets", "pr_url")
	wantColumns(t, db, "epics", "pr_url", "merged_at")
}

func TestApplyMigratesOldStore(t *testing.T) {
	t.Parallel()
	db := openStore(t)
	mustExec(t, db, `CREATE TABLE epics (
  id TEXT PRIMARY KEY,
  title TEXT NOT NULL,
  goal TEXT NOT NULL,
  done_when TEXT NOT NULL,
  position INTEGER NOT NULL,
  tracker_id TEXT
)`)
	mustExec(t, db, `CREATE TABLE tickets (
  id TEXT PRIMARY KEY,
  epic_id TEXT REFERENCES epics(id),
  kind TEXT NOT NULL DEFAULT 'story' CHECK (kind IN ('story', 'gap')),
  title TEXT NOT NULL,
  outcome TEXT NOT NULL,
  done_when TEXT NOT NULL,
  size TEXT NOT NULL CHECK (size IN ('P1', 'P2', 'P3', 'P5')),
  touches TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'todo' CHECK (status IN ('todo', 'in_progress', 'done')),
  tracker_id TEXT
)`)
	wantNone := count(t, db, "SELECT count(*) FROM pragma_table_info('tickets') WHERE name = 'pr_url'")
	if wantNone != 0 {
		t.Fatal("old tickets already has pr_url")
	}
	if err := Apply(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	wantColumns(t, db, "tickets", "pr_url")
	wantColumns(t, db, "epics", "pr_url", "merged_at")
}

func TestTicketNeedsEpic(t *testing.T) {
	t.Parallel()
	db := applied(t)
	const ticket = "INSERT INTO tickets (id, epic_id, title, outcome, done_when, size, touches) VALUES ('T1', 'E1', 't', 'o', 'd', 'P2', 'x')"
	if err := exec(t, db, ticket); err == nil {
		t.Fatal("ticket with a missing epic was accepted")
	}
	mustExec(t, db, "INSERT INTO epics (id, title, goal, done_when, position) VALUES ('E1', 't', 'g', 'd', 1)")
	mustExec(t, db, ticket)
}

type wave struct {
	ID   string
	Wave int
}

func waves(t *testing.T, db *sql.DB) []wave {
	t.Helper()
	rows, err := db.Query("SELECT ticket_id, wave FROM waves ORDER BY ticket_id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []wave
	for rows.Next() {
		var w wave
		if err := rows.Scan(&w.ID, &w.Wave); err != nil {
			t.Fatal(err)
		}
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestWavesView(t *testing.T) {
	t.Parallel()
	db := applied(t)
	mustExec(t, db, "INSERT INTO epics (id, title, goal, done_when, position) VALUES ('E1', 't', 'g', 'd', 1)")
	for _, id := range []string{"A", "B", "C", "D", "X", "Y"} {
		mustExec(t, db, "INSERT INTO tickets (id, epic_id, title, outcome, done_when, size, touches) VALUES (?, 'E1', 't', 'o', 'd', 'P2', 'x')", id)
	}
	for _, b := range [][2]string{{"A", "B"}, {"B", "C"}, {"X", "Y"}, {"Y", "X"}} {
		mustExec(t, db, "INSERT INTO blocks (blocker, blocked) VALUES (?, ?)", b[0], b[1])
	}
	for _, c := range []struct {
		name string
		done string
		want []wave
	}{
		{"all open", "", []wave{{"A", 1}, {"B", 2}, {"C", 3}, {"D", 1}}},
		{"A done", "A", []wave{{"B", 1}, {"C", 2}, {"D", 1}}},
	} {
		if c.done != "" {
			mustExec(t, db, "UPDATE tickets SET status = 'done' WHERE id = ?", c.done)
		}
		if got := waves(t, db); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: waves = %v, want %v", c.name, got, c.want)
		}
	}
}
