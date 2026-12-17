package plan

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/elvisgastelum/agent-config/internal/planstore"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
)

const (
	statusW  = 9  // interview
	createdW = 10 // 2026-12-01
)

// NewImportPicker opens the import picker: the plans stored with a SQLite engine, to import
// as JSON plans. standalone is true when it is the first screen (esc quits).
func NewImportPicker(env *tuiapp.Env, deps Deps, standalone bool) tuiapp.Flow {
	return newPicker(env, deps, runImport, standalone, func() (tuiapp.Flow, tea.Cmd) { return nil, nil })
}

// NewExportPicker opens the export picker: the JSON plans, to write as standalone SQLite files.
func NewExportPicker(env *tuiapp.Env, deps Deps, standalone bool) tuiapp.Flow {
	return newPicker(env, deps, runExport, standalone, func() (tuiapp.Flow, tea.Cmd) { return nil, nil })
}

// picker is the import or the export picker: a multi-select list of plans, then the confirm,
// run and result screens.
type picker struct {
	screen
	env        *tuiapp.Env
	deps       Deps
	look       look
	kind       runKind
	standalone bool
	back       func() (tuiapp.Flow, tea.Cmd)

	list   *list
	loaded bool
	err    error
}

// pickLoaded carries the result of loading the summaries.
type pickLoaded struct {
	sums []planstore.Summary
	err  error
}

func newPicker(env *tuiapp.Env, deps Deps, kind runKind, standalone bool, back func() (tuiapp.Flow, tea.Cmd)) *picker {
	p := &picker{env: env, deps: deps, look: look{env: env}, kind: kind, standalone: standalone, back: back, list: newList(false, 0)}
	p.list.multi = true
	p.list.selectable = p.selectable
	p.list.skip = func(s planstore.Summary) bool { return !p.selectable(s) }
	return p
}

// current reports a row that has nothing to do: in sync or up to date.
func (p *picker) current(s planstore.Summary) bool {
	if p.kind == runImport {
		return s.Import == planstore.ImportInSync
	}
	return s.Export == planstore.ExportCurrent
}

// needsAction reports a row that is checked when the list first loads.
func (p *picker) needsAction(s planstore.Summary) bool {
	if p.kind == runImport {
		return s.Import == planstore.ImportNeeded || s.Import == planstore.ImportNewer
	}
	return s.Export == planstore.ExportNone || s.Export == planstore.ExportOutdated
}

func (p *picker) selectable(s planstore.Summary) bool { return s.Err == nil && !p.current(s) }

// Init implements tuiapp.Flow.
func (p *picker) Init() tea.Cmd {
	deps := p.deps
	return tea.Batch(tea.WindowSize(), func() tea.Msg {
		sums, err := deps.Summaries(deps.Ctx, deps.Info)
		return pickLoaded{sums: sums, err: err}
	})
}

// CapturesInput implements tuiapp.InputCapturer: the filter reads text.
func (p *picker) CapturesInput() bool { return p.list.captures() }

// Keys implements tuiapp.KeyLiner.
func (p *picker) Keys() string {
	if p.list.editing {
		return "type to filter · enter: keep · ctrl+u: clear · esc: clear and leave"
	}
	end := "esc: back"
	if p.standalone {
		end = "esc: quit"
	}
	if p.err != nil {
		return end
	}
	verb := strings.ToLower(p.kind.verb())
	first, more := "space: pick a plan", []string{"a: all"}
	if n := len(p.list.selected()); n > 0 {
		first, more = "space: toggle", []string{"a: all", fmt.Sprintf("enter: %s %d", verb, n)}
	}
	full := strings.Join(append(append([]string{first}, more...), "s: sort", "r: reverse", "/: filter", end), " · ")
	if w := p.width; w == 0 || ansi.StringWidth(full) <= w {
		return full
	}
	return strings.Join(append(append([]string{first}, more...), "s/r: sort", "/: filter", end), " · ")
}

// Update implements tuiapp.Flow.
func (p *picker) Update(msg tea.Msg) (tuiapp.Flow, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width, p.height = msg.Width, msg.Height
	case pickLoaded:
		p.loaded, p.err = true, msg.err
		var rows []planstore.Summary
		for _, s := range msg.sums {
			if (p.kind == runImport && s.HasEngine) || (p.kind == runExport && s.HasJSON) {
				rows = append(rows, s)
			}
		}
		if !p.list.placed {
			for _, s := range rows {
				if s.State != "archived" && p.selectable(s) && p.needsAction(s) {
					p.list.picked[s.ID] = true
				}
			}
		}
		p.list.set(rows)
	case tea.KeyMsg:
		return p.key(msg)
	}
	return p, nil
}

func (p *picker) key(k tea.KeyMsg) (tuiapp.Flow, tea.Cmd) {
	if p.list.editing {
		p.list.keyed(k)
		return p, nil
	}
	if p.err != nil || !p.loaded {
		if k.String() == "esc" {
			return p.back()
		}
		return p, nil
	}
	switch k.String() {
	case "esc":
		return p.back()
	case "enter":
		sel := p.list.selected()
		if len(sel) == 0 {
			return p, nil
		}
		leave := "back"
		if p.standalone {
			leave = "quit"
		}
		r := newRun(p.env, p.deps, p.kind, sel, leave, func() (tuiapp.Flow, tea.Cmd) { return p, nil }, p.back)
		r.width, r.height = p.width, p.height
		return r, nil
	default:
		p.list.keyed(k)
	}
	return p, nil
}

