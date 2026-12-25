package planning_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/items/loop"
	"github.com/elvisgastelum/agent-config/internal/items/planning"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// Ported from tests/planning.test.ts (PLAN_SCHEMA and store migration). The SQL runs through
// planstore.Open, a fresh connection per call as an agent's call is; each store is a file, so
// state lasts between calls.

type row = map[string]any

type store struct {
	t    *testing.T
	path string
}

// newBareStore is an empty database file.
func newBareStore(t *testing.T) *store {
	t.Helper()
	return &store{t: t, path: filepath.Join(t.TempDir(), "store.db")}
}

// newStore is a store with the plan schema.
func newStore(t *testing.T) *store {
	t.Helper()
	s := newBareStore(t)
	s.exec(planning.PlanSchema())
	return s
}

// run executes sql, possibly several statements, on its own connection, which starts with foreign
// keys on and a busy timeout. A SELECT returns its rows; anything else returns none.
func (s *store) run(q string) ([]row, error) {
	db, err := planstore.Open(s.path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	ctx := context.Background()
	if !strings.HasPrefix(strings.ToUpper(strings.TrimSpace(q)), "SELECT") {
		_, err := db.ExecContext(ctx, q)
		return nil, err
	}
	rs, err := db.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	return scanRows(rs)
}

func scanRows(rs *sql.Rows) ([]row, error) {
	cols, err := rs.Columns()
	if err != nil {
		return nil, err
	}
	var rows []row
	for rs.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rs.Scan(ptrs...); err != nil {
			return nil, err
		}
		r := row{}
		for i, c := range cols {
			r[c] = vals[i]
		}
		rows = append(rows, r)
	}
	return rows, rs.Err()
}

// exec runs sql with foreign keys on and fails the test on error.
func (s *store) exec(sql string) {
	s.t.Helper()
	if _, err := s.run(sql); err != nil {
		s.t.Fatalf("sql: %v\n%s", err, sql)
	}
}

// execFails runs sql with foreign keys on and fails the test unless it reports an error.
func (s *store) execFails(sql string) {
	s.t.Helper()
	if _, err := s.run(sql); err == nil {
		s.t.Fatalf("store accepted %q", sql)
	}
}

// write runs sql under content.StoreWritePrefix, the pragma prefix the rendered skills no longer
// use (they write through agi, not sqlite3), so only tests and golden maps still read it
// (planstore connections already have foreign keys on).
func (s *store) write(sql string) error {
	_, err := s.run(content.StoreWritePrefix + " " + sql)
	return err
}

func (s *store) mustWrite(sql string) {
	s.t.Helper()
	if err := s.write(sql); err != nil {
		s.t.Fatalf("write %q: %v", sql, err)
	}
}

// query returns the rows of a SELECT.
func (s *store) query(sql string) []row {
	s.t.Helper()
	rows, err := s.run(sql)
	if err != nil {
		s.t.Fatalf("sql: %v\n%s", err, sql)
	}
	return rows
}

func (s *store) addTicket(id string, opts ...string) {
	s.t.Helper()
	status, size := "todo", "P3"
	if len(opts) > 0 {
		status = opts[0]
	}
	if len(opts) > 1 {
		size = opts[1]
	}
	s.exec("INSERT INTO tickets (id, title, outcome, done_when, size, touches, status) VALUES ('" +
		id + "', '" + id + "', 'outcome', 'criteria', '" + size + "', 'area', '" + status + "');")
}

func (s *store) block(blocker, blocked string) {
	s.t.Helper()
	s.exec("INSERT INTO blocks (blocker, blocked) VALUES ('" + blocker + "', '" + blocked + "');")
}

type wave struct {
	ID   string
	Wave int
}

func (s *store) waves() []wave {
	s.t.Helper()
	var out []wave
	for _, r := range s.query("SELECT ticket_id, wave FROM waves ORDER BY wave, ticket_id") {
		out = append(out, wave{r["ticket_id"].(string), int(r["wave"].(int64))})
	}
	return out
}

