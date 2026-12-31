package planning_test

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/gitroot"
	cont "github.com/elvisgastelum/agent-config/internal/items/continue"
	"github.com/elvisgastelum/agent-config/internal/items/loop"
	pl "github.com/elvisgastelum/agent-config/internal/items/planning"
	"github.com/elvisgastelum/agent-config/internal/planrepotest"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// TestPlanningAgiCommands runs what the planning skill tells an agent: agi run plan new, then agi run query
// with INSERT ... RETURNING id, a SELECT, and a foreign key that holds without any PRAGMA.
func TestPlanningAgiCommands(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	ctx := context.Background()
	dir := t.TempDir()
	init := exec.Command("git", "-c", "init.defaultBranch=main", "init")
	init.Dir = dir
	if out, err := init.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	info, err := gitroot.Resolve(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := planstore.NewPlan(ctx, info, planstore.NewOptions{
		Kind: pl.PlanKinds[0].Name, Name: "store-check", Request: "a request", Tracker: "store", Now: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	p, err := planstore.Resolve(dir, "store-check")
	if err != nil {
		t.Fatal(err)
	}
	query := func(sql string) planstore.Result {
		t.Helper()
		res, err := planstore.Query(ctx, p, sql, planstore.Options{})
		if err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return res
	}
	returnedID := func(res planstore.Result) string {
		t.Helper()
		if len(res.Rows) != 1 || len(res.Rows[0]) != 1 {
			t.Fatalf("rows = %v, want one id", res.Rows)
		}
		id, ok := res.Rows[0][0].(string)
		if !ok || id == "" {
			t.Fatalf("id = %v, want a non-empty string", res.Rows[0][0])
		}
		return id
	}

	epic := returnedID(query("INSERT INTO epics (title, goal, done_when, position) VALUES ('E', 'g', 'd', 1) RETURNING id"))
	ticket := returnedID(query("INSERT INTO tickets (epic_id, title, outcome, done_when, size, touches) VALUES ('" +
		epic + "', 'T', 'o', 'd', 'P2', 'src') RETURNING id"))

	res := query("SELECT id, epic_id FROM tickets")
	if len(res.Rows) != 1 || res.Rows[0][0] != ticket || res.Rows[0][1] != epic {
		t.Errorf("tickets = %v, want %s in epic %s", res.Rows, ticket, epic)
	}

	if _, err := planstore.Query(ctx, p, "INSERT INTO blocks (blocker, blocked) VALUES ('"+ticket+"', 'MISSING')", planstore.Options{}); err == nil {
		t.Error("a block naming a missing ticket was accepted")
	}
}

// TestLoopAgiCommands runs the plan writes the continue, brief and loop text tell an agent to make
// through agi run query: the status, session, PR and merged updates, with their trailing `;` and
// datetime('now'), and the epic PR query that /continue runs.
func TestLoopAgiCommands(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	ctx := context.Background()
	dir := t.TempDir()
	init := exec.Command("git", "-c", "init.defaultBranch=main", "init")
	init.Dir = dir
	if out, err := init.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	info, err := gitroot.Resolve(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := planstore.NewPlan(ctx, info, planstore.NewOptions{
		Kind: pl.PlanKinds[0].Name, Name: "loop-check", Request: "a request", Tracker: "store", Now: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	p, err := planstore.Resolve(dir, "loop-check")
	if err != nil {
		t.Fatal(err)
	}
	query := func(sql string) planstore.Result {
		t.Helper()
		res, err := planstore.Query(ctx, p, sql, planstore.Options{})
		if err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return res
	}
	returnedID := func(res planstore.Result) string {
		t.Helper()
		if len(res.Rows) != 1 || len(res.Rows[0]) != 1 {
			t.Fatalf("rows = %v, want one id", res.Rows)
		}
		id, ok := res.Rows[0][0].(string)
		if !ok || id == "" {
			t.Fatalf("id = %v, want a non-empty string", res.Rows[0][0])
		}
		return id
	}

	epic := returnedID(query("INSERT INTO epics (title, goal, done_when, position) VALUES ('E', 'g', 'd', 1) RETURNING id"))
	ticket := returnedID(query("INSERT INTO tickets (epic_id, title, outcome, done_when, size, touches) VALUES ('" +
		epic + "', 'T', 'o', 'd', 'P2', 'src') RETURNING id"))
	const session = "session-1"
	fill := func(s string) string {
		s = strings.ReplaceAll(s, "<ID>", ticket)
		s = strings.ReplaceAll(s, "<epic id>", epic)
		return strings.ReplaceAll(s, "<session id>", session)
	}
	status := func() any {
		t.Helper()
		res := query("SELECT status FROM tickets WHERE id = '" + ticket + "'")
		if len(res.Rows) != 1 {
			t.Fatalf("status rows = %v", res.Rows)
		}
		return res.Rows[0][0]
	}

	query(fill(loop.SetStatus("in_progress")))
	if got := status(); got != "in_progress" {
		t.Errorf("status = %v, want in_progress", got)
	}
	query(fill(loop.StartSession))
	query("UPDATE tickets SET pr_url = 'https://example.test/pr/1' WHERE id = '" + ticket + "';")
	query(fill("UPDATE ticket_sessions SET ended_at = datetime('now') WHERE ticket_id = '<ID>' AND session_id = '<session id>';"))
	if res := query("SELECT ended_at FROM ticket_sessions WHERE ticket_id = '" + ticket + "'"); len(res.Rows) != 1 || res.Rows[0][0] == nil {
		t.Errorf("ticket_sessions = %v, want one ended row", res.Rows)
	}
	query(fill(loop.SetStatus("done")))
	if got := status(); got != "done" {
		t.Errorf("status = %v, want done", got)
	}

	query(fill("UPDATE epics SET pr_url = 'https://example.test/pr/2' WHERE id = '<epic id>';"))
	if res := query(cont.EpicPRQuery()); len(res.Rows) != 1 || res.Rows[0][0] != epic {
		t.Errorf("EpicPRQuery = %v, want epic %s", res.Rows, epic)
	}
	query(fill(loop.SetEpicMerged()))
	if res := query(cont.EpicPRQuery()); len(res.Rows) != 0 {
		t.Errorf("EpicPRQuery after merge = %v, want no row", res.Rows)
	}
}

// TestQueriesByRepo runs the queries of the texts, as they are written there, on plans with tickets of two repos. The
// tickets come in the order they were made, which in a plan of an older agi is that of the ids.
func TestQueriesByRepo(t *testing.T) {
	t.Run("old ids", func(t *testing.T) { queriesByRepo(t, false) })
	t.Run("readable ids", func(t *testing.T) { queriesByRepo(t, true) })
}

func queriesByRepo(t *testing.T, readable bool) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	init := exec.Command("git", "init", "-q")
	init.Dir = dir
	if out, err := init.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	info, err := gitroot.Resolve(dir)
	if err != nil {
		t.Fatal(err)
	}
	const app, api = "github.com/team/app", "github.com/team/api"
	// plan makes a plan and returns what runs a query on it: the first of the columns that name a ticket, with the wave.
	plan := func(name string, rows ...string) func(sql, repo string) string {
		t.Helper()
		rep, err := planstore.NewPlan(t.Context(), info, planstore.NewOptions{Kind: "epic", Name: name, Request: "r", Tracker: "store", Now: time.Now()})
		if err != nil {
			t.Fatal(err)
		}
		if !readable {
			planrepotest.OldIDs(t, rep.Plan)
		}
		p, err := planstore.Resolve(dir, name)
		if err != nil {
			t.Fatal(err)
		}
		query := func(sql string) planstore.Result {
			t.Helper()
			res, err := planstore.Query(t.Context(), p, sql, planstore.Options{})
			if err != nil {
				t.Fatalf("%s: %v", sql, err)
			}
			return res
		}
		var made, names []string // pairs for a Replacer: the name of a ticket here and its id, and the other way round
		if readable {
			slices.Sort(rows[:len(rows)-1])
		}
		for _, sql := range rows {
			if m := regexp.MustCompile(`^INSERT INTO tickets \(id, (.*) VALUES \('(\w+)', `).FindStringSubmatch(sql); readable && m != nil {
				id := query("INSERT INTO tickets (" + m[1] + " VALUES (" + sql[len(m[0]):] + " RETURNING id").Rows[0][0].(string)
				made, names = append(made, m[2], id), append(names, id, m[2])
				continue
			}
			query(strings.NewReplacer(made...).Replace(sql))
		}
		return func(sql, repo string) string {
			t.Helper()
			res := query(strings.ReplaceAll(sql, loop.RepoPlaceholder, repo))
			var out []string
			for _, row := range res.Rows {
				if res.Columns[0] == "wave" {
					out = append(out, fmt.Sprintf("%v:%v", row[0], row[1]))
				} else {
					out = append(out, fmt.Sprint(row[0]))
				}
			}
			return strings.NewReplacer(names...).Replace(strings.Join(out, " "))
		}
	}
	ticket := func(id, repo, status, pr string) string {
		if repo != "NULL" {
			repo = "'" + repo + "'"
		}
		if pr != "NULL" {
			pr = "'" + pr + "'"
		}
		return fmt.Sprintf("INSERT INTO tickets (id, title, outcome, done_when, size, touches, status, repo, pr_url) VALUES ('%s', 't', 'o', 'd', 'P1', 'x', '%s', %s, %s)", id, status, repo, pr)
	}
	check := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}

	two := plan("two-repos",
		ticket("app1", app, "todo", "NULL"), ticket("app2", app, "todo", "NULL"), ticket("app3", app, "todo", "NULL"),
		ticket("api1", api, "todo", "NULL"), ticket("any1", "NULL", "todo", "NULL"),
		ticket("app4", app, "in_progress", "https://github.com/team/app/pull/1"), ticket("api2", api, "in_progress", "https://github.com/team/api/pull/1"),
		ticket("any2", "NULL", "in_progress", "https://github.com/team/api/pull/2"), ticket("app5", app, "in_progress", "NULL"),
		"INSERT INTO blocks (blocker, blocked) VALUES ('api1', 'app2'), ('app2', 'app3')")
	// app2 waits for a ticket of the other repo, so it is not in wave 1.
	check("waves of app", two(loop.WaveQuery, app), "1:any1 1:app1 2:app2 3:app3")
	check("waves of api", two(loop.WaveQuery, api), "1:any1 1:api1")
	check("waves without an origin", two(loop.WaveQuery, ""), "1:any1")
	check("in progress in app", two(loop.InProgressQuery, app), "any2 app4 app5")
	check("in progress in api", two(loop.InProgressQuery, api), "any2 api2")
	check("PRs of app", two(loop.MergedQuery+" ORDER BY t.created_at, t.id", app), "any2 app4")
	check("PRs of api", two(loop.MergedQuery+" ORDER BY t.created_at, t.id", api), "any2 api2")

	// A plan that names no repo gives the rows that it gave before the queries knew repos.
	solo := plan("solo",
		strings.Replace(strings.Replace(ticket("s1", "NULL", "todo", "NULL"), ", repo", "", 1), ", NULL, NULL", ", NULL", 1),
		strings.Replace(strings.Replace(ticket("s2", "NULL", "todo", "NULL"), ", repo", "", 1), ", NULL, NULL", ", NULL", 1),
		strings.Replace(strings.Replace(ticket("s3", "NULL", "in_progress", "https://example.test/1"), ", repo", "", 1), ", NULL, 'h", ", 'h", 1),
		"INSERT INTO blocks (blocker, blocked) VALUES ('s1', 's2')")
	const filter = " AND (t.repo = '<repo>' OR t.repo IS NULL)"
	for _, sql := range []string{loop.WaveQuery, loop.InProgressQuery, loop.MergedQuery} {
		before := strings.Replace(sql, filter, "", 1)
		if before == sql {
			t.Fatalf("no filter in %s", sql)
		}
		want := solo(before, "")
		if want == "" {
			t.Errorf("no rows for %s", sql)
		}
		for _, repo := range []string{app, ""} {
			check(sql, solo(sql, repo), want)
		}
	}
}
