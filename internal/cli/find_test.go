package cli

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFind(t *testing.T) {
	inEmptyRepo(t)
	mustRun(t, "run", "plan", "new", "feat", "rag", "build it")
	plan := time.Now().Format("01-2006") + "/rag"
	epic := addRecord(t, "INSERT INTO epics (title, goal, done_when, position) VALUES ('Search', 'g', 'd', 1)")
	id := addRecord(t, "INSERT INTO tickets (epic_id, title, outcome, done_when, size, touches) VALUES ('"+epic+"', 'Index the documents', 'o', 'd', 'P1', 'x')")
	file := filepath.Join(".plans", filepath.FromSlash(plan), "tickets", id+".json")

	wantRun(t, ExitOK, id+"  ticket  todo  Index the documents\n"+
		"  plan   "+plan+" (active), .plans\n"+
		"  epic   "+epic+"  Search\n"+
		"  file   "+file+"\n", "", "run", "find", strings.ToLower(id))
	wantRun(t, ExitOK, `[
  {
    "id": "`+id+`",
    "kind": "ticket",
    "title": "Index the documents",
    "status": "todo",
    "plan": "`+plan+`",
    "state": "active",
    "repo": "",
    "epic": "`+epic+`",
    "file": "`+strings.ReplaceAll(file, `\`, `\\`)+`"
  }
]
`, "", "run", "find", id, "--json")
	wantRun(t, ExitFailure, "[]\n", "error: no plan has the record FEX-2; agi looked in .plans\n", "run", "find", "--json", "FEX-2")
	for _, args := range [][]string{nil, {""}, {id, epic}, {id, "--bogus"}} {
		if code, out, errs := run(append([]string{"run", "find"}, args...)...); code != ExitUsage || out != "" || errs == "" {
			t.Errorf("%q: code %d stdout %q stderr %q", args, code, out, errs)
		}
	}
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q")
	wantRun(t, ExitFailure, "", "error: no plan has the record "+id+"; agi looked in .plans\n", "run", "find", id, "--project", repo)

	// A plan that is still only a SQLite file.
	repo = queryRepo(t)
	wantRun(t, ExitOK, "T1  ticket  done  first\n  plan   12-2026/demo (active), .plans\n  epic   E1  t\n  file   "+
		filepath.Join(".plans", "12-2026", "demo", "plan.sqlite")+"\n", "", "run", "find", "t1", "--project", repo)
}