func (s *store) wantWaves(want ...wave) {
	s.t.Helper()
	if got := s.waves(); !reflect.DeepEqual(got, want) {
		s.t.Errorf("waves = %v, want %v", got, want)
	}
}

func (s *store) wantRows(sql string, want []row) {
	s.t.Helper()
	if got := s.query(sql); !reflect.DeepEqual(got, want) {
		s.t.Errorf("%s = %v, want %v", sql, got, want)
	}
}

func (s *store) columnCount(table, column string) int {
	s.t.Helper()
	r := s.query("SELECT count(*) AS n FROM pragma_table_info('" + table + "') WHERE name = '" + column + "'")
	return int(r[0]["n"].(int64))
}

func TestPlanSchemaRunsAgain(t *testing.T) {
	s := newStore(t)
	s.exec(planning.PlanSchema())
}

func TestPlanSchemaWaves(t *testing.T) {
	s := newStore(t)
	s.addTicket("A", "done")
	for _, id := range []string{"B", "C", "D", "E"} {
		s.addTicket(id)
	}
	s.block("A", "C")
	s.block("B", "C")
	s.block("C", "D")
	s.wantWaves(wave{"B", 1}, wave{"E", 1}, wave{"C", 2}, wave{"D", 3})
}

func TestPlanSchemaCycleLeftOut(t *testing.T) {
	s := newStore(t)
	s.addTicket("X")
	s.addTicket("Y")
	s.block("X", "Y")
	s.block("Y", "X")
	s.wantWaves()
}

func TestPlanSchemaBehindCycleLeftOut(t *testing.T) {
	s := newStore(t)
	for _, id := range []string{"A", "C", "Y", "D", "E"} {
		s.addTicket(id)
	}
	s.block("A", "C")
	s.block("C", "Y")
	s.block("Y", "C")
	s.block("C", "D")
	s.wantWaves(wave{"A", 1}, wave{"E", 1})
}

func TestPlanSchemaRefusesGhostBlocker(t *testing.T) {
	s := newStore(t)
	s.addTicket("A")
	// The unchecked insert turns the checks off on its own connection.
	if _, err := s.run("PRAGMA foreign_keys = OFF; INSERT INTO blocks (blocker, blocked) VALUES ('UNCHECKED', 'A');"); err != nil {
		t.Fatalf("insert with the checks off failed: %v", err)
	}
	if err := s.write("INSERT INTO blocks (blocker, blocked) VALUES ('GHOST', 'A');"); err == nil {
		t.Error("a blocker that names no ticket was accepted under the write prefix")
	}
}

func TestPlanSchemaRejectsLargeStory(t *testing.T) {
	s := newStore(t)
	s.execFails("INSERT INTO tickets (id, title, outcome, done_when, size, touches, status) VALUES ('BIG', 'BIG', 'outcome', 'criteria', 'P8', 'area', 'todo');")
}

// oldSchema is the schema before tickets.pr_url and ticket_sessions, as stores written by 0.18.0 have it.
const oldSchema = `
CREATE TABLE plan (id INTEGER PRIMARY KEY CHECK (id = 1), title TEXT NOT NULL, kind TEXT NOT NULL, request TEXT NOT NULL, outcome TEXT, status TEXT NOT NULL DEFAULT 'interview', tracker TEXT NOT NULL DEFAULT 'store', created_at TEXT NOT NULL DEFAULT (datetime('now')));
CREATE TABLE epics (id TEXT PRIMARY KEY, title TEXT NOT NULL, goal TEXT NOT NULL, done_when TEXT NOT NULL, position INTEGER NOT NULL, tracker_id TEXT);
CREATE TABLE tickets (id TEXT PRIMARY KEY, epic_id TEXT REFERENCES epics(id), kind TEXT NOT NULL DEFAULT 'story', title TEXT NOT NULL, outcome TEXT NOT NULL, done_when TEXT NOT NULL, size TEXT NOT NULL, touches TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'todo', tracker_id TEXT);
CREATE TABLE blocks (blocker TEXT NOT NULL REFERENCES tickets(id), blocked TEXT NOT NULL REFERENCES tickets(id), PRIMARY KEY (blocker, blocked));
`

