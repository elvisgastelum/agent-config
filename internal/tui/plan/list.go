package plan

import (
	"fmt"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// sortKey is what the list is ordered by; `s` cycles them in this order.
type sortKey int

const (
	sortName sortKey = iota
	sortTitle
	sortCreated
	sortUpdated
	sortStatus
	sortProgress
	sortKeys
)

var sortNames = [sortKeys]string{"name", "title", "created", "updated", "status", "progress"}

// descending reports the natural direction of a key: newest and most done first.
func (k sortKey) descending() bool {
	return k == sortCreated || k == sortUpdated || k == sortProgress
}

// stateModes are the state filters `f` cycles through; the first is the default.
var stateModes = []struct {
	label string
	keep  func(state string) bool
}{
	{"active + cancelled", func(s string) bool { return s != "archived" }},
	{"active", func(s string) bool { return s == "active" }},
	{"cancelled", func(s string) bool { return s == "cancelled" }},
	{"archived", func(s string) bool { return s == "archived" }},
	{"all", func(string) bool { return true }},
}

// list is the plan list the hub and the pickers share: sorting, a text filter, an optional
// state filter, a cursor with a scrolling viewport and optional multi-select. It keeps the
// summaries in view order; extra counts rows after them (the hub's action entries) that the
// cursor reaches too.
type list struct {
	all  []planstore.Summary
	rows []planstore.Summary // all, filtered and sorted

	key     sortKey
	reverse bool

	filter  string
	editing bool

	states bool // `f` cycles the state filter; otherwise archived plans stay hidden
	state  int  // index into stateModes
	shown  int  // plans that pass the state filter, before the text filter

	extra  int
	cursor int // 0..len(rows)+extra-1
	top    int
	placed bool // plans were loaded once
	page   int  // rows per page, from the last fit

	// skip marks the plan rows the cursor passes over.
	skip func(planstore.Summary) bool

	// multi turns on space and `a`; selectable limits what they pick (nil: every row).
	multi      bool
	selectable func(planstore.Summary) bool
	picked     map[string]bool
}

func newList(states bool, extra int) *list {
	return &list{key: sortUpdated, states: states, extra: extra, page: 10, picked: map[string]bool{}}
}

// set replaces the plans, keeping the cursor on the same plan when it is still there.
func (l *list) set(all []planstore.Summary) {
	l.all = all
	l.rebuild()
	l.placed = true
}

func (l *list) total() int { return len(l.rows) + l.extra }

// onPlan returns the plan under the cursor.
func (l *list) onPlan() (planstore.Summary, bool) {
	if l.cursor < 0 || l.cursor >= len(l.rows) {
		return planstore.Summary{}, false
	}
	return l.rows[l.cursor], true
}

// onExtra returns which extra row the cursor is on.
func (l *list) onExtra() (int, bool) {
	if l.placed && l.cursor >= len(l.rows) && l.cursor < l.total() {
		return l.cursor - len(l.rows), true
	}
	return 0, false
}

// rebuild filters and sorts the plans again.
func (l *list) rebuild() {
	id, onPlan := "", false
	extra, onExtra := l.onExtra()
	if s, ok := l.onPlan(); ok {
		id, onPlan = s.ID, true
	}
	keep := stateModes[0].keep
	if l.states {
		keep = stateModes[l.state].keep
	}
	q := strings.ToLower(l.filter)
	l.rows, l.shown = nil, 0
	for _, s := range l.all {
		st := s.State
		if st == "" {
			st = "active"
		}
		if !keep(st) {
			continue
		}
		l.shown++
		if q != "" && !strings.Contains(strings.ToLower(s.ID), q) && !strings.Contains(strings.ToLower(s.Title), q) {
			continue
		}
		l.rows = append(l.rows, s)
	}
	sort.SliceStable(l.rows, func(i, j int) bool {
		c := l.compare(l.rows[i], l.rows[j])
		if c == 0 {
			return l.rows[i].ID < l.rows[j].ID
		}
		if l.key.descending() != l.reverse {
			return c > 0
		}
		return c < 0
	})
	switch {
	case onExtra:
		l.cursor = len(l.rows) + extra
	case onPlan:
		l.cursor = min(l.cursor, max(l.total()-1, 0))
		for i, s := range l.rows {
			if s.ID == id {
				l.cursor = i
			}
		}
	}
	l.cursor = max(min(l.cursor, l.total()-1), 0)
	l.settle(1)
}

// compare is the ascending order of two plans for the sort key.
func (l *list) compare(a, b planstore.Summary) int {
	switch l.key {
	case sortTitle:
		return strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title))
	case sortCreated:
		return strings.Compare(a.Created, b.Created)
	case sortUpdated:
		return cmpTime(a.Updated, b.Updated)
	case sortStatus:
		if c := strings.Compare(a.State, b.State); c != 0 {
			return c
		}
		return strings.Compare(a.Status, b.Status)
	case sortProgress:
		return a.Percent() - b.Percent()
	}
	return strings.Compare(a.ID, b.ID)
}

func cmpTime(a, b time.Time) int {
	switch {
	case a.Before(b):
		return -1
	case a.After(b):
		return 1
	}
	return 0
}

