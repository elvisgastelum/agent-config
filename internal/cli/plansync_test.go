package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planrepotest"
)

// syncMachines gives two machines with a code repo that is connected to one plan repo.
func syncMachines(t *testing.T) (r *planrepotest.Repo, a, b *planrepotest.Code, on func(c *planrepotest.Clone, code *planrepotest.Code)) {
	t.Setenv("CLAUDECODE", "")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	r = planrepotest.Prepared(t, "connected", func(r *planrepotest.Repo) {
		r.A.Connect(r)
		r.B.Connect(r)
	})
	a, b = r.A.Connect(r), r.B.Connect(r)
	on = func(c *planrepotest.Clone, code *planrepotest.Code) {
		t.Helper()
		c.Use()
		t.Chdir(code.Dir)
	}
	for _, m := range []struct {
		c    *planrepotest.Clone
		code *planrepotest.Code
	}{{r.B, b}, {r.A, a}} {
		on(m.c, m.code)
		saveInstalls(t, "", "planning")
	}
	return r, a, b, on
}

func mustRun(t *testing.T, args ...string) (out, errs string) {
	t.Helper()
	code, out, errs := run(args...)
	if code != ExitOK {
		t.Fatalf("%v: code=%d err=%q", args, code, errs)
	}
	var kept []string
	for _, line := range strings.SplitAfter(errs, "\n") {
		if !strings.Contains(line, "has no release version") { // true of every test build
			kept = append(kept, line)
		}
	}
	return out, strings.Join(kept, "")
}

