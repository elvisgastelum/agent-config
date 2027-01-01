package planstore

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/gitroot"
)

var newNow = time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)

func newOpts() NewOptions {
	return NewOptions{Kind: "feat", Name: "demo", Request: "build the demo", Tracker: "store", Now: newNow}
}

func TestNewPlanCreatesPlanJSON(t *testing.T) {
	t.Parallel()
	info := testInfo(t, false)
	rep, err := NewPlan(context.Background(), info, newOpts())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(info.Root, ".plans", "12-2026", "demo")
	want := Plan{ID: "12-2026/demo", Month: "12-2026", Slug: "demo", Format: FormatText, Dir: dir,
		DB: filepath.Join(info.MainCheckout, ".plans", "12-2026", "demo", content.PlanDB)}
	if rep.Plan != want {
		t.Fatalf("plan = %+v, want %+v", rep.Plan, want)
	}
	got, err := os.ReadFile(filepath.Join(dir, PlanJSON))
	if err != nil {
		t.Fatal(err)
	}
	wantJSON := "{\n" +
		"  \"created_at\": \"2026-12-17 10:00:00\",\n" +
		"  \"kind\": \"feat\",\n" +
		"  \"outcome\": null,\n" +
		"  \"prefix\": \"DEM\",\n" +
		"  \"request\": \"build the demo\",\n" +
		"  \"state\": \"active\",\n" +
		"  \"status\": \"interview\",\n" +
		"  \"title\": \"demo\",\n" +
		"  \"tracker\": \"store\"\n" +
		"}\n"
	if string(got) != wantJSON {
		t.Fatalf("plan.json = %q, want %q", got, wantJSON)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 || entries[0].Name() != PlanJSON || entries[1].Name() != content.PlanDB {
		t.Fatalf("plan dir entries = %v, want only %s and %s", entries, PlanJSON, content.PlanDB)
	}
	plans, err := ListPlans(info)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(plans, []Plan{want}) {
		t.Fatalf("ListPlans = %+v, want %+v", plans, want)
	}
}

func TestNewPlanReadsBack(t *testing.T) {
	t.Parallel()
	info := testInfo(t, false)
	o := newOpts()
	o.Tracker = "kaneo"
	rep, err := NewPlan(context.Background(), info, o)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(rep.Plan.Dir, PlanJSON))
	if err != nil || !strings.Contains(string(b), `"tracker": "kaneo"`) {
		t.Fatalf("plan.json = %q, %v", b, err)
	}
	res, err := Query(context.Background(), rep.Plan, "SELECT kind, tracker FROM plan", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(res.Rows, [][]any{{"feat", "kaneo"}}) {
		t.Fatalf("rows = %v", res.Rows)
	}
}

func TestNewPlanGitignore(t *testing.T) {
	t.Parallel()
	info := testInfo(t, false)
	rep, err := NewPlan(context.Background(), info, newOpts())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(info.Root, ".plans", ".gitignore")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Gitignore || string(b) != strings.Join(GitignoreLines, "\n")+"\n" {
		t.Fatalf("gitignore = %v %q", rep.Gitignore, b)
	}

	info = testInfo(t, false)
	pre := "# mine\n" + strings.Join(GitignoreLines, "\n") + "\n"
	if err := os.MkdirAll(filepath.Join(info.Root, ".plans"), 0o755); err != nil {
		t.Fatal(err)
	}
	path = filepath.Join(info.Root, ".plans", ".gitignore")
	if err := os.WriteFile(path, []byte(pre), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err = NewPlan(context.Background(), info, newOpts())
	if err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(path)
	if rep.Gitignore || string(b) != pre {
		t.Fatalf("gitignore = %v %q, want untouched", rep.Gitignore, b)
	}
}

func TestNewPlanRefusesExisting(t *testing.T) {
	t.Parallel()
	info := testInfo(t, false)
	nov := newOpts()
	nov.Now = time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)
	if _, err := NewPlan(context.Background(), info, nov); err != nil {
		t.Fatal(err)
	}
	var ex *ExistsError
	_, err := NewPlan(context.Background(), info, newOpts())
	if !errors.As(err, &ex) || ex.ID != "11-2026/demo" || ex.Name != "demo" {
		t.Fatalf("err = %v, want ExistsError for 11-2026/demo", err)
	}
	if _, statErr := os.Lstat(filepath.Join(info.Root, ".plans", "12-2026")); statErr == nil {
		t.Fatal("a refused plan created its month directory")
	}

	info = testInfo(t, true)
	if err := os.MkdirAll(filepath.Join(info.MainCheckout, ".plans", "12-2026", "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err = NewPlan(context.Background(), info, newOpts())
	if !errors.As(err, &ex) || ex.ID != "12-2026/demo" {
		t.Fatalf("err = %v, want ExistsError for 12-2026/demo", err)
	}
	if err := os.MkdirAll(filepath.Join(info.Root, ".plans", "12-2026", "other"), 0o755); err != nil {
		t.Fatal(err)
	}
	o := newOpts()
	o.Name = "other"
	_, err = NewPlan(context.Background(), info, o)
	if !errors.As(err, &ex) || ex.ID != "12-2026/other" {
		t.Fatalf("err = %v, want ExistsError for 12-2026/other", err)
	}
}

func TestNewPlanCleansUpOnFailure(t *testing.T) {
	t.Parallel()
	// a directory at .plans/.gitignore makes EnsureGitignore fail after the plan is written
	t.Run("made month dir", func(t *testing.T) {
		info := testInfo(t, false)
		plans := filepath.Join(info.Root, ".plans")
		if err := os.MkdirAll(filepath.Join(plans, ".gitignore"), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := NewPlan(context.Background(), info, newOpts()); err == nil {
			t.Fatal("NewPlan succeeded with a directory at .plans/.gitignore")
		}
		if _, err := os.Lstat(filepath.Join(plans, "12-2026")); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("failed NewPlan left its month directory: %v", err)
		}
		if _, err := os.Lstat(plans); err != nil {
			t.Fatalf(".plans that existed before NewPlan was removed: %v", err)
		}
	})

	t.Run("kept month dir", func(t *testing.T) {
		info := testInfo(t, false)
		plans := filepath.Join(info.Root, ".plans")
		if err := os.MkdirAll(filepath.Join(plans, ".gitignore"), 0o755); err != nil {
			t.Fatal(err)
		}
		other := filepath.Join(plans, "12-2026", "other")
		if err := os.MkdirAll(other, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(other, "keep.txt"), []byte("keep"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := NewPlan(context.Background(), info, newOpts()); err == nil {
			t.Fatal("NewPlan succeeded with a directory at .plans/.gitignore")
		}
		if _, err := os.Lstat(filepath.Join(plans, "12-2026", "demo")); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("failed NewPlan left its plan directory: %v", err)
		}
		if _, err := os.Lstat(filepath.Join(other, "keep.txt")); err != nil {
			t.Fatalf("NewPlan removed another plan's files: %v", err)
		}
	})
}

func TestNewPlanRefusesSQLitePlans(t *testing.T) {
	t.Parallel()
	info := testInfo(t, true)
	// a plain legacy plan.sqlite in the main checkout
	makeStore(t, filepath.Join(info.MainCheckout, ".plans", "11-2026", "demo", content.PlanDB), false)
	var ex *ExistsError
	_, err := NewPlan(context.Background(), info, newOpts())
	if !errors.As(err, &ex) || ex.ID != "11-2026/demo" {
		t.Fatalf("err = %v, want ExistsError for 11-2026/demo", err)
	}

	// a cache-marked plan.sqlite with no plan.json in the checkout is an orphan cache
	info = testInfo(t, true)
	makeStore(t, filepath.Join(info.MainCheckout, ".plans", "11-2026", "demo", content.PlanDB), true)
	_, err = NewPlan(context.Background(), info, newOpts())
	if !errors.As(err, &ex) || ex.ID != "11-2026/demo" {
		t.Fatalf("err = %v, want ExistsError for orphan cache 11-2026/demo", err)
	}
}

func TestNewPlanRefusesInvalid(t *testing.T) {
	t.Parallel()
	cases := map[string]func(*NewOptions){
		"kind":          func(o *NewOptions) { o.Kind = "bug" },
		"name space":    func(o *NewOptions) { o.Name = "Bad Name" },
		"name slash":    func(o *NewOptions) { o.Name = "a/b" },
		"name empty":    func(o *NewOptions) { o.Name = "" },
		"name long":     func(o *NewOptions) { o.Name = strings.Repeat("a", 65) },
		"request":       func(o *NewOptions) { o.Request = "  " },
		"tracker":       func(o *NewOptions) { o.Tracker = "jira" },
		"name trailer":  func(o *NewOptions) { o.Name = "demo-" },
		"reserved con":  func(o *NewOptions) { o.Name = "con" },
		"reserved lpt1": func(o *NewOptions) { o.Name = "lpt1" },
		"prefix":        func(o *NewOptions) { o.Prefix = "PRD" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			info := testInfo(t, false)
			o := newOpts()
			mutate(&o)
			if _, err := NewPlan(context.Background(), info, o); !errors.Is(err, ErrInvalidNew) {
				t.Fatalf("err = %v, want ErrInvalidNew", err)
			}
			if _, err := os.Lstat(filepath.Join(info.Root, ".plans")); err == nil {
				t.Fatal(".plans was created")
			}
		})
	}
}

// TestNewPlansHaveOtherLetters: also those that start at the same time, and in checkouts that do not have each other's
// files.
func TestNewPlansHaveOtherLetters(t *testing.T) {
	t.Parallel()
	main := testInfo(t, false)
	checkouts := []gitroot.Info{main, {Root: t.TempDir(), MainCheckout: main.Root}, {Root: t.TempDir(), MainCheckout: main.Root}}
	const n = 6
	type made struct{ prefix, err string }
	results := make(chan made, n)
	for i := range n {
		go func() {
			o := newOpts()
			o.Name = "run-sync-in-part-" + string(rune('a'+i)) // each of them would be RSI
			rep, err := NewPlan(context.Background(), checkouts[i%len(checkouts)], o)
			results <- made{rep.Prefix, fmt.Sprint(err)}
		}()
	}
	seen := map[string]bool{}
	for range n {
		r := <-results
		if r.err != "<nil>" || seen[r.prefix] {
			t.Errorf("a plan has %s: %s", r.prefix, r.err)
		}
		seen[r.prefix] = true
	}

	o := newOpts()
	o.Name = "run-sync-in-part-a"
	for _, info := range checkouts {
		if _, err := NewPlan(context.Background(), info, o); !errors.As(err, new(*ExistsError)) {
			t.Errorf("a second plan with a name: %v", err)
		}
	}
}

// TestNewPlanWhenTheMainCheckoutIsReadOnly: a worktree can still start a plan there, as before there was a lock.
func TestNewPlanWhenTheMainCheckoutIsReadOnly(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs permission bits that bind the current user")
	}
	info := testInfo(t, true)
	plans := filepath.Join(info.MainCheckout, ".plans")
	for _, dir := range []string{info.MainCheckout, plans} { // without .plans, and with one where no file can be locked
		if err := os.Chmod(dir, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
		rep, err := NewPlan(context.Background(), info, newOpts())
		if err != nil || filePrefix(rep.Plan.Dir) != "DEM" {
			t.Errorf("%s: %+v, %v", dir, rep, err)
		}
		if err := errors.Join(os.Chmod(dir, 0o755), os.RemoveAll(filepath.Join(info.Root, ".plans")), os.MkdirAll(plans, 0o755)); err != nil {
			t.Fatal(err)
		}
	}
}

// TestRefusedPlanLeavesNothing: a plan that is refused makes no file in the main checkout, not even the one of the lock.
func TestRefusedPlanLeavesNothing(t *testing.T) {
	t.Parallel()
	info := testInfo(t, true)
	plan := filepath.Join(info.Root, ".plans", "01-2026", "taken")
	if err := errors.Join(os.MkdirAll(plan, 0o755), os.WriteFile(filepath.Join(plan, PlanJSON), []byte(`{"prefix": "TAK"}`), 0o644)); err != nil {
		t.Fatal(err)
	}
	name, letters := newOpts(), newOpts()
	name.Name, letters.Prefix = "taken", "TAK"
	for _, o := range []NewOptions{name, letters} {
		if _, err := NewPlan(context.Background(), info, o); err == nil {
			t.Errorf("%s with %q is not refused", o.Name, o.Prefix)
		}
	}
	if _, err := os.Lstat(filepath.Join(info.MainCheckout, ".plans")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the main checkout has a .plans: %v", err)
	}
}
