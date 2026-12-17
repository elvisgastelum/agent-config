package plan_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/elvisgastelum/agent-config/internal/gitroot"
	"github.com/elvisgastelum/agent-config/internal/planstore"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
	"github.com/elvisgastelum/agent-config/internal/tui/apptest"
	tuiplan "github.com/elvisgastelum/agent-config/internal/tui/plan"
)

// flowRig drives the shell over any flow, like newRig does over the hub.
func flowRig(t *testing.T, accessible bool, open func(env *tuiapp.Env) tuiapp.Flow) *rig {
	t.Helper()
	_, a := apptest.NewApp(t)
	env := &tuiapp.Env{App: a, Accessible: accessible}
	m := tuiapp.NewStandalone(env, open)
	r := &rig{t: t, m: m}
	r.run(m.Init())
	r.send(tea.WindowSizeMsg{Width: tuiapp.MinWidth, Height: tuiapp.MinHeight})
	return r
}

// openPicker starts the hub and opens the import ("i") or export ("e") picker.
func openPicker(t *testing.T, deps tuiplan.Deps, accessible bool, key string) *rig {
	t.Helper()
	h := start(t, deps, accessible)
	waitFor(t, h, "Export plans")
	h.Press(key)
	return h
}

// lineWith is the screen line holding sub.
func lineWith(t *testing.T, screen, sub string) string {
	t.Helper()
	for _, l := range strings.Split(screen, "\n") {
		if strings.Contains(l, sub) {
			return l
		}
	}
	t.Fatalf("no line with %q in:\n%s", sub, screen)
	return ""
}

func TestImportPickerRows(t *testing.T) {
	_, deps := fixture(t)
	h := openPicker(t, deps, false, "i")
	s := waitFor(t, h, "Import plans · SQLite → JSON", "sort: updated ↓ · 4 of 4 shown",
		"Writes plan.json and one file per record here. Local progress stays.",
		"PLAN", "STATUS", "UPDATED", "IMPORT", "not imported", "imported · in sync",
		"space: toggle · a: all · enter: import 1 · s/r: sort · /: filter · esc: back")
	waitGone(t, h, "old-thing")
	if !strings.Contains(lineWith(t, s, "sqlite-only"), "› ◼ 12-2026/sqlite-only") {
		t.Errorf("the plan that needs an import is not checked under the cursor:\n%s", s)
	}
	for _, id := range []string{"team-sync", "figma-source", "kaneo-sync"} {
		l := lineWith(t, s, id)
		if !strings.Contains(l, "◻") || strings.Contains(l, "◼") || !strings.Contains(l, "imported · in sync") {
			t.Errorf("in-sync row %s: %q", id, l)
		}
	}
	h.Press("down", "down", "end") // the in-sync rows are skipped
	waitFor(t, h, "› ◼ 12-2026/sqlite-only")
	h.Press(" ")
	waitFor(t, h, "› ◻ 12-2026/sqlite-only", "space: pick a plan · a: all")
	waitGone(t, h, "enter: import")
	h.Press("enter") // nothing picked: nothing happens
	waitFor(t, h, "Import plans · SQLite → JSON")
	h.Press("a")
	waitFor(t, h, "› ◼ 12-2026/sqlite-only", "enter: import 1")
	h.Press("s")
	waitFor(t, h, "sort: status ↑", "› ◼ 12-2026/sqlite-only")
	h.Press("esc")
	waitFor(t, h, "Plans · ", "Import plans  (1 to import)")
	h.Press("ctrl+c")
	h.Finish()
}

func TestImportPickerStatusTexts(t *testing.T) {
	_, deps := fixture(t)
	deps.Summaries = func(ctx context.Context, info gitroot.Info) ([]planstore.Summary, error) {
		sums, err := planstore.Summaries(ctx, info)
		for i := range sums {
			switch sums[i].ID {
			case "12-2026/team-sync":
				sums[i].Import = planstore.ImportConflict
			case "12-2026/figma-source":
				sums[i].Import = planstore.ImportNewer
			}
		}
		return sums, err
	}
	h := openPicker(t, deps, false, "i")
	s := waitFor(t, h, "imported · SQLite has newer changes", "imported · JSON and SQLite both changed", "enter: import 2")
	if l := lineWith(t, s, "figma-source"); !strings.Contains(l, "◼") {
		t.Errorf("a newer row is not pre-checked: %q", l)
	}
	if l := lineWith(t, s, "team-sync"); !strings.Contains(l, "◻") {
		t.Errorf("a conflict row is pre-checked: %q", l)
	}
	if strings.Contains(s, "…") {
		t.Errorf("a status text was cut at 80 columns:\n%s", s)
	}
	fits(t, s)
	h.Press("down")
	for range 3 {
		if strings.Contains(h.m.View(), "› ◻ 12-2026/team-sync") {
			break
		}
		h.Press("down")
	}
	h.Press(" ")
	waitFor(t, h, "› ◼ 12-2026/team-sync", "enter: import 3")
	h.Press("ctrl+c")
	h.Finish()
}

