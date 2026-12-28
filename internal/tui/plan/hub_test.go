package plan_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/elvisgastelum/agent-config/internal/gitroot"
	"github.com/elvisgastelum/agent-config/internal/planstore"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
	"github.com/elvisgastelum/agent-config/internal/tui/apptest"
	tuiplan "github.com/elvisgastelum/agent-config/internal/tui/plan"
)

func TestHubListsPlans(t *testing.T) {
	_, deps := fixture(t)
	h := start(t, deps, false)
	screen := waitFor(t, h, "12-2026/team-sync", "[JSON + SQLite]", "50%", "enter: open")
	for _, want := range []string{"Plans · ", "sort: updated ↓", "show: active + cancelled", "PLAN", "FORMAT", "STATE", "PROGRESS", "UPDATED",
		"12-2026/figma-source", "11-2026/kaneo-sync", "cancelled", "[SQLite]", "12-2026/sqlite-only", " 0%", "█", "░",
		"Import plans  (1 to import)", "Export plans  (3 not exported)"} {
		if !strings.Contains(screen, want) {
			t.Errorf("hub lacks %q:\n%s", want, screen)
		}
	}
	if strings.Contains(screen, "old-thing") {
		t.Errorf("archived plan shown by default:\n%s", screen)
	}
	h.Press("f") // active
	waitFor(t, h, "show: active")
	if s := waitGone(t, h, "kaneo-sync"); !strings.Contains(s, "team-sync") {
		t.Errorf("active lacks team-sync:\n%s", s)
	}
	h.Press("f") // cancelled
	waitFor(t, h, "show: cancelled", "kaneo-sync")
	h.Press("f") // archived
	s := waitFor(t, h, "show: archived", "old-thing", "100%")
	if strings.Contains(s, "team-sync") {
		t.Errorf("archived view shows an active plan:\n%s", s)
	}
	h.Press("f") // all
	waitFor(t, h, "show: all", "old-thing", "team-sync", "kaneo-sync")
	h.Press("f") // back to the default
	waitFor(t, h, "show: active + cancelled")
	waitGone(t, h, "old-thing")
	h.Press("ctrl+c")
	h.Finish()
}

func TestHubSort(t *testing.T) {
	_, deps := fixture(t)
	h := start(t, deps, false)
	waitFor(t, h, "sort: updated ↓", "team-sync")
	// updated, status, progress, name
	for _, label := range []string{"sort: status ↑", "sort: progress ↓", "sort: name ↑"} {
		h.Press("s")
		waitFor(t, h, label)
	}
	s := waitFor(t, h, "sort: name ↑")
	before(t, s, "11-2026/kaneo-sync", "12-2026/figma-source")
	before(t, s, "12-2026/figma-source", "12-2026/team-sync")
	h.Press("r")
	s = waitFor(t, h, "sort: name ↓")
	before(t, s, "12-2026/team-sync", "12-2026/figma-source")
	before(t, s, "12-2026/figma-source", "11-2026/kaneo-sync")
	h.Press("s") // next key starts in its natural direction
	waitFor(t, h, "sort: title ↑")
	h.Press("s", "s")
	waitFor(t, h, "sort: updated ↓")
	h.Press("ctrl+c")
	h.Finish()
}

func TestHubFilter(t *testing.T) {
	_, deps := fixture(t)
	h := start(t, deps, false)
	waitFor(t, h, "team-sync")
	h.Press("/")
	waitFor(t, h, "type to filter", `filter: ""_`)
	h.Press("T", "e", "a", "m", "s")
	waitFor(t, h, `filter: "Teams"`, "0 of 4 shown")
	h.send(tea.KeyMsg{Type: tea.KeyBackspace})
	s := waitFor(t, h, `filter: "Team"`, "1 of 4 shown")
	if strings.Contains(s, "figma-source") {
		t.Errorf("filter keeps a non-matching plan:\n%s", s)
	}
	h.Press("enter") // keeps the text, leaves filter mode
	s = waitFor(t, h, `filter: "Team"`, "enter: open")
	if strings.Contains(s, "type to filter") {
		t.Errorf("still in filter mode:\n%s", s)
	}
	h.Press("/")
	h.Press("esc") // clears the text and leaves
	waitGone(t, h, "filter:")
	// The title matches too, and ? reaches the filter instead of opening help.
	h.Press("/", "?")
	waitFor(t, h, `filter: "?"`, "0 of 4 shown")
	h.send(tea.KeyMsg{Type: tea.KeyCtrlU})
	h.Press("F", "i", "g")
	waitFor(t, h, `filter: "Fig"`, "1 of 4 shown", "figma-source")
	h.Press("esc")
	waitFor(t, h, "team-sync", "kaneo-sync")
	h.Press("ctrl+c")
	h.Finish()
}

