package cli

import (
	"context"
	"crypto/sha256"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/items/loop"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// queryRepo builds a git checkout with one sqlite plan (12-2026/demo) holding a small ticket set.
func queryRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	planHome(t)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir := t.TempDir()
	git := func(a ...string) {
		t.Helper()
		full := append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com",
			"-c", "init.defaultBranch=main", "-c", "commit.gpgsign=false"}, a...)
		if out, err := exec.Command("git", full...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	git("init", "-q")
	if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "f.txt")
	git("commit", "-q", "-m", "init")
	planDir := filepath.Join(dir, ".plans", "12-2026", "demo")
	if err := os.MkdirAll(planDir, 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := planstore.Open(filepath.Join(planDir, "plan.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if err := planstore.Apply(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"INSERT INTO plan (id, title, kind, request) VALUES (1, 'P', 'feat', 'r')",
		"INSERT INTO epics (id, title, goal, done_when, position) VALUES ('E1', 't', 'g', 'd', 1)",
		"INSERT INTO tickets (id, epic_id, title, outcome, done_when, size, touches, status, pr_url) VALUES ('T1', 'E1', 'first', 'o', 'd', 'P2', 'x', 'done', 'http://t')",
		"INSERT INTO tickets (id, epic_id, title, outcome, done_when, size, touches, status) VALUES ('T22', 'E1', 'second', 'o', 'd', 'P2', 'x', 'todo')",
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	return dir
}

// noAutoImport keeps agi run query on the SQLite store of a SQLite-only plan for the test, so the
// tests of that backend do not migrate the plan on their first query.
func noAutoImport(t *testing.T) {
	t.Helper()
	autoImport = false
	t.Cleanup(func() { autoImport = true })
}

// sqliteHint is the stderr line agi run query prints for the SQLite-only plan of queryRepo when it is
// not migrated.
const sqliteHint = "hint: plan 12-2026/demo is stored only as SQLite; run \"agi run plan import --plan 12-2026/demo\" to make it a JSON plan\n"

func TestQueryOutput(t *testing.T) {
	noAutoImport(t)
	repo := queryRepo(t)
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"table with NULL and widths", []string{"SELECT id, status, pr_url FROM tickets ORDER BY id"},
			"id   status  pr_url\n---  ------  --------\nT1   done    http://t\nT22  todo    NULL\n"},
		{"table escapes", []string{"SELECT 'a' || char(10) || 'b' || char(9) || 'c\\d' AS v, 1.5 AS f"},
			"v          f\n---------  ---\na\\nb\\tc\\d  1.5\n"},
		{"json", []string{"--json", "SELECT id, pr_url, 9007199254740993 AS big, 2.5 AS f, '<&>' AS s FROM tickets WHERE id = 'T22'"},
			"[\n  {\n    \"id\": \"T22\",\n    \"pr_url\": null,\n    \"big\": 9007199254740993,\n    \"f\": 2.5,\n    \"s\": \"<&>\"\n  }\n]\n"},
		{"table control characters", []string{"SELECT 'a' || char(27) || '[2Jb' AS v"},
			"v\n---------\na\\x1b[2Jb\n"},
		{"sql after --", []string{"--", "-- note\nSELECT 1 AS one"}, "one\n---\n1\n"},
		{"json empty", []string{"--json", "SELECT id FROM tickets WHERE id = 'none'"}, "[]\n"},
		{"table empty", []string{"SELECT id FROM tickets WHERE id = 'none'"}, "id\n--\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out, errs := run(append([]string{"run", "query", "--project", repo}, tc.args...)...)
			if code != ExitOK || out != tc.want || errs != sqliteHint {
				t.Errorf("code=%d stderr=%q stdout:\n%q\nwant:\n%q", code, errs, out, tc.want)
			}
		})
	}
}

