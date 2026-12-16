package planstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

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