func TestImportRunsForReal(t *testing.T) {
	info, deps := fixture(t)
	h := openPicker(t, deps, false, "i")
	h.Press("enter")
	// A long temp folder (Windows) is clipped at 80 columns, so only the start of the line is checked.
	s := waitFor(t, h, "Import 1 plan into "+info.Root[:min(len(info.Root), 20)], "12-2026/sqlite-only  → .plans/12-2026/sqlite-only/",
		"SQLite stays as the plan's engine (gitignored). Nothing is committed.", "› Import", "  Cancel", "↑/↓: move · enter: select · esc: back")
	fits(t, strings.ReplaceAll(s, info.Root, "/r"))
	h.Press("esc") // back to the picker with the pick kept
	waitFor(t, h, "› ◼ 12-2026/sqlite-only", "enter: import 1")
	h.Press("enter", "down")
	waitFor(t, h, "› Cancel")
	h.Press("enter")
	waitFor(t, h, "› ◼ 12-2026/sqlite-only")
	h.Press("enter", "enter") // Import
	s = waitFor(t, h, "Next: review and commit .plans/ with the code.", "enter: back · esc: back")
	if !regexp.MustCompile(`✓ 12-2026/sqlite-only  imported  \d+ records, \d+ new events`).MatchString(s) {
		t.Errorf("result line missing:\n%s", s)
	}
	res := h.Finish().Env().Results()
	if len(res) != 1 || !strings.HasPrefix(res[0], "imported 12-2026/sqlite-only: ") || !strings.Contains(res[0], " records and ") ||
		!strings.Contains(res[0], "; ") || !strings.HasSuffix(res[0], " is its engine") {
		t.Errorf("results = %q", res)
	}
	if _, err := os.Stat(filepath.Join(info.Root, ".plans", "12-2026", "sqlite-only", "plan.json")); err != nil {
		t.Errorf("the plan was not imported: %v", err)
	}
	h.Press("enter") // the hub, reloaded
	waitFor(t, h, "Plans · ", "Import plans  (nothing to import)")
	if l := lineWith(t, h.m.View(), "sqlite-only"); !strings.Contains(l, "[JSON + SQLite]") {
		t.Errorf("the hub still shows the old format: %q", l)
	}
	sums, err := planstore.Summaries(context.Background(), info)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range sums {
		if s.ID == "12-2026/sqlite-only" && !s.HasJSON {
			t.Errorf("sqlite-only has no JSON plan: %+v", s)
		}
	}
	h.Press("i") // everything is in sync now: all rows dimmed, nothing checked
	waitFor(t, h, "space: pick a plan")
	waitGone(t, h, "◼")
	h.Press("ctrl+c")
	h.Finish()
}

func TestImportFailureKeepsGoing(t *testing.T) {
	info, deps := fixture(t)
	seed(t, info, "12-2026/second-only", "A second SQLite plan", []epic{{id: "E1"}}, []ticket{{id: "T1", epic: "E1", title: "t", status: "todo"}})
	var seen []string
	real := deps.Import
	deps.Import = func(ctx context.Context, root string, p planstore.Plan) (planstore.ImportReport, error) {
		seen = append(seen, p.ID)
		if strings.HasSuffix(p.ID, "/sqlite-only") {
			return planstore.ImportReport{}, errors.New("both sides changed\nrun it again later")
		}
		return real(ctx, root, p)
	}
	h := openPicker(t, deps, false, "i")
	waitFor(t, h, "enter: import 2")
	h.Press("enter", "enter")
	s := waitFor(t, h, "✗ 12-2026/sqlite-only  both sides changed", "✓ 12-2026/second-only  imported", "Next: review")
	if strings.Contains(s, "run it again later") {
		t.Errorf("only the first line of the error shows:\n%s", s)
	}
	if len(seen) != 2 {
		t.Errorf("imports run = %v, want both", seen)
	}
	res := h.Finish().Env().Results()
	var failed, ok int
	for _, r := range res {
		switch {
		case strings.HasPrefix(r, "12-2026/sqlite-only: both sides changed"):
			failed++
		case strings.HasPrefix(r, "imported 12-2026/second-only: "):
			ok++
		}
	}
	if failed != 1 || ok != 1 || len(res) != 2 {
		t.Errorf("results = %q", res)
	}
	h.Press("ctrl+c")
	h.Finish()
}