func TestQueryWrites(t *testing.T) {
	noAutoImport(t)
	repo := queryRepo(t)
	insert := "INSERT INTO findings (kind, lens, detail, why) VALUES ('gap', 'l', 'd', 'w')"
	code, out, errs := run("run", "query", "--project", repo, insert)
	if code != ExitOK || out != "changed 1 row\n" || errs != sqliteHint {
		t.Fatalf("insert: code=%d out=%q err=%q", code, out, errs)
	}
	code, out, _ = run("run", "query", "--project", repo, "SELECT count(*) AS n FROM findings")
	if code != ExitOK || out != "n\n-\n1\n" {
		t.Fatalf("count: code=%d out=%q", code, out)
	}
	code, out, _ = run("run", "query", "--project", repo, "--json", insert)
	if code != ExitOK || out != "{\n  \"changes\": 1\n}\n" {
		t.Fatalf("json write: code=%d out=%q", code, out)
	}
	// A new row gets a time+random id above 2^53, printed exactly.
	code, out, _ = run("run", "query", "--project", repo, "--json", insert+" RETURNING id")
	id := strings.TrimSuffix(strings.TrimPrefix(out, "[\n  {\n    \"id\": "), "\n  }\n]\n")
	if n, err := strconv.ParseInt(id, 10, 64); code != ExitOK || err != nil || n <= 1<<53 {
		t.Fatalf("returning json: code=%d out=%q", code, out)
	}
	code, out, _ = run("run", "query", "--project", repo, "DELETE FROM findings RETURNING id")
	lines := strings.Split(out, "\n")
	if code != ExitOK || len(lines) != 7 || lines[0] != "id" || lines[4] != id || lines[5] != "changed 3 rows" {
		t.Fatalf("returning table: code=%d out=%q", code, out)
	}
}

func TestQueryFailures(t *testing.T) {
	repo := queryRepo(t)
	json := filepath.Join(repo, ".plans", "12-2026", "only-json")
	if err := os.MkdirAll(json, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(json, "plan.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args []string
		code int
		msg  string
	}{
		{"attach", []string{"--plan", "demo", "ATTACH DATABASE 'x.db' AS x"}, ExitUsage, ""},
		{"two statements", []string{"--plan", "demo", "SELECT 1; SELECT 2"}, ExitUsage, ""},
		{"foreign key", []string{"--plan", "demo", "INSERT INTO tickets (id, epic_id, title, outcome, done_when, size, touches) VALUES ('T9', 'nope', 't', 'o', 'd', 'P2', 'x')"}, ExitFailure, ""},
		{"json plan with an invalid record", []string{"--plan", "only-json", "SELECT 1"}, ExitFailure, "plan.json"},
		{"no args", nil, ExitUsage, ""},
		{"two args", []string{"SELECT 1", "SELECT 2"}, ExitUsage, ""},
		{"unknown flag", []string{"--nope", "SELECT 1"}, ExitUsage, ""},
		{"unknown plan", []string{"--plan", "ghost", "SELECT 1"}, ExitUsage, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, out, errs := run(append([]string{"run", "query", "--project", repo}, tc.args...)...)
			if code != tc.code || out != "" || errs == "" || !strings.Contains(errs, tc.msg) {
				t.Errorf("code=%d (want %d) stdout=%q stderr=%q", code, tc.code, out, errs)
			}
		})
	}
	// the failed insert left nothing behind.
	if code, out, _ := run("run", "query", "--project", repo, "--plan", "demo", "SELECT count(*) AS n FROM tickets"); code != ExitOK || out != "n\n-\n2\n" {
		t.Errorf("after failure: code=%d out=%q", code, out)
	}
}

