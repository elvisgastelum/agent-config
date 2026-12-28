package plan_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/elvisgastelum/agent-config/internal/gitroot"
	"github.com/elvisgastelum/agent-config/internal/planstore"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
	"github.com/elvisgastelum/agent-config/internal/tui/apptest"
	tuiplan "github.com/elvisgastelum/agent-config/internal/tui/plan"
)

type epic struct{ id, pr, merged string }

type ticket struct {
	id, epic, title, status, pr string
	blockedBy                   []string
}

func nul(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// seed writes a SQLite plan into the checkout dir: .plans/<id>/plan.sqlite.
func seed(t *testing.T, info gitroot.Info, id, title string, epics []epic, tickets []ticket) {
	t.Helper()
	path := filepath.Join(info.MainCheckout, ".plans", filepath.FromSlash(id), "plan.sqlite")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := planstore.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := planstore.Apply(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	exec("INSERT INTO plan (id, title, kind, request) VALUES (1, ?, 'feat', 'request')", title)
	for i, e := range epics {
		exec("INSERT INTO epics (id, title, goal, done_when, position, pr_url, merged_at) VALUES (?, ?, 'g', 'd', ?, ?, ?)",
			e.id, "Epic "+e.id, i+1, nul(e.pr), nul(e.merged))
	}
	for _, tk := range tickets {
		exec("INSERT INTO tickets (id, epic_id, title, outcome, done_when, size, touches, status, pr_url) VALUES (?, ?, ?, 'o', 'd', 'P2', 'x', ?, ?)",
			tk.id, tk.epic, tk.title, tk.status, nul(tk.pr))
	}
	for _, tk := range tickets {
		for _, b := range tk.blockedBy {
			exec("INSERT INTO blocks (blocker, blocked) VALUES (?, ?)", b, tk.id)
		}
	}
}

func find(t *testing.T, info gitroot.Info, id string) planstore.Plan {
	t.Helper()
	plans, err := planstore.ListPlans(info)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range plans {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("no plan %s in %v", id, plans)
	return planstore.Plan{}
}

// toJSON imports a seeded SQLite plan as a JSON plan.
func toJSON(t *testing.T, info gitroot.Info, id string) planstore.Plan {
	t.Helper()
	if _, err := planstore.ImportPlan(context.Background(), info.Root, find(t, info, id)); err != nil {
		t.Fatal(err)
	}
	return find(t, info, id)
}

func setState(t *testing.T, p planstore.Plan, state string) {
	t.Helper()
	if err := planstore.SetPlanState(context.Background(), p, state); err != nil {
		t.Fatal(err)
	}
}

const teamSync = "12-2026/team-sync"

// teamSyncTickets: 5 of 10 done, S21 in progress, three blocked, four waves.
func teamSyncTickets() ([]epic, []ticket) {
	return []epic{{id: "E1", pr: "https://github.com/o/r/pull/59"}, {id: "E2", merged: "2026-12-01"}}, []ticket{
		{id: "S10", epic: "E1", title: "Store schema", status: "done"},
		{id: "S11", epic: "E1", title: "Query command", status: "done"},
		{id: "S12", epic: "E1", title: "Export command", status: "done"},
		{id: "S20", epic: "E2", title: "Import command", status: "done", blockedBy: []string{"S10"}},
		{id: "S21", epic: "E2", title: "JSON plan backend for agi run query", status: "in_progress", pr: "https://github.com/o/r/pull/53", blockedBy: []string{"S11"}},
		{id: "S22", epic: "E2", title: "Hub screen", status: "done", blockedBy: []string{"S12"}},
		{id: "S23", epic: "E2", title: "Collision-free ids for new records", status: "todo", blockedBy: []string{"S21"}},
		{id: "S24", epic: "E2", title: "Plan page", status: "todo", blockedBy: []string{"S21"}},
		{id: "S30", epic: "E2", title: "Export team-sync as JSON", status: "todo", blockedBy: []string{"S20"}},
		{id: "S40", epic: "E2", title: "Release notes", status: "todo", blockedBy: []string{"S23"}},
	}
}

// fixture is a checkout without git holding five plans and one archived plan.
func fixture(t *testing.T) (gitroot.Info, tuiplan.Deps) {
	t.Helper()
	dir := t.TempDir()
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	info := gitroot.Info{Root: dir, MainCheckout: dir}
	epics, tickets := teamSyncTickets()
	seed(t, info, teamSync, "Team sync for plans across worktrees", epics, tickets)
	toJSON(t, info, teamSync)

	one := func(id, title, status string) {
		seed(t, info, id, title, []epic{{id: "E1"}}, []ticket{{id: "T1", epic: "E1", title: "Only ticket", status: status}})
	}
	one("12-2026/figma-source", "Figma as a plan source", "todo")
	toJSON(t, info, "12-2026/figma-source")
	one("11-2026/kaneo-sync", "Kaneo tickets from a plan", "in_progress")
	setState(t, toJSON(t, info, "11-2026/kaneo-sync"), "cancelled")
	one("10-2026/old-thing", "An old plan", "done")
	setState(t, toJSON(t, info, "10-2026/old-thing"), "archived")
	one("12-2026/sqlite-only", "Stored only as SQLite", "todo")
	deps := tuiplan.Default(context.Background(), info)
	// The fixture keeps its SQLite-only plan for the import picker tests; TestHubMigratesSQLitePlans
	// turns the migration back on.
	deps.AutoImport = false
	return info, deps
}

// rig drives the app shell over one flow synchronously: every command a flow returns runs to
// its message before the next key, so a screen is read with no timing and no data race.
type rig struct {
	t *testing.T
	m *tuiapp.Model
}

func newRig(t *testing.T, deps tuiplan.Deps, accessible, standalone bool) *rig {
	t.Helper()
	_, a := apptest.NewApp(t)
	env := &tuiapp.Env{App: a, Accessible: accessible}
	m := tuiapp.NewStandalone(env, func(env *tuiapp.Env) tuiapp.Flow { return tuiplan.NewHub(env, deps, standalone) })
	r := &rig{t: t, m: m}
	r.run(m.Init())
	r.send(tea.WindowSizeMsg{Width: tuiapp.MinWidth, Height: tuiapp.MinHeight})
	return r
}

func start(t *testing.T, deps tuiplan.Deps, accessible bool) *rig {
	return newRig(t, deps, accessible, true)
}

func (r *rig) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case nil:
	case tea.BatchMsg:
		for _, c := range msg {
			r.run(c)
		}
	default:
		r.send(msg)
	}
}

func (r *rig) send(msg tea.Msg) {
	r.t.Helper()
	_, cmd := r.m.Update(msg)
	r.run(cmd)
}

var keyNames = map[string]tea.KeyType{
	"enter": tea.KeyEnter, "esc": tea.KeyEsc, "up": tea.KeyUp, "down": tea.KeyDown, "ctrl+c": tea.KeyCtrlC,
	"home": tea.KeyHome, "end": tea.KeyEnd, "pgup": tea.KeyPgUp, "pgdown": tea.KeyPgDown,
	"backspace": tea.KeyBackspace, "ctrl+u": tea.KeyCtrlU,
	"left": tea.KeyLeft, "right": tea.KeyRight, "tab": tea.KeyTab, "shift+tab": tea.KeyShiftTab, "delete": tea.KeyDelete,
}

// Press sends each key: a name from keyNames, or the text typed as runes.
func (r *rig) Press(names ...string) {
	r.t.Helper()
	for _, n := range names {
		if k, ok := keyNames[n]; ok {
			r.send(tea.KeyMsg{Type: k})
			continue
		}
		r.send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(n)})
	}
}