// statusText is the last column of a row.
func (p *picker) statusText(s planstore.Summary) string {
	l := p.look
	if s.Err != nil {
		return l.noteText("error: " + firstLine(s.Err))
	}
	if p.kind == runImport {
		switch s.Import {
		case planstore.ImportNeeded:
			return "not imported"
		case planstore.ImportInSync:
			return l.noteText("imported · in sync")
		case planstore.ImportNewer:
			return l.noteText("imported · SQLite has newer changes")
		}
		return l.noteText("imported · JSON and SQLite both changed")
	}
	date := s.ExportedAt.Format("2006-01-02")
	switch s.Export {
	case planstore.ExportNone:
		return "not exported"
	case planstore.ExportCurrent:
		return l.noteText("exported " + date + " · up to date")
	}
	return l.noteText("exported " + date + " · outdated")
}

func dateOf(s string) string {
	if r := []rune(s); len(r) > createdW {
		return string(r[:createdW])
	}
	return s
}

// View implements tuiapp.Flow.
func (p *picker) View() string {
	l := p.look
	width, height := p.dims()
	head := "Import plans" + l.sep() + "SQLite " + l.to() + " JSON"
	expl := "Writes plan.json, one file per record and the progress as events here."
	last := "IMPORT"
	if p.kind == runExport {
		head = "Export plans" + l.sep() + "JSON " + l.to() + " SQLite file"
		expl = "Writes .plans/<id>/export.sqlite (gitignored). The plan stays JSON."
		last = "EXPORT"
	}
	right := p.list.sortLabel(p.env.Accessible) + l.sep() + fmt.Sprintf("%d of %d shown", len(p.list.rows), p.list.shown)
	title := func() string {
		left := l.cut(head, max(width-ansi.StringWidth(right)-2, 1))
		return l.bold(left) + strings.Repeat(" ", max(width-ansi.StringWidth(left)-ansi.StringWidth(right), 1)) + right
	}
	switch {
	case p.err != nil:
		return l.bold(head) + "\n\n" + l.red("error: "+p.err.Error())
	case !p.loaded:
		return l.bold(head) + "\n\nLoading plans" + l.ellipsis()
	}
	lines := []string{title(), l.dim(l.cut(expl, width))}
	if f := p.list.filterLine(l.sep()); f != "" {
		lines = append(lines, f)
	}
	if len(p.list.rows) == 0 {
		msg := "No plan to " + strings.ToLower(p.kind.verb()) + "."
		if p.list.filter != "" {
			msg = "No plan matches the filter."
		}
		return strings.Join(append(lines, msg), "\n")
	}

	// The columns: the PLAN name is cut last; CREATED goes first, then STATUS.
	idW, textW := 8, ansi.StringWidth(last)
	for _, s := range p.list.rows {
		idW = max(idW, ansi.StringWidth(s.ID))
		textW = max(textW, ansi.StringWidth(p.statusText(s)))
	}
	idW = min(idW, 40)
	prefix := cursorW + ansi.StringWidth(l.box(true)) + 1
	fixed := prefix + 1 + updatedW + 1 + textW
	showCreated := fixed+idW+1+statusW+1+createdW <= width
	showStatus := showCreated || fixed+idW+1+statusW <= width
	extras := 0
	if showStatus {
		extras += 1 + statusW
	}
	if showCreated {
		extras += 1 + createdW
	}
	planW := min(idW, max(width-fixed-extras, 8))
	cols := func(plan, status, created, updated string) string {
		s := l.fit(plan, planW)
		if showStatus {
			s += " " + l.fit(status, statusW)
		}
		if showCreated {
			s += " " + l.fit(created, createdW)
		}
		return s + " " + l.fit(updated, updatedW) + " "
	}
	lines = append(lines, l.dim(strings.Repeat(" ", prefix)+cols("PLAN", "STATUS", "CREATED", "UPDATED")+last))
	budget := max(height-4-len(lines), 1)
	start, end := p.list.fit(budget)
	for i := start; i < end; i++ {
		s := p.list.rows[i]
		updated := l.none()
		if !s.Updated.IsZero() {
			updated = s.Updated.Format("2006-01-02")
		}
		created := dateOf(s.Created)
		if created == "" {
			created = l.none()
		}
		status := s.Status
		if s.Err != nil {
			status = ""
		}
		text := p.statusText(s)
		left := l.box(p.list.picked[s.ID]) + " " + cols(s.ID, status, created, updated)
		switch {
		case i == p.list.cursor:
			lines = append(lines, l.cursor()+" "+l.current(l.cut(left+text, width-2)))
		case !p.selectable(s):
			lines = append(lines, "  "+l.dim(l.cut(left+text, width-2)))
		case p.kind == runImport && s.Import == planstore.ImportConflict:
			lines = append(lines, "  "+l.cut(left, width-2)+l.red(l.cut(text, max(width-2-ansi.StringWidth(left), 0))))
		default:
			lines = append(lines, "  "+l.cut(left+text, width-2))
		}
	}
	return strings.Join(lines, "\n")
}
