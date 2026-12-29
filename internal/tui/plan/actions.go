package plan

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/elvisgastelum/agent-config/internal/items/planning"
	"github.com/elvisgastelum/agent-config/internal/planstore"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
)

// menuItem is one row of the actions menu; a disabled row is dimmed and skipped.
type menuItem struct {
	label, desc string
	off         bool
	run         func() (tuiapp.Flow, tea.Cmd)
}

// actionsMenu is the plan page's actions, opened with `a`.
type actionsMenu struct {
	screen
	page   *page
	look   look
	items  []menuItem
	cursor int
	err    error
	busy   bool // a state change is in flight
}

// stateDone carries the result of a state change.
type stateDone struct {
	to  string
	err error
}

func newActionsMenu(p *page) *actionsMenu {
	m := &actionsMenu{screen: screen{p.width, p.height}, page: p, look: p.look}
	v := p.view
	asJSON := p.sum.Format == planstore.FormatText
	to := p.look.to()
	state := v.State
	if state == "" {
		state = "active"
	}
	add := func(label, desc string, run func() (tuiapp.Flow, tea.Cmd)) {
		off := !asJSON
		if off {
			desc = "import first"
		}
		m.items = append(m.items, menuItem{label: label, desc: desc, off: off, run: run})
	}
	switch {
	case !asJSON:
		m.items = append(m.items, menuItem{label: "Import as JSON", desc: "writes plan.json and the records into this checkout",
			run: func() (tuiapp.Flow, tea.Cmd) { return m.transfer(runImport) }})
	case v.Import == planstore.ImportNewer || v.Import == planstore.ImportConflict:
		m.items = append(m.items, menuItem{label: "Import SQLite changes", desc: "brings the SQLite changes into the JSON plan",
			run: func() (tuiapp.Flow, tea.Cmd) { return m.transfer(runImport) }})
	}
	add("Edit plan", "title, kind, request, outcome, status", func() (tuiapp.Flow, tea.Cmd) { return newEditForm(p), nil })
	add("Export to SQLite file", "a standalone file for other SQLite tools", func() (tuiapp.Flow, tea.Cmd) { return m.transfer(runExport) })
	cancel := func() {
		add("Cancel plan", "state "+to+" cancelled; stays listed, agents skip it", func() (tuiapp.Flow, tea.Cmd) { return m.setState("cancelled") })
	}
	archive := func() {
		add("Archive plan", "state "+to+" archived; hidden from the hub and pickers", func() (tuiapp.Flow, tea.Cmd) { return m.setState("archived") })
	}
	reactivate := func() {
		add("Reactivate plan", "state "+to+" active", func() (tuiapp.Flow, tea.Cmd) { return m.setState("active") })
	}
	switch state {
	case "cancelled":
		reactivate()
		archive()
	case "archived":
		reactivate()
		cancel()
	default:
		cancel()
		archive()
	}
	if p.sum.Repo == nil { // plans of a plan repo are kept (planstore.DeletePlan)
		add("Delete plan", "removes the folder, progress and engine", func() (tuiapp.Flow, tea.Cmd) { return newDeleteScreen(p), nil })
	}
	m.items = append(m.items, menuItem{label: "Back", run: func() (tuiapp.Flow, tea.Cmd) { return p, nil }})
	m.cursor = -1
	m.step(1)
	return m
}

// step moves the cursor by d to the next enabled row.
func (m *actionsMenu) step(d int) {
	for i := m.cursor + d; i >= 0 && i < len(m.items); i += d {
		if !m.items[i].off {
			m.cursor = i
			return
		}
	}
}

// transfer runs the import or the export of this plan through the confirm and result screens;
// afterwards the hub is reloaded, since the plan's format may have changed.
func (m *actionsMenu) transfer(kind runKind) (tuiapp.Flow, tea.Cmd) {
	p := m.page
	leave := "back"
	r := newRun(p.env, p.deps, kind, []planstore.Summary{p.view.Summary}, leave, func() (tuiapp.Flow, tea.Cmd) { return m, nil }, p.back)
	r.width, r.height = m.width, m.height
	return r, nil
}

// setState changes the plan's state at once; it is reversible.
func (m *actionsMenu) setState(to string) (tuiapp.Flow, tea.Cmd) {
	deps, plan := m.page.deps, m.page.sum.Plan
	m.busy = true
	return m, func() tea.Msg { return stateDone{to: to, err: deps.SetState(deps.Ctx, plan, to)} }
}

// Init implements tuiapp.Flow.
func (m *actionsMenu) Init() tea.Cmd { return nil }

// Keys implements tuiapp.KeyLiner.
func (m *actionsMenu) Keys() string { return "↑/↓: move · enter: select · esc: back" }

