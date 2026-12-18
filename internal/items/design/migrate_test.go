package design_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/elvisgastelum/agent-config/internal/items/design"
)

// ACG-28: a store with the figma_ tables moves to the design_ tables, with a backup first and
// read-only views under the old names.

const planTables = `
CREATE TABLE tickets (id TEXT PRIMARY KEY, title TEXT NOT NULL);
CREATE TABLE epics (id TEXT PRIMARY KEY, title TEXT NOT NULL);
CREATE TABLE decisions (id INTEGER PRIMARY KEY, text TEXT NOT NULL);
INSERT INTO tickets VALUES ('T1', 'login'), ('T2', 'invoices');
INSERT INTO epics VALUES ('E1', 'billing');
INSERT INTO decisions VALUES (1, 'use cards'), (2, 'skip empty state');
`

const legacyRows = `
INSERT INTO figma_tracks VALUES ('T1', 'frontend', 'has screens', 'user'), ('T2', 'backend', 'api only', 'recommendation');
INSERT INTO figma_designs (id, url, file_key, node_id, scope_kind, name, version, status, reason) VALUES
  ('D1', 'https://figma.com/design/abc?node-id=1-2', 'abc', '1:2', 'frame', 'Invoices', 'v7', 'in_scope', NULL),
  ('D2', 'https://figma.com/design/abc?node-id=3-4', 'abc', '3:4', 'section', 'Old', NULL, 'stale', 'moved');
INSERT INTO figma_elements VALUES
  ('E1', 'D1', '1:3', 'screen', NULL, 'Invoice list', NULL, 'in_scope', NULL, NULL),
  ('E2', 'D1', '1:4', 'copy', 'E1', 'No invoices yet', 'No invoices yet', 'in_scope', NULL, NULL),
  ('E3', 'D1', '1:5', 'action', 'E1', 'Export', NULL, 'deferred', 'later', 'T2'),
  ('E4', 'D2', '3:5', 'component', NULL, 'Badge', NULL, 'out_of_scope', 'not used', NULL);
INSERT INTO figma_states VALUES ('E1', 'empty', 'node', 'E2', NULL), ('E1', 'loading', 'decision', NULL, 2), ('E1', 'error', 'not_applicable', NULL, NULL);
INSERT INTO figma_requirements VALUES
  ('R1', 'T1', 'Show empty copy', 'figma', NULL, NULL),
  ('R2', 'T1', 'Audit export', 'not_in_figma', 'user', 1);
INSERT INTO figma_trace VALUES ('R1', 'E2'), ('R1', 'E1');
INSERT INTO figma_gates (gate, scope, status, reason, decided_by) VALUES ('F1', 'T1', 'passed', NULL, 'check'), ('F3', 'T1', 'waived', 'time', 'user');
INSERT INTO figma_gaps (ticket_id, epic_id, element_id, kind, expected, actual, severity, action) VALUES
  ('T1', NULL, 'E2', 'missing', 'copy', 'none', 'high', 'fix'),
  (NULL, 'E1', 'E3', 'conflict', 'a', 'b', 'low', 'ask');
`

