package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planrepotest"
)

const sprintPlanSettings = `{"format": 1, "minAgiVersion": "0.30.0", "sprintDays": 10, "products": [{"id": "app"}], ` +
	`"hosts": {"git.example.com": "git"}}` + "\n"

// sprintMachines is prdMachines with sprint installed, sprints of 10 days and a plan with four tickets. It fixes the day
// to 2026-03-01.
func sprintMachines(t *testing.T) (a, b *planrepotest.Code, on func(second bool)) {
	t.Setenv("CLAUDECODE", "")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	r := planrepotest.Prepared(t, "sprint-pages", func(r *planrepotest.Repo) {
		r.A.Use()
		r.A.Git("pull", "-q", "--ff-only")
		r.A.Write(planrepo.SettingsFile, sprintPlanSettings)
		const plan = "plans/12-2026/shop/"
		r.A.Write(plan+"plan.json", `{"title": "Shop", "kind": "feat", "request": "r", "status": "written", "tracker": "store", "created_at": "2026-02-01 10:00:00"}`+"\n")
		for id, fields := range map[string]string{
			"T1": `"title": "First", "tracker_id": "SHOP-1", "points": 3, "status": "in_progress"`,
			"T2": `"title": "Second PRD-APP-001 R2", "points": 5, "status": "todo"`,
			"T3": `"title": "Third", "points": 2, "status": "done"`,
			"T4": `"title": "Fourth", "points": 8, "status": "todo"`,
		} {
			r.A.Write(plan+"tickets/"+id+".json", `{"id": "`+id+`", "kind": "story", "outcome": "o", "done_when": "d", "size": "P1", "touches": "x", `+fields+"}\n")
		}
		r.A.Git("add", "-A")
		r.A.Commit("settings and a plan")
		r.A.Git("push", "-q")
		r.A.Connect(r)
		r.B.Connect(r)
	})
	a, b = r.A.Connect(r), r.B.Connect(r)
	on = func(second bool) {
		t.Helper()
		c, code := r.A, a
		if second {
			c, code = r.B, b
		}
		c.Use()
		t.Chdir(code.Dir)
	}
	for _, second := range []bool{true, false} {
		on(second)
		saveInstalls(t, "", "sprint", "planning")
	}
	setSprintNow(t, time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC))
	return a, b, on
}

func setSprintNow(t *testing.T, now time.Time) {
	prev := sprintNow
	sprintNow = func() time.Time { return now }
	t.Cleanup(func() { sprintNow = prev })
}

func runStdin(stdin string, args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := executeWith(args, strings.NewReader(stdin), &out, &errb)
	return code, out.String(), errb.String()
}

// noBuildWarning drops the warning that a build without a release version gives.
func noBuildWarning(errs string) string {
	if strings.HasPrefix(errs, "warning: this build of agi ") {
		_, errs, _ = strings.Cut(errs, "\n")
	}
	return errs
}

// sprintPageFile is a page in the clone of code.
func sprintPageFile(code *planrepotest.Code, name string) string {
	return filepath.Join(code.Clone.Root, planrepo.SprintsDir, name)
}

