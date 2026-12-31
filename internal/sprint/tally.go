package sprint

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// The states of a ticket in a sprint.
const (
	StateDone       = "done"
	StateLate       = "late" // done, but after the sprint had ended
	StateInProgress = "in_progress"
	StateToDo       = "to_do"
)

// Points is the sum of the points done and in progress. A late ticket was not done at the end, so it is in progress.
type Points struct {
	Done       int `json:"done"`
	InProgress int `json:"in_progress"`
}

// Ticket is a ticket of a plan. PRDs and Rules are the ids that its texts name (PRD-APP-001 and R3); a ticket that
// names no PRD has the ones of its epic.
type Ticket struct {
	Plan     string   `json:"plan"`
	ID       string   `json:"id"`
	Tracker  string   `json:"tracker_id,omitempty"`
	Title    string   `json:"title"`
	Epic     string   `json:"epic,omitempty"` // its title
	Sprint   string   `json:"sprint,omitempty"`
	Status   string   `json:"status"`
	State    string   `json:"state"`
	Points   int      `json:"points"`
	Assignee string   `json:"assignee,omitempty"`
	Repo     string   `json:"repo,omitempty"`
	Due      string   `json:"due_date,omitempty"`
	PRDs     []string `json:"prds"`
	Rules    []string `json:"rules"`
}

// Name is what people call the ticket: its number in the tracker, or its id.
func (t Ticket) Name() string {
	if t.Tracker != "" {
		return t.Tracker
	}
	return t.ID
}

// Incomplete is a plan of which something could not be read, so the numbers can be wrong.
type Incomplete struct {
	Plan   string `json:"plan"`
	Reason string `json:"reason"`
}