// sortLabel is the header text: "sort: updated ↓", or "sort: updated desc" in accessible mode.
func (l *list) sortLabel(accessible bool) string {
	desc := l.key.descending() != l.reverse
	switch {
	case accessible && desc:
		return "sort: " + sortNames[l.key] + " desc"
	case accessible:
		return "sort: " + sortNames[l.key] + " asc"
	case desc:
		return "sort: " + sortNames[l.key] + " ↓"
	}
	return "sort: " + sortNames[l.key] + " ↑"
}

// showLabel is the header text of the state filter.
func (l *list) showLabel() string {
	if !l.states {
		return ""
	}
	return "show: " + stateModes[l.state].label
}

// filterLine is the text filter's header, "" when there is none.
func (l *list) filterLine(sep string) string {
	if !l.editing && l.filter == "" {
		return ""
	}
	text := fmt.Sprintf("filter: %q", l.filter)
	if l.editing {
		text += "_"
	}
	return fmt.Sprintf("%s%s%d of %d shown", text, sep, len(l.rows), l.shown)
}

// captures is true while the filter reads text.
func (l *list) captures() bool { return l.editing }

// keyed applies a list key; handled is false for any other key. In filter mode it takes every key.
func (l *list) keyed(k tea.KeyMsg) (handled bool) {
	if l.editing {
		l.edit(k)
		return true
	}
	switch k.String() {
	case "up", "k":
		l.step(-1)
	case "down", "j":
		l.step(1)
	case "pgup":
		l.move(-max(l.page, 1))
	case "pgdown":
		l.move(max(l.page, 1))
	case "home", "g":
		l.cursor = 0
		l.settle(1)
	case "end", "G":
		l.cursor = max(l.total()-1, 0)
		l.settle(-1)
	case "s":
		l.key, l.reverse = (l.key+1)%sortKeys, false
		l.rebuild()
	case "r":
		l.reverse = !l.reverse
		l.rebuild()
	case "f":
		if !l.states {
			return false
		}
		l.state = (l.state + 1) % len(stateModes)
		l.rebuild()
	case "/":
		l.editing = true
	case " ":
		if !l.multi {
			return false
		}
		l.toggle()
	case "a":
		if !l.multi {
			return false
		}
		l.toggleAll()
	default:
		return false
	}
	return true
}

func (l *list) edit(k tea.KeyMsg) {
	switch k.Type {
	case tea.KeyEnter:
		l.editing = false
		return
	case tea.KeyEsc:
		l.filter, l.editing = "", false
	case tea.KeyBackspace:
		if r := []rune(l.filter); len(r) > 0 {
			l.filter = string(r[:len(r)-1])
		}
	case tea.KeyCtrlU:
		l.filter = ""
	case tea.KeySpace:
		l.filter += " "
	case tea.KeyRunes:
		l.filter += string(k.Runes)
	default:
		return
	}
	l.rebuild()
}

func (l *list) skipped(i int) bool {
	return l.skip != nil && i < len(l.rows) && l.skip(l.rows[i])
}

// step moves one row in dir, passing over skipped rows; at an end the cursor stays.
func (l *list) step(dir int) {
	i := l.cursor + dir
	for i >= 0 && i < l.total() && l.skipped(i) {
		i += dir
	}
	if i >= 0 && i < l.total() {
		l.cursor = i
	}
}

func (l *list) move(n int) {
	dir := 1
	if n < 0 {
		dir, n = -1, -n
	}
	for range n {
		before := l.cursor
		l.step(dir)
		if l.cursor == before {
			break
		}
	}
}

// settle moves a cursor that rests on a skipped row to the nearest row that is not, looking in
// dir first.
func (l *list) settle(dir int) {
	if !l.skipped(l.cursor) {
		return
	}
	for _, d := range []int{dir, -dir} {
		for i := l.cursor; i >= 0 && i < l.total(); i += d {
			if !l.skipped(i) {
				l.cursor = i
				return
			}
		}
	}
}

// fit scrolls so the cursor row shows within budget rows, and returns the plan rows to draw
// as [start, end). A cursor on an extra row keeps the last plan rows in view.
func (l *list) fit(budget int) (start, end int) {
	budget = max(budget, 1)
	l.page = budget
	at := min(l.cursor, max(len(l.rows)-1, 0))
	if at < l.top {
		l.top = at
	}
	if at >= l.top+budget {
		l.top = at - budget + 1
	}
	l.top = max(min(l.top, len(l.rows)-budget), 0)
	return l.top, min(l.top+budget, len(l.rows))
}

func (l *list) pickable(s planstore.Summary) bool { return l.selectable == nil || l.selectable(s) }

func (l *list) toggle() {
	if s, ok := l.onPlan(); ok && l.pickable(s) {
		if l.picked[s.ID] {
			delete(l.picked, s.ID)
		} else {
			l.picked[s.ID] = true
		}
	}
}

// toggleAll picks every selectable shown plan, or clears them when all are picked.
func (l *list) toggleAll() {
	all := true
	for _, s := range l.rows {
		if l.pickable(s) && !l.picked[s.ID] {
			all = false
		}
	}
	for _, s := range l.rows {
		if !l.pickable(s) {
			continue
		}
		if all {
			delete(l.picked, s.ID)
		} else {
			l.picked[s.ID] = true
		}
	}
}

// selected is the picked plans, in view order.
func (l *list) selected() []planstore.Summary {
	var out []planstore.Summary
	for _, s := range l.rows {
		if l.picked[s.ID] {
			out = append(out, s)
		}
	}
	return out
}