// hashTree maps every file under dir (except the cache) to the sha256 of its bytes.
func hashTree(t *testing.T, dir string) map[string][32]byte {
	t.Helper()
	out := map[string][32]byte{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasPrefix(d.Name(), "plan.sqlite") {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		out[filepath.ToSlash(rel)] = sha256.Sum256(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// toJSONPlan turns the sqlite plan of queryRepo into a JSON plan (records only, no cache) and
// returns its directory.
func toJSONPlan(t *testing.T, repo string) string {
	t.Helper()
	planDir := filepath.Join(repo, ".plans", "12-2026", "demo")
	store := filepath.Join(planDir, "plan.sqlite")
	db, err := planstore.Open(store)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := planstore.WriteRecordDir(context.Background(), db, planDir); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		if err := os.Remove(store + suffix); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	return planDir
}

func TestQueryJSONPlan(t *testing.T) {
	repo := queryRepo(t)
	planDir := toJSONPlan(t, repo)
	before := hashTree(t, planDir)

	code, out, errs := run("run", "query", "--project", repo, "--plan", "demo", "INSERT INTO findings (kind, lens, detail, why) VALUES ('gap','l','d','w')")
	if code != ExitOK || out != "changed 1 row\n" || errs != "" {
		t.Fatalf("insert: code=%d out=%q err=%q", code, out, errs)
	}
	after := hashTree(t, planDir)
	var added []string
	for name, sum := range after {
		old, ok := before[name]
		switch {
		case !ok:
			added = append(added, name)
		case old != sum:
			t.Errorf("%s changed", name)
		}
	}
	for name := range before {
		if _, ok := after[name]; !ok {
			t.Errorf("%s was removed", name)
		}
	}
	if len(added) != 1 || !strings.HasPrefix(added[0], "findings/") {
		t.Errorf("new files = %v, want exactly one under findings/", added)
	}
	if code, out, _ = run("run", "query", "--project", repo, "--plan", "demo", "SELECT count(*) AS n FROM findings"); code != ExitOK || out != "n\n-\n1\n" {
		t.Errorf("count: code=%d out=%q", code, out)
	}
}

// hashAll maps every file under dir, the plan.sqlite cache and its sidecars included, to the
// sha256 of its bytes.
func hashAll(t *testing.T, dir string) map[string][32]byte {
	t.Helper()
	out := map[string][32]byte{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		out[filepath.ToSlash(rel)] = sha256.Sum256(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// changedNames lists the files added, removed or modified between two hashAll maps, sorted.
func changedNames(before, after map[string][32]byte) []string {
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

// A failed write changes no file under the plan dir, and a good write changes only what it must,
// on both backends, without a sqlite3 binary (PATH holds only git).
func TestQueryWriteSafety(t *testing.T) {
	for _, backend := range []string{"sqlite", "json"} {
		t.Run(backend, func(t *testing.T) {
			if backend == "sqlite" {
				noAutoImport(t)
			}
			repo := queryRepo(t)
			planDir := filepath.Join(repo, ".plans", "12-2026", "demo")
			if backend == "json" {
				planDir = toJSONPlan(t, repo)
			}
			git, err := exec.LookPath("git")
			if err != nil {
				t.Skip("git not installed")
			}
			binDir := t.TempDir()
			if runtime.GOOS == "windows" {
				// Git for Windows finds its own install from git.exe's real folder, so a link to it
				// fails; its cmd folder holds only git's launchers, and the check below proves sqlite3
				// is not among them.
				binDir = filepath.Dir(git)
			} else if err := os.Symlink(git, filepath.Join(binDir, "git")); err != nil {
				t.Skip("cannot symlink git: " + err.Error())
			}
			t.Setenv("PATH", binDir)
			if _, err := exec.LookPath("sqlite3"); err == nil {
				t.Fatal("sqlite3 is still on PATH")
			}
			query := func(sql string) (int, string, string) {
				return run("run", "query", "--project", repo, "--plan", "demo", sql)
			}
			// Warm-up: builds the JSON cache, or runs the store migration of the sqlite plan, so
			// the failing writes below are measured against a current store.
			if code, _, errs := query("SELECT 1"); code != ExitOK {
				t.Fatalf("warm-up: code=%d stderr=%q", code, errs)
			}
			for _, tc := range []struct{ name, sql, want string }{
				{"foreign key", "INSERT INTO tickets (id, epic_id, title, outcome, done_when, size, touches) VALUES ('T9', 'nope', 't', 'o', 'd', 'P2', 'x')", "foreign key"},
				{"check", "UPDATE tickets SET status = 'bogus'", "check"},
			} {
				before := hashAll(t, planDir)
				code, out, errs := query(tc.sql)
				if code != ExitFailure || out != "" || !strings.Contains(strings.ToLower(errs), tc.want) {
					t.Errorf("%s: code=%d stdout=%q stderr=%q", tc.name, code, out, errs)
				}
				if got := changedNames(before, hashAll(t, planDir)); len(got) != 0 {
					t.Errorf("%s: files changed: %v", tc.name, got)
				}
			}
			before := hashAll(t, planDir)
			code, out, errs := query("UPDATE tickets SET title = 'new' WHERE id = 'T1'")
			wantErr := ""
			if backend == "sqlite" {
				wantErr = sqliteHint
			}
			if code != ExitOK || out != "changed 1 row\n" || errs != wantErr {
				t.Fatalf("write: code=%d out=%q err=%q", code, out, errs)
			}
			got := changedNames(before, hashAll(t, planDir))
			want := []string{"plan.sqlite"}
			if backend == "json" {
				// The cache changes too, as its rows and record hashes follow the records.
				want = []string{"plan.sqlite", "tickets/T1.json"}
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("changed files = %v, want %v", got, want)
			}
		})
	}
}

// The first agi run query of a SQLite-only plan migrates it to a JSON plan and answers from it; later
// queries run on the JSON plan without a note.
func TestQueryMigratesSQLitePlan(t *testing.T) {
	repo := queryRepo(t)
	planDir := filepath.Join(repo, ".plans", "12-2026", "demo")
	code, out, errs := run("run", "query", "--project", repo, "SELECT id, status FROM tickets ORDER BY id")
	if code != ExitOK || out != "id   status\n---  ------\nT1   done\nT22  todo\n" ||
		!strings.HasPrefix(errs, "note: migrated plan 12-2026/demo from SQLite to a JSON plan in ") {
		t.Fatalf("first query: code=%d out=%q err=%q", code, out, errs)
	}
	if _, err := os.Stat(filepath.Join(planDir, planstore.PlanJSON)); err != nil {
		t.Fatalf("no plan.json after the first query: %v", err)
	}
	if ok, err := planstore.IsCache(filepath.Join(planDir, "plan.sqlite")); err != nil || !ok {
		t.Fatalf("store is not the engine after the first query: %v, %v", ok, err)
	}
	code, out, errs = run("run", "query", "--project", repo, "UPDATE tickets SET status = 'done' WHERE id = 'T22'")
	if code != ExitOK || out != "changed 1 row\n" || errs != "" {
		t.Fatalf("second query: code=%d out=%q err=%q", code, out, errs)
	}
	code, out, errs = run("run", "plan", "import", "--project", repo)
	if code != ExitOK || errs != "" || !strings.Contains(out, "nothing to import") {
		t.Fatalf("import after migration: code=%d out=%q err=%q", code, out, errs)
	}
}

// A legacy store that planning wrote into a linked worktree (none in the main checkout) is found
// from that worktree and migrated there on its first query; its engine moves to the main checkout.
func TestQueryMigratesWorktreeLegacyStore(t *testing.T) {
	src := queryRepo(t)
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q")
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "init")
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", wt, "-b", "wt")
	local := filepath.Join(wt, ".plans", "12-2026", "demo")
	if err := os.MkdirAll(local, 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(src, ".plans", "12-2026", "demo", "plan.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(local, "plan.sqlite"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errs := run("run", "query", "--project", wt, "SELECT count(*) AS n FROM tickets")
	if code != ExitOK || out != "n\n-\n2\n" || !strings.HasPrefix(errs, "note: migrated plan 12-2026/demo") {
		t.Fatalf("query: code=%d out=%q err=%q", code, out, errs)
	}
	if _, err := os.Stat(filepath.Join(local, planstore.PlanJSON)); err != nil {
		t.Fatalf("no plan.json in the worktree: %v", err)
	}
	if _, err := os.Stat(filepath.Join(local, "plan.sqlite")); !os.IsNotExist(err) {
		t.Fatalf("legacy store left in the worktree: %v", err)
	}
	if ok, err := planstore.IsCache(filepath.Join(repo, ".plans", "12-2026", "demo", "plan.sqlite")); err != nil || !ok {
		t.Fatalf("engine not in the main checkout: %v, %v", ok, err)
	}
}

// TestOldPlansInAReadOnlyFolder: agi reads a plan of an older agi without writing to it, also the queries of the skills.
func TestOldPlansInAReadOnlyFolder(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs permission bits that bind the current user")
	}
	noAutoImport(t)
	for _, format := range []string{"SQLite", "JSON"} {
		repo := queryRepo(t)
		plans, hint := filepath.Join(repo, ".plans"), sqliteHint
		if format == "JSON" {
			toJSONPlan(t, repo)
			hint = ""
		}
		// A query that names repo adds the column to the tables where no record has a value in it, and cannot in this folder.
		mustRun(t, "run", "query", "--project", repo, "INSERT INTO decisions (topic, question, answer, decided_by, repo) VALUES ('t', 'q', 'a', 'user', 'github.com/o/r')")
		mustRun(t, "run", "query", "--project", repo, "UPDATE tickets SET repo = 'github.com/o/r', status = CASE id WHEN 'T1' THEN 'done' ELSE 'todo' END")
		chmod := func(add, remove os.FileMode) {
			if err := filepath.WalkDir(plans, func(path string, d os.DirEntry, err error) error {
				if err != nil {
					return err
				}
				info, err := d.Info()
				if err != nil {
					return err
				}
				return os.Chmod(path, info.Mode()&^remove|add)
			}); err != nil {
				t.Fatal(err)
			}
		}
		t.Cleanup(func() { chmod(0o200, 0) })
		chmod(0, 0o222)
		before := hashAll(t, plans)

		wantRun(t, ExitOK, "plan 12-2026/demo: progress from local\n"+
			"ticket  tracker  title   status  owner  source\n"+
			"------  -------  ------  ------  -----  ------\n"+
			"T1      -        first   done    -      local\n"+
			"T22     -        second  todo    -      local\n", "", "run", "plan", "progress", "--project", repo)
		if code, out, errs := run("run", "find", "T22", "--project", repo); code != ExitOK || !strings.HasPrefix(out, "T22  ticket  todo  second\n") || errs != "" {
			t.Errorf("%s: find: code %d stdout %q stderr %q", format, code, out, errs)
		}
		for query, want := range map[string]string{
			loop.WaveQuery:       `[{"wave":1,"id":"T22","title":"second","epic_id":"E1"}]`,
			loop.InProgressQuery: "[]",
			loop.MergedQuery:     "[]",
			"SELECT w.* FROM waves w JOIN tickets t ON t.id = w.ticket_id ORDER BY w.wave, t.rowid": `[{"epic_id":"E1","ticket_id":"T22","wave":1}]`,
			"SELECT id FROM tickets ORDER BY rowid":                                                 `[{"id":"T1"},{"id":"T22"}]`,
		} {
			code, out, errs := run("run", "query", "--project", repo, "--json", strings.ReplaceAll(query, loop.RepoPlaceholder, "github.com/o/r"))
			if got := strings.Join(strings.Fields(out), ""); code != ExitOK || got != want || errs != hint {
				t.Errorf("%s: %s: code %d stdout %q stderr %q", format, query, code, got, errs)
			}
		}
		if after := hashAll(t, plans); !maps.Equal(before, after) {
			t.Errorf("%s: %v changed", format, changedNames(before, after))
		}
	}
}