func newOldStore(t *testing.T) *store {
	t.Helper()
	s := newBareStore(t)
	s.exec(oldSchema)
	return s
}

// migrate runs the migration the way an agent does: check, then add what is missing.
func (s *store) migrate() {
	s.t.Helper()
	m := loop.StoreMigration
	if len(s.query(m.Check)) == 0 {
		s.mustWrite(m.AddPRURL)
	}
	if len(s.query(m.EpicsCheck)) == 0 {
		s.mustWrite(m.AddEpicPRURL)
	}
	if len(s.query(m.EpicsMergedCheck)) == 0 {
		s.mustWrite(m.AddEpicMergedAt)
	}
	s.mustWrite(m.Sessions)
}

func TestMigrationNewStoreHasEpicsPRURL(t *testing.T) {
	s := newStore(t)
	if len(s.query(loop.StoreMigration.EpicsCheck)) == 0 {
		t.Error("new store lacks the epics.pr_url check row")
	}
	if n := s.columnCount("epics", "pr_url"); n != 1 {
		t.Errorf("epics.pr_url columns = %d, want 1", n)
	}
}

func TestMigrationAddsEpicsPRURL(t *testing.T) {
	s := newOldStore(t)
	s.exec(loop.StoreMigration.AddPRURL)
	s.exec("INSERT INTO epics VALUES ('E1', 'Epic', 'goal', 'done', 1, NULL);")
	if len(s.query(loop.StoreMigration.EpicsCheck)) != 0 {
		t.Error("epics.pr_url is present before the migration")
	}
	s.migrate()
	if n := s.columnCount("tickets", "pr_url"); n != 1 {
		t.Errorf("tickets.pr_url columns = %d, want 1", n)
	}
	if n := s.columnCount("epics", "pr_url"); n != 1 {
		t.Errorf("epics.pr_url columns = %d, want 1", n)
	}
	s.wantRows("SELECT id, pr_url FROM epics", []row{{"id": "E1", "pr_url": nil}})
}

func TestMigrationNewStoreHasEpicsMergedAt(t *testing.T) {
	s := newStore(t)
	if len(s.query(loop.StoreMigration.EpicsMergedCheck)) == 0 {
		t.Error("new store lacks the epics.merged_at check row")
	}
	if n := s.columnCount("epics", "merged_at"); n != 1 {
		t.Errorf("epics.merged_at columns = %d, want 1", n)
	}
}

func TestMigrationAddsEpicsMergedAt(t *testing.T) {
	s := newOldStore(t)
	s.exec(loop.StoreMigration.AddPRURL)
	s.exec(loop.StoreMigration.AddEpicPRURL)
	s.exec("INSERT INTO epics VALUES ('E1', 'Epic', 'goal', 'done', 1, NULL, 'https://x/pull/1');")
	if len(s.query(loop.StoreMigration.EpicsMergedCheck)) != 0 {
		t.Error("epics.merged_at is present before the migration")
	}
	s.migrate()
	if n := s.columnCount("epics", "merged_at"); n != 1 {
		t.Errorf("epics.merged_at columns = %d, want 1", n)
	}
	s.wantRows("SELECT id, pr_url, merged_at FROM epics", []row{{"id": "E1", "pr_url": "https://x/pull/1", "merged_at": nil}})
}

func TestMigrationTwiceLeavesOneMergedAt(t *testing.T) {
	s := newOldStore(t)
	s.migrate()
	s.migrate()
	if n := s.columnCount("epics", "merged_at"); n != 1 {
		t.Errorf("epics.merged_at columns = %d, want 1", n)
	}
}

func TestMigrationNeitherPRURLColumn(t *testing.T) {
	s := newOldStore(t)
	s.migrate()
	if n := s.columnCount("tickets", "pr_url"); n != 1 {
		t.Errorf("tickets.pr_url columns = %d, want 1", n)
	}
	if n := s.columnCount("epics", "pr_url"); n != 1 {
		t.Errorf("epics.pr_url columns = %d, want 1", n)
	}
}

