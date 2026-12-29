package planstore

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/items/design"
)

// legacyTree writes a seeded plan with every design kind to a new dir, then renames the design_
// directories to the figma_ names a plan written before ACG-28 holds.
func legacyTree(t *testing.T) (dir string, want map[string]string) {
	t.Helper()
	db := applied(t)
	seedPlan(t, db)
	seedFigma(t, db)
	dir = t.TempDir()
	if _, err := WriteRecordDir(context.Background(), db, dir); err != nil {
		t.Fatal(err)
	}
	want = readTree(t, dir)
	for _, tb := range design.Tables() {
		if err := os.Rename(filepath.Join(dir, tb.Name), filepath.Join(dir, tb.Legacy)); err != nil {
			t.Fatal(err)
		}
	}
	return dir, want
}

func TestLegacyDirsImportAndExport(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir, want := legacyTree(t)
	notes := filepath.Join(dir, "figma_tracks", "notes.txt")
	writeFile(t, notes, "keep")
	db := applied(t)
	if _, err := LoadRecordDir(ctx, dir, db); err != nil {
		t.Fatal(err)
	}
	for _, tb := range design.Tables() {
		if n := count(t, db, "SELECT count(*) FROM "+tb.Name); n == 0 {
			t.Errorf("%s has no rows after importing the legacy dirs", tb.Name)
		}
	}
	if _, err := WriteRecordDir(ctx, db, dir); err != nil {
		t.Fatal(err)
	}
	got := readTree(t, dir)
	for name, data := range want {
		if got[name] != data {
			t.Errorf("%s = %q, want %q", name, got[name], data)
		}
	}
	for name := range got {
		if strings.HasPrefix(name, "figma_") && name != "figma_tracks/notes.txt" {
			t.Errorf("legacy file %s was not removed", name)
		}
	}
	if got["figma_tracks/notes.txt"] != "keep" {
		t.Error("a non-JSON file of a legacy dir must stay")
	}
	for _, tb := range design.Tables() {
		if tb.Legacy == "figma_tracks" {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, tb.Legacy)); !os.IsNotExist(err) {
			t.Errorf("empty legacy dir %s was not removed: %v", tb.Legacy, err)
		}
	}
}

func TestLegacyDirsDuplicateRecords(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir, _ := legacyTree(t)
	same := []byte(readFile(t, filepath.Join(dir, "figma_tracks", "plan.json")))
	if err := os.MkdirAll(filepath.Join(dir, "design_tracks"), 0o755); err != nil {
		t.Fatal(err)
	}
	newPath := filepath.Join(dir, "design_tracks", "plan.json")
	if err := os.WriteFile(newPath, same, 0o644); err != nil {
		t.Fatal(err)
	}
	db := applied(t)
	if _, err := LoadRecordDir(ctx, dir, db); err != nil {
		t.Fatalf("identical duplicates: %v", err)
	}
	if n := count(t, db, "SELECT count(*) FROM design_tracks"); n != 1 {
		t.Errorf("design_tracks rows = %d, want 1", n)
	}

	if err := os.WriteFile(newPath, append([]byte(" "), same...), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadRecordDir(ctx, dir, applied(t))
	if err == nil || !strings.Contains(err.Error(), "design_tracks/plan.json") || !strings.Contains(err.Error(), "figma_tracks/plan.json") {
		t.Fatalf("differing duplicates: err = %v, want both paths", err)
	}
}

// legacyLayout turns a store with the design_ tables into one made before ACG-28: figma_ tables
// with the same rows, no design_ tables and no compat views.
func legacyLayout(t *testing.T, db *sql.DB) map[string]int {
	t.Helper()
	schema, err := os.ReadFile(filepath.Join("..", "items", "design", "testdata", "legacy_figma_schema.sql"))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := db.Query("SELECT name FROM sqlite_master WHERE type = 'view' AND (name LIKE 'figma\\_%' ESCAPE '\\' OR name LIKE 'design\\_%' ESCAPE '\\')")
	if err != nil {
		t.Fatal(err)
	}
	var views []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		views = append(views, n)
	}
	rows.Close()
	for _, v := range views {
		mustExec(t, db, "DROP VIEW "+v)
	}
	mustExec(t, db, string(schema))
	tables := design.Tables()
	counts := map[string]int{}
	for _, tb := range tables {
		cols := strings.Join(tb.Columns, ", ")
		mustExec(t, db, "INSERT INTO "+tb.Legacy+" ("+cols+") SELECT "+cols+" FROM "+tb.Name)
		counts[tb.Legacy] = count(t, db, "SELECT count(*) FROM "+tb.Legacy)
	}
	for i := len(tables) - 1; i >= 0; i-- {
		mustExec(t, db, "DROP TABLE "+tables[i].Name)
	}
	return counts
}

