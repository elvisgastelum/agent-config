package planstore

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// queryStore returns an applied, seeded store open on a file whose path the test can read.
func queryStore(t *testing.T) (*sql.DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "plan.sqlite")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := Apply(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	seedPlan(t, db)
	return db, path
}

func fileBytes(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func sameBytes(t *testing.T, path string, before []byte) {
	t.Helper()
	if after := fileBytes(t, path); string(after) != string(before) {
		t.Errorf("store file changed (%d -> %d bytes)", len(before), len(after))
	}
}

func isRefused(err error) bool {
	var r *RefusedError
	return errors.As(err, &r)
}

func TestQuerySelect(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, _ := queryStore(t)
	mustExec(t, db, "INSERT INTO epics (id, title, goal, done_when, position) VALUES ('E2', 't', 'g', 'd', 2)")
	res, err := queryDB(ctx, db, "SELECT id, position, pr_url FROM epics ORDER BY position")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res.Columns, []string{"id", "position", "pr_url"}) {
		t.Errorf("columns = %v", res.Columns)
	}
	want := [][]any{{"E1", int64(1), "http://pr"}, {"E2", int64(2), nil}}
	if !reflect.DeepEqual(res.Rows, want) {
		t.Errorf("rows = %#v, want %#v", res.Rows, want)
	}
	if res.Write {
		t.Error("a SELECT reported Write")
	}

	t.Run("big integer", func(t *testing.T) {
		res, err := queryDB(ctx, db, "SELECT 9007199254740993")
		if err != nil {
			t.Fatal(err)
		}
		if got, ok := res.Rows[0][0].(int64); !ok || got != 9007199254740993 {
			t.Errorf("value = %#v", res.Rows[0][0])
		}
	})
}

func TestQueryWrites(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, _ := queryStore(t)
	cases := []struct {
		name, sql, check string
		changes          int64
		wantCount        int
	}{
		{"insert", "INSERT INTO facts (id, topic, fact, source) VALUES (2, 't', 'f', 's')", "SELECT count(*) FROM facts", 1, 2},
		{"update", "UPDATE tickets SET status = 'todo'", "SELECT count(*) FROM tickets WHERE status = 'todo'", 2, 2},
		{"delete", "DELETE FROM findings WHERE id = 1", "SELECT count(*) FROM findings", 1, 0},
		{"ticket_sessions", "INSERT INTO ticket_sessions (ticket_id, session_id, started_at, last_seen_at) VALUES ('T2', 's2', 'a', 'b')", "SELECT count(*) FROM ticket_sessions", 1, 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res, err := queryDB(ctx, db, c.sql)
			if err != nil {
				t.Fatal(err)
			}
			if !res.Write || res.Changes != c.changes {
				t.Errorf("Write = %v, Changes = %d, want true, %d", res.Write, res.Changes, c.changes)
			}
			if n := count(t, db, c.check); n != c.wantCount {
				t.Errorf("count = %d, want %d", n, c.wantCount)
			}
		})
	}
	t.Run("insert returning", func(t *testing.T) {
		res, err := queryDB(ctx, db, "INSERT INTO facts (id, topic, fact, source) VALUES (9, 't', 'f', 's') RETURNING id")
		if err != nil {
			t.Fatal(err)
		}
		if !res.Write || !reflect.DeepEqual(res.Rows, [][]any{{int64(9)}}) {
			t.Errorf("result = %+v", res)
		}
		if count(t, db, "SELECT count(*) FROM facts WHERE id = 9") != 1 {
			t.Error("row not committed")
		}
	})
}

func TestQueryRollback(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("foreign key", func(t *testing.T) {
		db, path := queryStore(t)
		before := fileBytes(t, path)
		_, err := queryDB(ctx, db, "INSERT INTO tickets (id, epic_id, title, outcome, done_when, size, touches) VALUES ('T9', 'NOPE', 't', 'o', 'd', 'P2', 'x')")
		if err == nil {
			t.Fatal("no error")
		}
		sameBytes(t, path, before)
	})
	t.Run("check", func(t *testing.T) {
		db, path := queryStore(t)
		before := fileBytes(t, path)
		if _, err := queryDB(ctx, db, "UPDATE tickets SET status = 'bogus'"); err == nil {
			t.Fatal("no error")
		}
		sameBytes(t, path, before)
	})
	t.Run("foreign key check", func(t *testing.T) {
		db, path := queryStore(t)
		raw, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		conn, err := raw.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys=OFF"); err != nil {
			t.Fatal(err)
		}
		if _, err := conn.ExecContext(ctx, "INSERT INTO blocks (blocker, blocked) VALUES ('T1', 'MISSING')"); err != nil {
			t.Fatal(err)
		}
		conn.Close()
		raw.Close()

		before := fileBytes(t, path)
		_, err = queryDB(ctx, db, "INSERT INTO facts (id, topic, fact, source) VALUES (5, 't', 'f', 's')")
		if err == nil || !strings.Contains(err.Error(), "foreign key check failed") {
			t.Fatalf("err = %v", err)
		}
		sameBytes(t, path, before)
		res, err := queryDB(ctx, db, "SELECT * FROM blocks")
		if err != nil || len(res.Rows) != 2 {
			t.Errorf("read in a dangling store: %+v, %v", res, err)
		}
	})
}

