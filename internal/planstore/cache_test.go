package planstore

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/gitroot"
)

func makeStore(t *testing.T, path string, mark bool) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if err := Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	if mark {
		if err := MarkCache(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
}

func isCache(t *testing.T, path string) bool {
	t.Helper()
	got, err := IsCache(path)
	if err != nil {
		t.Fatalf("IsCache(%s): %v", path, err)
	}
	return got
}

func TestMarkCache(t *testing.T) {
	dir := t.TempDir()
	marked := filepath.Join(dir, "marked.sqlite")
	plain := filepath.Join(dir, "plain.sqlite")
	makeStore(t, marked, true)
	makeStore(t, plain, false)
	if !isCache(t, marked) {
		t.Error("marked store is not a cache")
	}
	if isCache(t, plain) {
		t.Error("unmarked store is a cache")
	}

	db, err := Open(marked)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mustExec(t, db, "VACUUM")
	if !isCache(t, marked) {
		t.Error("mark lost after VACUUM")
	}
	other := filepath.Join(dir, "other.sqlite")
	mustExec(t, db, "VACUUM INTO '"+other+"'")
	if !isCache(t, other) {
		t.Error("mark lost after VACUUM INTO")
	}

	schema := func(path string) []string {
		db, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		rows, err := db.Query("SELECT sql FROM sqlite_master ORDER BY name")
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var s *string
			if err := rows.Scan(&s); err != nil {
				t.Fatal(err)
			}
			if s != nil {
				out = append(out, *s)
			}
		}
		return out
	}
	if a, b := schema(marked), schema(plain); !reflect.DeepEqual(a, b) {
		t.Errorf("schema differs between marked and unmarked stores")
	}
}

func TestIsCacheNotSqlite(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name string
		body string
	}{
		{"empty", ""},
		{"short", strings.Repeat("x", 50)},
		{"garbage", strings.Repeat("not sqlite ", 20)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := filepath.Join(dir, c.name)
			if err := os.WriteFile(p, []byte(c.body), 0o644); err != nil {
				t.Fatal(err)
			}
			got, err := IsCache(p)
			if err != nil || got {
				t.Fatalf("got (%v, %v), want (false, nil)", got, err)
			}
		})
	}
	if _, err := IsCache(filepath.Join(dir, "missing")); err == nil {
		t.Error("missing file: want an error")
	}
	if _, err := IsCache(dir); err == nil {
		t.Skip("reading a directory does not error here")
	}
}

func planIDsOf(t *testing.T, info gitroot.Info) map[string]Format {
	t.Helper()
	plans, err := ListPlans(info)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]Format{}
	for _, p := range plans {
		out[p.ID] = p.Format
	}
	return out
}

func TestListPlansCache(t *testing.T) {
	root := t.TempDir()
	info := gitroot.Info{Root: root, MainCheckout: root}
	sqlite := func(id string) string { return filepath.Join(root, ".plans", filepath.FromSlash(id), "plan.sqlite") }
	makeStore(t, sqlite("12-2026/plain"), false)
	makeStore(t, sqlite("12-2026/cached"), true)
	put(t, root, "12-2026/cached", "plan.json", "{}")
	makeStore(t, sqlite("12-2026/orphan"), true)
	put(t, root, "12-2026/empty", "plan.sqlite", "")
	put(t, root, "12-2026/garbage", "plan.sqlite", strings.Repeat("garbage ", 40))

	want := map[string]Format{
		"12-2026/plain":   FormatSQLite,
		"12-2026/cached":  FormatText,
		"12-2026/empty":   FormatSQLite,
		"12-2026/garbage": FormatSQLite,
	}
	if got := planIDsOf(t, info); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestListPlansUnreadableStore(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("mode 0 files stay readable here")
	}
	root := t.TempDir()
	p := filepath.Join(root, ".plans", "12-2026", "locked", "plan.sqlite")
	makeStore(t, p, false)
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(p, 0o644) })
	got := planIDsOf(t, gitroot.Info{Root: root, MainCheckout: root})
	if got["12-2026/locked"] != FormatSQLite {
		t.Fatalf("got %v, want locked as sqlite", got)
	}
}