func TestQueryTextMigratesLegacyCache(t *testing.T) {
	t.Parallel()
	dir, _ := legacyTree(t)
	p := Plan{ID: "12-2026/legacy", Format: FormatText, Dir: dir, DB: filepath.Join(t.TempDir(), "plan.sqlite")}
	mustQuery(t, p, "SELECT 1")
	cache, err := OpenCache(p.DB)
	if err != nil {
		t.Fatal(err)
	}
	counts := legacyLayout(t, cache)
	cache.Close()
	for tb, n := range counts {
		if n == 0 {
			t.Fatalf("%s has no legacy rows", tb)
		}
	}
	backup := p.DB + design.BackupSuffix

	if res := mustQuery(t, p, "SELECT * FROM figma_tracks"); len(res.Rows) != counts["figma_tracks"] {
		t.Fatalf("figma_tracks rows = %d, want %d", len(res.Rows), counts["figma_tracks"])
	}
	if _, err := os.Stat(backup); err != nil {
		t.Fatalf("no backup: %v", err)
	}
	b, err := Open(backup)
	if err != nil {
		t.Fatal(err)
	}
	if typ := sqlString(t, b, "SELECT type FROM sqlite_master WHERE name = 'figma_tracks'"); typ != "table" {
		t.Errorf("backup figma_tracks is a %q, want table", typ)
	}
	for tb, n := range counts {
		if got := count(t, b, "SELECT count(*) FROM "+tb); got != n {
			t.Errorf("backup %s rows = %d, want %d", tb, got, n)
		}
	}
	b.Close()

	cache, err = OpenCache(p.DB)
	if err != nil {
		t.Fatal(err)
	}
	for _, tb := range design.Tables() {
		if got := count(t, cache, "SELECT count(*) FROM "+tb.Name); got != counts[tb.Legacy] {
			t.Errorf("%s rows = %d, want %d", tb.Name, got, counts[tb.Legacy])
		}
		if typ := sqlString(t, cache, "SELECT type FROM sqlite_master WHERE name = '"+tb.Legacy+"'"); typ != "view" {
			t.Errorf("%s is a %q, want view", tb.Legacy, typ)
		}
	}
	cache.Close()

	before := dumpCache(t, p)
	files := snapshot(t, dir)
	mustQuery(t, p, "SELECT count(*) FROM design_tracks")
	if _, err := os.Stat(backup + ".1"); !os.IsNotExist(err) {
		t.Errorf("second query made another backup: %v", err)
	}
	if after := dumpCache(t, p); !reflect.DeepEqual(before, after) {
		t.Error("second query changed the cache")
	}
	if got := changedFiles(files, snapshot(t, dir)); len(got) != 0 {
		t.Errorf("second query changed files: %v", got)
	}
}

func TestQuerySQLiteMigratesLegacyTables(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "plan.sqlite")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	seedPlan(t, db)
	seedFigma(t, db)
	counts := legacyLayout(t, db)
	db.Close()
	p := Plan{ID: "12-2026/sqlite", Format: FormatSQLite, DB: path}
	res := mustQuery(t, p, "SELECT count(*) FROM design_tracks")
	if res.Rows[0][0] != int64(counts["figma_tracks"]) {
		t.Errorf("design_tracks rows = %v, want %d", res.Rows[0][0], counts["figma_tracks"])
	}
	if _, err := os.Stat(path + design.BackupSuffix); err != nil {
		t.Errorf("no backup: %v", err)
	}
}

func sqlString(t *testing.T, db *sql.DB, q string) string {
	t.Helper()
	var s sql.NullString
	if err := db.QueryRow(q).Scan(&s); err != nil && err != sql.ErrNoRows {
		t.Fatal(err)
	}
	return s.String
}

