package plan

import (
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/elvisgastelum/agent-config/internal/planstore"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
)

const (
	overallBarW = 20
	epicBarW    = 10
	waveBarW    = 10
	minTickets  = 4  // ticket rows kept before the epics and waves are cut
	noteCap     = 32 // widest right-hand column of the ticket list
)

// page is a plan's progress page, opened from the hub.
type page struct {
	env  *tuiapp.Env
	deps Deps
	look look
	sum  planstore.Summary
	// back returns to the hub, reloaded.
	back func() (tuiapp.Flow, tea.Cmd)

	width, height int
	loaded        bool
	err           error
	view          planstore.View
	notice        string // one line under the heading, cleared by the next key

	all    bool                       // All tickets instead of To do
	items  []planstore.TicketProgress // the ticket list shown
	todo   int                        // tickets not done
	cursor int
	top    int
	rows   int // ticket rows per page, from the last View
}

// pageLoaded carries the result of loading the plan's view.
type pageLoaded struct {
	view planstore.View
	err  error
}

func newPage(env *tuiapp.Env, deps Deps, s planstore.Summary, back func() (tuiapp.Flow, tea.Cmd)) *page {
	return &page{env: env, deps: deps, look: look{env: env}, sum: s, back: back, rows: 5}
}

// Init implements tuiapp.Flow.
func (p *page) Init() tea.Cmd {
	deps, plan := p.deps, p.sum.Plan
	return tea.Batch(tea.WindowSize(), func() tea.Msg {
		v, err := deps.LoadView(deps.Ctx, deps.Info, plan)
		return pageLoaded{view: v, err: err}
	})
}

// reload loads the view again; until it arrives the page ignores every key but esc, so what a
// screen opened from it reads is fresh.
func (p *page) reload() tea.Cmd {
	p.loaded = false
	return p.Init()
}

// Keys implements tuiapp.KeyLiner.
func (p *page) Keys() string {
	if p.err != nil || !p.loaded {
		return "esc: back"
	}
	t := "t: all tickets"
	if p.all {
		t = "t: to do"
	}
	return "↑/↓: move · " + t + " · a: actions · esc: back"
}

// Update implements tuiapp.Flow.
func (p *page) Update(msg tea.Msg) (tuiapp.Flow, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width, p.height = msg.Width, msg.Height
	case pageLoaded:
		p.loaded, p.err, p.view = true, msg.err, msg.view
		p.rebuild()
	case tea.KeyMsg:
		p.notice = ""
		if msg.String() == "esc" {
			return p.back()
		}
		if p.err != nil || !p.loaded {
			return p, nil
		}
		switch msg.String() {
		case "up", "k":
			p.cursor = max(p.cursor-1, 0)
		case "down", "j":
			p.cursor = min(p.cursor+1, max(len(p.items)-1, 0))
		case "pgup":
			p.cursor = max(p.cursor-max(p.rows, 1), 0)
		case "pgdown":
			p.cursor = min(p.cursor+max(p.rows, 1), max(len(p.items)-1, 0))
		case "home", "g":
			p.cursor = 0
		case "end", "G":
			p.cursor = max(len(p.items)-1, 0)
		case "t":
			p.all = !p.all
			p.rebuild()
		case "a":
			return p.openActions()
		case "enter":
			return p.openTicket()
		}
	}
	return p, nil
}

// openActions opens the plan's actions menu.
func (p *page) openActions() (tuiapp.Flow, tea.Cmd) { return newActionsMenu(p), nil }

// openTicket opens the ticket under the cursor.
func (p *page) openTicket() (tuiapp.Flow, tea.Cmd) {
	if p.cursor < 0 || p.cursor >= len(p.items) {
		return p, nil
	}
	return newTicketScreen(p, p.items[p.cursor]), nil
}

// rebuild lists the tickets again, keeping the cursor on the same ticket when it is still there.
func (p *page) rebuild() {
	id := ""
	if p.cursor < len(p.items) {
		id = p.items[p.cursor].ID
	}
	p.items, p.todo = ticketList(p.view.Tickets, p.all)
	p.cursor = min(p.cursor, max(len(p.items)-1, 0))
	for i, t := range p.items {
		if t.ID == id {
			p.cursor = i
		}
	}
}