func TestResolveCacheWithoutPlan(t *testing.T) {
	repo := newRepo(t)
	makeStore(t, filepath.Join(repo, ".plans", "12-2026", "x", "plan.sqlite"), true)
	root := real(t, repo)

	_, err := Resolve(repo, "x")
	var ce *CacheWithoutPlanError
	if !errors.As(err, &ce) {
		t.Fatalf("got %v, want CacheWithoutPlanError", err)
	}
	if ce.RunFrom != "" || ce.ID != "12-2026/x" || ce.Checkout != root {
		t.Fatalf("got %+v", ce)
	}
	if msg := err.Error(); !strings.Contains(msg, root) ||
		!strings.Contains(msg, "a checkout whose branch has .plans/12-2026/x/plan.json") {
		t.Fatalf("message %q", msg)
	}

	_, err = Resolve(repo, "nope")
	var ue *UnknownError
	if !errors.As(err, &ue) {
		t.Fatalf("got %v, want UnknownError", err)
	}
	for _, id := range ue.Plans {
		if id == "12-2026/x" {
			t.Fatalf("unknown lists the orphan: %v", ue.Plans)
		}
	}
}

func TestResolveCacheFromWorktree(t *testing.T) {
	repo := newRepo(t)
	wt := filepath.Join(t.TempDir(), "wt")
	gitCmd(t, repo, "worktree", "add", "-b", "wt", wt)
	put(t, repo, "12-2026/x", "plan.json", "{}")
	makeStore(t, filepath.Join(repo, ".plans", "12-2026", "x", "plan.sqlite"), true)

	_, err := Resolve(wt, "x")
	var ce *CacheWithoutPlanError
	if !errors.As(err, &ce) {
		t.Fatalf("got %v, want CacheWithoutPlanError", err)
	}
	if ce.RunFrom != real(t, repo) {
		t.Fatalf("RunFrom %q, want %q", ce.RunFrom, real(t, repo))
	}
	if !strings.Contains(err.Error(), "run agi from "+ce.RunFrom) {
		t.Fatalf("message %q", err)
	}
}

func TestOpenCacheBeginsImmediate(t *testing.T) {
	cases := []struct {
		name string
		open func(string) (*sql.DB, error)
		busy bool
	}{
		{"cache", OpenCache, true},
		{"plain", Open, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			path := filepath.Join(t.TempDir(), "plan.sqlite")
			first, err := c.open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer first.Close()
			if err := Apply(ctx, first); err != nil {
				t.Fatal(err)
			}
			tx, err := first.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()

			second, err := Open(path)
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
			_, err = conn.ExecContext(ctx, "BEGIN IMMEDIATE")
			if c.busy {
				if err == nil || !strings.Contains(err.Error(), "database is locked") {
					t.Fatalf("got %v, want database is locked", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("a deferred transaction holds no lock: %v", err)
			}
			_, _ = conn.ExecContext(ctx, "ROLLBACK")
		})
	}
	if _, err := OpenCache("a?b"); err == nil {
		t.Error("OpenCache accepted a path with a ?")
	}
}

func TestHashFiles(t *testing.T) {
	base := map[string][]byte{"plan.json": []byte("{}"), "tickets/T1.json": []byte("a")}
	same := map[string][]byte{"tickets/T1.json": []byte("a"), "plan.json": []byte("{}")}
	if hashFiles(base) != hashFiles(same) {
		t.Error("hash depends on map order")
	}
	cases := []struct {
		name  string
		files map[string][]byte
	}{
		{"other name", map[string][]byte{"plan.json": []byte("{}"), "tickets/T2.json": []byte("a")}},
		{"other byte", map[string][]byte{"plan.json": []byte("{}"), "tickets/T1.json": []byte("b")}},
		{"extra file", map[string][]byte{"plan.json": []byte("{}"), "tickets/T1.json": []byte("a"), "x.json": nil}},
		{"moved byte", map[string][]byte{"plan.json": []byte("{}a"), "tickets/T1.json": nil}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if hashFiles(c.files) == hashFiles(base) {
				t.Error("hash did not change")
			}
		})
	}
}