func TestQueryMigration(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := applied(t)
	for _, s := range []string{
		"ALTER TABLE tickets DROP COLUMN pr_url",
		"ALTER TABLE epics DROP COLUMN pr_url",
		"ALTER TABLE epics DROP COLUMN merged_at",
		"DROP TABLE ticket_sessions",
	} {
		mustExec(t, db, s)
	}
	if _, err := queryDB(ctx, db, "SELECT pr_url FROM tickets"); err != nil {
		t.Fatal(err)
	}
	if count(t, db, "SELECT count(*) FROM sqlite_master WHERE name = 'ticket_sessions'") != 1 {
		t.Error("ticket_sessions was not recreated")
	}
}

func TestQueryRefusals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, path := queryStore(t)
	dir := t.TempDir()
	vacuumOut := filepath.Join(dir, "vac.db")
	attached := filepath.Join(dir, "x.db")
	before := fileBytes(t, path)

	refused := []string{
		"ATTACH '" + attached + "' AS x",
		"attach database 'x' as y",
		"/* c */ ATTACH 'x' AS y",
		"SELECT 1; ATTACH 'x' AS y",
		"SELECT ';' ; DROP TABLE plan",
		"DELETE FROM main.sqlite_master",
		"UPDATE sqlite_schema SET sql = ''",
		"INSERT INTO sqlite_temp_master VALUES ('table', 'z', 'z', 0, '')",
		"VACUUM",
		"VACUUM INTO '" + vacuumOut + "'",
		"SELECT load_extension('x')",
		"select LOAD_EXTENSION('x')",
		"CREATE TABLE z(a)",
		"DROP TABLE facts",
		"ALTER TABLE facts ADD COLUMN z",
		"CREATE TEMP TABLE z(a)",
		"BEGIN",
		"PRAGMA foreign_keys=OFF",
		"PRAGMA writable_schema=1",
		"PRAGMA journal_mode=OFF",
		"PRAGMA main.user_version = 5",
		"PRAGMA temp.table_info(x)",
		"EXPLAIN ATTACH 'x' AS y",
		"REINDEX",
		"ANALYZE",
		"SELECT randomblob(4)",
		"",
		"-- only a comment",
	}
	for _, s := range refused {
		t.Run("refuse "+s, func(t *testing.T) {
			_, err := queryDB(ctx, db, s)
			if !isRefused(err) {
				t.Fatalf("err = %v, want *RefusedError", err)
			}
		})
	}
	sameBytes(t, path, before)
	for _, f := range []string{attached, vacuumOut, filepath.Join(dir, "y"), "x", "y", "x.db"} {
		if _, err := os.Stat(f); err == nil {
			t.Errorf("%s was created", f)
		}
	}

	allowed := []struct {
		sql  string
		want any
	}{
		{"SELECT 1;\n-- c\n;", int64(1)},
		{"SELECT 'a;b'", "a;b"},
		{`SELECT "title" FROM plan -- ; DROP TABLE plan`, "P <&>"},
	}
	for _, c := range allowed {
		t.Run("allow "+c.sql, func(t *testing.T) {
			res, err := queryDB(ctx, db, c.sql)
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Rows) == 0 || res.Rows[0][0] != c.want {
				t.Errorf("rows = %#v, want %v", res.Rows, c.want)
			}
		})
	}
	if count(t, db, "SELECT count(*) FROM plan") != 1 {
		t.Error("plan table was dropped")
	}
}

