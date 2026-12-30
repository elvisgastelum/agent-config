package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepotest"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// oldPlan makes a plan in .plans of the code repo with progress, a session, a changed record, a deleted one, a body
// and an event that only the engine has.
func oldPlan(t *testing.T, code *planrepotest.Code, id string) string {
	t.Helper()
	dir := filepath.Join(code.Dir, ".plans", filepath.FromSlash(id))
	planrepotest.WriteText(t, filepath.Join(dir, "plan.json"), `{
  "created_at": "2026-11-02 10:00:00",
  "kind": "feat",
  "outcome": null,
  "request": "sell shoes",
  "state": "archived",
  "status": "written",
  "title": "Shoes",
  "tracker": "store"
}
`, 0o644)
	p, err := planstore.Resolve(code.Dir, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		"INSERT INTO epics (id, title, goal, done_when, position) VALUES ('E1', 'Shop', 'sell', 'sold', 1)",
		"INSERT INTO tickets (id, epic_id, kind, title, outcome, done_when, size, touches) VALUES ('T1', 'E1', 'story', 'Cart', 'a cart', 'it works', 'P1', 'cart.go'), ('T2', 'E1', 'story', 'Gone', 'x', 'y', 'P1', 'z')",
		"INSERT INTO decisions (topic, question, answer, decided_by) VALUES ('shop', 'Which?', 'This', 'user')",
		"UPDATE tickets SET status = 'in_progress' WHERE id = 'T1'",
		"UPDATE tickets SET title = 'Big cart', body = 'The *cart*.' WHERE id = 'T1'",
		"DELETE FROM tickets WHERE id = 'T2'",
		"INSERT INTO ticket_sessions (ticket_id, session_id, started_at, last_seen_at) VALUES ('T1', 'S1', '2026-11-02', '2026-11-03')",
		"UPDATE tickets SET status = 'done' WHERE id = 'T1'",
	} {
		if _, err := planstore.Query(t.Context(), p, sql, planstore.Options{}); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	events, err := filepath.Glob(filepath.Join(dir, "progress", "events", "*.json"))
	if err != nil || len(events) < 3 {
		t.Fatalf("events: %v, %v", events, err)
	}
	slices.Sort(events)
	if err := os.Remove(events[len(events)-1]); err != nil { // another worktree has it: here only the engine does
		t.Fatal(err)
	}
	return dir
}

// planState is everything that an export of the plan holds, without empty values: the optional columns are only in
// some exports.
func planState(t *testing.T, p planstore.Plan) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "state.sqlite")
	if _, err := planstore.ExportPlan(t.Context(), p, file); err != nil {
		t.Fatal(err)
	}
	db, err := planstore.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var all []string
	for _, table := range planstore.KnownTables() {
		rows, err := db.Query("SELECT * FROM " + table)
		if err != nil {
			continue // a design table that the plan does not have
		}
		cols, err := rows.Columns()
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			vals, ptrs := make([]any, len(cols)), make([]any, len(cols))
			for i := range vals {
				ptrs[i] = &vals[i]
			}
			if err := rows.Scan(ptrs...); err != nil {
				t.Fatal(err)
			}
			row := map[string]string{}
			for i, c := range cols {
				if vals[i] != nil {
					row[c] = fmt.Sprintf("%s", vals[i])
				}
			}
			all = append(all, table+" "+fmt.Sprint(row))
		}
		if err := rows.Close(); err != nil {
			t.Fatal(err)
		}
	}
	slices.Sort(all)
	return strings.Join(all, "\n")
}