func TestQueryTextWriteOnLegacyPlanMovesRecords(t *testing.T) {
	t.Parallel()
	dir, want := legacyTree(t)
	p := Plan{ID: "12-2026/legacy-write", Format: FormatText, Dir: dir, DB: filepath.Join(t.TempDir(), "plan.sqlite")}
	mustQuery(t, p, "INSERT INTO design_designs (id, url, file_key, node_id, scope_kind, name) VALUES ('D2', 'http://f', 'fk', '1:9', 'page', 'n2')")
	got := readTree(t, dir)
	for name := range got {
		if strings.HasPrefix(name, "figma_") {
			t.Errorf("legacy file %s stayed after a write", name)
		}
	}
	for name, data := range want {
		if got[name] != data {
			t.Errorf("%s = %q, want %q", name, got[name], data)
		}
	}
	if _, ok := got["design_designs/D2.json"]; !ok {
		t.Error("the new record was not written")
	}
	mustQuery(t, p, "SELECT count(*) FROM design_designs")
}

func TestQueryTextDeleteOnLegacyPlan(t *testing.T) {
	t.Parallel()
	dir, _ := legacyTree(t)
	p := Plan{ID: "12-2026/legacy-delete", Format: FormatText, Dir: dir, DB: filepath.Join(t.TempDir(), "plan.sqlite")}
	mustQuery(t, p, "DELETE FROM design_gaps")
	got := readTree(t, dir)
	for name := range got {
		if strings.HasPrefix(name, "figma_") || strings.HasPrefix(name, "design_gaps/") {
			t.Errorf("%s stayed", name)
		}
	}
	if _, ok := got["design_tracks/plan.json"]; !ok {
		t.Error("an untouched legacy record was lost")
	}
}

// figmaKeyed renames the design_ paths of files to the figma_ ones the old binary hashed.
func figmaKeyed(m map[string][]byte) map[string][]byte {
	out := map[string][]byte{}
	for k, v := range m {
		for _, tb := range design.Tables() {
			if strings.HasPrefix(k, tb.Name+"/") {
				k = tb.Legacy + k[len(tb.Name):]
			}
		}
		out[k] = v
	}
	return out
}

// A cache the old binary wrote holds hashes over figma_ paths; the new binary accepts them and
// rewrites them in the new form without discarding the cache.
func TestQueryTextAcceptsLegacyCacheHashes(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir, _ := legacyTree(t)
	p := Plan{ID: "12-2026/legacy-hash", Format: FormatText, Dir: dir, DB: filepath.Join(t.TempDir(), "plan.sqlite")}
	mustQuery(t, p, "SELECT 1")
	cache, err := OpenCache(p.DB)
	if err != nil {
		t.Fatal(err)
	}
	disk, _, err := recordFilesLegacy(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	render, _, err := renderRecords(ctx, cache)
	if err != nil {
		t.Fatal(err)
	}
	k, err := knowledgeHash(ctx, cache, figmaKeyed(render))
	if err != nil {
		t.Fatal(err)
	}
	if err := writeCacheHashes(ctx, cache, cacheHashes{Records: hashFiles(figmaKeyed(disk)), Knowledge: k}); err != nil {
		t.Fatal(err)
	}
	counts := legacyLayout(t, cache)
	cache.Close()

	res := mustQuery(t, p, "SELECT count(*) FROM design_tracks")
	if res.Rows[0][0] != int64(counts["figma_tracks"]) {
		t.Errorf("design_tracks rows = %v, want %d", res.Rows[0][0], counts["figma_tracks"])
	}
	cache, err = OpenCache(p.DB)
	if err != nil {
		t.Fatal(err)
	}
	defer cache.Close()
	h, ok, err := readCacheHashes(ctx, cache)
	if err != nil || !ok {
		t.Fatalf("hashes: %v %v", ok, err)
	}
	if want := hashFiles(disk); h.Records != want {
		t.Errorf("records hash not rewritten: %s, want %s", h.Records, want)
	}
	render, _, err = renderRecords(ctx, cache)
	if err != nil {
		t.Fatal(err)
	}
	if want, _ := knowledgeHash(ctx, cache, render); h.Knowledge != want {
		t.Errorf("knowledge hash not rewritten: %s, want %s", h.Knowledge, want)
	}
}

// legacyPlanRoot moves a legacy plan tree to <root>/.plans/12-2026/<slug> and returns its Plan.
func legacyPlanRoot(t *testing.T, format Format, slug string) (string, Plan) {
	t.Helper()
	src, _ := legacyTree(t)
	root := t.TempDir()
	dir := filepath.Join(root, ".plans", "12-2026", slug)
	if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(src, dir); err != nil {
		t.Fatal(err)
	}
	return root, Plan{ID: "12-2026/" + slug, Month: "12-2026", Slug: slug, Format: format, Dir: dir, DB: filepath.Join(t.TempDir(), "plan.sqlite")}
}

func TestImportPlanMigratesLegacySQLiteStore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "plan.sqlite")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	seedPlan(t, db)
	seedFigma(t, db)
	legacyLayout(t, db)
	db.Close()
	root := t.TempDir()
	p := Plan{ID: "12-2026/big", Month: "12-2026", Slug: "big", Format: FormatSQLite, Dir: filepath.Dir(path), DB: path}
	if _, err := ImportPlan(ctx, root, p); err != nil {
		t.Fatalf("ImportPlan on a legacy store: %v", err)
	}
	got := readTree(t, filepath.Join(root, ".plans", "12-2026", "big"))
	if _, ok := got["design_tracks/plan.json"]; !ok {
		t.Errorf("design_tracks record not written: %v", got)
	}
	if _, err := os.Stat(path + design.BackupSuffix); err != nil {
		t.Errorf("no backup: %v", err)
	}
}

