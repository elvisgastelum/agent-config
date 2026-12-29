package workflows_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/commands"
	"github.com/elvisgastelum/agent-config/internal/guide/card"
	"github.com/elvisgastelum/agent-config/internal/guide/workflows"
	_ "github.com/elvisgastelum/agent-config/internal/items/all"
)

// headings are the headings each card must have, by page name.
var headings = map[string][]string{
	"idea-to-tickets":     {"Facts and decisions", "Plan store", "Gaps before drafting", "Tickets", "Build later", "Example"},
	"delegation":          {"Write the brief", "Keep it yourself", "Rungs", "Verify and review", "Example"},
	"parallel-waves":      {"Cut the tickets", "Read the waves", "Work apart", "Merge one at a time", "Example"},
	"saving-context":      {"What fills a session", "Send out or keep", "Who does what", "Ask and read small", "Hand off", "Example"},
	"team-tracking":       {"One source of truth", "Take a ticket", "Finish it", "Share the plan", "Coming later", "Example"},
	"requests-to-sprints": {"Write the PRD", "Ready or not", "Fill the sprint", "Make tickets", "Example"},
	"design-first":        {"The design decides", "Get the exact links", "Ask what is missing", "Trace and compare", "Modes", "Example"},
}

// faults compares an index with the cards and returns what does not match.
func faults(index []workflows.Entry, cards []card.Card) []string {
	var out []string
	summaries := map[string]string{}
	for _, c := range cards {
		summaries[c.Name] = c.Summary
	}
	listed := map[string]bool{}
	for _, e := range index {
		summary, ok := summaries[e.Page]
		switch {
		case listed[e.Page]:
			out = append(out, e.Page+": listed twice")
		case !ok:
			out = append(out, e.Page+": an index line with no card")
		case summary != e.Summary:
			out = append(out, e.Page+": the summary differs from the card")
		}
		listed[e.Page] = true
	}
	for _, c := range cards {
		if !listed[c.Name] {
			out = append(out, c.Name+": a card with no index line")
		}
	}
	return out
}

// load returns the embedded cards.
func load(t *testing.T) []card.Card {
	t.Helper()
	cards, err := workflows.Cards()
	if err != nil {
		t.Fatal(err)
	}
	return cards
}

func TestFaults(t *testing.T) {
	a := card.Card{Name: "a", Summary: "A"}
	b := card.Card{Name: "b", Summary: "B"}
	lineA := workflows.Entry{Page: "a", Summary: "A"}
	for _, c := range []struct {
		name  string
		index []workflows.Entry
		cards []card.Card
		want  []string
	}{
		{"good", []workflows.Entry{lineA}, []card.Card{a}, nil},
		{"no line", []workflows.Entry{lineA}, []card.Card{a, b}, []string{"b: a card with no index line"}},
		{"no card", []workflows.Entry{lineA, {Page: "b", Summary: "B"}}, []card.Card{a}, []string{"b: an index line with no card"}},
		{"twice", []workflows.Entry{lineA, lineA}, []card.Card{a}, []string{"a: listed twice"}},
		{"summary", []workflows.Entry{{Page: "a", Summary: "B"}}, []card.Card{a}, []string{"a: the summary differs from the card"}},
	} {
		if got := faults(c.index, c.cards); !slices.Equal(got, c.want) {
			t.Errorf("%s: faults = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestIndex(t *testing.T) {
	cards := load(t)
	for _, f := range faults(workflows.Index(), cards) {
		t.Error(f)
	}
	if got := len(workflows.Index()); got != 7 {
		t.Errorf("%d entries, want 7", got)
	}
	for _, e := range workflows.Index() {
		if _, ok := catalog.Lookup(e.Item); !ok {
			t.Errorf("%s: no catalog item %q", e.Page, e.Item)
		}
		for _, c := range cards {
			if c.Name == e.Page && !strings.Contains(c.Text, "`"+e.Item+"`") {
				t.Errorf("%s: the card does not name its item `%s`", e.Page, e.Item)
			}
		}
	}
}

func TestCards(t *testing.T) {
	unavailable := func(path string) bool {
		_, c, _, ok := commands.Find(strings.Fields(path))
		return ok && c.Unavailable
	}
	for _, c := range load(t) {
		want, ok := headings[c.Name]
		if !ok {
			t.Errorf("%s: add its required headings to the headings map of this test", c.Name)
			continue
		}
		if !slices.Contains(want, "Example") {
			t.Errorf("%s: its required headings lack %q", c.Name, "Example")
		}
		for _, f := range card.Check(c, 4096, want, unavailable) {
			t.Error(f)
		}
	}
}