func TestImportInSyncResult(t *testing.T) {
	_, deps := fixture(t)
	deps.Summaries = func(ctx context.Context, info gitroot.Info) ([]planstore.Summary, error) {
		sums, err := planstore.Summaries(ctx, info)
		for i := range sums {
			if sums[i].ID == "12-2026/figma-source" {
				sums[i].Import = planstore.ImportNewer // the engine says so, the import finds nothing
			}
		}
		return sums, err
	}
	h := openPicker(t, deps, false, "i")
	h.Press("enter", "enter")
	waitFor(t, h, "✓ 12-2026/figma-source  in sync, nothing written")
	res := h.Finish().Env().Results()
	if len(res) < 1 || !strings.Contains(strings.Join(res, "\n"), "imported 12-2026/figma-source: nothing to import, the JSON plan in ") {
		t.Errorf("results = %q", res)
	}
	h.Press("ctrl+c")
	h.Finish()
}

func TestExportPicker(t *testing.T) {
	info, deps := fixture(t)
	h := openPicker(t, deps, false, "e")
	s := waitFor(t, h, "Export plans · JSON → SQLite file", "sort: updated ↓ · 3 of 3 shown",
		"Writes .plans/<id>/export.sqlite (gitignored). The plan stays JSON.",
		"EXPORT", "not exported", "enter: export 3")
	waitGone(t, h, "sqlite-only", "old-thing")
	if strings.Count(s, "◼") != 3 {
		t.Errorf("every plan needs an export and should be checked:\n%s", s)
	}
	h.Press("enter")
	waitFor(t, h, "Export 3 plans?", "12-2026/team-sync     → .plans/12-2026/team-sync/export.sqlite",
		"The plans stay JSON; export.sqlite is gitignored.", "› Export", "  Cancel")
	h.Press("enter")
	s = waitFor(t, h, "enter: back")
	if n := len(regexp.MustCompile(`✓ \S+\s+exported  \d+ records, \d+ events`).FindAllString(s, -1)); n != 3 {
		t.Errorf("%d exported lines, want 3:\n%s", n, s)
	}
	waitGone(t, h, "Next:")
	for _, id := range []string{"12-2026/team-sync", "12-2026/figma-source", "11-2026/kaneo-sync"} {
		if _, err := os.Stat(filepath.Join(info.Root, ".plans", filepath.FromSlash(id), "export.sqlite")); err != nil {
			t.Errorf("no export for %s: %v", id, err)
		}
	}
	res := h.Finish().Env().Results()
	if len(res) != 3 || !strings.HasPrefix(res[0], "exported ") || !strings.Contains(res[0], " records and ") ||
		!strings.Contains(res[0], " progress events to ") || !strings.HasSuffix(res[0], "export.sqlite") {
		t.Errorf("results = %q", res)
	}
	h.Press("enter")
	waitFor(t, h, "Plans · ", "Export plans  (all exported)")
	h.Press("e")
	s = waitFor(t, h, "space: pick a plan")
	if !regexp.MustCompile(`exported \d{4}-\d{2}-\d{2} · up to date`).MatchString(s) || strings.Contains(s, "◼") {
		t.Errorf("exported rows are not up to date and dimmed:\n%s", s)
	}
	h.Press("enter")
	waitFor(t, h, "Export plans · JSON")
	h.Press("ctrl+c")
	h.Finish()
}

