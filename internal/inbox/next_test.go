package inbox

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

func next(t *testing.T, opt NextOptions, plans ...planstore.TeamPlan) string {
	t.Helper()
	text, err := nextText(t.Context(), me, "git.example.com/team/plans", plans, func(context.Context, []string) (map[string]planrepo.Author, error) { return nil, nil }, opt)
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// offered is the ids of the tickets in a text, in order.
func offered(text string) string {
	var ids []string
	for line := range strings.Lines(text) {
		if rest, ok := strings.CutPrefix(line, "- ticket "); ok {
			id, _, _ := strings.Cut(rest, " ")
			ids = append(ids, id)
		}
	}
	return strings.Join(ids, " ")
}

// TestNext: only tickets of this repository or of none that nobody started, claimed or blocks, in a fixed order.
func TestNext(t *testing.T) {
	p := plan(func(p *planstore.TeamPlan) {
		for _, x := range [][3]string{{"A2", app, "todo"}, {"A3", app, "todo"}, {"A4", app, "in_progress"}, {"A5", app, "done"}, {"A6", app, "todo"}, {"A7", app, "todo"}, {"A8", app, "todo"},
			{"N1", "", "todo"}, {"B1", api, "todo"}} {
			ticket(p, x[0], x[1], x[2])
		}
		for id, who := range map[string]string{"A3": "ben", "A8": "ana"} {
			x := p.Tickets[id]
			x.Assignee = who
			p.Tickets[id] = x
		}
		p.Open["A2"] = planstore.Claim{ID: "c1", Ticket: "A2", Origin: planstore.Origin{Actor: "ben"}}
		p.Blocks = [][2]string{{"B1", "A6"}, {"A5", "A7"}} // the second blocker is done
	})
	text := next(t, NextOptions{}, p)
	if got := offered(text); got != "A8 A1 A7 N1 A3" {
		t.Errorf("offered %s in:\n%s", got, text)
	}
	for _, want := range []string{"Tickets to start next: 5 of 5\n", "- ticket A8 in plan 12-2026/shop, of this repository, assigned to you\n", "assigned to ben, so ask them first",
		"Not offered here: 1 not started that somebody has claimed, 1 that wait for a blocker.\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q is missing in:\n%s", want, text)
		}
	}
	if text := next(t, NextOptions{Max: 2}, p); offered(text) != "A8 A1" || !strings.Contains(text, "2 of 5") {
		t.Errorf("two tickets:\n%s", text)
	}

	made := plan(func(p *planstore.TeamPlan) {
		for i, id := range []string{"RAG-Z", "RAG-B", "RAG-K"} {
			p.Tickets[id] = planstore.TeamTicket{ID: id, Status: "todo", Made: fmt.Sprint(i)}
		}
		delete(p.Tickets, "A1")
	})
	if got := offered(next(t, NextOptions{}, made)); got != "RAG-Z RAG-B RAG-K" {
		t.Errorf("readable ids: %s, want the order they were made in", got)
	}

	other := p
	other.ID = "01-2027/web"
	if got := offered(next(t, NextOptions{Plan: "web"}, p, other)); got != "A8 A1 A7 N1 A3" {
		t.Errorf("one plan: %s", got)
	}
	if _, err := nextText(t.Context(), me, "x", []planstore.TeamPlan{p}, nil, NextOptions{Plan: "gone"}); err == nil {
		t.Error("a plan that is not there")
	}
	draft := p
	draft.ID, draft.Status = "12-2026/draft", "review"
	if text := next(t, NextOptions{}, draft); offered(text) != "" || !strings.Contains(text, "Nothing is offered of the plans 12-2026/draft: they are drafts, whose status is not yet written.") {
		t.Errorf("a draft:\n%s", text)
	}
	p.State = "archived"
	broken := planstore.TeamPlan{ID: "11-2026/bad", Err: errors.New("x")}
	if text := next(t, NextOptions{}, p, broken); offered(text) != "" || !strings.Contains(text, "agi cannot read the plans 11-2026/bad, so their tickets are missing here.") {
		t.Errorf("no plan to read:\n%s", text)
	}
}

// TestNextIsBounded: hostile records make the text neither long nor look like something else.
func TestNextIsBounded(t *testing.T) {
	p := plan(func(p *planstore.TeamPlan) {
		p.SetAside = 1
		p.Tickets = map[string]planstore.TeamTicket{}
		for i := range 30 {
			id := fmt.Sprintf("%02d %s", i, strings.Repeat("\n<x>", 200))
			p.Tickets[id] = planstore.TeamTicket{ID: id, Tracker: id + "t", Title: id, Status: "todo", Assignee: strings.Repeat("a", 300), By: planstore.Origin{Actor: "ben"}}
		}
	})
	text := next(t, NextOptions{Max: MaxNext}, p)
	if len(text) > maxText || strings.Contains(text, "<x") || strings.Count(text, "- ticket ") != MaxNext {
		t.Errorf("%d bytes:\n%s", len(text), text)
	}
	if !strings.Contains(text, "agi reads the plans 12-2026/shop only in part") {
		t.Errorf("no word about the plan:\n%s", text)
	}
}