func TestImportPlanOverLegacyJSONPlan(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	root, p := legacyPlanRoot(t, FormatText, "legacy-import")
	mustQuery(t, p, "SELECT 1")
	c, err := OpenCache(p.DB)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, c, "UPDATE design_designs SET name = 'changed'")
	mustExec(t, c, "DELETE FROM design_gaps")
	c.Close()
	if _, err := ImportPlan(ctx, root, p); err != nil {
		t.Fatalf("ImportPlan over a legacy JSON plan: %v", err)
	}
	got := readTree(t, p.Dir)
	for name := range got {
		if strings.HasPrefix(name, "figma_") || strings.HasPrefix(name, "design_gaps/") {
			t.Errorf("%s stayed", name)
		}
	}
	changed := false
	for name, data := range got {
		if strings.HasPrefix(name, "design_designs/") && strings.Contains(data, `"changed"`) {
			changed = true
		}
	}
	if !changed {
		t.Error("the changed record was not written under design_designs")
	}
	if _, ok := got["design_tracks/plan.json"]; !ok {
		t.Error("the kept record is missing")
	}
	if _, err := recordFiles(p.Dir); err != nil {
		t.Errorf("re-read: %v", err)
	}
}

// A listing never writes: a legacy SQLite store is read through its figma_ tables.
func TestLoadSQLiteReadsLegacyTablesWithoutMigrating(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "plan.sqlite")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	seedPlan(t, db)
	seedFigma(t, db)
	counts := legacyLayout(t, db)
	db.Close()
	mem, err := openMemory()
	if err != nil {
		t.Fatal(err)
	}
	defer mem.Close()
	if _, err := loadSQLite(ctx, mem, path); err != nil {
		t.Fatalf("loadSQLite on a legacy store: %v", err)
	}
	if got := count(t, mem, "SELECT count(*) FROM design_tracks"); got != counts["figma_tracks"] {
		t.Errorf("design_tracks rows = %d, want %d", got, counts["figma_tracks"])
	}
	if _, err := os.Stat(path + design.BackupSuffix); !os.IsNotExist(err) {
		t.Errorf("a read made a backup: %v", err)
	}
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if typ := sqlString(t, st, "SELECT type FROM sqlite_master WHERE name = 'figma_tracks'"); typ != "table" {
		t.Errorf("the read changed the store: figma_tracks is a %q", typ)
	}
}

// A legacy store in a read-only place is read as it is: no backup, no migration, and the design_
// names fail with a message that says why.
func TestQuerySQLiteReadOnlyLegacyStoreIsReadAsIs(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs permission bits that bind the current user")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "plan.sqlite")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	seedPlan(t, db)
	seedFigma(t, db)
	counts := legacyLayout(t, db)
	db.Close()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o444); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(dir, 0o755)
		_ = os.Chmod(path, 0o644)
	})
	p := Plan{ID: "12-2026/ro", Format: FormatSQLite, DB: path}
	res := mustQuery(t, p, "SELECT count(*) FROM figma_tracks")
	if res.Rows[0][0] != int64(counts["figma_tracks"]) {
		t.Errorf("figma_tracks rows = %v, want %d", res.Rows[0][0], counts["figma_tracks"])
	}
	_, err = Query(context.Background(), p, "SELECT count(*) FROM design_tracks", Options{})
	if err == nil || !strings.Contains(err.Error(), "pre-rename figma_* tables") || !strings.Contains(err.Error(), "read-only location") {
		t.Errorf("design_tracks: err = %v, want the read-only migration message", err)
	}
	if matches, _ := filepath.Glob(path + "*" + design.BackupSuffix + "*"); len(matches) != 0 {
		t.Errorf("backup files created: %v", matches)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Error("the store changed")
	}
}

