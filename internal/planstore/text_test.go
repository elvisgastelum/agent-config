package planstore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/items/design"
)

// textPlan writes the records of a seeded store into a plan dir and returns a Plan whose cache
// does not exist yet.
func textPlan(t *testing.T) Plan {
	t.Helper()
	db := applied(t)
	seedPlan(t, db)
	dir := t.TempDir()
	if _, err := WriteRecordDir(context.Background(), db, dir); err != nil {
		t.Fatal(err)
	}
	return Plan{ID: "12-2026/text", Format: FormatText, Origin: testOrigin, Dir: dir, DB: filepath.Join(t.TempDir(), "plan.sqlite")}
}

type fileState struct {
	data  string
	mtime time.Time
}

// ageFiles sets every file of dir far in the past, so a rewrite shows in the mtime.
func ageFiles(t *testing.T, dir string) {
	t.Helper()
	old := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		return os.Chtimes(p, old, old)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func snapshot(t *testing.T, dir string) map[string]fileState {
	t.Helper()
	out := map[string]fileState{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		out[filepath.ToSlash(rel)] = fileState{string(b), info.ModTime()}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// stmtOf returns the statement of schema that starts with prefix, up to its ;.
func stmtOf(t *testing.T, schema, prefix string) string {
	t.Helper()
	i := strings.Index(schema, prefix)
	if i < 0 {
		t.Fatalf("no %q in the schema", prefix)
	}
	j := strings.Index(schema[i:], ";")
	if j < 0 {
		t.Fatalf("%q is not terminated", prefix)
	}
	return schema[i : i+j+1]
}

func TestQueryTextBuildsCache(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := textPlan(t)
	res, err := Query(ctx, p, "SELECT count(*) FROM tickets", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != 1 || res.Rows[0][0] != int64(2) {
		t.Fatalf("rows = %#v, want 2 tickets", res.Rows)
	}
	if ok, err := IsCache(p.DB); err != nil || !ok {
		t.Fatalf("IsCache = %v, %v, want true", ok, err)
	}
	db, err := OpenCache(p.DB)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h, ok, err := readCacheHashes(ctx, db)
	if err != nil || !ok {
		t.Fatalf("readCacheHashes = %v, %v", ok, err)
	}
	files, err := recordFiles(p.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if h.Records != hashFiles(files) || h.Knowledge == "" {
		t.Errorf("hashes = %+v, want records %s", h, hashFiles(files))
	}
}

func TestQueryTextInsertWritesOneFile(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := textPlan(t)
	ageFiles(t, p.Dir)
	before := snapshot(t, p.Dir)
	res, err := Query(ctx, p, "INSERT INTO facts (id, topic, fact, source) VALUES (2, 't2', 'f2', 's2')", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Write || res.Changes != 1 {
		t.Fatalf("result = %+v", res)
	}
	after := snapshot(t, p.Dir)
	if len(after) != len(before)+1 {
		t.Fatalf("files %d -> %d, want one more", len(before), len(after))
	}
	for name, st := range after {
		old, ok := before[name]
		if !ok {
			if name != "facts/2.json" {
				t.Errorf("unexpected new file %s", name)
			}
			continue
		}
		if st != old {
			t.Errorf("%s changed (bytes or mtime)", name)
		}
	}
	files, err := recordFiles(p.Dir)
	if err != nil {
		t.Fatal(err)
	}
	db, err := OpenCache(p.DB)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if h, _, _ := readCacheHashes(ctx, db); h.Records != hashFiles(files) {
		t.Error("the records hash does not match the files after the write")
	}
}

func TestQueryTextSchemaStatements(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := textPlan(t)
	plan := stmtOf(t, Schema(), "CREATE TABLE IF NOT EXISTS plan ")
	fig := stmtOf(t, design.Schema(), "CREATE TABLE IF NOT EXISTS design_tracks ")
	for name, sql := range map[string]string{
		"known plan table":   plan,
		"known design table": fig,
		"lower case":         strings.ToLower(fig),
	} {
		res, err := Query(ctx, p, sql, Options{})
		if err != nil || res.Write || len(res.Rows) != 0 {
			t.Errorf("%s: result %+v, err %v, want a no-op", name, res, err)
		}
	}
	if _, err := os.Stat(p.DB); err == nil {
		t.Error("a no-op schema statement opened the cache")
	}
	for name, sql := range map[string]string{
		"drop table":      "DROP TABLE facts",
		"alter table":     "ALTER TABLE facts ADD COLUMN x TEXT",
		"create index":    "CREATE INDEX i ON facts (topic)",
		"unknown table":   "CREATE TABLE IF NOT EXISTS mine (id INTEGER)",
		"without exists":  "CREATE TABLE mine (id INTEGER)",
		"changed columns": strings.Replace(plan, "title TEXT NOT NULL", "title TEXT", 1),
		"explain drop":    "EXPLAIN DROP TABLE facts",
	} {
		_, err := Query(ctx, p, sql, Options{})
		if !isRefused(err) {
			t.Errorf("%s: err = %v, want *RefusedError", name, err)
		}
	}
}

func TestQueryTextRefusesCacheMetaWrites(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := textPlan(t)
	for _, sql := range []string{
		"INSERT INTO agi_cache (key, value) VALUES ('x', 'y')",
		"UPDATE agi_cache SET value = 'x'",
		"DELETE FROM AGI_CACHE",
	} {
		_, err := Query(ctx, p, sql, Options{})
		if !isRefused(err) || !strings.Contains(err.Error(), "agi_cache") {
			t.Errorf("%s: err = %v, want a refusal naming agi_cache", sql, err)
		}
	}
	for _, sql := range []string{
		"INSERT INTO agi_events (id, body) VALUES ('x', 'y')",
		"UPDATE agi_events SET body = 'x'",
		"DELETE FROM agi_events",
	} {
		_, err := Query(ctx, p, sql, Options{})
		if !isRefused(err) || !strings.Contains(err.Error(), "agi_events") {
			t.Errorf("%s: err = %v, want a refusal naming agi_events", sql, err)
		}
	}
	res, err := Query(ctx, p, "SELECT count(*) FROM agi_cache", Options{})
	if err != nil || res.Rows[0][0] != int64(5) {
		t.Errorf("reading agi_cache: %v, %v", res.Rows, err)
	}
}

// sameState compares bytes and modification time.
func sameState(a, b fileState) bool { return a.data == b.data && a.mtime.Equal(b.mtime) }

// changedFiles lists, sorted, the files added, removed or changed (bytes or mtime) from before to after.
func changedFiles(before, after map[string]fileState) []string {
	var out []string
	for name, st := range after {
		if old, ok := before[name]; !ok || !sameState(old, st) {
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

// noTempFiles fails when a staging file is left anywhere under dir.
func noTempFiles(t *testing.T, dir string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && strings.Contains(d.Name(), ".agi-tmp-") {
			t.Errorf("staging file left behind: %s", p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

type cacheDump struct {
	render   map[string][]byte
	hashes   cacheHashes
	progress string
}

// dumpCache reads what the cache holds: its knowledge rows rendered, its hashes and the ticket progress.
func dumpCache(t *testing.T, p Plan) cacheDump {
	t.Helper()
	ctx := context.Background()
	db, err := OpenCache(p.DB)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var d cacheDump
	if d.render, _, err = renderRecords(ctx, db); err != nil {
		t.Fatal(err)
	}
	var ok bool
	if d.hashes, ok, err = readCacheHashes(ctx, db); err != nil || !ok {
		t.Fatalf("readCacheHashes = %v, %v", ok, err)
	}
	rows, err := db.QueryContext(ctx, "SELECT id, status, coalesce(pr_url, '') FROM tickets ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, status, pr string
		if err := rows.Scan(&id, &status, &pr); err != nil {
			t.Fatal(err)
		}
		d.progress += id + "|" + status + "|" + pr + ";"
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return d
}

// cacheSQL runs a statement directly on the plan's cache, outside agi run query.
func cacheSQL(t *testing.T, p Plan, query string, args ...any) {
	t.Helper()
	db, err := OpenCache(p.DB)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
}

func mustQuery(t *testing.T, p Plan, query string) Result {
	t.Helper()
	res, err := Query(context.Background(), p, query, Options{})
	if err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return res
}

// hashesMatchFiles asserts the stored records hash is the hash of the files on disk.
func hashesMatchFiles(t *testing.T, p Plan) {
	t.Helper()
	files, err := recordFiles(p.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := dumpCache(t, p).hashes.Records; got != hashFiles(files) {
		t.Errorf("the stored records hash does not match the files on disk")
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func writeFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestQueryTextSilentRebuild(t *testing.T) {
	t.Parallel()
	p := textPlan(t)
	mustQuery(t, p, "UPDATE tickets SET status = 'done', pr_url = 'http://pr' WHERE id = 'T1'")
	mustQuery(t, p, "UPDATE epics SET merged_at = '2026-02-02'")
	mustQuery(t, p, "INSERT INTO ticket_sessions (ticket_id, session_id, started_at, last_seen_at) VALUES ('T1', 's9', 'a', 'b')")

	t1 := filepath.Join(p.Dir, "tickets", "T1.json")
	old := readFile(t, t1)
	edited := strings.Replace(old, `"title": "t"`, `"title": "renamed"`, 1)
	if edited == old {
		t.Fatalf("no title to edit in %s", old)
	}
	writeFile(t, t1, edited)
	d56 := readFile(t, filepath.Join(p.Dir, "decisions", "56.json"))
	d57 := strings.Replace(d56, `"id": 56`, `"id": 57`, 1)
	if d57 == d56 {
		t.Fatalf("no id to edit in %s", d56)
	}
	writeFile(t, filepath.Join(p.Dir, "decisions", "57.json"), d57)

	res := mustQuery(t, p, "SELECT title FROM tickets WHERE id = 'T1'")
	if len(res.Rows) != 1 || res.Rows[0][0] != "renamed" {
		t.Fatalf("title rows = %#v, want renamed", res.Rows)
	}
	if res = mustQuery(t, p, "SELECT count(*) FROM decisions"); res.Rows[0][0] != int64(2) {
		t.Errorf("decisions = %#v, want the hand-added one too", res.Rows)
	}
	for query, want := range map[string]int64{
		"SELECT count(*) FROM tickets WHERE id = 'T1' AND status = 'done' AND pr_url = 'http://pr'": 1,
		"SELECT count(*) FROM epics WHERE merged_at = '2026-02-02'":                                 1,
		"SELECT count(*) FROM ticket_sessions WHERE session_id = 's9'":                              1,
	} {
		if res = mustQuery(t, p, query); res.Rows[0][0] != want {
			t.Errorf("%s = %#v, want %d (progress lost in the rebuild)", query, res.Rows, want)
		}
	}
	hashesMatchFiles(t, p)
}

func TestQueryTextDiverged(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	check := func(t *testing.T, err error, reason CacheStateReason) {
		t.Helper()
		var cse *CacheStateError
		if !errors.As(err, &cse) || cse.Reason != reason {
			t.Fatalf("err = %v, want *CacheStateError with reason %v", err, reason)
		}
		if !strings.Contains(err.Error(), "agi run plan import") {
			t.Errorf("message does not name agi run plan import: %v", err)
		}
	}
	t.Run("knowledge row changed", func(t *testing.T) {
		p := textPlan(t)
		mustQuery(t, p, "SELECT 1")
		cacheSQL(t, p, "UPDATE tickets SET title = 'sneaky' WHERE id = 'T1'")
		_, err := Query(ctx, p, "SELECT 1", Options{})
		check(t, err, CacheDiverged)
	})
	t.Run("records edited too", func(t *testing.T) {
		p := textPlan(t)
		mustQuery(t, p, "SELECT 1")
		cacheSQL(t, p, "UPDATE tickets SET title = 'sneaky' WHERE id = 'T1'")
		t2 := filepath.Join(p.Dir, "tickets", "T2.json")
		writeFile(t, t2, strings.Replace(readFile(t, t2), `"title": "t"`, `"title": "edited"`, 1))
		ageFiles(t, p.Dir)
		files := snapshot(t, p.Dir)
		rows := dumpCache(t, p)
		for _, q := range []string{"SELECT 1", "INSERT INTO facts (id, topic, fact, source) VALUES (9, 't', 'f', 's')"} {
			_, err := Query(ctx, p, q, Options{})
			check(t, err, CacheDiverged)
		}
		if got := snapshot(t, p.Dir); !reflect.DeepEqual(got, files) {
			t.Errorf("record files changed: %v", changedFiles(files, got))
		}
		if got := dumpCache(t, p); !reflect.DeepEqual(got, rows) {
			t.Error("cache rows or hashes changed")
		}
	})
	t.Run("progress written outside agi is divergence", func(t *testing.T) {
		root, p := importLayout(t, textPlan(t))
		mustQuery(t, p, "SELECT 1")
		cacheSQL(t, p, "UPDATE tickets SET status = 'done'")
		files := snapshot(t, p.Dir)
		_, err := Query(ctx, p, "SELECT 1", Options{})
		check(t, err, CacheDiverged)
		if got := snapshot(t, p.Dir); !reflect.DeepEqual(got, files) {
			t.Errorf("the refused query changed files: %v", changedFiles(files, got))
		}
		rep, err := ImportPlan(ctx, root, p)
		if err != nil {
			t.Fatal(err)
		}
		if rep.Events != 2 || rep.Written != 0 || rep.Removed != 0 {
			t.Errorf("report = %+v, want 2 events and no record file", rep)
		}
		wrote := changedFiles(files, snapshot(t, p.Dir))
		if len(wrote) != 2 {
			t.Fatalf("changed files = %v, want 2 new events", wrote)
		}
		for _, name := range wrote {
			if _, ok := files[name]; ok || !strings.HasPrefix(name, EventsDir+"/") {
				t.Errorf("unexpected file %s", name)
			}
		}
		if res := mustQuery(t, p, "SELECT count(*) FROM tickets WHERE status = 'done'"); res.Rows[0][0] != int64(2) {
			t.Errorf("rows = %#v", res.Rows)
		}
		for _, suffix := range []string{"", "-wal", "-shm"} {
			if err := os.Remove(p.DB + suffix); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
		}
		if res := mustQuery(t, p, "SELECT count(*) FROM tickets WHERE status = 'done'"); res.Rows[0][0] != int64(2) {
			t.Errorf("rows after the rebuild = %#v, want both done", res.Rows)
		}
	})
}

func TestQueryTextNoStoredHash(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := textPlan(t)
	db, err := OpenCache(p.DB)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRecordDir(ctx, p.Dir, db); err != nil {
		t.Fatal(err)
	}
	var tables int
	hashTable := "SELECT count(*) FROM sqlite_master WHERE name = '" + cacheMetaTable + "'"
	if err := db.QueryRow(hashTable).Scan(&tables); err != nil || tables != 0 {
		t.Fatalf("setup: %d hash tables, %v", tables, err)
	}
	files := snapshot(t, p.Dir)
	_, err = Query(ctx, p, "UPDATE tickets SET title = 'x'", Options{})
	var cse *CacheStateError
	if !errors.As(err, &cse) || cse.Reason != CacheNoHash {
		t.Fatalf("err = %v, want CacheNoHash", err)
	}
	if err := db.QueryRow(hashTable).Scan(&tables); err != nil || tables != 0 {
		t.Errorf("the refused query wrote hashes: %d, %v", tables, err)
	}
	if got := count(t, db, "SELECT count(*) FROM tickets WHERE title = 't'"); got != 2 {
		t.Errorf("tickets titled t = %d, want 2", got)
	}
	if got := snapshot(t, p.Dir); !reflect.DeepEqual(got, files) {
		t.Errorf("record files changed: %v", changedFiles(files, got))
	}
	root, q := importLayout(t, p)
	rep, err := ImportPlan(ctx, root, q)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Written != 0 || rep.Removed != 0 {
		t.Errorf("report = %+v, want the records equal", rep)
	}
	if res := mustQuery(t, q, "SELECT count(*) FROM tickets"); res.Rows[0][0] != int64(2) {
		t.Errorf("rows = %#v", res.Rows)
	}
}

func TestQueryTextWritesTouchOnlyTheirFiles(t *testing.T) {
	t.Parallel()
	p := textPlan(t)
	mustQuery(t, p, "SELECT 1")
	for _, tc := range []struct {
		name, sql string
		want      []string
		gone      bool
	}{
		{"update", "UPDATE tickets SET title = 'new' WHERE id = 'T1'", []string{"tickets/T1.json"}, false},
		{"delete", "DELETE FROM findings WHERE id = 1", []string{"findings/1.json"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ageFiles(t, p.Dir)
			before := snapshot(t, p.Dir)
			res := mustQuery(t, p, tc.sql)
			if !res.Write || res.Changes != 1 {
				t.Fatalf("result = %+v", res)
			}
			after := snapshot(t, p.Dir)
			if got := changedFiles(before, after); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("changed files = %v, want %v", got, tc.want)
			}
			if _, ok := after[tc.want[0]]; ok == tc.gone {
				t.Errorf("%s present = %v", tc.want[0], ok)
			}
			hashesMatchFiles(t, p)
			mustQuery(t, p, "SELECT 1")
			if got := changedFiles(after, snapshot(t, p.Dir)); len(got) != 0 {
				t.Errorf("the next query rewrote %v", got)
			}
		})
	}
}

func TestQueryTextFigmaRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := applied(t)
	seedPlan(t, db)
	seedFigma(t, db)
	dir := t.TempDir()
	if _, err := WriteRecordDir(ctx, db, dir); err != nil {
		t.Fatal(err)
	}
	p := Plan{ID: "12-2026/figma", Format: FormatText, Dir: dir, DB: filepath.Join(t.TempDir(), "plan.sqlite")}
	for _, table := range []string{"design_designs", "design_requirements", "design_tracks", "design_trace"} {
		if res := mustQuery(t, p, "SELECT count(*) FROM "+table); res.Rows[0][0] != int64(1) {
			t.Errorf("%s rows = %#v, want 1", table, res.Rows)
		}
	}
	ageFiles(t, dir)
	before := snapshot(t, dir)
	res := mustQuery(t, p, "INSERT INTO design_designs (id, url, file_key, node_id, scope_kind, name) VALUES ('D2', 'http://f', 'fk', '1:9', 'page', 'n2')")
	if !res.Write || res.Changes != 1 {
		t.Fatalf("result = %+v", res)
	}
	if got := changedFiles(before, snapshot(t, dir)); !reflect.DeepEqual(got, []string{"design_designs/D2.json"}) {
		t.Errorf("changed files = %v", got)
	}
	hashesMatchFiles(t, p)
}

// faultVars restores the swapped fault points when the test ends.
func faultVars(t *testing.T) {
	t.Helper()
	fs, rfs, wh, ch := recordFS, restoreFS, writeHashes, commitHook
	t.Cleanup(func() { recordFS, restoreFS, writeHashes, commitHook = fs, rfs, wh, ch })
}

func TestQueryTextFaults(t *testing.T) {
	ctx := context.Background()
	injected := errors.New("injected fault")
	nth := func(n int) func() bool {
		calls := 0
		return func() bool { calls++; return calls == n }
	}
	for _, tc := range []struct {
		name, sql, want string
		inject          func()
	}{
		{"statement fails (CHECK)", "INSERT INTO design_tracks (scope, track, reason, decided_by) VALUES ('plan', 'bogus', 'r', 'user')", "check", func() {}},
		{"foreign key fails", "UPDATE tickets SET epic_id = 'nope' WHERE id = 'T1'", "foreign key", func() {}},
		{"createTemp fails on the second file", "UPDATE tickets SET title = title || 'x'", "injected fault", func() {
			fail := nth(2)
			recordFS.createTemp = func(dir, pattern string) (*os.File, error) {
				if fail() {
					return nil, injected
				}
				return os.CreateTemp(dir, pattern)
			}
		}},
		{"rename fails on the second file", "UPDATE tickets SET title = title || 'x'", "injected fault", func() {
			fail := nth(2)
			recordFS.rename = func(from, to string) error {
				if fail() {
					return injected
				}
				return os.Rename(from, to)
			}
		}},
		{"remove fails on the second file", "DELETE FROM facts", "injected fault", func() {
			fail := nth(2)
			recordFS.remove = func(name string) error {
				if fail() {
					return injected
				}
				return os.Remove(name)
			}
		}},
		{"writeHashes fails", "UPDATE tickets SET title = title || 'x'", "injected fault", func() {
			writeHashes = func(context.Context, querier, cacheHashes) error { return injected }
		}},
		{"commit fails", "UPDATE tickets SET title = title || 'x'", "injected fault", func() {
			commitHook = func(func() error) error { return injected }
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			faultVars(t)
			p := textPlan(t)
			mustQuery(t, p, "INSERT INTO facts (id, topic, fact, source) VALUES (2, 't2', 'f2', 's2')")
			ageFiles(t, p.Dir)
			files := snapshot(t, p.Dir)
			rows := dumpCache(t, p)
			tc.inject()
			_, err := Query(ctx, p, tc.sql, Options{})
			if err == nil || !strings.Contains(strings.ToLower(err.Error()), tc.want) {
				t.Fatalf("err = %v, want one containing %q", err, tc.want)
			}
			if got := snapshot(t, p.Dir); !reflect.DeepEqual(changedFiles(files, got), []string(nil)) {
				t.Errorf("files changed (bytes, mtime or set): %v", changedFiles(files, got))
			}
			noTempFiles(t, p.Dir)
			if got := dumpCache(t, p); !reflect.DeepEqual(got, rows) {
				t.Errorf("the cache changed after the failure")
			}
		})
	}
}

func TestQueryTextIgnoresLeftoverTempFiles(t *testing.T) {
	t.Parallel()
	p := textPlan(t)
	leftover := filepath.Join(p.Dir, "tickets", ".T1.json.agi-tmp-123")
	writeFile(t, leftover, "{ not json")
	if res := mustQuery(t, p, "SELECT count(*) FROM tickets"); res.Rows[0][0] != int64(2) {
		t.Errorf("rows = %#v", res.Rows)
	}
	files, err := recordFiles(p.Dir)
	if err != nil {
		t.Fatal(err)
	}
	for name := range files {
		if strings.Contains(name, "agi-tmp") {
			t.Errorf("the temp file is hashed as a record: %s", name)
		}
	}
	hashesMatchFiles(t, p)
	// The next query, under the lock, removes every leftover temp file (top level and Kind dirs).
	if _, err := os.Stat(leftover); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the leftover file is still there: %v", err)
	}
	top := filepath.Join(p.Dir, ".plan.json.agi-tmp-9")
	keep := filepath.Join(p.Dir, "tickets", "notes.agi-tmp-1") // no leading dot: not ours
	writeFile(t, top, "x")
	writeFile(t, keep, "y")
	mustQuery(t, p, "SELECT 1")
	if _, err := os.Stat(top); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the top-level leftover is still there: %v", err)
	}
	if got := readFile(t, keep); got != "y" {
		t.Errorf("a file that is not a temp file was touched: %q", got)
	}
}

func TestQueryTextFaultAfterCommit(t *testing.T) {
	faultVars(t)
	ctx := context.Background()
	p := textPlan(t)
	mustQuery(t, p, "SELECT 1")
	ageFiles(t, p.Dir)
	files := snapshot(t, p.Dir)
	injected := errors.New("injected after commit")
	commitHook = func(commit func() error) error {
		if err := commit(); err != nil {
			return err
		}
		return injected
	}
	_, err := Query(ctx, p, "UPDATE tickets SET title = 'after' WHERE id = 'T1'", Options{})
	if !errors.Is(err, injected) {
		t.Fatalf("err = %v, want the injected error", err)
	}
	if got := changedFiles(files, snapshot(t, p.Dir)); len(got) != 0 {
		t.Errorf("the files were not restored: %v", got)
	}
	commitHook = func(commit func() error) error { return commit() }
	// The cache committed the new rows with the new hashes, but the files are old: the cache did
	// not diverge, so the next query rebuilds it from the old files. It is not stuck, and the
	// failed write is gone from both.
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
}

func TestQueryTextRestoreFails(t *testing.T) {
	faultVars(t)
	injected := errors.New("injected rename fault")
	p := textPlan(t)
	mustQuery(t, p, "SELECT 1")
	calls := 0
	recordFS.rename = func(from, to string) error {
		if calls++; calls == 2 {
			return injected
		}
		return os.Rename(from, to)
	}
	restoreErr := errors.New("injected restore fault")
	restoreFS.rename = func(string, string) error { return restoreErr }
	_, err := Query(context.Background(), p, "UPDATE tickets SET title = title || 'x'", Options{})
	if err == nil || !errors.Is(err, injected) || !errors.Is(err, restoreErr) || !strings.Contains(err.Error(), "restore") {
		t.Fatalf("err = %v, want both the rename and the restore errors", err)
	}
	noTempFiles(t, p.Dir)
}

func TestQueryTextConcurrentWrites(t *testing.T) {
	t.Parallel()
	p := textPlan(t)
	mustQuery(t, p, "SELECT 1")
	ageFiles(t, p.Dir)
	before := snapshot(t, p.Dir)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = Query(context.Background(), p, fmt.Sprintf("INSERT INTO facts (id, topic, fact, source) VALUES (%d, 't', 'f', 's')", 10+i), Options{})
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("writer %d: %v", i, err)
		}
	}
	if res := mustQuery(t, p, "SELECT count(*) FROM facts"); res.Rows[0][0] != int64(3) {
		t.Errorf("facts = %#v, want 3", res.Rows)
	}
	if got := changedFiles(before, snapshot(t, p.Dir)); !reflect.DeepEqual(got, []string{"facts/10.json", "facts/11.json"}) {
		t.Errorf("changed files = %v", got)
	}
	hashesMatchFiles(t, p)
}

func TestQueryTextWaitsForTheCacheLock(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := textPlan(t)
	mustQuery(t, p, "SELECT 1")
	db, err := OpenCache(p.DB)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil) // BEGIN IMMEDIATE: holds the write lock
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	done := make(chan error, 1)
	go func() {
		_, err := Query(ctx, p, "SELECT count(*) FROM tickets", Options{})
		done <- err
	}()
	time.Sleep(200 * time.Millisecond)
	select {
	case err := <-done:
		t.Fatalf("the query did not wait for the lock: %v", err)
	default:
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("the query failed after the lock was released: %v", err)
	}
	if time.Since(start) < 200*time.Millisecond {
		t.Error("the query finished before the lock was released")
	}
}

func TestQueryTextLinkedWorktree(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := newRepo(t)
	planDir := filepath.Join(repo, ".plans", "12-2026", "demo")
	db := applied(t)
	seedPlan(t, db)
	if _, err := WriteRecordDir(ctx, db, planDir); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, repo, "add", ".plans")
	gitCmd(t, repo, "commit", "-m", "plan")
	wt := filepath.Join(t.TempDir(), "wt")
	gitCmd(t, repo, "worktree", "add", wt, "-b", "feature")

	p, err := Resolve(wt, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if p.Format != FormatText {
		t.Fatalf("format = %v", p.Format)
	}
	wantDB := filepath.Join(real(t, repo), ".plans", "12-2026", "demo", "plan.sqlite")
	if real(t, filepath.Dir(p.DB)) != filepath.Dir(wantDB) || filepath.Base(p.DB) != "plan.sqlite" {
		t.Fatalf("cache path = %s, want %s", p.DB, wantDB)
	}
	main := snapshot(t, planDir)
	res := mustQuery(t, p, "INSERT INTO findings (kind, lens, detail, why) VALUES ('gap', 'l2', 'd2', 'w2') RETURNING id")
	if !res.Write || res.Changes != 1 || len(res.Rows) != 1 {
		t.Fatalf("result = %+v", res)
	}
	newFile := fmt.Sprintf("%d.json", res.Rows[0][0])
	if ok, err := IsCache(wantDB); err != nil || !ok {
		t.Errorf("IsCache(%s) = %v, %v, want a marked cache in the main checkout", wantDB, ok, err)
	}
	after := snapshot(t, planDir)
	delete(after, "plan.sqlite")
	for name := range after {
		if strings.HasPrefix(name, "plan.sqlite") {
			delete(after, name)
		}
	}
	if got := changedFiles(main, after); len(got) != 0 {
		t.Errorf("the main checkout's records changed: %v", got)
	}
	if got := readFile(t, filepath.Join(p.Dir, "findings", newFile)); !strings.Contains(got, "l2") {
		t.Errorf("the worktree's new record = %q", got)
	}
	if _, err := os.Stat(filepath.Join(planDir, "findings", newFile)); err == nil {
		t.Error("the new record appeared in the main checkout")
	}
	if real(t, p.Dir) == real(t, planDir) {
		t.Error("the plan dir is the main checkout's")
	}
}

func TestQueryTextMisnamedRecordFile(t *testing.T) {
	t.Parallel()
	p := textPlan(t)
	if err := os.Rename(filepath.Join(p.Dir, "tickets", "T1.json"), filepath.Join(p.Dir, "tickets", "odd.json")); err != nil {
		t.Fatal(err)
	}
	if res := mustQuery(t, p, "SELECT count(*) FROM tickets"); res.Rows[0][0] != int64(2) {
		t.Fatalf("rows = %#v", res.Rows)
	}
	ageFiles(t, p.Dir)
	files := snapshot(t, p.Dir)
	rows := dumpCache(t, p)
	_, err := Query(context.Background(), p, "UPDATE tickets SET title = 'x'", Options{})
	if err == nil || !strings.Contains(err.Error(), "agi run plan import") {
		t.Fatalf("err = %v, want one naming agi run plan import", err)
	}
	if got := snapshot(t, p.Dir); !reflect.DeepEqual(got, files) {
		t.Errorf("record files changed: %v", changedFiles(files, got))
	}
	noTempFiles(t, p.Dir)
	if got := dumpCache(t, p); !reflect.DeepEqual(got, rows) {
		t.Error("the cache changed after the refusal")
	}
	root, q := importLayout(t, p)
	if _, err := ImportPlan(context.Background(), root, q); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(q.Dir, "tickets", "odd.json")); err == nil {
		t.Error("odd.json is still there")
	}
	if got := readFile(t, filepath.Join(q.Dir, "tickets", "T1.json")); got == "" {
		t.Error("tickets/T1.json is empty")
	}
	if res := mustQuery(t, q, "UPDATE tickets SET title = 'x'"); res.Changes != 2 {
		t.Errorf("result = %+v", res)
	}
}

func TestQueryTextBigIntegerID(t *testing.T) {
	t.Parallel()
	const big = "9007199254740993"
	p := textPlan(t)
	d56 := readFile(t, filepath.Join(p.Dir, "decisions", "56.json"))
	bigFile := strings.Replace(d56, `"id": 56`, `"id": `+big, 1)
	if bigFile == d56 {
		t.Fatalf("no id to edit in %s", d56)
	}
	path := filepath.Join(p.Dir, "decisions", big+".json")
	writeFile(t, path, bigFile)
	if res := mustQuery(t, p, "SELECT id FROM decisions ORDER BY id DESC LIMIT 1"); res.Rows[0][0] != int64(9007199254740993) {
		t.Fatalf("id = %#v, want %s", res.Rows, big)
	}
	ageFiles(t, p.Dir)
	before := snapshot(t, p.Dir)
	mustQuery(t, p, "INSERT INTO facts (id, topic, fact, source) VALUES (2, 't2', 'f2', 's2')")
	if got := changedFiles(before, snapshot(t, p.Dir)); !reflect.DeepEqual(got, []string{"facts/2.json"}) {
		t.Fatalf("changed files after the insert = %v", got)
	}
	before = snapshot(t, p.Dir)
	mustQuery(t, p, "UPDATE decisions SET answer = 'b' WHERE id = "+big)
	if got := changedFiles(before, snapshot(t, p.Dir)); !reflect.DeepEqual(got, []string{"decisions/" + big + ".json"}) {
		t.Fatalf("changed files after the update = %v", got)
	}
	if got := readFile(t, path); !strings.Contains(got, `"id": `+big) || !strings.Contains(got, `"answer": "b"`) {
		t.Errorf("rewritten file = %s", got)
	}
}

func TestQueryTextRefusesCaseOnlyIDRename(t *testing.T) {
	t.Parallel()
	p := textPlan(t)
	// A ticket nothing refers to, so the rename is not stopped by a foreign key first.
	mustQuery(t, p, "INSERT INTO tickets (id, epic_id, title, outcome, done_when, size, touches) VALUES ('Z9', 'E1', 't', 'o', 'd', 'P2', 'x')")
	ageFiles(t, p.Dir)
	files := snapshot(t, p.Dir)
	rows := dumpCache(t, p)
	_, err := Query(context.Background(), p, "UPDATE tickets SET id = 'z9' WHERE id = 'Z9'", Options{})
	if err == nil || !strings.Contains(err.Error(), "differ only in letter case") {
		t.Fatalf("err = %v, want one naming the letter-case collision", err)
	}
	if got := snapshot(t, p.Dir); !reflect.DeepEqual(got, files) {
		t.Errorf("record files changed: %v", changedFiles(files, got))
	}
	noTempFiles(t, p.Dir)
	if got := dumpCache(t, p); !reflect.DeepEqual(got, rows) {
		t.Error("the cache changed after the refusal")
	}
}
