package cards

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/commands"
	"github.com/elvisgastelum/agent-config/internal/guide/card"
)

// headings are the headings each concept card must have.
var headings = map[string][]string{
	"guards":          {"What blocks what", "When a call is refused", "Leave a mode"},
	"plan-repo":       {"Work in it", "When a line warns", "Only the user"},
	"plans":           {"When to start one", "Read and write", "What git holds", "Progress and sharing"},
	"scopes":          {"User scope", "Project scope", "User only", "See and remove"},
	"troubleshooting": {"Look first", "A command does not run", "Nothing changed after an install", "An uninstall kept files"},
	"updates":         {"Two ways to update", "Channels", "What is re-applied", "Go back"},
}

func TestCards(t *testing.T) {
	list, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	unavailable := func(path string) bool {
		_, c, _, ok := commands.Find(strings.Fields(path))
		return ok && c.Unavailable
	}
	var names []string
	for _, c := range list {
		names = append(names, c.Name)
		for _, fault := range card.Check(c, Limit, headings[c.Name], unavailable) {
			t.Error(fault)
		}
	}
	if want := slices.Sorted(maps.Keys(headings)); !slices.Equal(names, want) {
		t.Errorf("cards = %q, want %q", names, want)
	}
}
