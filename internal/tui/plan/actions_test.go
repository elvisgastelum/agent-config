package plan_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/gitroot"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// choose moves the menu cursor to label and presses enter.
func choose(t *testing.T, h *rig, label string) {
	t.Helper()
	for range 12 {
		if strings.Contains(h.m.View(), "› "+label) {
			h.Press("enter")
			return
		}
		h.Press("down")
	}
	t.Fatalf("the cursor never reached %q:\n%s", label, h.m.View())
}

// summary reads one plan's summary from the checkout.
func summary(t *testing.T, info gitroot.Info, id string) planstore.Summary {
	t.Helper()
	sums, err := planstore.Summaries(context.Background(), info)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range sums {
		if s.ID == id {
			return s
		}
	}
	t.Fatalf("no plan %s", id)
	return planstore.Summary{}
}

func view(t *testing.T, info gitroot.Info, id string) planstore.View {
	t.Helper()
	v, err := planstore.LoadView(context.Background(), info, find(t, info, id))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestActionsMenuEntries(t *testing.T) {
	_, deps := fixture(t)
	h := openPage(t, deps, false, "team")
	h.Press("a")
	s := waitFor(t, h, "12-2026/team-sync · actions", "› Edit plan", "title, kind, request, outcome, status", "Export to SQLite file",
		"Cancel plan", "state → cancelled; stays listed, agents skip it", "Archive plan", "state → archived; hidden from the hub and pickers",
		"Delete plan", "removes the folder, progress and engine", "Back", "↑/↓: move · enter: select · esc: back")
	waitGone(t, h, "Import as JSON", "Import SQLite changes", "Reactivate", "import first")
	fits(t, s)
	h.Press("esc")
	waitFor(t, h, "Overall")
	h.Press("ctrl+c")
	h.Finish()

	// A SQLite plan: Import as JSON first, the rest waits.
	h = openPage(t, deps, false, "sqlite-only")
	h.Press("a")
	s = waitFor(t, h, "› Import as JSON", "Edit plan", "import first", "Delete plan", "Back")
	if n := strings.Count(s, "import first"); n != 5 {
		t.Errorf("%d rows wait for the import, want 5 (edit, export, cancel, archive, delete):\n%s", n, s)
	}
	h.Press("down")
	waitFor(t, h, "› Back")
	h.Press("up")
	waitFor(t, h, "› Import as JSON")
	h.Press("down", "enter")
	waitFor(t, h, "Overall")
	h.Press("ctrl+c")
	h.Finish()

	// A JSON plan with SQLite changes: the import comes first.
	for _, state := range []planstore.ImportState{planstore.ImportNewer, planstore.ImportConflict} {
		d := deps
		d.LoadView = func(ctx context.Context, info gitroot.Info, p planstore.Plan) (planstore.View, error) {
			v, err := planstore.LoadView(ctx, info, p)
			v.Import = state
			return v, err
		}
		d.Import = func(context.Context, string, planstore.Plan) (planstore.ImportReport, error) {
			return planstore.ImportReport{}, errors.New("both changed\nrefusing")
		}
		h = openPage(t, d, false, "figma")
		h.Press("a")
		waitFor(t, h, "› Import SQLite changes", "Edit plan", "Export to SQLite file")
		waitGone(t, h, "import first", "Import as JSON")
		h.Press("enter")
		waitFor(t, h, "Import 1 plan into")
		h.Press("enter")
		waitFor(t, h, "✗ 12-2026/figma-source  both changed")
		waitGone(t, h, "refusing")
		h.Press("enter")
		waitFor(t, h, "Plans · ", "figma-source")
		h.Press("ctrl+c")
		h.Finish()
	}
}

func TestActionsImportAsJSON(t *testing.T) {
	info, deps := fixture(t)
	h := openPage(t, deps, false, "sqlite-only")
	h.Press("a", "enter")
	waitFor(t, h, "Import 1 plan into", "12-2026/sqlite-only  → .plans/12-2026/sqlite-only/")
	h.Press("down", "enter") // Cancel: back on the menu
	waitFor(t, h, "› Import as JSON")
	h.Press("enter", "enter")
	waitFor(t, h, "✓ 12-2026/sqlite-only  imported", "Next: review and commit")
	h.Press("enter")
	s := waitFor(t, h, "Plans · ")
	if !regexp.MustCompile(`12-2026/sqlite-only\s+\[JSON \+ SQLite\]`).MatchString(s) {
		t.Errorf("hub not reloaded:\n%s", s)
	}
	if !summary(t, info, "12-2026/sqlite-only").HasJSON {
		t.Error("the plan was not imported")
	}
	h.Press("ctrl+c")
	h.Finish()
}

func TestActionsExportOne(t *testing.T) {
	info, deps := fixture(t)
	h := openPage(t, deps, false, "figma")
	h.Press("a")
	choose(t, h, "Export to SQLite file")
	waitFor(t, h, "Export 1 plan?", "→ .plans/12-2026/figma-source/export.sqlite")
	h.Press("enter")
	waitFor(t, h, "✓ 12-2026/figma-source  exported")
	if _, err := os.Stat(filepath.Join(info.Root, ".plans", "12-2026", "figma-source", "export.sqlite")); err != nil {
		t.Error(err)
	}
	h.Press("esc")
	waitFor(t, h, "Plans · ")
	h.Press("ctrl+c")
	h.Finish()
}

func TestActionsState(t *testing.T) {
	info, deps := fixture(t)
	const id = "12-2026/team-sync"
	state := func() string { return summary(t, info, id).State }
	h := openPage(t, deps, false, "team")
	h.Press("a")
	choose(t, h, "Cancel plan")
	s := waitFor(t, h, "state → cancelled", "cancelled · interview", "Overall")
	fits(t, s)
	if state() != "cancelled" {
		t.Errorf("state = %q", state())
	}
	h.Press("down") // the notice goes with the next key
	waitGone(t, h, "state → cancelled")
	h.Press("a")
	s = waitFor(t, h, "› Edit plan", "Reactivate plan", "Archive plan")
	waitGone(t, h, "Cancel plan")
	choose(t, h, "Archive plan")
	waitFor(t, h, "state → archived", "archived · interview")
	if state() != "archived" {
		t.Errorf("state = %q", state())
	}
	h.Press("a")
	waitFor(t, h, "Reactivate plan", "Cancel plan")
	waitGone(t, h, "Archive plan")
	choose(t, h, "Reactivate plan")
	waitFor(t, h, "state → active", "active · interview")
	if state() != "active" {
		t.Errorf("state = %q", state())
	}
	h.Press("ctrl+c")
	h.Finish()

	// An error stays on the menu.
	deps.SetState = func(context.Context, planstore.Plan, string) error { return errors.New("engine busy") }
	h = openPage(t, deps, false, "team")
	h.Press("a")
	choose(t, h, "Archive plan")
	waitFor(t, h, "error: engine busy", "› Archive plan")
	h.Press("ctrl+c")
	h.Finish()
}

func TestActionsEditPlan(t *testing.T) {
	info, deps := fixture(t)
	const id = "12-2026/figma-source"
	h := openPage(t, deps, false, "figma")
	h.Press("a", "enter")
	s := waitFor(t, h, "Edit "+id, "› Title    Figma as a plan source█", "Kind     ‹ feat ›", "Status   ‹ interview ›", "Request", "Outcome",
		"Save", "Cancel", "tab: next field · ←/→: move caret · enter: next · esc: cancel")
	fits(t, s)
	h.Press(" ", "2") // typed at the caret: `?`, `q` and `a` too
	h.Press("?", "q", "a")
	waitFor(t, h, "Figma as a plan source 2?qa█")
	h.Press("backspace", "backspace", "backspace")
	h.Press("tab")
	waitFor(t, h, "› Kind", "←/→: choose")
	h.Press("right", "tab", "right")
	waitFor(t, h, "Kind     ‹ epic ›", "Status   ‹ review ›")
	h.Press("tab", "tab", "tab")
	waitFor(t, h, "› Save", "enter: save")
	h.Press("left", "right")
	waitFor(t, h, "› Cancel")
	h.Press("left", "enter")
	s = waitFor(t, h, "saved", "figma-source", "review", "Figma as a plan source 2")
	v := view(t, info, id)
	if v.Title != "Figma as a plan source 2" || v.Status != "review" || v.Kind != "epic" {
		t.Errorf("saved plan = %q %q %q", v.Title, v.Kind, v.Status)
	}
	h.Press("down")
	waitGone(t, h, "saved")

	// Cancel and esc leave without saving.
	h.Press("a", "enter", "x", "esc")
	waitFor(t, h, "Overall")
	h.Press("a", "enter", "tab", "tab", "tab", "tab", "tab", "tab", "enter")
	waitFor(t, h, "Overall")
	if got := view(t, info, id).Title; got != "Figma as a plan source 2" {
		t.Errorf("title = %q after cancel", got)
	}

	// The planstore refusal stays on the form.
	h.Press("a", "enter", "ctrl+u", "tab", "tab", "tab", "tab", "tab", "enter")
	waitFor(t, h, "Edit "+id, "error: the title and the request cannot be empty", "› Save")
	h.Press("esc")
	waitFor(t, h, "Overall")
	if got := view(t, info, id).Title; got != "Figma as a plan source 2" {
		t.Errorf("title = %q after the refusal", got)
	}
	h.Press("ctrl+c")
	h.Finish()
}

func TestActionsEditKeepsText(t *testing.T) {
	info, deps := fixture(t)
	const id = "12-2026/figma-source"
	request := "line one\nline two\n\nüñí  spaced  \n"
	if err := planstore.EditPlan(context.Background(), find(t, info, id), planstore.PlanEdit{
		Title: "Figma as a plan source", Kind: "feat", Request: request, Status: "interview"}); err != nil {
		t.Fatal(err)
	}
	h := openPage(t, deps, false, "figma")
	h.Press("a", "enter", "tab", "tab", "tab")
	waitFor(t, h, "› Request  line one↵line two↵↵üñí  spaced  ↵█")
	h.Press("tab", "tab", "enter")
	waitFor(t, h, "saved")
	if got := view(t, info, id).Request; got != request {
		t.Errorf("request = %q, want %q", got, request)
	}
	h.Press("ctrl+c")
	h.Finish()
}

func TestActionsEditScrolls(t *testing.T) {
	info, deps := fixture(t)
	long := strings.Repeat("0123456789 ", 12)
	if err := planstore.EditPlan(context.Background(), find(t, info, "12-2026/figma-source"), planstore.PlanEdit{
		Title: long, Kind: "feat", Request: "r", Status: "interview"}); err != nil {
		t.Fatal(err)
	}
	h := openPage(t, deps, false, "figma")
	h.Press("a", "enter")
	s := waitFor(t, h, "…", "█")
	fits(t, s)
	h.Press("home")
	s = waitFor(t, h, "█0123456789")
	fits(t, s)
	h.Press("ctrl+c")
	h.Finish()
}

func TestActionsDelete(t *testing.T) {
	info, deps := fixture(t)
	const id = "12-2026/figma-source"
	dir := filepath.Join(info.Root, ".plans", "12-2026", "figma-source")
	calls := 0
	real := deps.Delete
	deps.Delete = func(ctx context.Context, root string, p planstore.Plan, typed string) (planstore.DeleteReport, error) {
		calls++
		return real(ctx, root, p, typed)
	}
	h := openPage(t, deps, false, "figma")
	h.Press("a")
	choose(t, h, "Delete plan")
	s := waitFor(t, h, "Delete "+id+"?", "Removes .plans/"+id+"/", " plan.json, ", " records, progress/", " and its engine.",
		"Committed files can come back from git; uncommitted ones cannot.", "Type the slug to confirm:", "█", "enter: delete · esc: cancel")
	fits(t, s)
	h.Press("f", "i", "g", "m", "a", "?", "enter")
	waitFor(t, h, "type figma-source to delete it", "figma?")
	if _, err := os.Stat(dir); err != nil || calls != 0 {
		t.Errorf("a wrong slug deleted or called Delete: %v, %d calls", err, calls)
	}
	h.Press("ctrl+u")
	for _, r := range "figma-source" {
		h.Press(string(r))
	}
	h.Press("enter")
	waitFor(t, h, "Deleted "+id+".", "any key: back")
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) || calls != 1 {
		t.Errorf("plan folder after delete: %v, %d calls", err, calls)
	}
	h.Press("x")
	waitFor(t, h, "Plans · ")
	h.Press("/", "ctrl+u", "enter")
	waitFor(t, h, "team-sync", "kaneo-sync")
	waitGone(t, h, "figma-source")
	for _, other := range []string{"12-2026/team-sync", "11-2026/kaneo-sync", "12-2026/sqlite-only"} {
		if _, err := os.Stat(filepath.Join(info.Root, ".plans", filepath.FromSlash(other))); err != nil {
			t.Errorf("another plan was touched: %v", err)
		}
	}

	// esc cancels; an error from Delete stays on the screen.
	h.Press("ctrl+c")
	h.Finish()
	h = openPage(t, deps, false, "team")
	h.Press("a")
	choose(t, h, "Delete plan")
	waitFor(t, h, "Type the slug")
	h.Press("esc")
	waitFor(t, h, "Overall")
	h.Press("ctrl+c")
	h.Finish()
	deps.Delete = func(context.Context, string, planstore.Plan, string) (planstore.DeleteReport, error) {
		return planstore.DeleteReport{}, errors.New("the engine is busy")
	}
	h.Press("ctrl+c")
	h.Finish()
	h = openPage(t, deps, false, "kaneo")
	h.Press("a")
	choose(t, h, "Delete plan")
	for _, r := range "kaneo-sync" {
		h.Press(string(r))
	}
	h.Press("enter")
	waitFor(t, h, "the engine is busy", "Type the slug")
	h.Press("ctrl+c")
	h.Finish()
}

