package sprint

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/planstore"
)

var (
	end  = time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC)
	over = time.Date(2026, 3, 11, 12, 0, 0, 0, time.UTC)
	page = &Page{Label: "sprint-2026-01", Year: 2026, Num: 1, Start: end.AddDate(0, 0, -9), End: end}
)

func ticket(id, status string, points int, at time.Time) planstore.TeamTicket {
	return planstore.TeamTicket{ID: id, Title: "Title " + id, Status: status, Points: points, StatusAt: at, Sprint: "sprint-2026-01"}
}

func plan(id, state string, tickets ...planstore.TeamTicket) planstore.TeamPlan {
	p := planstore.TeamPlan{ID: id, State: state, Tickets: map[string]planstore.TeamTicket{}}
	for _, t := range tickets {
		p.Tickets[t.ID] = t
	}
	return p
}

func teamPlans() []planstore.TeamPlan {
	other := ticket("T7", "done", 100, end)
	other.Sprint = "sprint-2026-02"
	named := ticket("T2", "in_progress", 20, end)
	named.Tracker = "SHOP-2"
	aside := plan("12-2026/e", "active")
	aside.SetAside = 2
	return []planstore.TeamPlan{
		plan("12-2026/a", "active",
			ticket("T1", "done", 3, end),
			ticket("T2", "done", 5, over),
			ticket("T3", "done", 2, over.Add(-time.Millisecond)),
			ticket("T4", "done", 1, time.Time{}),
			ticket("T5", "in_progress", 8, end),
			ticket("T6", "todo", 13, end),
			other),
		plan("12-2026/b", "cancelled", ticket("T1", "done", 1, end), named, ticket("T3", "done", 2, over)),
		plan("12-2026/c", "archived", ticket("T1", "done", 4, end)),
		{ID: "12-2026/d", Err: errors.New("broken")},
		aside,
	}
}

// states is "plan/ticket=state" of each ticket.
func states(list []Ticket) string {
	var out []string
	for _, t := range list {
		out = append(out, strings.TrimPrefix(t.Plan, "12-2026/")+"/"+t.ID+"="+t.State)
	}
	return strings.Join(out, " ")
}

func TestTally(t *testing.T) {
	r := Tally("sprint-2026-01", page, teamPlans())
	if r.Points != (Points{Done: 11, InProgress: 15}) || r.Start != "2026-03-01" || r.End != "2026-03-10" {
		t.Errorf("result = %+v", r)
	}
	want := "a/T1=done a/T2=late a/T3=done a/T4=done a/T5=in_progress a/T6=to_do b/T1=done b/T3=late c/T1=done"
	if got := states(r.Tickets); got != want {
		t.Errorf("states = %s, want %s", got, want)
	}
	if want := []Excluded{{"12-2026/b", "SHOP-2", "its plan is cancelled"}}; !slices.Equal(r.Excluded, want) {
		t.Errorf("excluded = %+v", r.Excluded)
	}
	incomplete := []Incomplete{{"12-2026/d", "agi cannot read it"}, {"12-2026/e", "agi left out 2 of its records or values"}}
	if !slices.Equal(r.Incomplete, incomplete) {
		t.Errorf("incomplete = %+v", r.Incomplete)
	}
	for _, want := range []string{"sprint-2026-01: 11 points done, 15 points in progress\n",
		"late: T2 was done after the sprint ended on 2026-03-10", "excluded: SHOP-2 of 12-2026/b: its plan is cancelled\n",
		"incomplete: plan 12-2026/d: agi cannot read it\n"} {
		if !strings.Contains(r.Text(), want) {
			t.Errorf("text lacks %q:\n%s", want, r.Text())
		}
	}
	// Without a page or an end no ticket is late.
	for _, p := range []*Page{nil, {Label: "sprint-2026-01"}} {
		if r := Tally("sprint-2026-01", p, teamPlans()); r.Points != (Points{Done: 18, InProgress: 8}) || r.End != "" {
			t.Errorf("%+v: %+v", p, r.Points)
		}
	}
}

func TestOpen(t *testing.T) {
	r := Open(teamPlans())
	if got, want := states(r.Tickets), "a/T5=in_progress a/T6=to_do"; got != want {
		t.Errorf("tickets = %s, want %s", got, want)
	}
	if r.Tickets[0].Points != 8 || r.Tickets[0].Sprint != "sprint-2026-01" || len(r.Incomplete) != 2 {
		t.Errorf("backlog = %+v", r)
	}
	first, second := ticket("RAG-Z", "todo", 1, end), ticket("RAG-B", "todo", 1, end)
	first.Made, second.Made = "1", "2"
	if got := states(Open([]planstore.TeamPlan{plan("12-2026/f", "active", second, first)}).Tickets); got != "f/RAG-Z=to_do f/RAG-B=to_do" {
		t.Errorf("readable ids: %s, want the order they were made in", got)
	}
	if got := Open(nil).Text(); got != "no open tickets\n" {
		t.Errorf("empty = %q", got)
	}
}

func TestPRDsAndRules(t *testing.T) {
	own := ticket("T1", "todo", 1, end)
	own.Title, own.Outcome, own.DoneWhen, own.Epic = "PRD-APP-001 R3", "PRD-APP-002 and R12, R3 again", "PRD-APP-001", "E1"
	none := ticket("T2", "todo", 1, end)
	none.Epic, none.Title = "E1", "Do R1"
	p := plan("12-2026/a", "active", own, none)
	p.Epics = map[string]planstore.TeamEpic{"E1": {Title: "Epic", Goal: "PRD-APP-009 R7", DoneWhen: "PRD-WEB-SHOP-1000"}}
	got := Open([]planstore.TeamPlan{p}).Tickets
	for i, want := range []struct{ prds, rules []string }{
		{[]string{"PRD-APP-001", "PRD-APP-002"}, []string{"R3", "R12"}},
		{[]string{"PRD-APP-009", "PRD-WEB-SHOP-1000"}, []string{"R1"}},
	} {
		if !slices.Equal(got[i].PRDs, want.prds) || !slices.Equal(got[i].Rules, want.rules) || got[i].Epic != "Epic" {
			t.Errorf("%s: %+v", got[i].ID, got[i])
		}
	}
}

func TestSameBytes(t *testing.T) {
	var many []planstore.TeamTicket
	for i := range 30 {
		many = append(many, ticket("T"+strconv.Itoa(i), "done", i, end))
	}
	plans := append(teamPlans(), plan("12-2026/f", "active", many...))
	bytesOf := func() string {
		tally, open := Tally("sprint-2026-01", page, plans), Open(plans)
		data, err := json.Marshal([]any{tally, open})
		if err != nil {
			t.Fatal(err)
		}
		return string(data) + tally.Text() + open.Text()
	}
	first := bytesOf()
	for range 20 {
		if got := bytesOf(); got != first {
			t.Fatalf("differs:\n%s\n%s", first, got)
		}
	}
}
