package cli

import (
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// gitIn runs git in dir with the test identity.
func gitIn(t *testing.T, dir string, a ...string) {
	t.Helper()
	full := append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com",
		"-c", "commit.gpgsign=false"}, a...)
	if out, err := exec.Command("git", full...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", a, err, out)
	}
}

// planSeams replaces the terminal check and the TUI launcher; it records the screens opened.
func planSeams(t *testing.T, terminal bool) *[]int {
	t.Helper()
	oldTerm, oldRun := planTerminal, runPlanTUI
	t.Cleanup(func() { planTerminal, runPlanTUI = oldTerm, oldRun })
	var opened []int
	planTerminal = func(*cobra.Command) bool { return terminal }
	runPlanTUI = func(_ *cobra.Command, screen int) error { opened = append(opened, screen); return nil }
	return &opened
}

// planHome gives the test an empty home folder where the planning item is installed, so `agi run`
// runs its commands and none of them reads the real configuration.
func planHome(t *testing.T) {
	t.Helper()
	for _, k := range slices.Concat(paths.PathEnvVars, paths.FromOS().LegacySettings()) {
		t.Setenv(k, "")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	saveInstalls(t, "", "planning")
}

// inEmptyRepo moves the test into a new git repo with no plans, so a command run without
// --project resolves that repo and never this checkout or its main checkout, whose .plans are
// real.
func inEmptyRepo(t *testing.T) {
	t.Helper()
	planHome(t)
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	t.Chdir(dir)
}

func TestPlanOpensTUIOnlyInATerminalWithoutFlags(t *testing.T) {
	inEmptyRepo(t)
	for _, tc := range []struct {
		args     []string
		terminal bool
		want     []int
	}{
		{[]string{"run", "plan"}, true, []int{planHub}},
		{[]string{"run", "plan", "import"}, true, []int{planImportPicker}},
		{[]string{"run", "plan", "export"}, true, []int{planExportPicker}},
		{[]string{"run", "plan"}, false, nil},
		{[]string{"run", "plan", "import"}, false, nil},
		{[]string{"run", "plan", "export"}, false, nil},
		{[]string{"run", "plan", "import", "--plan", "nope", "--project", t.TempDir()}, true, nil},
		{[]string{"run", "plan", "export", "--project", t.TempDir()}, true, nil},
		{[]string{"run", "plan", "export", "--out", filepath.Join(t.TempDir(), "x.sqlite")}, true, nil},
	} {
		opened := planSeams(t, tc.terminal)
		code, _, errs := run(tc.args...)
		if !slices.Equal(*opened, tc.want) {
			t.Errorf("%v (terminal %v): opened %v, want %v (code %d, stderr %q)", tc.args, tc.terminal, *opened, tc.want, code, errs)
		}
		if tc.want != nil && code != ExitOK {
			t.Errorf("%v: code %d, stderr %q", tc.args, code, errs)
		}
	}
}

// The old top-level names are gone: they are unknown commands that open nothing and change nothing.
func TestPlanAndQueryRunOnlyUnderRun(t *testing.T) {
	repo := newPlanEnv(t)
	t.Chdir(repo)
	opened := planSeams(t, true)
	for _, args := range [][]string{{"plan"}, {"plan", "new", "feat", "demo", "build it"}, {"query", "SELECT 1"}} {
		wantRun(t, ExitUsage, "", "error: unknown command \""+args[0]+"\""+runUsageTail, args...)
	}
	if _, err := os.Stat(filepath.Join(repo, ".plans")); len(*opened) != 0 || !os.IsNotExist(err) {
		t.Errorf("an old name ran: opened %v, .plans: %v", *opened, err)
	}
}

func TestPlanBareWithoutTerminalIsAUsageError(t *testing.T) {
	inEmptyRepo(t)
	planSeams(t, false)
	code, out, errs := run("run", "plan")
	if code != ExitUsage || out != "" || !strings.Contains(errs, "agi run plan needs new, export, import, progress or publish") {
		t.Fatalf("code=%d out=%q err=%q", code, out, errs)
	}
}

func TestPlanImportMakesAJSONPlanInOneStep(t *testing.T) {
	noAutoImport(t)
	repo := queryRepo(t)
	planDir := filepath.Join(repo, ".plans", "12-2026", "demo")
	dbPath := filepath.Join(planDir, "plan.sqlite")
	if code, _, errs := run("run", "query", "--project", repo, "UPDATE tickets SET status = 'done' WHERE id = 'T1'"); code != ExitOK {
		t.Fatalf("query: code=%d err=%q", code, errs)
	}
	code, out, errs := run("run", "plan", "import", "--project", repo)
	if code != ExitOK || errs != "" || !strings.HasPrefix(out, "imported 12-2026/demo: ") || !strings.Contains(out, "progress events") {
		t.Fatalf("import: code=%d out=%q err=%q", code, out, errs)
	}
	if _, err := os.Stat(filepath.Join(planDir, planstore.PlanJSON)); err != nil {
		t.Fatalf("no plan.json after import: %v", err)
	}
	events, err := os.ReadDir(filepath.Join(planDir, "progress", "events"))
	if err != nil || len(events) == 0 {
		t.Fatalf("no progress events after import: %v, %v", events, err)
	}
	if ok, err := planstore.IsCache(dbPath); err != nil || !ok {
		t.Fatalf("IsCache after import = %v, %v; want true", ok, err)
	}
	// The JSON plan answers queries with no hint, and progress survives a rebuild from JSON.
	if err := os.Remove(dbPath); err != nil {
		t.Fatal(err)
	}
	code, out, errs = run("run", "query", "--project", repo, "SELECT status FROM tickets WHERE id = 'T1'")
	if code != ExitOK || errs != "" || out != "status\n------\ndone\n" {
		t.Fatalf("query after import: code=%d out=%q err=%q", code, out, errs)
	}
	code, out, errs = run("run", "plan", "import", "--project", repo)
	if code != ExitOK || errs != "" || !strings.Contains(out, "nothing to import") {
		t.Fatalf("second import: code=%d out=%q err=%q", code, out, errs)
	}
}

func TestPlanImportRefusesWhenBothSidesChanged(t *testing.T) {
	repo := queryRepo(t)
	planDir := filepath.Join(repo, ".plans", "12-2026", "demo")
	if code, _, errs := run("run", "plan", "import", "--project", repo); code != ExitOK {
		t.Fatalf("import: code=%d err=%q", code, errs)
	}
	db, err := planstore.OpenCache(filepath.Join(planDir, "plan.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE tickets SET title = 'engine' WHERE id = 'T1'"); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	t22 := filepath.Join(planDir, "tickets", "T22.json")
	data, err := os.ReadFile(t22)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(t22, append(data, '\n'), 0o644); err != nil { // an edit of the records
		t.Fatal(err)
	}
	before := hashTree(t, planDir)
	code, out, errs := run("run", "plan", "import", "--project", repo)
	if code != ExitFailure || out != "" || !strings.Contains(errs, "nothing was written") {
		t.Fatalf("import: code=%d out=%q err=%q", code, out, errs)
	}
	if after := hashTree(t, planDir); !maps.Equal(before, after) {
		t.Error("a refused import changed the plan folder")
	}
}

func TestPlanExportWritesAStandaloneFile(t *testing.T) {
	repo := queryRepo(t)
	planDir := filepath.Join(repo, ".plans", "12-2026", "demo")
	// A SQLite-only plan is not exported: it is imported first.
	code, _, errs := run("run", "plan", "export", "--project", repo)
	if code != ExitFailure || !strings.Contains(errs, "agi run plan import") {
		t.Fatalf("export of a SQLite plan: code=%d err=%q", code, errs)
	}
	if code, _, errs := run("run", "plan", "import", "--project", repo); code != ExitOK {
		t.Fatalf("import: code=%d err=%q", code, errs)
	}
	code, out, errs := run("run", "plan", "export", "--project", repo)
	want := filepath.Join(planDir, planstore.ExportFile)
	// The printed path comes from git, which can spell the temp folder differently from Go on
	// Windows (a short 8.3 name against the long one), so only its plan part is compared.
	tail := filepath.Join(".plans", "12-2026", "demo", planstore.ExportFile)
	if code != ExitOK || errs != "" || !strings.HasPrefix(out, "exported 12-2026/demo: ") || !strings.HasSuffix(out, tail+"\n") {
		t.Fatalf("export: code=%d out=%q err=%q", code, out, errs)
	}
	if ok, err := planstore.IsExport(want); err != nil || !ok {
		t.Fatalf("IsExport = %v, %v", ok, err)
	}
	other := filepath.Join(t.TempDir(), "copy.sqlite")
	if code, _, errs := run("run", "plan", "export", "--project", repo, "--out", other); code != ExitOK {
		t.Fatalf("export --out: code=%d err=%q", code, errs)
	}
	if ok, err := planstore.IsExport(other); err != nil || !ok {
		t.Fatalf("IsExport(--out) = %v, %v", ok, err)
	}
	if code, _, errs := run("run", "plan", "export", "--project", repo, "--out", t.TempDir()); code != ExitUsage || !strings.Contains(errs, "is a directory") {
		t.Fatalf("export --out <dir>: code=%d err=%q", code, errs)
	}
	// The export is never listed as a plan.
	if code, out, errs := run("run", "query", "--project", repo, "SELECT count(*) AS n FROM tickets"); code != ExitOK || out != "n\n-\n2\n" {
		t.Fatalf("query: code=%d out=%q err=%q", code, out, errs)
	}
}

func TestPlanOrphanCacheNamesPlanJSON(t *testing.T) {
	repo := queryRepo(t)
	// The import makes the main checkout's plan a JSON plan and its store the engine; with
	// nothing committed, a worktree of the same repository has the engine but no plan.json.
	if code, _, errs := run("run", "plan", "import", "--project", repo); code != ExitOK {
		t.Fatalf("import: code=%d err=%q", code, errs)
	}
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", wt, "-b", "wt")
	code, out, errs := run("run", "plan", "export", "--project", wt)
	if code != ExitUsage || out != "" {
		t.Fatalf("export in worktree: code=%d (want %d) out=%q err=%q", code, ExitUsage, out, errs)
	}
	if !strings.Contains(errs, "plan.json") {
		t.Errorf("stderr %q does not name plan.json", errs)
	}
}

func TestPlanUsageErrorMapsCacheWithoutPlan(t *testing.T) {
	err := planUsageError(&planstore.CacheWithoutPlanError{ID: "12-2026/demo", Cache: "x", Checkout: "y"})
	var ee *ExitError
	if !errors.As(err, &ee) || ee.Code != ExitUsage {
		t.Fatalf("planUsageError = %#v; want ExitError with ExitUsage", err)
	}
	var cwp *planstore.CacheWithoutPlanError
	if !errors.As(err, &cwp) {
		t.Errorf("planUsageError dropped the CacheWithoutPlanError")
	}
}