// countFiles is the regular files under dir.
func countFiles(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			n++
		}
		return nil
	})
	return n
}

func TestTicketDetails(t *testing.T) {
	info, deps := fixture(t)
	events := filepath.Join(info.Root, ".plans", "12-2026", "team-sync", "progress", "events")
	before := countFiles(t, events)
	h := openPage(t, deps, false, "team")
	h.Press("enter")
	s := waitFor(t, h, "S21  JSON plan backend for agi query", "Epic", "E2  Epic E2", "PR #53 · https://github.com/o/r/pull/53",
		"Blockers", "S11", "Open blockers", "Status", "‹ in progress ›", "←/→: choose · enter: save · esc: back")
	fits(t, s)
	h.Press("enter") // unchanged: back with no event
	waitFor(t, h, "Overall")
	waitGone(t, h, "→ ")
	if n := countFiles(t, events); n != before {
		t.Errorf("an unchanged status wrote %d files", n-before)
	}
	h.Press("enter", "right")
	waitFor(t, h, "‹ done ›")
	h.Press("left", "left")
	waitFor(t, h, "‹ to do ›")
	h.Press("right", "right", "enter")
	waitFor(t, h, "S21 → done", "6 of 10 done")
	if n := countFiles(t, events); n != before+1 {
		t.Errorf("event files %d -> %d, want one more", before, n)
	}
	h.Press("down")
	waitGone(t, h, "S21 → done")

	// An error stays on the ticket.
	deps.SetStatus = func(context.Context, planstore.Plan, string, string) error { return errors.New("no write") }
	h.Press("ctrl+c")
	h.Finish()
	h = openPage(t, deps, false, "team")
	h.Press("enter", "right", "enter")
	waitFor(t, h, "error: no write", "S23  Collision-free ids")
	h.Press("esc")
	waitFor(t, h, "Overall")
	h.Press("ctrl+c")
	h.Finish()
}

