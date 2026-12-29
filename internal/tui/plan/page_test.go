package plan_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/gitroot"
	"github.com/elvisgastelum/agent-config/internal/planstore"
	tuiplan "github.com/elvisgastelum/agent-config/internal/tui/plan"
)

// openPage starts the hub and opens the one plan whose ID or title holds query.
func openPage(t *testing.T, deps tuiplan.Deps, accessible bool, query string) *rig {
	t.Helper()
	h := start(t, deps, accessible)
	waitFor(t, h, "Export plans")
	h.Press("/")
	for _, r := range query {
		h.Press(string(r))
	}
	h.Press("enter")
	waitFor(t, h, `filter: "`+query+`"`, "1 of ")
	h.Press("enter")
	waitFor(t, h, "Overall")
	return h
}

func TestPageShowsProgress(t *testing.T) {
	_, deps := fixture(t)
	h := openPage(t, deps, false, "team")
	s := waitFor(t, h, "12-2026/team-sync  [JSON + SQLite]  active · interview", "Team sync for plans across worktrees",
		"Overall", "50%", "5 of 10 done", "done 5 · in progress 1 · to do 4 (3 blocked)",
		"Epics", "E1", "Epic E1", "3/3 100%", "PR #59 · awaiting merge", "E2", "Epic E2", "2/7", "merged",
		"Waves  (from dependencies)", "To do  (5)", "↑/↓: move · t: all tickets · a: actions · esc: back")
	// Waves: done, partly done, partly ready, blocked.
	for _, want := range []string{"done", "S10 S11 S12", "2/3", "S20 ✓  S21 ◐  S22 ✓", "0/3", "S23 ← S21  S24 ← S21  S30 ○", "blocked", "S40 ← S23"} {
		if !strings.Contains(s, want) {
			t.Errorf("page lacks %q:\n%s", want, s)
		}
	}
	// To do: in progress first, then ready, then blocked.
	before(t, s, "◐ S21  JSON plan backend for agi run query", "○ S30")
	before(t, s, "○ S30", "○ S23")
	before(t, s, "○ S23", "○ S24")
	before(t, s, "○ S24", "○ S40")
	for _, want := range []string{"in progress · PR #53", "ready", "blocked by S21", "blocked by S23"} {
		if !strings.Contains(s, want) {
			t.Errorf("ticket list lacks %q:\n%s", want, s)
		}
	}
	if !strings.Contains(s, "› ◐ S21") {
		t.Errorf("cursor is not on the first ticket:\n%s", s)
	}
	fits(t, s)

	h.Press("down")
	waitFor(t, h, "› ○ S30")
	h.Press("t")
	s = waitFor(t, h, "All tickets  (10)", "t: to do", "S10", "done")
	if !strings.Contains(s, "› ○ S30") {
		t.Errorf("cursor left its ticket when the list changed:\n%s", s)
	}
	fits(t, s)
	h.Press("t")
	waitFor(t, h, "To do  (5)", "t: all tickets")
	h.Press("a")
	waitFor(t, h, "12-2026/team-sync · actions")
	h.Press("esc")
	waitFor(t, h, "To do  (5)")
	h.Press("enter")
	waitFor(t, h, "Open blockers", "Status")
	h.Press("esc")
	waitFor(t, h, "To do  (5)")
	h.Press("esc")
	waitFor(t, h, "Plans · ", "sort: updated", "enter: open")
	h.Press("ctrl+c")
	h.Finish()
}

func TestPageSQLiteOnly(t *testing.T) {
	_, deps := fixture(t)
	h := openPage(t, deps, false, "sqlite-only")
	waitFor(t, h, "12-2026/sqlite-only  [SQLite]", "Stored only as SQLite: import it as JSON to change it.", "0%", "0 of 1 done")
	h.Press("esc", "ctrl+c")
	h.Finish()
}

func TestPageSQLiteNewer(t *testing.T) {
	_, deps := fixture(t)
	for _, state := range []planstore.ImportState{planstore.ImportNewer, planstore.ImportConflict} {
		d := deps
		d.LoadView = func(ctx context.Context, info gitroot.Info, p planstore.Plan) (planstore.View, error) {
			v, err := planstore.LoadView(ctx, info, p)
			v.Import = state
			return v, err
		}
		h := openPage(t, d, false, "figma")
		waitFor(t, h, "SQLite has newer changes than the JSON plan: import them first.")
		h.Press("ctrl+c")
		h.Finish()
	}
}