func TestImportAndExportJSONPlan(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()

	src := applied(t)
	seedPlan(t, src)
	dir := filepath.Join(tmp, "plan")
	if _, err := Export(ctx, src, dir); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(tmp, "cache", "plan.sqlite")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportJSONPlan(ctx, path, dir); err != nil {
		t.Fatal(err)
	}
	db, err := OpenCache(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if !isCache(t, path) {
		t.Error("store lost the cache mark")
	}

	files, err := recordFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	rendered, _, err := renderRecords(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err := readCacheHashes(ctx, db)
	if err != nil || !ok {
		t.Fatalf("readCacheHashes = (%+v, %v, %v)", got, ok, err)
	}
	want := cacheHashes{Records: hashFiles(files), Knowledge: hashFiles(rendered)}
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if got.Records != got.Knowledge {
		t.Error("an exported store should render to the same bytes as its files")
	}

	// agi_cache holds rows now, and export still works.
	if n := count(t, db, "SELECT count(*) FROM agi_cache"); n != 2 {
		t.Fatalf("agi_cache holds %d rows, want 2", n)
	}
	if _, err := Export(ctx, db, filepath.Join(tmp, "again")); err != nil {
		t.Fatalf("export with agi_cache rows: %v", err)
	}

	// Exporting the cache again stores the hashes of the files as written.
	again := filepath.Join(tmp, "again")
	if _, err := ExportJSONPlan(ctx, path, again); err != nil {
		t.Fatal(err)
	}
	againFiles, err := recordFiles(again)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok, err := readCacheHashes(ctx, db); err != nil || !ok || got.Records != hashFiles(againFiles) {
		t.Errorf("hashes after export = (%+v, %v, %v), want records %s", got, ok, err, hashFiles(againFiles))
	}

	// Hashes are absent on a store that never had them.
	if _, ok, err := readCacheHashes(ctx, src); err != nil || ok {
		t.Errorf("plain store: ok=%v err=%v, want false, nil", ok, err)
	}
	mustExec(t, db, "DELETE FROM agi_cache WHERE key = 'knowledge'")
	if _, ok, err := readCacheHashes(ctx, db); err != nil || ok {
		t.Errorf("one row missing: ok=%v err=%v, want false, nil", ok, err)
	}
}

func TestJSONPlanImportExportHoldTheLock(t *testing.T) {
	ctx := context.Background()
	tmp := t.TempDir()
	src := applied(t)
	seedPlan(t, src)
	dir := filepath.Join(tmp, "plan")
	if _, err := Export(ctx, src, dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(tmp, "plan.sqlite")
	if _, err := ImportJSONPlan(ctx, path, dir); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name string
		run  func() error
	}{
		{"import", func() error { _, err := ImportJSONPlan(ctx, path, dir); return err }},
		{"export", func() error { _, err := ExportJSONPlan(ctx, path, dir); return err }},
	} {
		t.Run(c.name, func(t *testing.T) {
			holder, err := OpenCache(path)
			if err != nil {
				t.Fatal(err)
			}
			defer holder.Close()
			tx, err := holder.BeginTx(ctx, nil) // BEGIN IMMEDIATE: holds the write lock
			if err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			done := make(chan error, 1)
			go func() { done <- c.run() }()
			time.Sleep(200 * time.Millisecond)
			select {
			case err := <-done:
				t.Fatalf("%s did not wait for the lock: %v", c.name, err)
			default:
			}
			if err := tx.Rollback(); err != nil {
				t.Fatal(err)
			}
			if err := <-done; err != nil {
				t.Fatalf("%s failed after the lock was released: %v", c.name, err)
			}
			if time.Since(start) < 200*time.Millisecond {
				t.Errorf("%s finished before the lock was released", c.name)
			}
		})
	}
}

func TestRecordFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := recordFiles(dir); err == nil {
		t.Fatal("a missing plan.json should be an error")
	}
	write("plan.json", "{}")
	write("tickets/T1.json", "t1")
	write("tickets/notes.txt", "ignored")
	write("tickets/sub.json/inner.json", "ignored")
	write("other/x.json", "ignored")
	write("readme.json", "ignored")
	got, err := recordFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]byte{"plan.json": []byte("{}"), "tickets/T1.json": []byte("t1")}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