func TestTicketOnSQLitePlan(t *testing.T) {
	info, deps := fixture(t)
	dir := filepath.Join(info.Root, ".plans", "12-2026", "sqlite-only")
	before := countFiles(t, dir)
	h := openPage(t, deps, false, "sqlite-only")
	h.Press("enter")
	s := waitFor(t, h, "T1  Only ticket", "import the plan as JSON to change its status", "esc: back")
	waitGone(t, h, "‹", "enter: save")
	fits(t, s)
	h.Press("right", "enter")
	waitFor(t, h, "import the plan as JSON to change its status")
	if n := countFiles(t, dir); n != before {
		t.Errorf("%d files written for a SQLite plan", n-before)
	}
	h.Press("esc")
	waitFor(t, h, "Overall")
	h.Press("ctrl+c")
	h.Finish()
}

func TestActionsAccessible(t *testing.T) {
	_, deps := fixture(t)
	h := openPage(t, deps, true, "team")
	h.Press("a")
	s := waitFor(t, h, "12-2026/team-sync | actions", "> Edit plan", "state -> cancelled", "up/down: move | enter: select | esc: back")
	for _, bad := range []string{"›", "·", "→", "…", "↑", "↓"} {
		if strings.Contains(s, bad) {
			t.Errorf("accessible menu has %q:\n%s", bad, s)
		}
	}
	h.Press("enter")
	s = waitFor(t, h, "Edit 12-2026/team-sync", "Kind     < feat >", "left/right: move caret")
	for _, bad := range []string{"‹", "›", "█", "↵"} {
		if strings.Contains(s, bad) {
			t.Errorf("accessible form has %q:\n%s", bad, s)
		}
	}
	h.Press("ctrl+c")
	h.Finish()
}

func TestActionsFit80x24(t *testing.T) {
	_, deps := fixture(t)
	h := openPage(t, deps, false, "team")
	h.Press("a")
	fits(t, waitFor(t, h, "actions"))
	choose(t, h, "Cancel plan")
	fits(t, waitFor(t, h, "state → cancelled"))
	h.Press("a", "enter")
	fits(t, waitFor(t, h, "Edit 12-2026/team-sync"))
	h.Press("esc", "a")
	choose(t, h, "Delete plan")
	fits(t, waitFor(t, h, "Type the slug"))
	h.Press("t", "e", "a", "m", "enter")
	fits(t, waitFor(t, h, "type team-sync to delete it"))
	h.Press("ctrl+c")
	h.Finish()
}