// TestCommandsSyncThePlanRepo: plain commands on two machines share their changes.
func TestCommandsSyncThePlanRepo(t *testing.T) {
	r, a, b, on := syncMachines(t)
	mustRun(t, "run", "plan", "new", "feat", "demo", "build it")
	mustRun(t, "run", "query", "UPDATE plan SET title = 'From ana'")
	on(r.B, b)
	if out, errs := mustRun(t, "run", "query", "SELECT title FROM plan"); !strings.Contains(out, "From ana") || errs != "" {
		t.Errorf("out=%q err=%q", out, errs)
	}
	mustRun(t, "run", "query", "UPDATE plan SET outcome = 'From ben'")
	on(r.A, a)
	mustRun(t, "status") // any command brings it in
	if out := r.A.Git("-C", a.Clone.Root, "rev-parse", "HEAD"); out != r.A.Git("--git-dir="+r.Remote, "rev-parse", "main") {
		t.Error("status did not sync")
	}

	// Offline: a warning, and the same output and exit code. The change arrives later.
	if err := os.Rename(r.Remote, r.Remote+".away"); err != nil {
		t.Fatal(err)
	}
	out, errs := mustRun(t, "run", "query", "--json", "UPDATE plan SET title = 'Offline'")
	if out != "{\n  \"changes\": 1\n}\n" || strings.Count(errs, "warning: agi could not reach the plan repo git.example.com/team/plans") != 1 || strings.Count(errs, "\n") != 1 {
		t.Errorf("offline: out=%q err=%q", out, errs)
	}
	head := r.A.Git("-C", a.Clone.Root, "rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(a.Clone.Root, "sprints"), nil, 0o644); err != nil { // would be named by a sync
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"run", "hook", "planning-guard"}, {"run", "statusline"}, {"--help"}, {"help"}, {"--version"}, {"run"}, {"unknown"}, {}, {"install", "--dry-run", "planning"},
	} {
		withStdin(t, "{}")
		if _, _, errs := run(args...); strings.Contains(errs, "plan repo") {
			t.Errorf("%v synced: %s", args, errs)
		}
	}
	if err := os.Remove(filepath.Join(a.Clone.Root, "sprints")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(r.Remote+".away", r.Remote); err != nil {
		t.Fatal(err)
	}
	t.Chdir(r.A.Home) // the folder that counts is the one the command works on
	mustRun(t, "run", "query", "--project", a.Dir, "SELECT 1")
	if now := r.A.Git("--git-dir="+r.Remote, "rev-parse", "main"); now != head {
		t.Errorf("the remote has %s, want %s", now, head)
	}
	on(r.B, b)
	if out, _ := mustRun(t, "run", "query", "SELECT title, outcome FROM plan"); !strings.Contains(out, "Offline") || !strings.Contains(out, "From ben") {
		t.Errorf("out = %s", out)
	}
	// A command that fails still pushes what waits.
	body := filepath.Join(filepath.Dir(globOne(t, filepath.Join(b.Clone.Plans, "*", "demo", "plan.json"))), "plan.md")
	if err := os.WriteFile(body, []byte("# Text\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := run("run", "query", "SELECT nothing FROM nowhere"); code == ExitOK {
		t.Fatal("the query worked")
	}
	on(r.A, a)
	if out, _ := mustRun(t, "run", "query", "SELECT body FROM plan"); !strings.Contains(out, "# Text") {
		t.Errorf("out = %s", out)
	}
}

func globOne(t *testing.T, pattern string) string {
	t.Helper()
	found, err := filepath.Glob(pattern)
	if err != nil || len(found) != 1 {
		t.Fatalf("%s: %v, %v", pattern, found, err)
	}
	return found[0]
}

// TestPlanningNeverPushes: under the planning guard agi run query commits and fetches, and does not push.
func TestPlanningNeverPushes(t *testing.T) {
	r, a, b, on := syncMachines(t)
	mustRun(t, "run", "plan", "new", "feat", "demo", "build it")
	remote := func() string { return r.A.Git("--git-dir="+r.Remote, "rev-parse", "main") }
	transcript := filepath.Join(r.A.Home, ".claude", "projects", "-code", "S1.jsonl")
	write := func(name string) {
		t.Helper()
		line := `{"type":"user","message":{"role":"user","content":"<command-name>/` + name + `</command-name>"}}` + "\n"
		if err := os.MkdirAll(filepath.Dir(transcript), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(transcript, []byte(line), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("planning")
	t.Setenv("CLAUDECODE", "1")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "S1")
	on(r.B, b)
	t.Setenv("CLAUDECODE", "")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "")
	mustRun(t, "run", "query", "UPDATE plan SET outcome = 'From ben'")
	on(r.A, a)
	t.Setenv("CLAUDECODE", "1")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "S1")
	was := remote()
	if _, errs := mustRun(t, "run", "query", "UPDATE plan SET title = 'Planned'"); errs != "" {
		t.Errorf("err = %q", errs)
	}
	if out, _ := mustRun(t, "run", "query", "SELECT title, outcome FROM plan"); !strings.Contains(out, "Planned") || !strings.Contains(out, "From ben") {
		t.Errorf("out = %s", out)
	}
	if remote() != was {
		t.Fatal("a planning run pushed")
	}
	if out := r.A.Git("-C", a.Clone.Root, "status", "--porcelain"); out != "" {
		t.Errorf("not committed: %s", out)
	}
	// Without the transcript nobody can tell, so nothing leaves and the user hears why.
	if err := os.Remove(transcript); err != nil {
		t.Fatal(err)
	}
	if _, errs := mustRun(t, "run", "query", "SELECT 1"); !strings.Contains(errs, "cannot find the transcript") || remote() != was {
		t.Errorf("err = %q", errs)
	}
	write("continue")
	if _, errs := mustRun(t, "run", "query", "SELECT 1"); errs != "" || remote() == was {
		t.Errorf("after planning nothing was pushed: %q", errs)
	}
}

// TestConnected: a repository without a plan repo, or without a clone of it, starts no git.
func TestConnected(t *testing.T) {
	r, a, _, _ := syncMachines(t)
	data := paths.FromOS().DataDir()
	sub := filepath.Join(a.Dir, "some", "folder")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if c := planrepo.Connected(data, sub); c == nil || c.Root != a.Clone.Root {
		t.Errorf("in a folder of the repository: %+v", c)
	}
	t.Setenv("PATH", t.TempDir())
	for name, dir := range map[string]string{"not connected": r.A.Dir, "no repository": t.TempDir()} {
		if c := planrepo.Connected(data, dir); c != nil {
			t.Errorf("%s: %+v", name, c)
		}
	}
	if c := planrepo.Connected(t.TempDir(), a.Dir); c != nil {
		t.Errorf("no clone: %+v", c)
	}
}

func TestSyncLimit(t *testing.T) {
	for setting, want := range map[string]string{"": "15s", "40": "40s", "0": "15s", "x": "15s", "601": "15s"} {
		got, err := syncLimit(setting)
		if got.String() != want || (err != nil) != (want == "15s" && setting != "") {
			t.Errorf("%q: %v, %v", setting, got, err)
		}
	}
}

// TestRemovingThroughAgi: every way that docs/plan-repo.md names to remove something reaches the other machine,
// and stays so.
func TestRemovingThroughAgi(t *testing.T) {
	r, a, b, on := syncMachines(t)
	mustRun(t, "run", "plan", "new", "feat", "demo", "build it")
	addRecord(t, "INSERT INTO facts (topic, fact, source) VALUES ('x', 'x', 'x')")
	addRecord(t, "INSERT INTO decisions (topic, question, answer, why, decided_by) VALUES ('x', 'x', 'x', 'x', 'user')")
	addRecord(t, "INSERT INTO findings (kind, lens, detail, why) VALUES ('gap', 'x', 'x', 'x')")
	e1 := addRecord(t, "INSERT INTO epics (title, goal, done_when, position, body) VALUES ('x', 'x', 'x', 1, 'epic text')")
	e2 := addRecord(t, "INSERT INTO epics (title, goal, done_when, position) VALUES ('x', 'x', 'x', 2)")
	t1 := addRecord(t, "INSERT INTO tickets (epic_id, title, outcome, done_when, size, touches, body) VALUES ('"+e1+"', 'x', 'x', 'x', 'P1', 'x', 'ticket text')")
	t2 := addRecord(t, "INSERT INTO tickets (epic_id, title, outcome, done_when, size, touches, body) VALUES ('"+e1+"', 'x', 'x', 'x', 'P1', 'x', 'more text')")
	mustRun(t, "run", "query", "INSERT INTO blocks (blocker, blocked) VALUES ('"+t1+"', '"+t2+"')")
	mustRun(t, "run", "query", "UPDATE plan SET body = 'plan text'")
	ids := strings.NewReplacer("E1", e1, "E2", e2, "T1", t1, "T2", t2)
	for _, c := range []struct{ remove, look, before, after string }{
		{"DELETE FROM blocks WHERE blocker = 'T1' AND blocked = 'T2'", "SELECT count(*) AS n FROM blocks", "1", "0"},
		{"DELETE FROM tickets WHERE id = 'T1'", "SELECT count(*) AS n FROM tickets WHERE id = 'T1'", "1", "0"},
		{"DELETE FROM epics WHERE id = 'E2'", "SELECT count(*) AS n FROM epics WHERE id = 'E2'", "1", "0"},
		{"DELETE FROM facts", "SELECT count(*) AS n FROM facts", "1", "0"},
		{"DELETE FROM decisions", "SELECT count(*) AS n FROM decisions", "1", "0"},
		{"DELETE FROM findings", "SELECT count(*) AS n FROM findings", "1", "0"},
		{"UPDATE tickets SET body = NULL WHERE id = 'T2'", "SELECT count(body) AS n FROM tickets WHERE id = 'T2'", "1", "0"},
		{"UPDATE epics SET body = NULL WHERE id = 'E1'", "SELECT count(body) AS n FROM epics WHERE id = 'E1'", "1", "0"},
		{"UPDATE plan SET body = NULL", "SELECT count(body) AS n FROM plan", "1", "0"},
		{"UPDATE plan SET state = 'archived'", "SELECT state AS n FROM plan", "active", "archived"},
		{"UPDATE plan SET state = 'cancelled'", "SELECT state AS n FROM plan", "archived", "cancelled"},
	} {
		c.remove, c.look = ids.Replace(c.remove), ids.Replace(c.look)
		seen := func(want string) {
			t.Helper()
			out, errs := mustRun(t, "run", "query", "--plan", "demo", "--json", c.look)
			if !strings.Contains(out, `"n": `+want) && !strings.Contains(out, `"n": "`+want+`"`) || errs != "" {
				t.Errorf("%s: %s, want %s, err=%q", c.remove, out, want, errs)
			}
		}
		on(r.B, b)
		seen(c.before)
		on(r.A, a)
		if _, errs := mustRun(t, "run", "query", "--plan", "demo", c.remove); errs != "" {
			t.Errorf("%s: %s", c.remove, errs)
		}
		for range 2 {
			on(r.B, b)
			seen(c.after)
			on(r.A, a)
			seen(c.after)
		}
	}
}

// TestWarningAboutFilesDeletedByHand: the command that the warning names does what the person wanted.
func TestWarningAboutFilesDeletedByHand(t *testing.T) {
	r, a, b, on := syncMachines(t)
	mustRun(t, "run", "plan", "new", "feat", "demo", "build it")
	epic := addRecord(t, "INSERT INTO epics (title, goal, done_when, position) VALUES ('x', 'x', 'x', 1)")
	id := addRecord(t, "INSERT INTO tickets (epic_id, title, outcome, done_when, size, touches, body) VALUES ('"+epic+"', 'x', 'x', 'x', 'P1', 'x', 'text')")
	files, _ := filepath.Glob(filepath.Join(a.Clone.Root, "plans", "*", "demo", "tickets", id+".*"))
	if len(files) != 2 {
		t.Fatalf("the ticket has the files %q", files)
	}
	for _, file := range files {
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
	}
	count := func(want string) {
		t.Helper()
		if out, errs := mustRun(t, "run", "query", "--plan", "demo", "--json", "SELECT count(body) AS n FROM tickets"); !strings.Contains(out, `"n": `+want) || errs != "" {
			t.Errorf("out=%s err=%q", out, errs)
		}
	}
	_, errs := mustRun(t, "run", "query", "SELECT id FROM tickets")
	named := regexp.MustCompile(`agi run query --plan (\S+) "(DELETE [^"]+)"`).FindStringSubmatch(errs)
	if !strings.Contains(errs, "agi brought it back") || named == nil {
		t.Fatalf("the warning is %q", errs)
	}
	on(r.B, b)
	count("1")
	on(r.A, a)
	mustRun(t, "run", "query", "--plan", named[1], named[2])
	count("0")
	on(r.B, b)
	count("0")
}

// TestGuideDoesNotSync: every guard lets agi guide pass because it only prints, so it leaves the clone alone.
func TestGuideDoesNotSync(t *testing.T) {
	r, _, b, on := syncMachines(t)
	mustRun(t, "run", "plan", "new", "feat", "demo", "build it")
	on(r.B, b)
	remote := func() string { return r.A.Git("--git-dir="+r.Remote, "rev-parse", "main") }
	home, code, pushed := treeState(t, r.B.Home), treeState(t, b.Dir), remote()
	for _, args := range [][]string{{"guide"}, {"guide", "list"}, {"guide", "run", "plan", "new"}, {"guide", "nosuch"}} {
		run(args...)
	}
	if !reflect.DeepEqual(home, treeState(t, r.B.Home)) || !reflect.DeepEqual(code, treeState(t, b.Dir)) || remote() != pushed {
		t.Error("agi guide changed something")
	}
	mustRun(t, "catalog")
	if reflect.DeepEqual(home, treeState(t, r.B.Home)) {
		t.Error("catalog did not sync, so the check of guide proves nothing")
	}
}