func TestPlanMove(t *testing.T) {
	r, a, b, on := syncMachines(t)
	dir := oldPlan(t, a, "11-2026/shoes")
	planrepotest.WriteText(t, filepath.Join(dir, "notes.txt"), "mine", 0o644)
	source, err := planstore.Resolve(a.Dir, "shoes")
	if err != nil {
		t.Fatal(err)
	}
	state := planState(t, source)
	for _, part := range []string{"archived", "Big cart", "The *cart*.", "done", "S1", "This"} {
		if !strings.Contains(state, part) {
			t.Fatalf("%s is not in the state of the source:\n%s", part, state)
		}
	}
	code, home := treeState(t, a.Dir), treeState(t, r.A.Home)
	remote := func() string { return r.A.Git("--git-dir="+r.Remote, "rev-parse", "main") }
	before := remote()

	out, errs := mustRun(t, "run", "plan", "move", "--dry-run")
	planrepotest.Contains(t, out, "would copy 11-2026/shoes: 4 records and ", "dry run: nothing was changed")
	planrepotest.Contains(t, errs, "not copied: notes.txt")
	if !reflect.DeepEqual(code, treeState(t, a.Dir)) || !reflect.DeepEqual(home, treeState(t, r.A.Home)) || remote() != before {
		t.Error("the dry run changed something")
	}

	out, _ = mustRun(t, "run", "plan", "move")
	planrepotest.Contains(t, out, "copied 11-2026/shoes: 4 records and ", ".plans of this repository was not changed")
	after := remote()
	if after == before {
		t.Error("the plan was not pushed")
	}
	out, _ = mustRun(t, "run", "plan", "move")
	planrepotest.Contains(t, out, "already there 11-2026/shoes: the plan repo has every file of it\n")
	if remote() != after || !reflect.DeepEqual(code, treeState(t, a.Dir)) {
		t.Error("the second run changed something, or .plans was changed")
	}

	// The other machine has the same state, and works on.
	on(r.B, b)
	mustRun(t, "status")
	store, err := planstore.OpenStore(t.Context(), b.DataDir, b.Dir)
	if err != nil {
		t.Fatal(err)
	}
	target, _, err := store.Find(t.Context(), "shoes")
	if err != nil {
		t.Fatal(err)
	}
	if got := planState(t, target); got != state {
		t.Errorf("the state differs:\n%s\nwant\n%s", got, state)
	}
	mustRun(t, "run", "query", "--plan", "shoes", "UPDATE tickets SET title = 'Huge cart' WHERE id = 'T1'")

	on(r.A, a)
	out, _ = mustRun(t, "run", "plan", "move")
	planrepotest.Contains(t, out, "already there 11-2026/shoes", "1 more are only in the plan repo")
	if _, err := planstore.Query(t.Context(), source, "UPDATE tickets SET title = 'Small cart' WHERE id = 'T1'", planstore.Options{}); err != nil {
		t.Fatal(err)
	}
	exit, out, errs := run("run", "plan", "move")
	if exit != ExitFailure {
		t.Errorf("exit code %d", exit)
	}
	planrepotest.Contains(t, out, "not copied 11-2026/shoes", "does not write over it", "not the same there: tickets/T1.json;")
	planrepotest.Contains(t, errs, "1 plan is not in the plan repo as in .plans")
	if out, _ := mustRun(t, "run", "query", "--plan", "shoes", "SELECT title FROM tickets"); !strings.Contains(out, "Huge cart") {
		t.Errorf("the plan repo has %s", out)
	}
}

// TestPlanMoveSecret: one secret stops the whole move, and is not shown.
func TestPlanMoveSecret(t *testing.T) {
	r, a, _, _ := syncMachines(t)
	oldPlan(t, a, "11-2026/clean")
	secret := "ghp_" + strings.Repeat("a1B2", 9)
	planrepotest.WriteText(t, filepath.Join(oldPlan(t, a, "11-2026/shoes"), "tickets", "T1.md"), "use "+secret+"\n", 0o644)
	before := r.A.Git("--git-dir="+r.Remote, "rev-parse", "main")
	for _, args := range [][]string{{"run", "plan", "move", "--dry-run"}, {"run", "plan", "move"}} {
		code, out, errs := run(args...)
		if code != ExitFailure || strings.Contains(out+errs, secret) {
			t.Errorf("%v: code %d\n%s%s", args, code, out, errs)
		}
		planrepotest.Contains(t, out, "not copied 11-2026/shoes: it holds what looks like a secret", "not copied 11-2026/clean")
		planrepotest.Contains(t, errs, "nothing was moved", "plans/11-2026/shoes/tickets/T1.md")
	}
	if left := planFolders(t, a); len(left) > 0 || r.A.Git("--git-dir="+r.Remote, "rev-parse", "main") != before {
		t.Errorf("something was moved: %v", left)
	}
	mustRun(t, "run", "plan", "move", "--plan", "clean")
	if left := planFolders(t, a); len(left) != 1 {
		t.Errorf("moved: %v", left)
	}
}