func TestSprintFlow(t *testing.T) {
	golden, err := filepath.Abs("../../testdata/golden/sprint/tally/stdout") // before the test changes folder
	if err != nil {
		t.Fatal(err)
	}
	a, b, on := sprintMachines(t)
	sprint := func(args ...string) string {
		t.Helper()
		out, errs := mustRun(t, append([]string{"run", "sprint"}, args...)...)
		if noBuildWarning(errs) != "" {
			t.Errorf("%v: stderr %q", args, errs)
		}
		return out
	}
	want := "sprint-2026-01\n2026-03-01 to 2026-03-10\ncapacity: estimate (0 of 3 sprint pages with velocity)\n"
	if out := sprint("next"); out != want {
		t.Errorf("next = %q", out)
	}
	file := sprintPageFile(a, "sprint-2026-01.md")
	if out := sprint("new"); out != "sprint-2026-01\n"+file+"\n" {
		t.Errorf("new = %q", out)
	}
	if out := sprint("backlog"); !strings.Contains(out, "SHOP-1") || !strings.Contains(out, "Fourth") || strings.Contains(out, "Third") {
		t.Errorf("backlog = %q", out)
	}
	want = "SHOP-1: First is in sprint-2026-01 now\nT2: Second PRD-APP-001 R2 is in sprint-2026-01 now\n" +
		"T3: Third is in sprint-2026-01 now\nT4: Fourth is in sprint-2026-01 now\n"
	if out := sprint("take", "sprint-2026-01", "shop-1", "T2", "12-2026/shop/T3", "T4"); out != want {
		t.Errorf("take = %q", out)
	}
	// Done now, which is long after the sprint of March ended.
	mustRun(t, "run", "query", "--plan", "12-2026/shop", "UPDATE tickets SET status = 'done' WHERE id = 'T2'")

	on(true)
	if out := sprint("drop", "T4"); out != "T4: Fourth left sprint-2026-01\n" {
		t.Errorf("drop = %q", out)
	}
	on(false)
	want = `sprint-2026-01: 2 points done, 8 points in progress
in progress  SHOP-1   3  First
late         T2       5  Second PRD-APP-001 R2
done         T3       2  Third
late: T2 was done after the sprint ended on 2026-03-10; its points count as in progress
`
	tally := func(args ...string) string {
		t.Helper()
		code, out, errs := runStdin("{nope", append([]string{"run", "sprint", "tally"}, args...)...)
		if code != 0 || noBuildWarning(errs) != "" {
			t.Errorf("tally %v: %d %q", args, code, errs)
		}
		return out
	}
	if out := tally(); out != want {
		t.Errorf("tally = %q, want %q", out, want)
	}
	got := tally("--json")
	setSprintNow(t, time.Date(2031, 7, 9, 0, 0, 0, 0, time.UTC))
	if again := tally("--json"); again != got {
		t.Errorf("another day gives other bytes:\n%s\n%s", got, again)
	}
	if updatingGoldens() {
		writeFile(t, golden, got)
	}
	if want := readFile(t, golden); got != want {
		t.Errorf("stdout differs from %s:\n%s", golden, got)
	}

	out := sprint("remove", "sprint-2026-01")
	for _, want := range []string{"Removed sprints/sprint-2026-01.md.", "Tickets that still are in sprint-2026-01: 3."} {
		if !strings.Contains(out, want) {
			t.Errorf("remove = %q, want %q", out, want)
		}
	}
	on(true)
	sprint("backlog")
	if _, err := os.Stat(sprintPageFile(b, "sprint-2026-01.md")); !os.IsNotExist(err) {
		t.Errorf("the page is still on the other machine: %v", err)
	}
}

func TestSprintUsageErrors(t *testing.T) {
	a, _, _ := sprintMachines(t)
	mustRun(t, "run", "sprint", "new")
	for _, c := range []struct {
		args []string
		want string
	}{
		{nil, "needs a subcommand"},
		{[]string{"bogus"}, "unknown run sprint subcommand"},
		{[]string{"next", "extra"}, "takes no argument"},
		{[]string{"next", "--bogus"}, "--bogus"},
		{[]string{"next", "--runtime", "claude"}, "--runtime"},
		{[]string{"--dry-run", "next"}, "--dry-run"},
		{[]string{"new", "tomorrow"}, "must be a date as YYYY-MM-DD"},
		{[]string{"take", "sprint-2026-01"}, "takes a sprint label and at least one ticket"},
		{[]string{"take", "sprint-26", "T1"}, "is not the label of a sprint"},
		{[]string{"take", "sprint-2026-09", "T1"}, "has no page of sprint-2026-09"},
		{[]string{"take", "sprint-2026-01", "T1", "T99"}, "has the ticket T99"},
		{[]string{"take", "sprint-2026-01", "T1", "--json"}, "--json"},
		{[]string{"drop"}, "takes at least one ticket"},
		{[]string{"tally", "extra"}, "is not the label of a sprint"},
		{[]string{"tally", "sprint-2026-01", "x"}, "takes at most a sprint label"},
		{[]string{"remove"}, "takes exactly one"},
		{[]string{"remove", "../x"}, "is no page in"},
	} {
		code, out, errs := runStdin("{}", append([]string{"run", "sprint"}, c.args...)...)
		errs = noBuildWarning(errs)
		if code != ExitUsage || out != "" || !strings.HasPrefix(errs, "error: ") || !strings.Contains(errs, c.want) {
			t.Errorf("%v: %d %q %q, want %q", c.args, code, out, errs, c.want)
		}
	}
	// A take that names an unknown ticket changes none.
	if text := readFile(t, filepath.Join(a.Clone.Root, "plans", "12-2026", "shop", "tickets", "T1.json")); strings.Contains(text, "sprint-2026") {
		t.Errorf("T1 = %s", text)
	}
}