// ticketList is the tickets to show and how many are not done: with all false, the tickets not
// done, in progress first, then ready, then blocked, each by ID; otherwise every ticket in view
// order.
func ticketList(all []planstore.TicketProgress, every bool) (items []planstore.TicketProgress, todo int) {
	for _, t := range all {
		if t.Status != "done" {
			todo++
		}
	}
	if every {
		return slices.Clone(all), todo
	}
	rank := func(t planstore.TicketProgress) int {
		switch {
		case t.Status == "in_progress":
			return 0
		case t.Ready():
			return 1
		}
		return 2
	}
	for _, t := range all {
		if t.Status != "done" {
			items = append(items, t)
		}
	}
	slices.SortStableFunc(items, func(a, b planstore.TicketProgress) int {
		if c := rank(a) - rank(b); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return items, todo
}

// prLabel is "PR #n" for a pull request URL ending in /pull/<n>, else "PR".
func prLabel(url string) string {
	if i := strings.LastIndex(url, "/pull/"); i >= 0 {
		n := strings.TrimRight(url[i+len("/pull/"):], "/")
		if n != "" && strings.Trim(n, "0123456789") == "" {
			return "PR #" + n
		}
	}
	return "PR"
}

// epicNote is what an epic's pull request says.
func epicNote(e planstore.EpicProgress) string {
	switch {
	case e.MergedAt != "":
		return "merged"
	case e.PRURL != "":
		return prLabel(e.PRURL) + " · awaiting merge"
	}
	return ""
}

func percent(done, total int) int {
	if total == 0 {
		return 0
	}
	return done * 100 / total
}

// capSection says how many of n lines fit in budget, and whether a "… more" line takes the last
// one.
func capSection(n, budget int) (show int, more bool) {
	switch {
	case n <= budget:
		return n, false
	case budget <= 1:
		return 0, true
	}
	return budget - 1, true
}

func (p *page) heading() string {
	v := p.view
	state := v.State
	if state == "" {
		state = "active"
	}
	return p.look.bold(v.ID) + "  " + v.Badge() + "  " + state + p.look.sep() + v.Status
}

// View implements tuiapp.Flow.
func (p *page) View() string {
	l := p.look
	width, height := p.width, p.height
	if width == 0 {
		width = defWidth
	}
	if height == 0 {
		height = defHeight
	}
	switch {
	case p.err != nil:
		return l.bold(p.sum.ID) + "\n\n" + l.red("error: "+p.err.Error())
	case !p.loaded:
		return l.bold(p.sum.ID) + "\n\nLoading plan" + l.ellipsis()
	}
	v := p.view
	room := height - 4 // the shell's header, blanks and key line

	head := []string{p.heading()}
	if p.notice != "" {
		head = append(head, l.cut(p.notice, width))
	}
	head = append(head, l.cut(v.Title, width))
	switch {
	case !v.HasJSON:
		head = append(head, l.cut("Stored only as SQLite: import it as JSON to change it.", width))
	case v.Import == planstore.ImportNewer || v.Import == planstore.ImportConflict:
		head = append(head, l.cut("SQLite has newer changes than the JSON plan: import them first.", width))
	}
	if n := len(v.SetAside); n > 0 {
		head = append(head, l.cut(fmt.Sprintf("Set aside: %d (dangling references or clashing changes; agi run query names them)", n), width))
	}
	head = append(head,
		fmt.Sprintf("Overall  %s  %d%%   %d of %d done", l.bar(overallBarW, v.Done, v.TicketCount), v.Percent(), v.Done, v.TicketCount),
		"         "+l.cut(p.counts(), width-9))

	epics, waves := p.epicLines(width), p.waveLines(width)
	var cycle []string
	if len(v.Cycle) > 0 {
		cycle = []string{l.cut("  cycle  "+strings.Join(v.Cycle, " ")+"  (dependency cycle)", width)}
	}
	used := len(head) + 1 // the ticket list's own header
	if len(epics) > 0 {
		used++
	}
	if len(waves)+len(cycle) > 0 {
		used++
	}
	rest := max(room-used-len(cycle)-min(max(len(p.items), 1), minTickets), 0)
	eBudget := min(len(epics), max(rest/2, rest-len(waves)))
	showE, moreE := capSection(len(epics), eBudget)
	showW, moreW := capSection(len(waves), rest-eBudget)

	lines := head
	if len(epics) > 0 {
		lines = append(lines, l.bold("Epics"))
		lines = append(lines, epics[:showE]...)
		if moreE {
			lines = append(lines, fmt.Sprintf("  %s %d more epics", l.ellipsis(), len(epics)-showE))
		}
	}
	if len(waves)+len(cycle) > 0 {
		lines = append(lines, l.bold("Waves")+"  (from dependencies)")
		lines = append(lines, waves[:showW]...)
		if moreW {
			lines = append(lines, fmt.Sprintf("  %s %d more waves", l.ellipsis(), len(waves)-showW))
		}
		lines = append(lines, cycle...)
	}
	return strings.Join(append(lines, p.ticketLines(width, room-len(lines))...), "\n")
}

// counts is the second line of the overall progress.
func (p *page) counts() string {
	v := p.view
	s := fmt.Sprintf("done %d%sin progress %d%sto do %d", v.Done, p.look.sep(), v.InProgress, p.look.sep(), v.Todo)
	if v.Blocked > 0 {
		s += fmt.Sprintf(" (%d blocked)", v.Blocked)
	}
	return s
}

// epicLines is one line per epic, columns aligned.
func (p *page) epicLines(width int) []string {
	v, l := p.view, p.look
	var idW, cntW, titleW, noteW int
	counts := make([]string, len(v.Epics))
	for i, e := range v.Epics {
		counts[i] = fmt.Sprintf("%d/%d %d%%", e.Done, e.Total, percent(e.Done, e.Total))
		idW, cntW = max(idW, ansi.StringWidth(e.ID)), max(cntW, len(counts[i]))
		titleW, noteW = max(titleW, ansi.StringWidth(e.Title)), max(noteW, ansi.StringWidth(l.noteText(epicNote(e))))
	}
	gap := 0
	if noteW > 0 {
		gap = 2
	}
	titleW = max(min(titleW, width-(2+idW+2+2+epicBarW+2+cntW+gap+noteW)), 8)
	out := make([]string, len(v.Epics))
	for i, e := range v.Epics {
		out[i] = l.cut("  "+l.fit(e.ID, idW)+"  "+l.fit(e.Title, titleW)+"  "+l.bar(epicBarW, e.Done, e.Total)+"  "+
			l.fit(counts[i], cntW)+strings.Repeat(" ", gap)+l.noteText(epicNote(e)), width)
	}
	return out
}

// noteText adapts the separator of a note to the display mode.
func (l look) noteText(s string) string {
	return strings.ReplaceAll(s, " · ", l.sep())
}

// waveLines is one line per wave.
func (p *page) waveLines(width int) []string {
	v, l := p.view, p.look
	type wave struct {
		num, label string
		done, n    int
		entries    string
	}
	var ws []wave
	numW, labelW := 1, 0
	for i, ids := range v.Waves {
		w := wave{num: fmt.Sprint(i + 1)}
		var open, ready bool
		for _, id := range ids {
			if t, ok := v.Ticket(id); ok {
				w.n++
				if t.Status == "done" {
					w.done++
				} else {
					open = true
					ready = ready || t.Ready()
				}
			}
		}
		switch {
		case !open:
			w.label = "done"
		case !ready:
			w.label = "blocked"
		default:
			w.label = fmt.Sprintf("%d/%d", w.done, w.n)
		}
		sep := "  "
		if w.label == "blocked" {
			sep = l.sep()
		}
		var parts []string
		for _, id := range ids {
			t, ok := v.Ticket(id)
			switch {
			case !ok || w.label == "done":
				parts = append(parts, id)
			case t.Status != "done" && len(t.OpenBlockers) > 0:
				parts = append(parts, id+" "+l.arrow()+" "+strings.Join(t.OpenBlockers, ","))
			default:
				parts = append(parts, id+" "+l.mark(t.Status))
			}
		}
		if w.label == "done" {
			sep = " "
		}
		w.entries = strings.Join(parts, sep)
		numW, labelW = max(numW, len(w.num)), max(labelW, len(w.label))
		ws = append(ws, w)
	}
	out := make([]string, len(ws))
	for i, w := range ws {
		out[i] = l.cut("  "+l.fit(w.num, numW)+"  "+l.bar(waveBarW, w.done, w.n)+"  "+l.fit(w.label, labelW)+"  "+w.entries, width)
	}
	return out
}

// note is the right-hand column of a ticket row.
func (p *page) note(t planstore.TicketProgress) string {
	pr := ""
	if t.PRURL != "" {
		pr = p.look.sep() + prLabel(t.PRURL)
	}
	switch {
	case t.Status == "done":
		return "done" + pr
	case t.Status == "in_progress":
		return "in progress" + pr
	case len(t.OpenBlockers) > 0:
		return "blocked by " + strings.Join(t.OpenBlockers, ", ")
	}
	return "ready"
}

// ticketLines is the ticket list header and as many rows as rows allows, scrolled so the cursor
// row shows.
func (p *page) ticketLines(width, rows int) []string {
	l := p.look
	name := fmt.Sprintf("To do  (%d)", p.todo)
	if p.all {
		name = fmt.Sprintf("All tickets  (%d)", len(p.view.Tickets))
	}
	budget := max(rows-1, 1)
	p.rows = budget
	if p.cursor < p.top {
		p.top = p.cursor
	}
	if p.cursor >= p.top+budget {
		p.top = p.cursor - budget + 1
	}
	p.top = max(min(p.top, len(p.items)-budget), 0)
	end := min(p.top+budget, len(p.items))
	if len(p.items) > budget {
		name += fmt.Sprintf("  %d-%d of %d", p.top+1, end, len(p.items))
	}
	out := []string{l.bold(name)}
	if len(p.items) == 0 {
		return append(out, "  Nothing to do.")
	}
	var idW, noteW int
	for _, t := range p.items {
		idW, noteW = max(idW, ansi.StringWidth(t.ID)), max(noteW, ansi.StringWidth(p.note(t)))
	}
	noteW = min(noteW, noteCap)
	markW := ansi.StringWidth(l.mark("done"))
	titleW := max(width-(2+markW+1+idW+2+2+noteW), 10)
	for i := p.top; i < end; i++ {
		t := p.items[i]
		text := strings.TrimRight(l.mark(t.Status)+" "+l.fit(t.ID, idW)+"  "+l.fit(t.Title, titleW)+"  "+l.fit(p.note(t), noteW), " ")
		switch {
		case i == p.cursor:
			out = append(out, l.cursor()+" "+l.current(text))
		case t.Status == "done":
			out = append(out, "  "+l.dim(text))
		default:
			out = append(out, "  "+text)
		}
	}
	return out
}