func readFixture(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "legacy_figma_schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func openDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path+"?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func mustExec(t *testing.T, db *sql.DB, q string) {
	t.Helper()
	if _, err := db.Exec(q); err != nil {
		t.Fatalf("%v\n%s", err, q)
	}
}

// legacyStore builds a store as an older release left it, closes it, and returns a copy of the
// file next to it.
func legacyStore(t *testing.T) (path, copyPath string) {
	t.Helper()
	dir := t.TempDir()
	path = filepath.Join(dir, "plan.sqlite")
	db := openDB(t, path)
	mustExec(t, db, planTables)
	mustExec(t, db, readFixture(t))
	mustExec(t, db, legacyRows)
	db.Close()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	copyPath = filepath.Join(t.TempDir(), "copy.sqlite")
	if err := os.WriteFile(copyPath, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path, copyPath
}

// dump is the sorted rows of a query, one string each.
func dump(t *testing.T, db *sql.DB, q string) []string {
	t.Helper()
	rows, err := db.Query(q)
	if err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	var out []string
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		out = append(out, fmt.Sprintf("%#v", vals))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

func typeOf(t *testing.T, db *sql.DB, name string) string {
	t.Helper()
	var typ string
	err := db.QueryRow("SELECT type FROM sqlite_master WHERE name = ?", name).Scan(&typ)
	if err == sql.ErrNoRows {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return typ
}

// everything dumps the schema and every table's rows.
func everything(t *testing.T, db *sql.DB) string {
	t.Helper()
	master := dump(t, db, "SELECT name, type, sql FROM sqlite_master ORDER BY name")
	var sb strings.Builder
	sb.WriteString(strings.Join(master, "\n"))
	for _, n := range dump(t, db, "SELECT name FROM sqlite_master WHERE type = 'table'") {
		name := n[strings.Index(n, `"`)+1 : strings.LastIndex(n, `"`)]
		sb.WriteString("\n-- " + name + "\n" + strings.Join(dump(t, db, "SELECT * FROM \""+name+"\""), "\n"))
	}
	return sb.String()
}

func count(t *testing.T, db *sql.DB, table string) int {
	t.Helper()
	var n int
	if err := db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestMigrateMovesEveryRowToTheDesignTables(t *testing.T) {
	_, path := legacyStore(t)
	ctx := context.Background()
	before := map[string][]string{}
	pre := openDB(t, path)
	for _, tb := range design.Tables() {
		before[tb.Name] = dump(t, pre, "SELECT * FROM "+tb.Legacy)
		if len(before[tb.Name]) < 2 {
			t.Fatalf("fixture has %d rows in %s", len(before[tb.Name]), tb.Legacy)
		}
	}
	pre.Close()

	db := openDB(t, path)
	backup, err := design.Migrate(ctx, db, path)
	if err != nil {
		t.Fatal(err)
	}
	if backup != path+design.BackupSuffix {
		t.Errorf("backup = %q", backup)
	}
	for _, tb := range design.Tables() {
		if got := dump(t, db, "SELECT * FROM "+tb.Name); !slices.Equal(got, before[tb.Name]) {
			t.Errorf("%s rows differ:\n%v\nwant\n%v", tb.Name, got, before[tb.Name])
		}
		if typ := typeOf(t, db, tb.Name); typ != "table" {
			t.Errorf("%s is %q", tb.Name, typ)
		}
		if typ := typeOf(t, db, tb.Legacy); typ != "view" {
			t.Errorf("%s is %q, want view", tb.Legacy, typ)
		}
		if got := dump(t, db, "SELECT * FROM "+tb.Legacy); !slices.Equal(got, before[tb.Name]) {
			t.Errorf("view %s differs", tb.Legacy)
		}
		if _, err := db.Exec("INSERT INTO " + tb.Legacy + " SELECT * FROM " + tb.Name + " LIMIT 1"); err == nil {
			t.Errorf("insert into view %s succeeded", tb.Legacy)
		}
	}
	if typ := typeOf(t, db, design.CoverageView); typ != "view" {
		t.Errorf("%s is %q", design.CoverageView, typ)
	}
	if got, want := dump(t, db, "SELECT * FROM "+design.LegacyCoverageView), dump(t, db, "SELECT * FROM "+design.CoverageView); !slices.Equal(got, want) || len(got) == 0 {
		t.Errorf("legacy coverage = %v, want %v", got, want)
	}
	if _, err := db.Exec("INSERT INTO figma_tracks (scope, track, reason, decided_by) VALUES ('X', 'other', 'r', 'user')"); err == nil {
		t.Error("the figma_tracks view accepted a write")
	}
	if fk := dump(t, db, "PRAGMA foreign_key_check"); len(fk) != 0 {
		t.Errorf("foreign_key_check: %v", fk)
	}
}

func TestMigrateBacksUpTheStoreFirst(t *testing.T) {
	path, _ := legacyStore(t)
	db := openDB(t, path)
	backup, err := design.Migrate(context.Background(), db, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(backup); err != nil {
		t.Fatal(err)
	}
	b := openDB(t, backup)
	for _, tb := range design.Tables() {
		if typ := typeOf(t, b, tb.Legacy); typ != "table" {
			t.Errorf("backup %s is %q, want table", tb.Legacy, typ)
		}
		if n := count(t, b, tb.Legacy); n < 2 {
			t.Errorf("backup %s holds %d rows", tb.Legacy, n)
		}
		if typ := typeOf(t, b, tb.Name); typ != "" {
			t.Errorf("backup has %s as %q", tb.Name, typ)
		}
	}
}

func TestMigrateSecondRunIsANoOp(t *testing.T) {
	path, _ := legacyStore(t)
	ctx := context.Background()
	db := openDB(t, path)
	if _, err := design.Migrate(ctx, db, path); err != nil {
		t.Fatal(err)
	}
	after := everything(t, db)
	backup, err := design.Migrate(ctx, db, path)
	if err != nil || backup != "" {
		t.Fatalf("second run = %q, %v", backup, err)
	}
	if _, err := os.Stat(path + design.BackupSuffix + ".1"); err == nil {
		t.Error("a second backup was written")
	}
	if got := everything(t, db); got != after {
		t.Error("the second run changed the store")
	}
}

func TestMigrateFailureLeavesTheStoreUnchanged(t *testing.T) {
	path, _ := legacyStore(t)
	db := openDB(t, path)
	// An incompatible design_gaps makes the last copy fail, after the earlier ones ran.
	mustExec(t, db, "CREATE TABLE design_gaps (id INTEGER PRIMARY KEY)")
	before := everything(t, db)
	backup, err := design.Migrate(context.Background(), db, path)
	if err == nil {
		t.Fatal("migrate succeeded")
	}
	if !strings.Contains(err.Error(), "design: migrate store") {
		t.Errorf("error = %v", err)
	}
	if backup == "" {
		t.Error("no backup path with the error")
	}
	if got := everything(t, db); got != before {
		t.Errorf("the store changed:\n%s\nwas\n%s", got, before)
	}
	// No transaction is left open on the pool.
	for i := 0; i < 3; i++ {
		if _, err := db.Exec("BEGIN; ROLLBACK;"); err != nil {
			t.Fatalf("pool is unusable: %v", err)
		}
	}
}

func TestMigrateTxRunsInTheCallersTransaction(t *testing.T) {
	path, _ := legacyStore(t)
	ctx := context.Background()
	db := openDB(t, path)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	did, err := design.MigrateTx(ctx, tx)
	if err != nil || !did {
		t.Fatalf("first = %v, %v", did, err)
	}
	did, err = design.MigrateTx(ctx, tx)
	if err != nil || did {
		t.Fatalf("second = %v, %v", did, err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if typeOf(t, db, "design_tracks") != "table" || typeOf(t, db, "figma_tracks") != "view" {
		t.Error("the store was not migrated")
	}
	if n := count(t, db, "design_gaps"); n != 2 {
		t.Errorf("design_gaps has %d rows", n)
	}
}

func TestMigrateFreshStoreIsANoOp(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plan.sqlite")
	db := openDB(t, path)
	mustExec(t, db, planTables)
	mustExec(t, db, design.Schema())
	mustExec(t, db, design.Schema())
	if typ := typeOf(t, db, "figma_tracks"); typ != "view" {
		t.Fatalf("figma_tracks is %q", typ)
	}
	var typ string
	if err := db.QueryRow(design.MigrationCheck).Scan(&typ); err != nil || typ != "view" {
		t.Fatalf("check = %q, %v", typ, err)
	}
	before := everything(t, db)
	backup, err := design.Migrate(context.Background(), db, path)
	if err != nil || backup != "" {
		t.Fatalf("migrate = %q, %v", backup, err)
	}
	if got := everything(t, db); got != before {
		t.Error("migrate changed a fresh store")
	}
	if _, err := os.Stat(path + design.BackupSuffix); err == nil {
		t.Error("a backup was written")
	}
}

func TestMigrationColumnsMatchTheSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plan.sqlite")
	db := openDB(t, path)
	mustExec(t, db, planTables)
	mustExec(t, db, design.Schema())
	for _, tb := range design.Tables() {
		rows, err := db.Query("SELECT name FROM pragma_table_info('" + tb.Name + "') ORDER BY cid")
		if err != nil {
			t.Fatal(err)
		}
		var cols []string
		for rows.Next() {
			var c string
			rows.Scan(&c)
			cols = append(cols, c)
		}
		rows.Close()
		if !slices.Equal(cols, tb.Columns) {
			t.Errorf("%s columns = %v, want %v", tb.Name, cols, tb.Columns)
		}
	}
}

func TestMigrateReturnsTheLstatErrorOfTheBackupName(t *testing.T) {
	path, _ := legacyStore(t)
	db := openDB(t, path)
	// A regular file where a directory is expected makes Lstat fail with ENOTDIR, not ENOENT.
	notDir := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(notDir, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := design.Migrate(context.Background(), db, filepath.Join(notDir, "plan.sqlite"))
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("migrate succeeded")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("migrate loops on a backup name it cannot stat")
	}
	if typeOf(t, db, "figma_tracks") != "table" {
		t.Error("the store changed")
	}
}

// When the migration fails on a legacy store that holds a dangling foreign key, the error names
// the offending rows so the data can be fixed.
func TestMigrateFailureNamesTheRowsOfAForeignKeyViolation(t *testing.T) {
	path, _ := legacyStore(t)
	seed, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	// An incompatible design_gaps makes the last copy fail.
	if _, err := seed.Exec(`INSERT INTO figma_requirements VALUES ('R9', 'NOPE', 'dangling', 'figma', NULL, NULL);
CREATE TABLE design_gaps (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	seed.Close()
	db := openDB(t, path)
	_, err = design.Migrate(context.Background(), db, path)
	if err == nil {
		t.Fatal("migrate succeeded")
	}
	if !strings.Contains(err.Error(), "figma_requirements") || !strings.Contains(err.Error(), "foreign key") {
		t.Errorf("Migrate error does not name the rows: %v", err)
	}
	if typeOf(t, db, "figma_tracks") != "table" {
		t.Error("the store changed")
	}

	tx, err := openDB(t, path).BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	_, err = design.MigrateTx(context.Background(), tx)
	if err == nil || !strings.Contains(err.Error(), "figma_requirements") || !strings.Contains(err.Error(), "foreign key") {
		t.Errorf("MigrateTx error does not name the rows: %v", err)
	}
}

// Two processes migrating one store at once: both succeed, the rows move once, and only the
// run that migrated keeps a backup.
func TestMigrateConcurrentRunsMigrateOnce(t *testing.T) {
	for iter := 0; iter < 5; iter++ {
		path, _ := legacyStore(t)
		want := map[string]int{}
		pre := openDB(t, path)
		for _, tb := range design.Tables() {
			want[tb.Name] = count(t, pre, tb.Legacy)
		}
		pre.Close()
		var dbs [2]*sql.DB
		for i := range dbs {
			db, err := sql.Open("sqlite", path+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(10000)")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { db.Close() })
			dbs[i] = db
		}
		start := make(chan struct{})
		var wg sync.WaitGroup
		var backups [2]string
		var errs [2]error
		for i := range dbs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				backups[i], errs[i] = design.Migrate(context.Background(), dbs[i], path)
			}()
		}
		close(start)
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Fatalf("iter %d: run %d: %v", iter, i, err)
			}
		}
		if (backups[0] == "") == (backups[1] == "") {
			t.Errorf("iter %d: backups = %q, want exactly one non-empty", iter, backups)
		}
		files, err := filepath.Glob(path + "*.before-design*")
		if err != nil {
			t.Fatal(err)
		}
		if len(files) != 1 {
			t.Errorf("iter %d: backup files = %v, want exactly one", iter, files)
		}
		for name, n := range want {
			if got := count(t, dbs[0], name); got != n {
				t.Errorf("iter %d: %s holds %d rows, want %d", iter, name, got, n)
			}
		}
		if typ := typeOf(t, dbs[0], "figma_tracks"); typ != "view" {
			t.Errorf("iter %d: figma_tracks is %q, want view", iter, typ)
		}
	}
}
