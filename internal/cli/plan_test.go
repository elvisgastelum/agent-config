package cli

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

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

// jsonPlanRepo is queryRepo with its plan turned into a JSON plan: the records are exported and
// plan.sqlite is removed, so only plan.json is left for import to read.
func jsonPlanRepo(t *testing.T) string {
	t.Helper()
	repo := queryRepo(t)
	planDir := filepath.Join(repo, ".plans", "12-2026", "demo")
	db, err := planstore.Open(filepath.Join(planDir, "plan.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := planstore.Export(context.Background(), db, planDir); err != nil {
		t.Fatal(err)
	}
	_ = db.Close()
	if err := os.Remove(filepath.Join(planDir, "plan.sqlite")); err != nil {
		t.Fatal(err)
	}
	return repo
}

func TestPlanImportMarksCache(t *testing.T) {
	repo := jsonPlanRepo(t)
	dbPath := filepath.Join(repo, ".plans", "12-2026", "demo", "plan.sqlite")
	code, out, errs := run("plan", "import", "--project", repo)
	if code != ExitOK || errs != "" {
		t.Fatalf("import: code=%d out=%q err=%q", code, out, errs)
	}
	if ok, err := planstore.IsCache(dbPath); err != nil || !ok {
		t.Fatalf("IsCache after import = %v, %v; want true", ok, err)
	}
	// The query assertion needs the query command to accept a cache; it is left in place for that.
	if code, out, errs := run("query", "--project", repo, "--plan", "demo", "SELECT count(*) FROM tickets"); code != ExitOK {
		t.Errorf("query after import: code=%d out=%q err=%q", code, out, errs)
	}
}

func TestPlanExportMarksCurrentCheckout(t *testing.T) {
	repo := queryRepo(t)
	dbPath := filepath.Join(repo, ".plans", "12-2026", "demo", "plan.sqlite")
	if ok, err := planstore.IsCache(dbPath); err != nil || ok {
		t.Fatalf("IsCache before export = %v, %v; want false", ok, err)
	}
	// The first export turns a sqlite plan into a JSON plan; its store stays unmarked.
	code, out, errs := run("plan", "export", "--project", repo)
	if code != ExitOK || errs != "" {
		t.Fatalf("export: code=%d out=%q err=%q", code, out, errs)
	}
	if ok, err := planstore.IsCache(dbPath); err != nil || ok {
		t.Fatalf("IsCache after exporting a sqlite plan = %v, %v; want false", ok, err)
	}
	// Now a JSON plan with an unhashed cache: agi query refuses it and names export and import.
	code, _, errs = run("query", "--project", repo, "--plan", "demo", "SELECT count(*) FROM tickets")
	if code == ExitOK || !strings.Contains(errs, "agi plan export") || !strings.Contains(errs, "agi plan import") {
		t.Fatalf("query on an unhashed cache: code=%d err=%q", code, errs)
	}
	// Exporting the JSON plan marks the cache and stores the hashes; the next query runs.
	if code, out, errs = run("plan", "export", "--project", repo); code != ExitOK || errs != "" {
		t.Fatalf("second export: code=%d out=%q err=%q", code, out, errs)
	}
	if ok, err := planstore.IsCache(dbPath); err != nil || !ok {
		t.Fatalf("IsCache after exporting the JSON plan = %v, %v; want true", ok, err)
	}
	if code, out, errs = run("query", "--project", repo, "--plan", "demo", "SELECT count(*) AS n FROM tickets"); code != ExitOK || out != "n\n-\n2\n" {
		t.Fatalf("query after export: code=%d out=%q err=%q", code, out, errs)
	}
}

func TestPlanExportOutLeavesSourceAlone(t *testing.T) {
	repo := queryRepo(t)
	other := t.TempDir()
	dbPath := filepath.Join(repo, ".plans", "12-2026", "demo", "plan.sqlite")
	code, out, errs := run("plan", "export", "--project", repo, "--out", other)
	if code != ExitOK || errs != "" {
		t.Fatalf("export: code=%d out=%q err=%q", code, out, errs)
	}
	if _, err := os.Stat(filepath.Join(other, ".plans", "12-2026", "demo", planstore.PlanJSON)); err != nil {
		t.Fatalf("export wrote no plan.json into --out: %v", err)
	}
	if ok, err := planstore.IsCache(dbPath); err != nil || ok {
		t.Fatalf("IsCache of source after --out export = %v, %v; want false", ok, err)
	}
}

func TestPlanOrphanCacheNamesPlanJSON(t *testing.T) {
	repo := queryRepo(t)
	// Marking the main checkout's store and committing nothing leaves a cache with no plan.json
	// in a worktree of the same repository.
	// The first export makes it a JSON plan, the second marks its store as the cache.
	for range 2 {
		if code, _, errs := run("plan", "export", "--project", repo); code != ExitOK {
			t.Fatalf("export: code=%d err=%q", code, errs)
		}
	}
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", wt, "-b", "wt")
	code, out, errs := run("plan", "export", "--project", wt)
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