func TestPickersStandalone(t *testing.T) {
	_, deps := fixture(t)
	for name, open := range map[string]func(*tuiapp.Env, tuiplan.Deps, bool) tuiapp.Flow{
		"import": tuiplan.NewImportPicker, "export": tuiplan.NewExportPicker,
	} {
		h := flowRig(t, false, func(env *tuiapp.Env) tuiapp.Flow { return open(env, deps, true) })
		waitFor(t, h, "esc: quit", "PLAN")
		h.Press("esc")
		if v := h.m.View(); v != "" {
			t.Errorf("%s: the app did not quit on esc:\n%s", name, v)
		}
		if h.m.ExitCode() != 0 {
			t.Errorf("%s: exit code %d", name, h.m.ExitCode())
		}
		_, a := apptest.NewApp(t)
		f := open(&tuiapp.Env{App: a}, deps, true)
		if next, _ := f.Update(tea.KeyMsg{Type: tea.KeyEsc}); next != nil {
			t.Errorf("%s: esc returned a flow", name)
		}
	}
	// A standalone run ends with the app.
	h := flowRig(t, false, func(env *tuiapp.Env) tuiapp.Flow { return tuiplan.NewExportPicker(env, deps, true) })
	h.Press("enter", "enter")
	waitFor(t, h, "enter: quit · esc: quit")
	h.Press("enter")
	if v := h.m.View(); v != "" {
		t.Errorf("the app did not quit after the result:\n%s", v)
	}
}

func TestPickerAccessible(t *testing.T) {
	_, deps := fixture(t)
	real := deps.Import
	deps.Import = func(ctx context.Context, root string, p planstore.Plan) (planstore.ImportReport, error) {
		if strings.HasSuffix(p.ID, "/sqlite-only") {
			return planstore.ImportReport{}, errors.New("refused")
		}
		return real(ctx, root, p)
	}
	h := openPicker(t, deps, true, "i")
	s := waitFor(t, h, "Import plans | SQLite -> JSON", "sort: updated desc | 4 of 4 shown", "> [x] 12-2026/sqlite-only",
		"[ ] 12-2026/team-sync", "imported | in sync", "space: toggle | a: all | enter: import 1")
	for _, bad := range []string{"◼", "◻", "›", "·", "→", "…", "↑", "↓"} {
		if strings.Contains(s, bad) {
			t.Errorf("accessible picker has %q:\n%s", bad, s)
		}
	}
	h.Press("enter")
	s = waitFor(t, h, "Import 1 plan into", "-> .plans/12-2026/sqlite-only/", "> Import")
	if strings.Contains(s, "→") {
		t.Errorf("accessible confirm has an arrow:\n%s", s)
	}
	h.Press("enter")
	s = waitFor(t, h, "failed 12-2026/sqlite-only  refused")
	waitGone(t, h, "✗", "✓", "Next:")
	h.Press("ctrl+c")
	h.Finish()

	h = openPicker(t, deps, true, "e")
	h.Press("enter", "enter")
	s = waitFor(t, h, "ok 12-2026/team-sync", "exported  20 records")
	waitGone(t, h, "✓")
	h.Press("ctrl+c")
	h.Finish()
}

func TestPickerFits80x24(t *testing.T) {
	info, deps := fixture(t)
	for i := range 20 {
		id := "12-2026/" + strings.Repeat("a-long-plan-name-", 2) + string(rune('a'+i))
		seed(t, info, id, "Plan number", []epic{{id: "E1"}}, []ticket{{id: "T1", epic: "E1", title: "t", status: "todo"}})
	}
	deps.Summaries = func(ctx context.Context, info gitroot.Info) ([]planstore.Summary, error) {
		sums, err := planstore.Summaries(ctx, info)
		for i := range sums {
			if i%3 == 0 {
				sums[i].Import = planstore.ImportConflict
			}
		}
		return sums, err
	}
	h := openPicker(t, deps, false, "i")
	s := waitFor(t, h, "Import plans · SQLite → JSON", "imported · JSON and SQLite both changed", "not imported")
	fits(t, s)
	if strings.Count(s, "imported · JSON and SQLite both changed") == 0 {
		t.Errorf("status text cut:\n%s", s)
	}
	h.Press("end")
	fits(t, waitFor(t, h, "›"))
	h.Press("/", "a", "-")
	fits(t, waitFor(t, h, `filter: "a-"`))
	h.Press("ctrl+c")
	h.Finish()
}

// TestPickerOnTheHarness runs the export picker through the real program loop.
func TestPickerOnTheHarness(t *testing.T) {
	_, deps := fixture(t)
	h := apptest.Start(t, apptest.Options{
		Start: func(env *tuiapp.Env) tuiapp.Flow { return tuiplan.NewExportPicker(env, deps, true) },
	})
	h.WaitFor("Export plans", "not exported", "enter: export 3")
	h.Press("esc")
	if m := h.Finish(); m.ExitCode() != 0 {
		t.Errorf("exit code %d, want 0", m.ExitCode())
	}
}
