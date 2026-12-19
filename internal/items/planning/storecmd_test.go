package planning_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/gitroot"
	cont "github.com/elvisgastelum/agent-config/internal/items/continue"
	"github.com/elvisgastelum/agent-config/internal/items/loop"
	pl "github.com/elvisgastelum/agent-config/internal/items/planning"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// TestStoreCommands runs the store commands the skills tell an agent to use against PlanSchema()
// on the running OS: sqlite3, then python3, python and py as the fallbacks (RIG-63). A tool that
// is not installed is skipped, and the log says which ones ran.
func TestStoreCommands(t *testing.T) {
	tests := []struct {
		name   string
		prog   string
		args   []string // before the store path
		python bool
	}{
		{"sqlite3", "sqlite3", nil, false},
		{"python3", "python3", []string{"-m", "sqlite3"}, true},
		{"python", "python", []string{"-m", "sqlite3"}, true},
		{"py", "py", []string{"-3", "-m", "sqlite3"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path, err := exec.LookPath(tt.prog)
			if err != nil {
				t.Skipf("%s not found: %v", tt.prog, err)
			}
			t.Logf("found %s at %s", tt.prog, path)
			if tt.python {
				// The sqlite3 command line module needs Python 3.12.
				probe := append(append([]string{}, tt.args[:len(tt.args)-2]...), "-c", "import sys; print(sys.version_info >= (3, 12))")
				out, err := exec.Command(path, probe...).CombinedOutput()
				if err != nil {
					t.Skipf("%s probe failed: %v: %s", tt.prog, err, out)
				}
				if strings.TrimSpace(string(out)) != "True" {
					t.Skipf("%s is older than 3.12: %s", tt.prog, out)
				}
			}

			dir := filepath.Join(t.TempDir(), ".plans", "12-2026")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			// Forward slashes, as the skill text says.
			store := filepath.ToSlash(filepath.Join(dir, content.PlanDB))

			// python3 -m sqlite3 runs one statement per line, so the PRAGMAs of the prefix
			// each go on a line of their own; PlanSchema has no other same-line statements.
			split := func(s string) string {
				if tt.python {
					return strings.ReplaceAll(s, "; PRAGMA", ";\nPRAGMA")
				}
				return s
			}
			run := func(stdin string) string {
				t.Helper()
				cmd := exec.Command(path, append(append([]string{}, tt.args...), store)...)
				cmd.Stdin = strings.NewReader(stdin)
				out, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("%s %v: %v\n%s", tt.prog, tt.args, err, out)
				}
				return string(out)
			}

			schema := split(pl.PlanSchema())
			run(schema)
			run(schema) // idempotent

			title := "Store command check"
			kind := pl.PlanKinds[0].Name
			run(split(content.StoreWritePrefix) + "\nINSERT INTO plan (id, title, kind, request) VALUES (1, '" + title + "', '" + kind + "', 'a request');\n")

			if out := run("SELECT title FROM plan;\n"); !strings.Contains(out, title) {
				t.Errorf("SELECT title: got %q, want it to contain %q", out, title)
			}
		})
	}
}

// TestPlanningAgiCommands runs what the planning skill tells an agent: agi plan new, then agi query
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
// through agi query: the status, session, PR and merged updates, with their trailing `;` and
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