// TestSprintNotConnected: sprints live in the plan repo alone, and a company folder of before stays as it is.
func TestSprintNotConnected(t *testing.T) {
	path := paths.FromOS().Var("PATH")
	home := contentEnv(t)
	t.Setenv("PATH", path) // the command asks git where it is
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	saveInstalls(t, "", "sprint")
	t.Chdir(t.TempDir())
	company := t.TempDir()
	page := filepath.Join(company, "sprint-2026-01.md")
	const text = "---\nvelocity_done: 13\n---\n"
	writeFile(t, page, text)
	for _, withCompany := range []bool{false, true} {
		doc := `{"version":1,"products":[]}`
		if withCompany {
			doc = `{"version":1,"products":[],"company":{"path":` + jsonQuote(company) + `}}`
		}
		writeFile(t, filepath.Join(home, ".config", "agent-config", "products.json"), doc)
		for _, args := range [][]string{{"next"}, {"new"}, {"roadmap"}, {"tally"}, {"remove", "sprint-2026-01"}} {
			code, out, errs := run(append([]string{"run", "sprint"}, args...)...)
			if code != ExitUsage || out != "" || !strings.Contains(errs, planrepo.ConnectCommand) || strings.Contains(errs, company) != withCompany {
				t.Errorf("%v, company %v: %d %q %q", args, withCompany, code, out, errs)
			}
		}
	}
	entries, err := os.ReadDir(company)
	if err != nil || len(entries) != 1 || readFile(t, page) != text {
		t.Errorf("the company folder changed: %v, %v", entries, err)
	}
}

// TestSprintNextWithCapacity: what /sprint reads from next --json, and that a sprint follows the last page.
func TestSprintNextWithCapacity(t *testing.T) {
	a, _, _ := sprintMachines(t)
	for name, page := range map[string]string{
		"sprint-2026-01.md": "velocity_done: 13\nend: 2026-01-20",
		"sprint-2026-02.md": "velocity_done: 10\nend: 2026-02-10",
		"sprint-2026-03.md": "velocity_done: 12\nend: 2026-02-25",
	} {
		writeFile(t, sprintPageFile(a, name), "---\n"+page+"\n---\n")
	}
	out, _ := mustRun(t, "run", "sprint", "next")
	want := "sprint-2026-04\n2026-02-26 to 2026-03-07\ncapacity: mean of last 3: 11.7 points (sprint-2026-01: 13, sprint-2026-02: 10, sprint-2026-03: 12)\n"
	if out != want {
		t.Errorf("next = %q, want %q", out, want)
	}
	out, _ = mustRun(t, "run", "sprint", "next", "--json")
	want = `{
  "label": "sprint-2026-04",
  "start": "2026-02-26",
  "end": "2026-03-07",
  "folder": ` + jsonQuote(filepath.Join(a.Clone.Root, planrepo.SprintsDir)) + `,
  "capacity": {
    "source": "mean_of_last_3",
    "points": 11.7,
    "pages": [
      {
        "label": "sprint-2026-01",
        "velocity_done": 13
      },
      {
        "label": "sprint-2026-02",
        "velocity_done": 10
      },
      {
        "label": "sprint-2026-03",
        "velocity_done": 12
      }
    ]
  }
}
`
	if out != want {
		t.Errorf("next --json = %s, want %s", out, want)
	}
}