func TestPageSetAside(t *testing.T) {
	info, deps := fixture(t)
	seed(t, info, "12-2026/aside", "Aside", []epic{{id: "E1"}}, []ticket{{id: "T1", epic: "E1", title: "t", status: "todo"}})
	p := toJSON(t, info, "12-2026/aside")
	h := openPage(t, deps, false, "aside")
	if s := waitFor(t, h, "Overall"); strings.Contains(s, "Set aside") {
		t.Errorf("a clean plan shows a set-aside line:\n%s", s)
	}
	h.Press("ctrl+c")
	h.Finish()
	if err := os.Remove(filepath.Join(p.Dir, "epics", "E1.json")); err != nil {
		t.Fatal(err)
	}
	h = openPage(t, deps, false, "aside")
	fits(t, waitFor(t, h, "Set aside: 1 (dangling references", "Overall"))
	h.Press("ctrl+c")
	h.Finish()
}

func TestPageLoadError(t *testing.T) {
	_, deps := fixture(t)
	h := openPage(t, deps, false, "figma") // loads fine
	h.Press("ctrl+c")
	h.Finish()
	deps.LoadView = func(context.Context, gitroot.Info, planstore.Plan) (planstore.View, error) {
		return planstore.View{}, fmt.Errorf("cannot read")
	}
	h = start(t, deps, false)
	waitFor(t, h, "Export plans")
	h.Press("enter")
	waitFor(t, h, "error: cannot read", "esc: back")
	h.Press("esc")
	waitFor(t, h, "Plans · ", "Export plans")
	h.Press("ctrl+c")
	h.Finish()
}

func TestPageFitsTerminal(t *testing.T) {
	info, deps := fixture(t)
	var epics []epic
	var tickets []ticket
	for e := range 9 {
		id := fmt.Sprintf("E%d", e+1)
		epics = append(epics, epic{id: id, pr: "https://github.com/o/r/pull/1"})
		for n := range 5 {
			tk := ticket{id: fmt.Sprintf("T%d%d", e+1, n+1), epic: id, title: strings.Repeat("a long ticket title ", 4), status: "todo"}
			if n > 0 {
				tk.blockedBy = []string{fmt.Sprintf("T%d%d", e+1, n)}
			}
			tickets = append(tickets, tk)
		}
	}
	seed(t, info, "12-2026/big", "A big plan", epics, tickets)
	toJSON(t, info, "12-2026/big")
	h := openPage(t, deps, false, "big")
	s := waitFor(t, h, "more epics", "To do  (45)", "› ○ T11")
	fits(t, s)
	h.Press("end")
	s = waitFor(t, h, "› ○ T95")
	fits(t, s)
	h.Press("home", "pgdown", "pgdown")
	fits(t, waitFor(t, h, "›"))
	h.Press("t")
	fits(t, waitFor(t, h, "All tickets  (45)"))
	h.Press("ctrl+c")
	h.Finish()
}

func TestPageAccessible(t *testing.T) {
	_, deps := fixture(t)
	h := openPage(t, deps, true, "team")
	s := waitFor(t, h, "Overall", "[####", "50%", "5 of 10 done", "done 5 | in progress 1 | to do 4 (3 blocked)",
		"S20 [x]  S21 [~]  S22 [x]", "S23 <- S21", "[~] S21", "[ ] S30", "> [~] S21", "up/down: move | t: all tickets")
	for _, bad := range []string{"█", "░", "✓", "◐", "○", "←", "›", "·", "…"} {
		if strings.Contains(s, bad) {
			t.Errorf("accessible page has %q:\n%s", bad, s)
		}
	}
	h.Press("t")
	waitFor(t, h, "All tickets  (10)", "[x] S10")
	h.Press("ctrl+c")
	h.Finish()
}

func TestRenderSamples(t *testing.T) {
	_, deps := fixture(t)
	h := start(t, deps, false)
	hubScreen := waitFor(t, h, "Export plans", "team-sync", "kaneo-sync")
	t.Logf("hub:\n%s", hubScreen)
	h.Press("/", "t", "e", "a", "m", "enter", "enter")
	pageScreen := waitFor(t, h, "Overall", "To do")
	t.Logf("plan page:\n%s", pageScreen)
	h.Press("t")
	t.Logf("plan page, all tickets:\n%s", waitFor(t, h, "All tickets"))
	h.Press("a")
	t.Logf("actions menu:\n%s", waitFor(t, h, "· actions", "Edit plan"))
	h.Press("enter")
	t.Logf("edit form:\n%s", waitFor(t, h, "Edit 12-2026/team-sync", "Request"))
	h.Press("esc", "esc")
	waitFor(t, h, "Plans · ")
	h.Press("i")
	t.Logf("import picker:\n%s", waitFor(t, h, "Import plans · "))
	h.Press("ctrl+c")
	h.Finish()
}