// Update implements tuiapp.Flow.
func (m *actionsMenu) Update(msg tea.Msg) (tuiapp.Flow, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case stateDone:
		m.busy = false
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.page.notice = "state " + m.look.to() + " " + msg.to
		return m.page, m.page.reload()
	case tea.KeyMsg:
		if m.busy {
			return m, nil
		}
		m.err = nil
		switch msg.String() {
		case "esc":
			return m.page, nil
		case "up", "k":
			m.step(-1)
		case "down", "j":
			m.step(1)
		case "enter":
			if it := m.items[m.cursor]; it.run != nil {
				return it.run()
			}
		}
	}
	return m, nil
}

// View implements tuiapp.Flow.
func (m *actionsMenu) View() string {
	l := m.look
	width, _ := m.dims()
	lines := []string{l.bold(m.page.sum.ID + l.sep() + "actions")}
	if m.busy {
		lines = append(lines, l.dim("saving"+l.ellipsis()))
	}
	if m.err != nil {
		lines = append(lines, l.red(l.cut("error: "+firstLine(m.err), width)))
	}
	labelW := 0
	for _, it := range m.items {
		labelW = max(labelW, ansi.StringWidth(it.label))
	}
	for i, it := range m.items {
		text := strings.TrimRight(l.fit(it.label, labelW)+"  "+it.desc, " ")
		switch {
		case it.off:
			lines = append(lines, "  "+l.dim(l.cut(text, width-2)))
		case i == m.cursor:
			lines = append(lines, l.cursor()+" "+l.current(l.cut(text, width-2)))
		default:
			lines = append(lines, "  "+l.cut(text, width-2))
		}
	}
	return strings.Join(lines, "\n")
}

// arrows names the left and right keys for the display mode.
func arrows(env *tuiapp.Env) string {
	if env.Accessible {
		return "left/right"
	}
	return "←/→"
}

// editForm edits the plan row: title, kind, status, request and outcome.
type editForm struct {
	screen
	page *page
	look look

	title, request, outcome *textField
	kind, status            *choice

	focus  int
	err    error
	saving bool
}

const (
	focusTitle = iota
	focusKind
	focusStatus
	focusRequest
	focusOutcome
	focusSave
	focusCancel
	focusCount
)

// editDone carries the result of saving the plan.
type editDone struct{ err error }

func newEditForm(p *page) *editForm {
	v := p.view
	var kinds []string
	for _, k := range planning.PlanKinds {
		kinds = append(kinds, k.Name)
	}
	return &editForm{
		screen: screen{p.width, p.height}, page: p, look: p.look,
		title: newTextField(v.Title), request: newTextField(v.Request), outcome: newTextField(v.Outcome),
		kind: newChoice(kinds, v.Kind), status: newChoice(planstore.PlanStatuses, v.Status),
	}
}

// Init implements tuiapp.Flow.
func (f *editForm) Init() tea.Cmd { return nil }

// CapturesInput implements tuiapp.InputCapturer: a text field reads every key.
func (f *editForm) CapturesInput() bool { return f.text() != nil }

func (f *editForm) text() *textField {
	switch f.focus {
	case focusTitle:
		return f.title
	case focusRequest:
		return f.request
	case focusOutcome:
		return f.outcome
	}
	return nil
}

// Keys implements tuiapp.KeyLiner.
func (f *editForm) Keys() string {
	switch f.focus {
	case focusKind, focusStatus:
		return "tab: next field · " + arrows(f.look.env) + ": choose · enter: next · esc: cancel"
	case focusSave:
		return "enter: save · tab: next field · esc: cancel"
	case focusCancel:
		return "enter: cancel · tab: next field · esc: cancel"
	}
	return "tab: next field · " + arrows(f.look.env) + ": move caret · enter: next · esc: cancel"
}

// Update implements tuiapp.Flow.
func (f *editForm) Update(msg tea.Msg) (tuiapp.Flow, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		f.width, f.height = msg.Width, msg.Height
	case editDone:
		f.saving = false
		if msg.err != nil {
			f.err = msg.err
			return f, nil
		}
		f.page.notice = "saved"
		return f.page, f.page.reload()
	case tea.KeyMsg:
		return f.key(msg)
	}
	return f, nil
}

