package plan

import (
	"fmt"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/elvisgastelum/agent-config/internal/planstore"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
)

// The two action entries after the plans.
const (
	actionImport = iota
	actionExport
	actions
)

// Column widths of the hub, one space apart; the PLAN column takes what is left.
const (
	cursorW   = 2
	formatW   = 15 // [JSON + SQLite]
	stateW    = 9  // cancelled
	barW      = 10
	percentW  = 4
	progressW = barW + 2 + percentW
	updatedW  = 10
	hubFixedW = cursorW + formatW + stateW + progressW + updatedW + 4
	defWidth  = 80
	defHeight = 24
)

// hub is the plan hub: every plan with its storage badge, state and progress, plus the import
// and export entries.
type hub struct {
	env        *tuiapp.Env
	deps       Deps
	look       look
	standalone bool

	list          *list
	width, height int
	loaded        bool
	err           error
	migrated      []string // plan ids the last load imported from SQLite
}

// hubLoaded carries the result of loading the summaries.
type hubLoaded struct {
	sums     []planstore.Summary
	migrated []string
	err      error
}

// NewHub opens the plan hub. standalone is true when the hub is the first screen of the app
// (agi run plan), so esc quits; otherwise esc goes back to the menu.
func NewHub(env *tuiapp.Env, deps Deps, standalone bool) tuiapp.Flow {
	return &hub{env: env, deps: deps, look: look{env: env}, standalone: standalone, list: newList(true, actions)}
}

// Init implements tuiapp.Flow.
func (h *hub) Init() tea.Cmd { return tea.Batch(tea.WindowSize(), h.load()) }

func (h *hub) load() tea.Cmd {
	deps := h.deps
	return func() tea.Msg {
		sums, err := deps.Summaries(deps.Ctx, deps.Info)
		if err != nil || !deps.AutoImport || deps.Import == nil {
			return hubLoaded{sums: sums, err: err}
		}
		var migrated []string
		for _, s := range sums {
			if s.Err != nil || s.Import != planstore.ImportNeeded {
				continue
			}
			// A failed import writes nothing; the plan stays SQLite-only for the import picker,
			// which shows why.
			if _, ierr := deps.Import(deps.Ctx, deps.Info.Root, s.Plan); ierr == nil {
				migrated = append(migrated, s.ID)
			}
		}
		if len(migrated) > 0 {
			sums, err = deps.Summaries(deps.Ctx, deps.Info)
		}
		return hubLoaded{sums: sums, migrated: migrated, err: err}
	}
}

// reopen is how a child flow returns to the hub: the same hub, reloaded so changes show.
func (h *hub) reopen() (tuiapp.Flow, tea.Cmd) {
	h.loaded = false
	return h, h.Init()
}

// CapturesInput implements tuiapp.InputCapturer: the filter reads text.
func (h *hub) CapturesInput() bool { return h.list.captures() }

// Keys implements tuiapp.KeyLiner.
func (h *hub) Keys() string {
	if h.list.editing {
		return "type to filter · enter: keep · ctrl+u: clear · esc: clear and leave"
	}
	end := "esc: quit"
	if !h.standalone {
		end = "esc: back"
	}
	if h.err != nil {
		return end
	}
	full := strings.Join([]string{"enter: open", "i: import", "e: export", "s: sort", "r: reverse", "f: show", "/: filter", end}, " · ")
	if w := h.width; w == 0 || ansi.StringWidth(full) <= w {
		return full
	}
	return strings.Join([]string{"enter: open", "i/e: import/export", "s/r: sort", "f: show", "/: filter", end}, " · ")
}

// Update implements tuiapp.Flow.
func (h *hub) Update(msg tea.Msg) (tuiapp.Flow, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		h.width, h.height = msg.Width, msg.Height
	case hubLoaded:
		h.loaded, h.err, h.migrated = true, msg.err, msg.migrated
		h.list.set(msg.sums)
	case tea.KeyMsg:
		return h.key(msg)
	}
	return h, nil
}

func (h *hub) key(k tea.KeyMsg) (tuiapp.Flow, tea.Cmd) {
	if !h.loaded && h.err == nil {
		// The plans are loading: nothing is opened from a list that may be stale.
		if k.String() == "esc" {
			return nil, nil
		}
		return h, nil
	}
	if h.list.editing {
		h.list.keyed(k)
		return h, nil
	}
	if h.err != nil {
		if k.String() == "esc" {
			return nil, nil
		}
		return h, nil
	}
	switch k.String() {
	case "esc":
		return nil, nil
	case "i":
		return h.openImport()
	case "e":
		return h.openExport()
	case "enter":
		if s, ok := h.list.onPlan(); ok {
			p := newPage(h.env, h.deps, s, h.reopen)
			p.width, p.height = h.width, h.height
			return p, p.Init()
		}
		switch a, _ := h.list.onExtra(); a {
		case actionImport:
			return h.openImport()
		case actionExport:
			return h.openExport()
		}
	default:
		h.list.keyed(k)
	}
	return h, nil
}

// openImport opens the import picker.
func (h *hub) openImport() (tuiapp.Flow, tea.Cmd) {
	f := newPicker(h.env, h.deps, runImport, false, h.reopen)
	f.width, f.height = h.width, h.height
	return f, f.Init()
}