// Reads that touch no column of a table, or only its rowid alias, reach the authorizer with an
// empty database name; they are allowed.
func TestQueryRowidReads(t *testing.T) {
	t.Parallel()
	db, _ := queryStore(t)
	for _, s := range []string{"SELECT count(*) FROM facts", "SELECT id FROM plan", `SELECT "id" FROM plan -- ; DROP TABLE plan`} {
		t.Run(s, func(t *testing.T) {
			if _, err := queryDB(context.Background(), db, s); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestQueryPragmas(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, _ := queryStore(t)
	for _, s := range []string{
		"PRAGMA table_info(tickets)",
		"PRAGMA foreign_key_list(blocks)",
		"SELECT name FROM pragma_table_info('tickets')",
	} {
		t.Run(s, func(t *testing.T) {
			res, err := queryDB(ctx, db, s)
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Rows) == 0 {
				t.Error("no rows")
			}
		})
	}
	res, err := queryDB(ctx, db, "PRAGMA foreign_keys")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res.Rows, [][]any{{int64(1)}}) {
		t.Errorf("foreign_keys = %#v", res.Rows)
	}
}

func TestQueryExplainWrite(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, _ := queryStore(t)
	res, err := queryDB(ctx, db, "EXPLAIN INSERT INTO facts (id, topic, fact, source) VALUES (7, 't', 'f', 's')")
	if err != nil {
		t.Fatal(err)
	}
	if res.Write {
		t.Error("EXPLAIN reported Write")
	}
	if n := count(t, db, "SELECT count(*) FROM facts"); n != 1 {
		t.Errorf("facts = %d, want 1", n)
	}
}

func TestQueryPlans(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := newRepo(t)
	put(t, repo, "12-2026/json-plan", "plan.json", `{"kind":"feat","request":"r","title":"P"}`)
	put(t, repo, "12-2026/db-plan", "plan.sqlite", "")

	t.Run("text plan", func(t *testing.T) {
		p, err := Resolve(repo, "json-plan")
		if err != nil {
			t.Fatal(err)
		}
		res, err := Query(ctx, p, "SELECT count(*) FROM plan", Options{})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Rows) != 1 || res.Rows[0][0] != int64(1) {
			t.Fatalf("rows = %#v, want one row holding 1", res.Rows)
		}
		if ok, err := IsCache(p.DB); err != nil || !ok {
			t.Errorf("IsCache(%s) = %v, %v, want true", p.DB, ok, err)
		}
	})
	t.Run("missing store", func(t *testing.T) {
		p := Plan{ID: "12-2026/x", Format: FormatSQLite, DB: filepath.Join(t.TempDir(), "plan.sqlite")}
		_, err := Query(ctx, p, "SELECT 1", Options{})
		if err == nil || !strings.Contains(err.Error(), "no plan.sqlite") {
			t.Fatalf("err = %v", err)
		}
		if _, err := os.Stat(p.DB); err == nil {
			t.Error("plan.sqlite was created")
		}
	})
	t.Run("sqlite plan", func(t *testing.T) {
		p, err := Resolve(repo, "db-plan")
		if err != nil {
			t.Fatal(err)
		}
		if p.Format != FormatSQLite {
			t.Fatalf("format = %v", p.Format)
		}
		res, err := Query(ctx, p, "SELECT count(*) FROM sqlite_master WHERE name = 'plan'", Options{})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(res.Rows, [][]any{{int64(1)}}) {
			t.Errorf("rows = %#v", res.Rows)
		}
	})
}

// An ordinary error that only quotes the schema-write wording is not a refusal.
func TestQuerySchemaWriteWordingIsNotARefusal(t *testing.T) {
	t.Parallel()
	db, _ := queryStore(t)
	for _, q := range []string{
		"SELECT [may not be modified] FROM facts",
		"SELECT [table sqlite_x may not be modified] FROM facts",
		"SELECT [y: table sqlite_x may not be modified] FROM facts",
		"SELECT * FROM [table sqlite_x may not be modified]",
	} {
		_, err := queryDB(context.Background(), db, q)
		var refused *RefusedError
		if err == nil || errors.As(err, &refused) {
			t.Errorf("%s: err = %v, want a plain error", q, err)
		}
	}
}

// hashFile is the sha256 of the bytes of one file.
func hashFile(t *testing.T, path string) [32]byte {
	t.Helper()
	return sha256.Sum256(fileBytes(t, path))
}

// hashDir maps every regular file under dir (slash paths relative to dir) to the sha256 of its bytes.
func hashDir(t *testing.T, dir string) map[string][32]byte {
	t.Helper()
	out := map[string][32]byte{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		out[filepath.ToSlash(rel)] = hashFile(t, p)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// changedSet is the sorted names that were added, removed or modified between two hashDir maps.
func changedSet(before, after map[string][32]byte) []string {
	var out []string
	for name, sum := range after {
		if old, ok := before[name]; !ok || old != sum {
			out = append(out, name)
		}
	}
	for name := range before {
		if _, ok := after[name]; !ok {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// noJournal asserts no rollback journal or WAL sidecar is left beside the database. The DSN sets
// no journal_mode, so SQLite uses its default rollback journal, which it deletes after each
// transaction; a -wal or -shm file would mean the mode changed.
func noJournal(t *testing.T, dbPath string) {
	t.Helper()
	for _, suffix := range []string{"-journal", "-wal", "-shm"} {
		if _, err := os.Stat(dbPath + suffix); err == nil {
			t.Errorf("%s was left behind", dbPath+suffix)
		} else if !errors.Is(err, os.ErrNotExist) {
			t.Error(err)
		}
	}
}

// A failed agi run query write changes no byte of the store. upgrade() persists the store migration
// (its own transaction) even when the statement then fails (RIG-128), so every case first runs a
// SELECT 1 to bring the store current; only then are "bytes identical" claims meaningful. The
// last subtest documents that limit. Nothing here may shell out, hence the empty PATH.
func TestQueryWriteSafetySQLite(t *testing.T) {
	t.Setenv("PATH", "")
	ctx := context.Background()
	newPlan := func(t *testing.T) (Plan, string) {
		t.Helper()
		db, path := queryStore(t)
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		return Plan{ID: "12-2026/s", Format: FormatSQLite, DB: path}, path
	}
	cases := []struct {
		name, sql, want, check string
		wantRows               int64
		dangling               bool
	}{
		{"foreign key insert", "INSERT INTO tickets (id, epic_id, title, outcome, done_when, size, touches) VALUES ('T9', 'NOPE', 't', 'o', 'd', 'P2', 'x')", "foreign key", "SELECT count(*) FROM tickets", 2, false},
		{"foreign key update", "UPDATE tickets SET epic_id = 'nope' WHERE id = 'T1'", "foreign key", "SELECT count(*) FROM tickets WHERE epic_id = 'E1'", 2, false},
		{"check update", "UPDATE tickets SET status = 'bogus'", "check", "SELECT count(*) FROM tickets WHERE status = 'done'", 2, false},
		{"check insert", "INSERT INTO decisions (id, topic, question, answer, decided_by) VALUES (57, 't', 'q', 'a', 'bogus')", "check", "SELECT count(*) FROM decisions", 1, false},
		{"foreign key check", "INSERT INTO facts (id, topic, fact, source) VALUES (5, 't', 'f', 's')", "foreign key check failed", "SELECT count(*) FROM facts", 1, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, path := newPlan(t)
			if tc.dangling {
				raw, err := sql.Open("sqlite", path)
				if err != nil {
					t.Fatal(err)
				}
				conn, err := raw.Conn(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys=OFF"); err != nil {
					t.Fatal(err)
				}
				if _, err := conn.ExecContext(ctx, "INSERT INTO blocks (blocker, blocked) VALUES ('T1', 'MISSING')"); err != nil {
					t.Fatal(err)
				}
				conn.Close()
				raw.Close()
			}
			// Warm-up: bring the store current, see the function comment.
			if _, err := Query(ctx, p, "SELECT 1", Options{}); err != nil {
				t.Fatal(err)
			}
			before := hashFile(t, path)
			_, err := Query(ctx, p, tc.sql, Options{})
			if err == nil || !strings.Contains(strings.ToLower(err.Error()), tc.want) {
				t.Fatalf("err = %v, want one containing %q", err, tc.want)
			}
			if hashFile(t, path) != before {
				t.Error("the store bytes changed after a failed write")
			}
			noJournal(t, path)
			res, err := Query(ctx, p, tc.check, Options{})
			if err != nil {
				t.Fatal(err)
			}
			if res.Rows[0][0] != tc.wantRows {
				t.Errorf("%s = %#v, want %d", tc.check, res.Rows[0][0], tc.wantRows)
			}
			if hashFile(t, path) != before {
				t.Error("the store bytes changed after the follow-up read")
			}
		})
	}

	// The limit: the migration of an old store is persisted before the statement runs, so a
	// failed write on an old store still changes the file, but only by the migration.
	t.Run("old store migrates even when the write fails", func(t *testing.T) {
		db, path := queryStore(t)
		mustExec(t, db, "DROP TABLE ticket_sessions")
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		p := Plan{ID: "12-2026/s", Format: FormatSQLite, DB: path}
		before := hashFile(t, path)
		_, err := Query(ctx, p, "UPDATE tickets SET epic_id = 'nope' WHERE id = 'T1'", Options{})
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "foreign key") {
			t.Fatalf("err = %v", err)
		}
		if hashFile(t, path) == before {
			t.Error("the migration was not persisted")
		}
		noJournal(t, path)
		res, err := Query(ctx, p, "SELECT count(*) FROM sqlite_master WHERE name = 'ticket_sessions'", Options{})
		if err != nil || res.Rows[0][0] != int64(1) {
			t.Errorf("ticket_sessions = %+v, %v, want recreated", res, err)
		}
		if res, err := Query(ctx, p, "SELECT count(*) FROM tickets WHERE epic_id = 'E1'", Options{}); err != nil || res.Rows[0][0] != int64(2) {
			t.Errorf("tickets = %+v, %v, want the failed write undone", res, err)
		}
	})
}

// A failed write to a JSON plan changes no record file and not the cache. A crash partway through
// the renames can leave a mix of old and new files; that limit is not asserted, because it is not
// guaranteed. Nothing here may shell out, hence the empty PATH.
func TestQueryWriteSafetyText(t *testing.T) {
	t.Setenv("PATH", "")
	ctx := context.Background()
	injected := errors.New("injected fault")
	nth := func(n int) func() bool {
		calls := 0
		return func() bool { calls++; return calls == n }
	}
	bump := "UPDATE tickets SET title = title || 'x'"
	progress := "UPDATE tickets SET status = 'done', pr_url = 'u' WHERE id = 'T1'"
	mixed := "UPDATE tickets SET title = 'x', status = 'done' WHERE id = 'T1'"
	createFails := func() {
		fail := nth(2)
		recordFS.createTemp = func(dir, pattern string) (*os.File, error) {
			if fail() {
				return nil, injected
			}
			return os.CreateTemp(dir, pattern)
		}
	}
	renameFails := func() {
		fail := nth(2)
		recordFS.rename = func(from, to string) error {
			if fail() {
				return injected
			}
			return os.Rename(from, to)
		}
	}
	hashesFail := func() {
		writeHashes = func(context.Context, querier, cacheHashes) error { return injected }
	}
	commitFails := func() {
		commitHook = func(func() error) error { return injected }
	}
	commitBusy := func() {
		commitHook = func(func() error) error {
			return errors.New("planstore: commit: database is locked (5) (SQLITE_BUSY)")
		}
	}
	failing := []struct {
		name, sql, want string
		inject          func()
	}{
		{"check", "INSERT INTO design_tracks (scope, track, reason, decided_by) VALUES ('plan', 'bogus', 'r', 'user')", "check", func() {}},
		{"check on tickets", "UPDATE tickets SET status = 'bogus'", "check", func() {}},
		{"foreign key update", "UPDATE tickets SET epic_id = 'nope' WHERE id = 'T1'", "foreign key", func() {}},
		{"foreign key insert", "INSERT INTO tickets (id, epic_id, title, outcome, done_when, size, touches) VALUES ('T9', 'NOPE', 't', 'o', 'd', 'P2', 'x')", "foreign key", func() {}},
		{"createTemp fails on the second file", bump, "injected fault", createFails},
		{"rename fails on the second file", bump, "injected fault", renameFails},
		{"remove fails on the second file", "DELETE FROM facts", "injected fault", func() {
			fail := nth(2)
			recordFS.remove = func(name string) error {
				if fail() {
					return injected
				}
				return os.Remove(name)
			}
		}},
		{"writeHashes fails", bump, "injected fault", hashesFail},
		{"commit fails before committing", bump, "injected fault", commitFails},
		{"commit reports busy without committing", bump, "database is locked", commitBusy},
		{"progress: createTemp fails on the second event", progress, "injected fault", createFails},
		{"progress: rename fails on the second event", progress, "injected fault", renameFails},
		{"progress: writeHashes fails", progress, "injected fault", hashesFail},
		{"progress: commit fails before committing", progress, "injected fault", commitFails},
		{"progress: commit reports busy without committing", progress, "database is locked", commitBusy},
		{"record and event: rename fails on the event", mixed, "injected fault", renameFails},
		{"record and event: commit fails before committing", mixed, "injected fault", commitFails},
	}
	for _, tc := range failing {
		t.Run("fails: "+tc.name, func(t *testing.T) {
			faultVars(t)
			p := textPlan(t)
			// Warm-up: builds the cache, and adds a second fact for the remove fault.
			mustQuery(t, p, "INSERT INTO facts (id, topic, fact, source) VALUES (2, 't2', 'f2', 's2')")
			recs := hashDir(t, p.Dir)
			cache := hashFile(t, p.DB)
			tc.inject()
			_, err := Query(ctx, p, tc.sql, Options{})
			if err == nil || !strings.Contains(strings.ToLower(err.Error()), tc.want) {
				t.Fatalf("err = %v, want one containing %q", err, tc.want)
			}
			if got := hashDir(t, p.Dir); !reflect.DeepEqual(got, recs) {
				t.Errorf("record files changed: %v", changedSet(recs, got))
			}
			if hashFile(t, p.DB) != cache {
				t.Error("the cache bytes changed after a failed write")
			}
			noTempFiles(t, p.Dir)
			noJournal(t, p.DB)
		})
	}

	good := []struct {
		name, sql string
		want      []string
		events    int // new files under progress/events (their names are random)
	}{
		{"one title", "UPDATE tickets SET title = 'new' WHERE id = 'T1'", []string{"tickets/T1.json"}, 0},
		{"every title", bump, []string{"tickets/T1.json", "tickets/T2.json"}, 0},
		{"insert a fact", "INSERT INTO facts (id, topic, fact, source) VALUES (2, 't2', 'f2', 's2')", []string{"facts/2.json"}, 0},
		{"delete a finding", "DELETE FROM findings WHERE id = 1", []string{"findings/1.json"}, 0},
		{"progress only", "UPDATE tickets SET status = 'todo'", nil, 0},
		{"progress", "UPDATE tickets SET status = 'done' WHERE id = 'T1'", nil, 1},
		{"no-op", "UPDATE tickets SET title = title", nil, 0},
	}
	for _, tc := range good {
		t.Run("writes: "+tc.name, func(t *testing.T) {
			p := textPlan(t)
			mustQuery(t, p, "SELECT 1")
			before := hashDir(t, p.Dir)
			mustQuery(t, p, tc.sql)
			after := hashDir(t, p.Dir)
			var records, events []string
			for _, name := range changedSet(before, after) {
				if strings.HasPrefix(name, EventsDir+"/") && strings.HasSuffix(name, ".json") {
					events = append(events, name)
				} else {
					records = append(records, name)
				}
			}
			if !reflect.DeepEqual(records, tc.want) || len(events) != tc.events {
				t.Errorf("changed files = %v and %v, want %v and %d events", records, events, tc.want, tc.events)
			}
			hashesMatchFiles(t, p)
			noTempFiles(t, p.Dir)
		})
	}

	// The cache bytes are not asserted here: the cache committed, and the next query rebuilds it
	// from the old files.
	t.Run("commit reports busy after it committed", func(t *testing.T) {
		faultVars(t)
		p := textPlan(t)
		mustQuery(t, p, "SELECT 1")
		before := hashDir(t, p.Dir)
		busy := errors.New("planstore: commit: database is locked (5) (SQLITE_BUSY)")
		commitHook = func(commit func() error) error {
			if err := commit(); err != nil {
				return err
			}
			return busy
		}
		_, err := Query(ctx, p, "UPDATE tickets SET title = 'after' WHERE id = 'T1'", Options{})
		if !errors.Is(err, busy) {
			t.Fatalf("err = %v, want the busy error", err)
		}
		if got := hashDir(t, p.Dir); !reflect.DeepEqual(got, before) {
			t.Errorf("record files were not restored: %v", changedSet(before, got))
		}
		commitHook = func(commit func() error) error { return commit() }
		res, err := Query(ctx, p, "SELECT title FROM tickets WHERE id = 'T1'", Options{})
		var cse *CacheStateError
		if errors.As(err, &cse) {
			t.Fatalf("the next query is stuck: %v", err)
		}
		if err != nil {
			t.Fatal(err)
		}
		if res.Rows[0][0] != "t" {
			t.Errorf("title = %#v, want the old value t", res.Rows[0][0])
		}
		hashesMatchFiles(t, p)
	})
}
