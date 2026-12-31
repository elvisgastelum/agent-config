package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/items/loop"
)

// TestPlanRepoTexts runs what the texts of /continue tell a session in a connected repository, in the checkout and in a
// worktree of it.
func TestPlanRepoTexts(t *testing.T) {
	_, a, _, _ := syncMachines(t)
	t.Setenv("T3CODE_THREAD_ID", "s1")
	gitIn(t, a.Dir, "remote", "add", "origin", "git@github.com:team/app.git")
	t1, t2 := claimFixture(t)
	mustRun(t, "run", "query", "UPDATE tickets SET repo = 'github.com/team/app' WHERE id = '"+t1+"'")
	mustRun(t, "run", "query", "UPDATE tickets SET repo = 'github.com/team/api' WHERE id = '"+t2+"'")
	tree := filepath.Join(filepath.Dir(a.Dir), "tree")
	gitIn(t, a.Dir, "worktree", "add", "-q", "-b", "SHOP-1/work", tree)

	id := strings.Fields(planListIn(t, a.Dir))
	if len(id) != 1 || !strings.HasSuffix(id[0], "/demo") {
		t.Fatalf("the plans are %q", id)
	}
	mustRun(t, "run", "plan", "new", "feat", "more", "a second plan")
	for _, dir := range []string{a.Dir, tree} {
		t.Chdir(dir)
		if got := planListIn(t, a.Dir); !strings.Contains(got, id[0]) || !strings.Contains(got, "/more") {
			t.Errorf("in %s the plans are %q", dir, got)
		}
		out, _ := mustRun(t, "run", "query", "--plan", id[0], strings.ReplaceAll(loop.WaveQuery, loop.RepoPlaceholder, "github.com/team/app"))
		if !strings.Contains(out, "Title T1") || strings.Contains(out, "Title T2") {
			t.Errorf("in %s the wave query gives %q", dir, out)
		}
	}

	// In the worktree: claim, start, stop again. The claim leaves the status alone.
	if out, _ := mustRun(t, "run", "claim", t1); !strings.HasPrefix(out, "claimed ") {
		t.Errorf("claim: %q", out)
	}
	status := func(want string) {
		t.Helper()
		if out, _ := mustRun(t, "run", "query", "--plan", id[0], "SELECT status FROM tickets WHERE id = '"+t1+"'"); !strings.Contains(out, "\n"+want+"\n") {
			t.Errorf("status %q, want %s", out, want)
		}
	}
	status("todo")
	mustRun(t, "run", "query", "--plan", id[0], strings.ReplaceAll(loop.SetStatus("in_progress"), "<ID>", t1))
	status("in_progress")
	mustRun(t, "run", "query", "--plan", id[0], strings.ReplaceAll(loop.SetStatus("todo"), "<ID>", t1))
	if out, _ := mustRun(t, "run", "claim", t1, "--release"); !strings.HasPrefix(out, "released ") {
		t.Errorf("release: %q", out)
	}

	// A worker in another session records its PR, though the parent has the claim.
	mustRun(t, "run", "claim", t1)
	t.Setenv("T3CODE_THREAD_ID", "s2")
	mustRun(t, "run", "query", "--plan", id[0], "UPDATE tickets SET pr_url = 'https://github.com/team/app/pull/1' WHERE id = '"+t1+"'")

	// Removing a ticket and retiring a plan.
	mustRun(t, "run", "query", "--plan", id[0], "DELETE FROM tickets WHERE id = '"+t2+"'")
	mustRun(t, "run", "query", "--plan", id[0], "UPDATE plan SET state = 'archived'")
}

// planListIn runs the command that lists the plans, with and without --project, and returns the ids it names.
func planListIn(t *testing.T, root string) string {
	t.Helper()
	var got []string
	for _, project := range [][]string{nil, {"--project", root}} {
		code, out, errs := run(append([]string{"run", "query", "--plan", "?", "SELECT 1"}, project...)...)
		_, ids, ok := strings.Cut(errs, "; plans: ")
		if code != ExitUsage || out != "" || !ok {
			t.Fatalf("code=%d out=%q err=%q", code, out, errs)
		}
		ids, _, _ = strings.Cut(ids, "\n")
		got = append(got, ids)
	}
	if got[0] != got[1] {
		t.Errorf("without --project %q, with it %q", got[0], got[1])
	}
	return got[0]
}

// The words above are those of the text.
func TestListPlansCommand(t *testing.T) {
	if want := `agi run query --project <main checkout root> --plan "?" "SELECT 1"`; loop.ListPlans != want {
		t.Errorf("ListPlans is %s", loop.ListPlans)
	}
}
