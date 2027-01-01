package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// newPlanEnv isolates HOME and the config folders, fixes the clock at December 2026 and returns
// a new git repo; every test passes --project so the real .plans is never touched.
func newPlanEnv(t *testing.T) string {
	t.Helper()
	planHome(t)
	old := planNow
	planNow = func() time.Time { return time.Date(2026, 12, 17, 10, 0, 0, 0, time.Local) }
	t.Cleanup(func() { planNow = old })
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q")
	return repo
}

func TestPlanNewCreatesAJSONPlan(t *testing.T) {
	repo := newPlanEnv(t)
	code, out, errs := run("run", "plan", "new", "feat", "demo", "build it", "--project", repo)
	dir := filepath.Join(repo, ".plans", "12-2026", "demo")
	if code != ExitOK || errs != "" || !strings.HasPrefix(out, "created 12-2026/demo in ") || !strings.HasSuffix(out, " (tracker store, ids DEM-...)\n") {
		t.Fatalf("code=%d out=%q err=%q", code, out, errs)
	}
	// Compare the tail only: on Windows the temp dir may print as an 8.3 short path (RUNNER~1).
	if rel := filepath.Join(".plans", "12-2026", "demo"); !strings.Contains(out, rel) {
		t.Errorf("out %q lacks %s", out, rel)
	}
	for _, f := range []string{filepath.Join(dir, "plan.json"), filepath.Join(repo, ".plans", ".gitignore")} {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("missing %s: %v", f, err)
		}
	}
	code, qout, errs := run("run", "query", "--project", repo, "SELECT kind, tracker, title FROM plan")
	if code != ExitOK || !strings.Contains(qout, "feat") || !strings.Contains(qout, "store") || !strings.Contains(qout, "demo") {
		t.Fatalf("query: code=%d out=%q err=%q", code, qout, errs)
	}
}

// The repo settings layer (.plans/settings.json) sets tracking kaneo.
func TestPlanNewUsesTheKaneoTracker(t *testing.T) {
	repo := newPlanEnv(t)
	if err := os.MkdirAll(filepath.Join(repo, ".plans"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".plans", "settings.json"), []byte(`{"tracking":"kaneo"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, errs := run("run", "plan", "new", "ticket", "demo", "build it", "--project", repo)
	if code != ExitOK || errs != "" || !strings.HasSuffix(out, " (tracker kaneo, ids DEM-...)\n") {
		t.Fatalf("code=%d out=%q err=%q", code, out, errs)
	}
}

func TestPlanNewRefusesAnExistingName(t *testing.T) {
	repo := newPlanEnv(t)
	if code, _, errs := run("run", "plan", "new", "fix", "demo", "one", "--project", repo); code != ExitOK {
		t.Fatalf("first: code=%d err=%q", code, errs)
	}
	code, out, errs := run("run", "plan", "new", "fix", "demo", "two", "--project", repo)
	if code != 1 || out != "" || !strings.Contains(errs, "already exists") {
		t.Fatalf("code=%d out=%q err=%q", code, out, errs)
	}
}

func TestPlanNewUsageErrorsCreateNothing(t *testing.T) {
	repo := newPlanEnv(t)
	for _, args := range [][]string{
		{"run", "plan", "new", "feat", "demo", "--project", repo},
		{"run", "plan", "new", "bug", "demo", "x", "--project", repo},
		{"run", "plan", "new", "feat", "demo", "x", "--prefix", "PRD", "--project", repo},
	} {
		if code, _, errs := run(args...); code != ExitUsage {
			t.Errorf("%v: code=%d err=%q", args, code, errs)
		}
	}
	if _, err := os.Stat(filepath.Join(repo, ".plans")); !os.IsNotExist(err) {
		t.Errorf(".plans exists: %v", err)
	}
}

func TestPlanNewHelpShowsThePrefix(t *testing.T) {
	newPlanEnv(t)
	if code, out, _ := run("run", "plan", "new", "--help"); code != ExitOK || !strings.Contains(out, `plan new <kind> <name> "<request>" [--prefix <letters>]`) {
		t.Errorf("code=%d out=%q", code, out)
	}
}

func TestPlanNewOutsideARepo(t *testing.T) {
	newPlanEnv(t)
	code, _, errs := run("run", "plan", "new", "feat", "demo", "x", "--project", t.TempDir())
	if code == ExitOK || !strings.Contains(errs, "not inside a git repository") {
		t.Fatalf("code=%d err=%q", code, errs)
	}
}

func TestPlanNewInAnOlderPlanRepo(t *testing.T) {
	_, a, _, _ := syncMachines(t)
	_, errs := mustRun(t, "run", "plan", "new", "feat", "demo", "build it")
	if want := "hint: the plan repo " + a.Clone.Key + " lets in agi 0.30.0, but agi before 0.38.0 cannot read this plan; "; !strings.Contains(errs, want) {
		t.Errorf("stderr %q, want %q", errs, want)
	}
}