func (f *editForm) key(k tea.KeyMsg) (tuiapp.Flow, tea.Cmd) {
	if f.saving {
		return f, nil
	}
	f.err = nil
	switch k.String() {
	case "esc":
		return f.page, nil
	case "tab":
		f.focus = (f.focus + 1) % focusCount
	case "shift+tab":
		f.focus = (f.focus + focusCount - 1) % focusCount
	case "down":
		f.focus = min(f.focus+1, focusCount-1)
	case "up":
		f.focus = max(f.focus-1, 0)
	case "enter":
		switch f.focus {
		case focusSave:
			// Only what the user changed is saved: the rest keeps what the plan holds now.
			e := planstore.PlanEdit{Title: f.title.changed(), Kind: f.kind.changed(), Request: f.request.changed(),
				Outcome: f.outcome.changed(), Status: f.status.changed()}
			if e == (planstore.PlanEdit{}) {
				f.page.notice = "nothing changed"
				return f.page, f.page.reload()
			}
			f.saving = true
			deps, plan := f.page.deps, f.page.sum.Plan
			return f, func() tea.Msg { return editDone{err: deps.EditPlan(deps.Ctx, plan, e)} }
		case focusCancel:
			return f.page, nil
		}
		f.focus++
	default:
		switch {
		case f.text() != nil:
			f.text().key(k)
		case f.focus == focusKind || f.focus == focusStatus:
			c := f.kind
			if f.focus == focusStatus {
				c = f.status
			}
			switch k.String() {
			case "left":
				c.move(-1)
			case "right":
				c.move(1)
			}
		default:
			switch k.String() {
			case "left":
				f.focus = focusSave
			case "right":
				f.focus = focusCancel
			}
		}
	}
	return f, nil
}

// View implements tuiapp.Flow.
func (f *editForm) View() string {
	l := f.look
	width, _ := f.dims()
	const labelW = 9
	lines := []string{l.bold("Edit " + f.page.sum.ID), ""}
	row := func(at int, label, body string) {
		mark := "  "
		if f.focus == at {
			mark = l.cursor() + " "
		}
		lines = append(lines, mark+l.fit(label, labelW)+body)
	}
	fw := max(width-2-labelW, 4)
	row(focusTitle, "Title", f.title.render(l, fw, f.focus == focusTitle))
	row(focusKind, "Kind", f.kind.render(l, ""))
	row(focusStatus, "Status", f.status.render(l, ""))
	row(focusRequest, "Request", f.request.render(l, fw, f.focus == focusRequest))
	row(focusOutcome, "Outcome", f.outcome.render(l, fw, f.focus == focusOutcome))
	button := func(at int, label string) string {
		if f.focus == at {
			return l.cursor() + " " + l.current(label)
		}
		return "  " + label
	}
	lines = append(lines, "", button(focusSave, "Save")+"  "+button(focusCancel, "Cancel"))
	if f.err != nil {
		lines = append(lines, l.red(l.cut("error: "+firstLine(f.err), width)))
	}
	lines = append(lines, "", l.dim(l.cut("Saved in the same checked transaction as agi run query; only plan.json changes.", width)))
	return strings.Join(lines, "\n")
}

// deleteScreen asks for the plan's slug before it removes the plan.
type deleteScreen struct {
	screen
	page    *page
	look    look
	field   *textField
	err     error
	busy    bool
	deleted bool
}

// deleteDone carries the result of the delete.
type deleteDone struct{ err error }

func newDeleteScreen(p *page) *deleteScreen {
	return &deleteScreen{screen: screen{p.width, p.height}, page: p, look: p.look, field: newTextField("")}
}

// Init implements tuiapp.Flow.
func (d *deleteScreen) Init() tea.Cmd { return nil }

// CapturesInput implements tuiapp.InputCapturer: the slug is typed.
func (d *deleteScreen) CapturesInput() bool { return !d.deleted }

// Keys implements tuiapp.KeyLiner.
func (d *deleteScreen) Keys() string {
	if d.deleted {
		return "any key: back"
	}
	return "enter: delete · esc: cancel"
}

// Update implements tuiapp.Flow.
func (d *deleteScreen) Update(msg tea.Msg) (tuiapp.Flow, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		d.width, d.height = msg.Width, msg.Height
	case deleteDone:
		d.busy = false
		if msg.err != nil {
			d.err = msg.err
			return d, nil
		}
		d.deleted = true
	case tea.KeyMsg:
		if d.deleted {
			return d.page.back()
		}
		if d.busy {
			return d, nil
		}
		d.err = nil
		switch msg.String() {
		case "esc":
			return d.page, nil
		case "enter":
			p := d.page
			typed := d.field.String()
			if typed != p.sum.Slug {
				d.err = fmt.Errorf("type %s to delete it", p.sum.Slug)
				return d, nil
			}
			d.busy = true
			deps, plan := p.deps, p.sum.Plan
			return d, func() tea.Msg {
				_, err := deps.Delete(deps.Ctx, deps.Info.Root, plan, typed)
				return deleteDone{err: err}
			}
		default:
			d.field.key(msg)
		}
	}
	return d, nil
}