func TestMigrationTwiceLeavesOnePRURLEach(t *testing.T) {
	s := newOldStore(t)
	s.migrate()
	s.migrate()
	if n := s.columnCount("tickets", "pr_url"); n != 1 {
		t.Errorf("tickets.pr_url columns = %d, want 1", n)
	}
	if n := s.columnCount("epics", "pr_url"); n != 1 {
		t.Errorf("epics.pr_url columns = %d, want 1", n)
	}
}

func TestMigrationOldStoreAcceptsWrite(t *testing.T) {
	s := newOldStore(t)
	s.exec("INSERT INTO epics VALUES ('E1', 'Epic', 'goal', 'done', 1, NULL); INSERT INTO tickets (id, epic_id, title, outcome, done_when, size, touches, status) VALUES ('T-1', 'E1', 'One', 'o', 'd', 'P2', 'src', 'in_progress'), ('T-2', 'E1', 'Two', 'o', 'd', 'P1', 'src', 'todo'); INSERT INTO blocks VALUES ('T-1', 'T-2');")
	before := s.query("SELECT * FROM tickets ORDER BY id")
	s.migrate()
	after := s.query("SELECT * FROM tickets ORDER BY id")
	for _, r := range before {
		r["pr_url"] = nil
	}
	if !reflect.DeepEqual(after, before) {
		t.Errorf("tickets after migration = %v, want %v", after, before)
	}
	s.wantRows("SELECT count(*) AS n FROM blocks", []row{{"n": int64(1)}})
	s.mustWrite("UPDATE tickets SET pr_url = 'https://example.test/pr/1' WHERE id = 'T-1'; INSERT INTO ticket_sessions (ticket_id, session_id, started_at, last_seen_at) VALUES ('T-1', 's1', datetime('now'), datetime('now'));")
	s.wantRows("SELECT pr_url FROM tickets WHERE id = 'T-1'", []row{{"pr_url": "https://example.test/pr/1"}})
	s.wantRows("SELECT ticket_id, session_id, ended_at FROM ticket_sessions", []row{{"ticket_id": "T-1", "session_id": "s1", "ended_at": nil}})
}

func TestMigrationIsIdempotent(t *testing.T) {
	s := newOldStore(t)
	s.migrate()
	s.migrate()
	newStore(t).migrate()
}

func TestMigrationNewStoreHasPRURLAndSessions(t *testing.T) {
	s := newStore(t)
	s.addTicket("A")
	s.mustWrite("UPDATE tickets SET pr_url = 'u' WHERE id = 'A';")
	if len(s.query(loop.StoreMigration.Check)) == 0 {
		t.Error("new store lacks the tickets.pr_url check row")
	}
	if err := s.write("INSERT INTO ticket_sessions (ticket_id, session_id, started_at, last_seen_at) VALUES ('GHOST', 's', 'now', 'now');"); err == nil {
		t.Error("a session for a ticket that does not exist was accepted")
	}
}

func TestMigrationDeletingTicketDeletesSessions(t *testing.T) {
	s := newStore(t)
	s.addTicket("A")
	s.addTicket("B")
	s.mustWrite("INSERT INTO ticket_sessions (ticket_id, session_id, started_at, last_seen_at) VALUES ('A', 's1', 'now', 'now'), ('B', 's2', 'now', 'now');")
	s.mustWrite("DELETE FROM tickets WHERE id = 'A';")
	s.wantRows("SELECT ticket_id FROM ticket_sessions", []row{{"ticket_id": "B"}})
}

func TestStoreWritePrefix(t *testing.T) {
	if content.StoreWritePrefix != "PRAGMA busy_timeout = 5000; PRAGMA foreign_keys = ON;" {
		t.Errorf("write prefix = %q", content.StoreWritePrefix)
	}
	if strings.Contains(content.StoreWritePrefix, ".timeout") {
		t.Error("write prefix uses the CLI-only .timeout")
	}
}

func TestWavesViewLayersMigratedStore(t *testing.T) {
	s := newOldStore(t)
	s.migrate()
	s.exec(planning.PlanSchema())
	s.addTicket("A")
	s.addTicket("B")
	s.block("A", "B")
	s.wantWaves(wave{"A", 1}, wave{"B", 2})
}