// Finish is the shell after the app quit.
func (r *rig) Finish() *tuiapp.Model { return r.m }

// waitFor checks the screen holds every text (a name kept from the timed harness) and returns it.
func waitFor(t *testing.T, h *rig, texts ...string) string {
	t.Helper()
	screen := h.m.View()
	for _, s := range texts {
		if !strings.Contains(screen, s) {
			t.Fatalf("screen lacks %q:\n%s", s, screen)
		}
	}
	return screen
}

// waitGone checks the screen holds none of the texts and returns it.
func waitGone(t *testing.T, h *rig, texts ...string) string {
	t.Helper()
	screen := h.m.View()
	for _, s := range texts {
		if strings.Contains(screen, s) {
			t.Fatalf("screen still holds %q:\n%s", s, screen)
		}
	}
	return screen
}

// fits fails when the screen is taller than 24 lines or wider than 80 runes.
func fits(t *testing.T, screen string) {
	t.Helper()
	lines := strings.Split(screen, "\n")
	if len(lines) > 24 {
		t.Errorf("%d lines, want at most 24:\n%s", len(lines), screen)
	}
	for _, l := range lines {
		if n := utf8.RuneCountInString(l); n > 80 {
			t.Errorf("%d runes in %q", n, l)
		}
	}
}

func before(t *testing.T, screen, a, b string) {
	t.Helper()
	i, j := strings.Index(screen, a), strings.Index(screen, b)
	if i < 0 || j < 0 || i >= j {
		t.Errorf("want %q before %q (at %d, %d) in:\n%s", a, b, i, j, screen)
	}
}

func count(s, sub string) int { return strings.Count(s, sub) }