func planFolders(t *testing.T, code *planrepotest.Code) []string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(code.Clone.Plans, "*", "*", "plan.json"))
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// TestPlanMoveLeavesOut: what cannot be moved, or is only on this machine, is named and does not stop the others.
func TestPlanMoveLeavesOut(t *testing.T) {
	r, a, _, _ := syncMachines(t)
	planrepotest.WriteText(t, filepath.Join(a.Dir, ".git", "info", "exclude"), ".plans/11-2026/private/\n", 0o644)
	oldPlan(t, a, "11-2026/good")
	oldPlan(t, a, "11-2026/private")
	planrepotest.WriteText(t, filepath.Join(oldPlan(t, a, "11-2026/broken"), "tickets", "T1.json"), "{", 0o644)
	planrepotest.WriteText(t, filepath.Join(oldPlan(t, a, "11-2026/conflict"), "tickets", "T1.md"), "<<<<<<< a\nx\n=======\ny\n>>>>>>> b\n", 0o644)
	planrepotest.WriteText(t, filepath.Join(oldPlan(t, a, "11-2026/claimed"), "progress", "events", "20261102100000aaaa.json"), `{"table":"claims","key":{"claim_id":"20261102100000aaaa","ticket_id":"T1"},"field":"*","value":{},"time":"2026-11-02T10:00:00.000Z"}`, 0o644)
	planrepotest.WriteText(t, filepath.Join(a.Dir, ".plans", "11-2026", "sqlite", "plan.sqlite"), "old", 0o600)

	code, out, errs := run("run", "plan", "move")
	if code != ExitFailure {
		t.Errorf("exit code %d", code)
	}
	planrepotest.Contains(t, out, "\ncopied 11-2026/good", "left out 11-2026/private: git ignores it here", "left out 11-2026/sqlite: it is only a SQLite file",
		"not copied 11-2026/broken: ", "not copied 11-2026/conflict: tickets/T1.md cannot be shared", "not copied 11-2026/claimed: ")
	planrepotest.Contains(t, errs, "3 plans are not in the plan repo")
	if got := planFolders(t, a); len(got) != 1 {
		t.Errorf("moved: %v", got)
	}
	out, _ = mustRun(t, "run", "plan", "move", "--plan", "private")
	planrepotest.Contains(t, out, "copied 11-2026/private")
	if code, out, _ := run("run", "plan", "move", "--plan", "sqlite"); code != ExitFailure || !strings.Contains(out, "agi run plan import --plan 11-2026/sqlite") {
		t.Errorf("sqlite: code %d %s", code, out)
	}
	if code, _, errs := run("run", "plan", "move", "--plan", "nothing"); code != ExitUsage || !strings.Contains(errs, `no plan "nothing"`) {
		t.Errorf("unknown: code %d %s", code, errs)
	}
	if out := r.A.Git("--git-dir="+r.Remote, "ls-tree", "-r", "--name-only", "main"); strings.Contains(out, "broken") || strings.Contains(out, "claimed") {
		t.Errorf("the remote has %s", out)
	}
}

// TestPlanMoveNeedsAPlanRepo: without one there is no place to move to.
func TestPlanMoveNeedsAPlanRepo(t *testing.T) {
	r, a, _, _ := syncMachines(t)
	t.Chdir(r.A.CodeRepo("alone"))
	if code, _, errs := run("run", "plan", "move"); code != ExitUsage || !strings.Contains(errs, "is not connected to a plan repo") {
		t.Errorf("code %d: %s", code, errs)
	}
	t.Chdir(a.Dir)
	if out, _ := mustRun(t, "run", "plan", "move"); out != "no plans under .plans\n" {
		t.Errorf("no plans: %s", out)
	}
}

// TestPlanMoveLineEnds: a checkout with the line ends of Windows moves what git has.
func TestPlanMoveLineEnds(t *testing.T) {
	r, a, _, _ := syncMachines(t)
	body := filepath.Join(oldPlan(t, a, "11-2026/shoes"), "tickets", "T1.md")
	planrepotest.WriteText(t, body, "one\ntwo\n", 0o644)
	r.A.Git("-C", a.Dir, "add", ".plans")
	r.A.Git("-C", a.Dir, "commit", "-q", "-m", "a plan")
	planrepotest.WriteText(t, body, "one\r\ntwo\r\n", 0o644)
	record := filepath.Join(filepath.Dir(body), "T1.json")
	planrepotest.WriteText(t, record, strings.ReplaceAll(planrepotest.ReadText(t, record), "\n", "\r\n"), 0o644)
	for _, want := range []string{"copied 11-2026/shoes", "already there 11-2026/shoes"} {
		out, _ := mustRun(t, "run", "plan", "move")
		planrepotest.Contains(t, out, want)
	}
	for _, name := range []string{"T1.md", "T1.json"} {
		if text := r.A.Git("--git-dir="+r.Remote, "show", "main:plans/11-2026/shoes/tickets/"+name); strings.Contains(text, "\r") {
			t.Errorf("%s has the line ends of Windows: %q", name, text)
		}
	}
	if text := planrepotest.ReadText(t, body); text != "one\r\ntwo\r\n" {
		t.Errorf("the source was changed: %q", text)
	}
}