// Excluded is a ticket of the sprint that does not count.
type Excluded struct {
	Plan   string `json:"plan"`
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// Result is the output of Tally. Start and End are the dates of the sprint page, "" when it has none.
type Result struct {
	Sprint     string       `json:"sprint"`
	Start      string       `json:"start,omitempty"`
	End        string       `json:"end,omitempty"`
	Points     Points       `json:"points"`
	Tickets    []Ticket     `json:"tickets"`
	Excluded   []Excluded   `json:"excluded"`
	Incomplete []Incomplete `json:"incomplete"`
}

// Tally adds up the points of the sprint label over the plans of a plan repo. page is the page of the sprint, or nil.
// The result depends on the plans and the page alone and never on the time of the call: the end of the sprint comes from
// the page, and a ticket that was done after it is late.
func Tally(label string, page *Page, plans []planstore.TeamPlan) Result {
	res := Result{Sprint: label, Tickets: []Ticket{}, Excluded: []Excluded{}, Incomplete: incomplete(plans)}
	var over time.Time
	if page != nil {
		res.Start, res.End = dateText(page.Start), dateText(page.End)
		if !page.End.IsZero() {
			over = overAt(page.End)
		}
	}
	for _, p := range plans {
		for _, t := range tickets(p) {
			if t.Sprint != label {
				continue
			}
			at := p.Tickets[t.ID].StatusAt
			if t.State == StateDone && !over.IsZero() && !at.IsZero() && !at.Before(over) {
				t.State = StateLate
			}
			if p.State == "cancelled" && t.Status != "done" {
				res.Excluded = append(res.Excluded, Excluded{Plan: t.Plan, ID: t.Name(), Reason: "its plan is cancelled"})
				continue
			}
			switch t.State {
			case StateDone:
				res.Points.Done += t.Points
			case StateLate, StateInProgress:
				res.Points.InProgress += t.Points
			}
			res.Tickets = append(res.Tickets, t)
		}
	}
	return res
}

// overAt is when the last day of a sprint is over everywhere on earth, so that it does not depend on where a machine or a
// person is.
func overAt(end time.Time) time.Time { return end.AddDate(0, 0, 1).Add(12 * time.Hour) }

// Backlog is the output of `run sprint backlog`.
type Backlog struct {
	Tickets    []Ticket     `json:"tickets"`
	Incomplete []Incomplete `json:"incomplete"`
}

// Open lists the tickets that a sprint could take: those of the active plans that are not done. A ticket that is in a
// sprint already names it.
func Open(plans []planstore.TeamPlan) Backlog {
	res := Backlog{Tickets: []Ticket{}, Incomplete: incomplete(plans)}
	for _, p := range plans {
		if p.Err != nil || p.State != "active" {
			continue
		}
		for _, t := range tickets(p) {
			if t.State != StateDone {
				res.Tickets = append(res.Tickets, t)
			}
		}
	}
	return res
}

func incomplete(plans []planstore.TeamPlan) []Incomplete {
	out := []Incomplete{}
	for _, p := range plans {
		switch {
		case p.Err != nil:
			out = append(out, Incomplete{p.ID, "agi cannot read it"})
		case p.SetAside > 0:
			out = append(out, Incomplete{p.ID, fmt.Sprintf("agi left out %d of its records or values", p.SetAside)})
		}
	}
	return out
}

var (
	prdID  = regexp.MustCompile(`\bPRD-[A-Z0-9][A-Z0-9-]*-[0-9]{3,}\b`)
	ruleID = regexp.MustCompile(`\bR[1-9][0-9]*\b`)
)

// tickets are the tickets of a plan in the order they were made.
func tickets(p planstore.TeamPlan) []Ticket {
	out := make([]Ticket, 0, len(p.Tickets))
	for _, t := range slices.SortedFunc(maps.Values(p.Tickets), planstore.TeamTicket.Compare) {
		epic := p.Epics[t.Epic]
		text := t.Title + "\n" + t.Outcome + "\n" + t.DoneWhen
		prds := ids(prdID, text)
		if len(prds) == 0 {
			prds = ids(prdID, epic.Title+"\n"+epic.Goal+"\n"+epic.DoneWhen)
		}
		state := StateToDo
		switch t.Status {
		case "done":
			state = StateDone
		case "in_progress":
			state = StateInProgress
		}
		out = append(out, Ticket{Plan: p.ID, ID: t.ID, Tracker: t.Tracker, Title: t.Title, Epic: epic.Title, Sprint: t.Sprint, Status: t.Status,
			State: state, Points: t.Points, Assignee: t.Assignee, Repo: t.Repo, Due: t.Due, PRDs: prds, Rules: ids(ruleID, text)})
	}
	return out
}

// ids are the different matches of re in text, in the order of the text.
func ids(re *regexp.Regexp, text string) []string {
	out := []string{}
	for _, id := range re.FindAllString(text, -1) {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// Text renders the result as the text output of `run sprint tally`.
func (r Result) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %d points done, %d points in progress\n", r.Sprint, r.Points.Done, r.Points.InProgress)
	writeTickets(&b, r.Tickets, func(t Ticket) string { return strings.ReplaceAll(t.State, "_", " ") })
	for _, t := range r.Tickets {
		if t.State == StateLate {
			fmt.Fprintf(&b, "late: %s was done after the sprint ended on %s; its points count as in progress\n", plain(t.Name()), r.End)
		}
	}
	for _, e := range r.Excluded {
		fmt.Fprintf(&b, "excluded: %s of %s: %s\n", plain(e.ID), plain(e.Plan), e.Reason)
	}
	writeIncomplete(&b, r.Incomplete)
	return b.String()
}

// Text renders the backlog as the text output of `run sprint backlog`.
func (r Backlog) Text() string {
	var b strings.Builder
	if len(r.Tickets) == 0 {
		b.WriteString("no open tickets\n")
	}
	writeTickets(&b, r.Tickets, func(t Ticket) string {
		if t.Sprint == "" {
			return "-"
		}
		return plain(t.Sprint)
	})
	writeIncomplete(&b, r.Incomplete)
	return b.String()
}

func writeTickets(b *strings.Builder, list []Ticket, first func(Ticket) string) {
	firstW, nameW, ptW := 0, 0, 2
	for _, t := range list {
		firstW, nameW = max(firstW, len(first(t))), max(nameW, len(plain(t.Name())))
		ptW = max(ptW, len(strconv.Itoa(t.Points)))
	}
	for _, t := range list {
		fmt.Fprintf(b, "%-*s  %-*s  %*d  %s\n", firstW, first(t), nameW, plain(t.Name()), ptW, t.Points, plain(t.Title))
	}
}

func writeIncomplete(b *strings.Builder, list []Incomplete) {
	for _, p := range list {
		fmt.Fprintf(b, "incomplete: plan %s: %s\n", plain(p.Plan), p.Reason)
	}
}

func plain(s string) string { return planstore.PlainText(s, 0) }