func TestSprintRoadmapAndRemove(t *testing.T) {
	a, b, on := sprintMachines(t)
	roadmap := sprintPageFile(a, "roadmap.md")
	if out, _ := mustRun(t, "run", "sprint", "roadmap"); out != roadmap+"\n" {
		t.Errorf("roadmap = %q", out)
	}
	if text := readFile(t, roadmap); !strings.HasPrefix(text, "# Roadmap · actualizado 2026-03-01\n") {
		t.Errorf("roadmap.md = %q", text)
	}
	if code, _, errs := run("run", "sprint", "roadmap"); code != ExitFailure || !strings.Contains(errs, "sprints/roadmap.md already") {
		t.Errorf("roadmap again: %d %q", code, errs)
	}
	mustRun(t, "run", "sprint", "new")
	outside := filepath.Join(a.Dir, "sprint-2026-01.md")
	writeFile(t, outside, "x\n")
	if code, _, errs := run("run", "sprint", "remove", outside); code != ExitUsage || !strings.Contains(errs, "is no page in") {
		t.Errorf("remove of a file elsewhere: %d %q", code, errs)
	}
	for arg, name := range map[string]string{"ROADMAP": "roadmap.md", sprintPageFile(a, "sprint-2026-01.md"): "sprint-2026-01.md"} {
		if out, _ := mustRun(t, "run", "sprint", "remove", arg); !strings.HasPrefix(out, "Removed sprints/"+name+". ") {
			t.Errorf("remove %s = %q", arg, out)
		}
	}
	on(true)
	mustRun(t, "run", "sprint", "backlog")
	if left, _ := os.ReadDir(filepath.Dir(sprintPageFile(b, "x"))); len(left) != 0 {
		t.Errorf("the other machine still has %v", left)
	}
}

// TestSprintRemoveOfAChangedPage: the other machine pushes a change of the page while the command runs.
func TestSprintRemoveOfAChangedPage(t *testing.T) {
	_, b, on := sprintMachines(t)
	mustRun(t, "run", "sprint", "new")
	on(true)
	mustRun(t, "run", "sprint", "next")
	on(false)
	raced := false
	planrepo.SetAt(t, func(point, _ string) error {
		if raced || point != "committed" {
			return nil
		}
		raced = true
		on(true)
		defer on(false)
		page := sprintPageFile(b, "sprint-2026-01.md")
		writeFile(t, page, readFile(t, page)+"\nchanged\n")
		mustRun(t, "run", "sprint", "next")
		return nil
	})
	code, out, errs := run("run", "sprint", "remove", "sprint-2026-01")
	if !raced {
		t.Fatal("nobody raced")
	}
	if code != ExitFailure || out != "" || !strings.Contains(errs, "sprints/sprint-2026-01.md is back") {
		t.Errorf("code=%d out=%q err=%q", code, out, errs)
	}
}

// TestSprintPrintsPlainText: a damaged record cannot send escapes to the terminal of a teammate.
func TestSprintPrintsPlainText(t *testing.T) {
	a, _, _ := sprintMachines(t)
	file := filepath.Join(a.Clone.Root, "plans", "12-2026", "shop", "tickets", "T1.json")
	writeFile(t, file, strings.Replace(readFile(t, file), `"points"`, `"sprint": "sprint-2026-01\u0000\u001b[31mEVIL", "points"`, 1))
	for _, args := range [][]string{{"backlog"}, {"drop", "T1"}} {
		out, _ := mustRun(t, append([]string{"run", "sprint"}, args...)...)
		if !strings.Contains(out, "EVIL") || strings.ContainsAny(out, "\x00\x1b") {
			t.Errorf("%v = %q", args, out)
		}
	}
}
