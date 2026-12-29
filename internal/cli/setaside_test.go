package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// asidePlan is the JSON plan of toJSONPlan, with the working directory in its temp repo.
func asidePlan(t *testing.T) (repo, planDir string) {
	t.Helper()
	repo = queryRepo(t)
	t.Chdir(repo)
	return repo, toJSONPlan(t, repo)
}

func putFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// setEpic makes the ticket's file name another epic; epic is the JSON text of the value.
func setEpic(t *testing.T, planDir, ticket, epic string) {
	t.Helper()
	path := filepath.Join(planDir, "tickets", ticket+".json")
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	next := strings.Replace(string(body), `"epic_id": "E1"`, `"epic_id": `+epic, 1)
	if next == string(body) {
		t.Fatalf("no epic_id E1 in %s", body)
	}
	putFile(t, path, next)
}

func addBlock(t *testing.T, planDir, blocker string) {
	t.Helper()
	putFile(t, filepath.Join(planDir, "blocks", blocker+"--T1.json"),
		fmt.Sprintf("{\n  \"blocked\": \"T1\",\n  \"blocker\": %q\n}\n", blocker))
}

const (
	missingEpic   = "warning: plan 12-2026/demo: tickets T1: epic_id names the missing epics E9; the field reads empty\n"
	deletedTicket = "warning: plan 12-2026/demo: blocks T22, T1: blocker names the deleted tickets T22; the record is left out\n"
)

func TestSetAsideWarnings(t *testing.T) {
	repo, planDir := asidePlan(t)
	commands := [][]string{
		{"query", "SELECT id FROM tickets WHERE id = 'T1'"},
		{"query", "--json", "SELECT id FROM tickets WHERE id = 'T1'"},
		{"plan", "import"},
		{"plan", "export", "--out", filepath.Join(t.TempDir(), "out.sqlite")},
		{"plan", "progress"},
	}
	check := func(want string) map[int]string {
		t.Helper()
		outs := map[int]string{}
		for i, c := range commands {
			args := append([]string{"run"}, c...)
			code, out, errs := run(append(args, "--project", repo, "--plan", "demo")...)
			if code != ExitOK || errs != want {
				t.Errorf("%v: code %d, stderr:\n%swant:\n%s", c, code, errs, want)
			}
			outs[i] = out
		}
		return outs
	}
	clean := check("")

	// A reference to a record that no file holds.
	setEpic(t, planDir, "T1", `"E9"`)
	missing := check(missingEpic)
	for i := range commands {
		if missing[i] != clean[i] {
			t.Errorf("%v: stdout changed from %q to %q", commands[i], clean[i], missing[i])
		}
	}

	// A reference to a record that a tombstone deleted, beside it.
	addBlock(t, planDir, "T22")
	putFile(t, filepath.Join(planDir, "progress", "events", "zzzzzzzzzzzzz0.json"),
		`{"field":"*","key":{"id":"T22"},"table":"tickets","time":"2026-01-01T00:00:00.000Z","value":null}`)
	deleted := check(deletedTicket + missingEpic)
	for i := range 2 {
		if deleted[i] != clean[i] {
			t.Errorf("%v: stdout changed from %q to %q", commands[i], clean[i], deleted[i])
		}
	}
}

func TestSetAsideWarningsAreCounted(t *testing.T) {
	repo, planDir := asidePlan(t)
	for i := range 8 {
		addBlock(t, planDir, fmt.Sprintf("X%d", i))
	}
	code, _, errs := run("run", "query", "--project", repo, "--plan", "demo", "SELECT 1")
	lines := strings.Split(strings.TrimSuffix(errs, "\n"), "\n")
	if code != ExitOK || len(lines) != 6 || !strings.Contains(lines[4], "blocks X4, T1:") || lines[5] != "warning: plan 12-2026/demo: and 3 more" {
		t.Errorf("code %d, stderr:\n%s", code, errs)
	}
}

func TestSetAsideWarningsAreSafeToPrint(t *testing.T) {
	repo, planDir := asidePlan(t)
	setEpic(t, planDir, "T1", `"E\u001b[2J\u001b]0;x\u0007\r\nwarning: \u009b1m\u202e`+strings.Repeat("é", 500)+`"`)
	code, _, errs := run("run", "query", "--project", repo, "--plan", "demo", "SELECT 1")
	want := `warning: plan 12-2026/demo: tickets T1: epic_id names the missing epics E\x1b[2J\x1b]0;x\a\r\nwarning: \u009b1m\u202e` +
		strings.Repeat("é", 15) + "...; the field reads empty\n"
	if code != ExitOK || errs != want {
		t.Errorf("code %d, stderr:\n%q\nwant:\n%q", code, errs, want)
	}
}

// TestImportWarnsAboutTheFilesOnDisk: an import with nothing to bring in does not load the plan, but
// its warnings are about the files as they are now, also right after a pull.
func TestImportWarnsAboutTheFilesOnDisk(t *testing.T) {
	repo, planDir := asidePlan(t)
	ticket := filepath.Join(planDir, "tickets", "T1.json")
	good, err := os.ReadFile(ticket)
	if err != nil {
		t.Fatal(err)
	}
	importing := func(when, want string) {
		t.Helper()
		code, out, errs := run("run", "plan", "import", "--project", repo, "--plan", "demo")
		if code != ExitOK || errs != want || !strings.Contains(out, "nothing to import") {
			t.Errorf("%s: code %d, stdout %q, stderr:\n%swant:\n%s", when, code, out, errs, want)
		}
	}
	engine := filepath.Join(planDir, "plan.sqlite")
	noEngine := func() {
		t.Helper()
		if _, err := os.Stat(engine); !os.IsNotExist(err) {
			t.Errorf("the import made an engine: %v", err)
		}
	}
	query := func() {
		t.Helper()
		if code, _, errs := run("run", "query", "--project", repo, "--plan", "demo", "SELECT 1"); code != ExitOK {
			t.Fatalf("query: %d %s", code, errs)
		}
	}

	setEpic(t, planDir, "T1", `"E9"`)
	importing("no engine", missingEpic)
	noEngine()

	putFile(t, ticket, string(good))
	query()
	setEpic(t, planDir, "T1", `"E9"`)
	importing("broken by a pull", missingEpic)

	query()
	putFile(t, ticket, string(good))
	importing("fixed by a pull", "")

	putFile(t, filepath.Join(planDir, "tickets", "T1.json"), "{")
	importing("unreadable", "")
}

func TestSetAsideWarningEscapesThePlanID(t *testing.T) {
	repo, planDir := asidePlan(t)
	setEpic(t, planDir, "T1", `"E9"`)
	if err := os.Rename(planDir, planDir+"\x1b[2J"); err != nil {
		t.Skipf("the file system refuses the name: %v", err)
	}
	_, _, errs := run("run", "query", "--project", repo, "SELECT 1")
	if want := strings.Replace(missingEpic, "demo", `demo\x1b[2J`, 1); errs != want {
		t.Errorf("stderr = %q, want %q", errs, want)
	}
}