// The backup made while importing a worktree's legacy store goes to the main checkout with the
// engine, beside one already there, and goes with the plan, so the name can be used again.
func TestWorktreeLegacyStoreBackupFollowsTheEngine(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	info := testInfo(t, true)
	legacyPlan(t, info.Root, "wt-figma", func(db *sql.DB) {
		seedFigma(t, db)
		legacyLayout(t, db)
	})
	p := findPlan(t, info, "wt-figma")
	taken := p.Engine + design.BackupSuffix
	if err := os.MkdirAll(filepath.Dir(p.Engine), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, taken, "an older backup")
	if _, err := ImportPlan(ctx, info.Root, p); err != nil {
		t.Fatal(err)
	}
	if left := engineBackups(p.DB); len(left) != 0 {
		t.Errorf("left in the worktree: %v", left)
	}
	if got, _ := os.ReadFile(taken); string(got) != "an older backup" {
		t.Error("the older backup was overwritten")
	}
	backup, err := Open(taken + ".1")
	if err != nil {
		t.Fatal(err)
	}
	if n := count(t, backup, "SELECT count(*) FROM figma_tracks"); n == 0 {
		t.Error("the moved backup has no figma_tracks rows")
	}
	backup.Close()

	// Only the names Migrate gives go with the plan.
	p = findPlan(t, info, "wt-figma")
	var mine []string
	ends := []string{"-mine", ".0", ".01", ".+1"}
	if runtime.GOOS != "windows" { // which drops a trailing dot
		ends = append(ends, ".")
	}
	for _, end := range ends {
		mine = append(mine, p.DB+design.BackupSuffix+end)
		writeFile(t, mine[len(mine)-1], "kept by the user")
	}
	if _, err := DeletePlan(ctx, info.Root, p, "wt-figma"); err != nil {
		t.Fatal(err)
	}
	if left := engineBackups(p.DB); len(left) != 0 {
		t.Errorf("left after delete: %v", left)
	}
	for _, path := range mine {
		if err := os.Remove(path); err != nil {
			t.Errorf("the user's file is gone: %v", err)
		}
	}
	if err := os.Remove(filepath.Dir(p.DB)); err != nil {
		t.Fatal(err)
	}
}

func TestDeletedMigratedPlanFreesItsName(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, engine := range map[string]bool{"with an engine": true, "engine deleted before": false} {
		t.Run(name, func(t *testing.T) {
			info := testInfo(t, true)
			p := importedPlan(t, info, "again")
			writeFile(t, p.DB+design.BackupSuffix, "backup")
			if !engine {
				if err := os.Remove(p.DB); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := DeletePlan(ctx, info.Root, p, "again"); err != nil {
				t.Fatal(err)
			}
			now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
			if _, err := NewPlan(ctx, info, NewOptions{Kind: "feat", Name: "again", Request: "r", Tracker: "store", Now: now}); err != nil {
				t.Errorf("new plan after delete: %v", err)
			}
		})
	}
}

func TestDeletePlanLeavesASymlinkedMonthAlone(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need a privilege on Windows")
	}
	info := testInfo(t, true)
	p := importedPlan(t, info, "again")
	if err := os.Remove(p.DB); err != nil {
		t.Fatal(err)
	}
	month := filepath.Dir(filepath.Dir(p.DB))
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.Rename(month, elsewhere); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, month); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(elsewhere, "again", filepath.Base(p.DB)+design.BackupSuffix)
	writeFile(t, backup, "backup")
	if _, err := DeletePlan(context.Background(), info.Root, p, "again"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{backup, month} {
		if _, err := os.Lstat(path); err != nil {
			t.Errorf("%s: %v", path, err)
		}
	}
}