// View implements tuiapp.Flow.
func (d *deleteScreen) View() string {
	l := d.look
	width, _ := d.dims()
	p := d.page
	if d.deleted {
		return "Deleted " + p.sum.ID + "."
	}
	lines := []string{
		l.bold("Delete " + p.sum.ID + "?"),
		l.cut("Removes .plans/"+p.sum.ID+"/", width),
		fmt.Sprintf(" plan.json, %d records, progress/", p.view.Records),
		" its engine and backups.",
		"Committed files can come back from git; uncommitted ones cannot.",
		"Type the slug to confirm:",
		d.field.render(l, width, true),
	}
	if d.err != nil {
		lines = append(lines, l.red(l.cut(firstLine(d.err), width)))
	}
	return strings.Join(lines, "\n")
}

// ticketScreen shows one ticket and, on a JSON plan, changes its status.
type ticketScreen struct {
	screen
	page   *page
	look   look
	ticket planstore.TicketProgress
	status *choice
	asJSON bool
	err    error
	busy   bool
}

// ticketDone carries the result of a status change.
type ticketDone struct {
	to  string
	err error
}

func statusLabel(s string) string {
	if s == "todo" {
		return "to do"
	}
	return strings.ReplaceAll(s, "_", " ")
}

func newTicketScreen(p *page, t planstore.TicketProgress) *ticketScreen {
	return &ticketScreen{screen: screen{p.width, p.height}, page: p, look: p.look, ticket: t,
		status: newChoice(planstore.TicketStatuses, t.Status), asJSON: p.sum.Format == planstore.FormatText}
}

// Init implements tuiapp.Flow.
func (t *ticketScreen) Init() tea.Cmd { return nil }

// Keys implements tuiapp.KeyLiner.
func (t *ticketScreen) Keys() string {
	if !t.asJSON {
		return "esc: back"
	}
	return arrows(t.look.env) + ": choose · enter: save · esc: back"
}

// Update implements tuiapp.Flow.
func (t *ticketScreen) Update(msg tea.Msg) (tuiapp.Flow, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		t.width, t.height = msg.Width, msg.Height
	case ticketDone:
		t.busy = false
		if msg.err != nil {
			t.err = msg.err
			return t, nil
		}
		t.page.notice = t.ticket.ID + " " + t.look.to() + " " + statusLabel(msg.to)
		return t.page, t.page.reload()
	case tea.KeyMsg:
		if t.busy {
			return t, nil
		}
		t.err = nil
		switch msg.String() {
		case "esc":
			return t.page, nil
		case "left", "h":
			if t.asJSON {
				t.status.move(-1)
			}
		case "right", "l":
			if t.asJSON {
				t.status.move(1)
			}
		case "enter":
			if !t.asJSON {
				return t, nil
			}
			to := t.status.value()
			if to == t.ticket.Status {
				return t.page, nil
			}
			t.busy = true
			deps, plan, id := t.page.deps, t.page.sum.Plan, t.ticket.ID
			return t, func() tea.Msg { return ticketDone{to: to, err: deps.SetStatus(deps.Ctx, plan, id, to)} }
		}
	}
	return t, nil
}

// View implements tuiapp.Flow.
func (t *ticketScreen) View() string {
	l := t.look
	width, _ := t.dims()
	tk := t.ticket
	const labelW = 15
	epic := tk.EpicID
	for _, e := range t.page.view.Epics {
		if e.ID == tk.EpicID && e.Title != "" {
			epic += "  " + e.Title
		}
	}
	pr := l.none()
	if tk.PRURL != "" {
		pr = prLabel(tk.PRURL) + l.sep() + tk.PRURL
	}
	list := func(ids []string) string {
		if len(ids) == 0 {
			return l.none()
		}
		return strings.Join(ids, ", ")
	}
	row := func(label, body string) string { return l.cut(l.fit(label, labelW)+body, width) }
	lines := []string{
		l.bold(l.cut(tk.ID+"  "+tk.Title, width)), "",
		row("Epic", epic),
		row("PR", pr),
		row("Blockers", list(tk.Blockers)),
		row("Open blockers", list(tk.OpenBlockers)),
		"",
	}
	if t.asJSON {
		lines = append(lines, l.fit("Status", labelW)+t.status.render(l, statusLabel(t.status.value())))
	} else {
		lines = append(lines, l.fit("Status", labelW)+statusLabel(tk.Status),
			l.dim("import the plan as JSON to change its status"))
	}
	if t.err != nil {
		lines = append(lines, l.red(l.cut("error: "+firstLine(t.err), width)))
	}
	return strings.Join(lines, "\n")
}