func TestHubFitsTerminal(t *testing.T) {
	info, deps := fixture(t)
	seed(t, info, "12-2026/an-extremely-long-plan-slug-that-cannot-fit-its-column", "Long", nil, nil)
	for i := range 30 {
		seed(t, info, fmt.Sprintf("11-2026/many-%02d", i), "Many", nil, nil)
	}
	h := start(t, deps, false)
	fits(t, waitFor(t, h, "Export plans", "many-"))
	h.Press("/")
	for _, r := range "extremely" {
		h.Press(string(r))
	}
	h.Press("enter")
	fits(t, waitFor(t, h, "12-2026/an-extremely", "…", "1 of 35 shown"))
	h.Press("/")
	h.Press("esc")
	waitFor(t, h, "Export plans", "many-")
	h.Press("end")
	s := waitFor(t, h, "› Export plans")
	fits(t, s)
	h.Press("up", "up", "up")
	s = waitFor(t, h, "›")
	if strings.Contains(s, "› Import") || strings.Contains(s, "› Export") {
		t.Errorf("cursor still on an action entry:\n%s", s)
	}
	fits(t, s)
	h.Press("pgup")
	fits(t, waitFor(t, h, "›"))
	h.Press("ctrl+c")
	h.Finish()
}

func TestHubActionEntries(t *testing.T) {
	_, deps := fixture(t)
	h := start(t, deps, false)
	waitFor(t, h, "Export plans")
	h.Press("i")
	waitFor(t, h, "Import plans · SQLite → JSON", "esc: back")
	h.Press("esc")
	waitFor(t, h, "Plans · ", "team-sync")
	h.Press("e")
	waitFor(t, h, "Export plans · JSON → SQLite file")
	h.Press("esc")
	waitFor(t, h, "Plans · ", "team-sync")
	h.Press("end", "enter") // the cursor reaches the export entry
	waitFor(t, h, "Export plans · JSON → SQLite file")
	h.Press("esc", "ctrl+c")
	h.Finish()
}

func TestHubEmptyAndError(t *testing.T) {
	_, deps := fixture(t)
	empty := deps
	empty.Summaries = func(ctx context.Context, info gitroot.Info) ([]planstore.Summary, error) { return nil, nil }
	h := start(t, empty, false)
	waitFor(t, h, "No plans under .plans in this checkout.", "Import plans", "Export plans")
	h.Press("ctrl+c")
	h.Finish()

	broken := deps
	broken.Summaries = func(ctx context.Context, info gitroot.Info) ([]planstore.Summary, error) {
		return nil, errors.New("disk on fire")
	}
	h = start(t, broken, false)
	waitFor(t, h, "error: disk on fire", "esc: quit")
	h.Press("esc")
	if m := h.Finish(); m.ExitCode() != 0 {
		t.Errorf("exit code %d, want 0", m.ExitCode())
	}
}

func TestHubAccessible(t *testing.T) {
	_, deps := fixture(t)
	h := start(t, deps, true)
	s := waitFor(t, h, "team-sync", "[####", "sort: updated desc", "show: active + cancelled")
	for _, bad := range []string{"█", "░", "›", "↓", "↑", "…", "—"} {
		if strings.Contains(s, bad) {
			t.Errorf("accessible hub has %q:\n%s", bad, s)
		}
	}
	if !strings.Contains(s, "> ") || !strings.Contains(s, "50%") {
		t.Errorf("accessible hub lacks the cursor or the percent:\n%s", s)
	}
	h.Press("r")
	waitFor(t, h, "sort: updated asc")
	h.Press("ctrl+c")
	h.Finish()
}

func TestHubNotStandaloneKeys(t *testing.T) {
	_, deps := fixture(t)
	h := newRig(t, deps, false, false)
	waitFor(t, h, "i/e: import/export", "esc: back")
	h.Press("ctrl+c")
	h.Finish()
}

// TestHubOnTheHarness runs the hub through the real program loop, as agi run plan starts it.
func TestHubOnTheHarness(t *testing.T) {
	_, deps := fixture(t)
	h := apptest.Start(t, apptest.Options{
		Start: func(env *tuiapp.Env) tuiapp.Flow { return tuiplan.NewHub(env, deps, true) },
	})
	h.WaitFor("12-2026/team-sync", "[JSON + SQLite]", "50%", "enter: open")
	h.Press("esc") // standalone: the hub's esc quits
	if m := h.Finish(); m.ExitCode() != 0 {
		t.Errorf("exit code %d, want 0", m.ExitCode())
	}
}

// Opening the hub migrates every SQLite-only plan to JSON and says so; nothing is left to import.
func TestHubMigratesSQLitePlans(t *testing.T) {
	info, deps := fixture(t)
	deps.AutoImport = true
	h := start(t, deps, false)
	waitFor(t, h, "Migrated from SQLite to JSON: 12-2026/sqlite-only", "Import plans  (nothing to import)")
	h.Press("ctrl+c")
	h.Finish()
	if _, err := os.Stat(filepath.Join(info.Root, ".plans", "12-2026", "sqlite-only", planstore.PlanJSON)); err != nil {
		t.Fatalf("no plan.json after the hub opened: %v", err)
	}
}
