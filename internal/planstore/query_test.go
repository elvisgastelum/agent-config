package planstore

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"reflect"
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