// openExport opens the export picker.
func (h *hub) openExport() (tuiapp.Flow, tea.Cmd) {
	f := newPicker(h.env, h.deps, runExport, false, h.reopen)
	f.width, f.height = h.width, h.height
	return f, f.Init()
}

// importCount is the plans with something to import; archived plans are hidden from the pickers.
func importCount(all []planstore.Summary) int {
	n := 0
	for _, s := range all {
		if s.State != "archived" && s.Import != planstore.ImportInSync {
			n++
		}
	}
	return n
}

// exportCounts is the JSON plans whose export is outdated or missing.
func exportCounts(all []planstore.Summary) (outdated, none int) {
	for _, s := range all {
		if s.State == "archived" || !s.HasJSON {
			continue
		}
		switch s.Export {
		case planstore.ExportOutdated:
			outdated++
		case planstore.ExportNone:
			none++
		}
	}
	return outdated, none
}

func (h *hub) actionLines() []string {
	var imp, exp string
	if n := importCount(h.list.all); n > 0 {
		imp = fmt.Sprintf("(%d to import)", n)
	} else {
		imp = "(nothing to import)"
	}
	var parts []string
	outdated, none := exportCounts(h.list.all)
	if outdated > 0 {
		parts = append(parts, fmt.Sprintf("%d outdated", outdated))
	}
	if none > 0 {
		parts = append(parts, fmt.Sprintf("%d not exported", none))
	}
	if len(parts) > 0 {
		exp = "(" + strings.Join(parts, ", ") + ")"
	} else {
		exp = "(all exported)"
	}
	return []string{"Import plans  " + imp, "Export plans  " + exp}
}

// View implements tuiapp.Flow.
func (h *hub) View() string {
	l := h.look
	width, height := h.width, h.height
	if width == 0 {
		width = defWidth
	}
	if height == 0 {
		height = defHeight
	}
	if h.err != nil {
		return h.title(width) + "\n\n" + l.red("error: "+h.err.Error())
	}
	if !h.loaded {
		return h.title(width) + "\n\nLoading plans" + l.ellipsis()
	}
	lines := []string{h.title(width)}
	if f := h.list.filterLine(l.sep()); f != "" {
		lines = append(lines, f)
	}
	if len(h.migrated) > 0 {
		lines = append(lines, l.dim("Migrated from SQLite to JSON: "+strings.Join(h.migrated, ", ")))
	}
	acts := h.actionLines()
	room := height - 4 - len(lines) - len(acts) // the shell's header, blanks and key line
	planW := max(width-hubFixedW, 8)
	if len(h.list.rows) == 0 {
		msg := "No plans under .plans in this checkout."
		if len(h.list.all) > 0 {
			msg = "No plan matches the filter or the show setting."
		}
		lines = append(lines, msg)
	} else {
		lines = append(lines, l.dim(h.columns(planW, "PLAN", "FORMAT", "STATE", "PROGRESS", "UPDATED")))
		start, end := h.list.fit(room - 1)
		for i := start; i < end; i++ {
			lines = append(lines, h.row(i, planW))
		}
	}
	for i, a := range acts {
		mark, text := "  ", a
		if at, ok := h.list.onExtra(); ok && at == i {
			mark, text = l.cursor()+" ", l.current(a)
		}
		lines = append(lines, mark+text)
	}
	return strings.Join(lines, "\n")
}

// title is the first line: the checkout, then the sort and the state filter at the right edge.
func (h *hub) title(width int) string {
	left := "Plans" + h.look.sep() + filepath.Base(h.deps.Info.Root)
	right := h.list.sortLabel(h.env.Accessible)
	if s := h.list.showLabel(); s != "" {
		right += h.look.sep() + s
	}
	room := width - ansi.StringWidth(right) - 2
	left = h.look.cut(left, max(room, 1))
	gap := max(width-ansi.StringWidth(left)-ansi.StringWidth(right), 1)
	return h.look.bold(left) + strings.Repeat(" ", gap) + right
}

func (h *hub) columns(planW int, plan, format, state, progress, updated string) string {
	l := h.look
	return strings.Repeat(" ", cursorW) + l.fit(plan, planW) + " " + l.fit(format, formatW) + " " + l.fit(state, stateW) + " " +
		l.fit(progress, progressW) + " " + updated
}

// row draws plan row i.
func (h *hub) row(i, planW int) string {
	l := h.look
	s := h.list.rows[i]
	progress := "error"
	if s.Err == nil {
		progress = l.bar(barW, s.Done, s.TicketCount) + "  " + fmt.Sprintf("%*s", percentW, fmt.Sprintf("%d%%", s.Percent()))
	}
	updated := l.none()
	if !s.Updated.IsZero() {
		updated = s.Updated.Format("2006-01-02")
	}
	state := s.State
	if state == "" {
		state = "active"
	}
	text := strings.TrimRight(h.columns(planW, s.ID, s.Badge(), state, progress, updated)[cursorW:], " ")
	switch {
	case i == h.list.cursor:
		return l.cursor() + " " + l.current(text)
	case s.State == "cancelled":
		return "  " + l.dim(text)
	}
	return "  " + text
}
