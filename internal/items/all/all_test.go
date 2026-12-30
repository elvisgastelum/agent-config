package all_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	_ "github.com/elvisgastelum/agent-config/internal/items/all"
)

// TestCatalogOrder pins the registry to the 0.26 catalog: every item once, in CATALOG order.
func TestCatalogOrder(t *testing.T) {
	want := []string{"model-ladder", "kaneo", "commit", "continue", "brief", "planning", "prd", "sprint", "mcp-server", "t3-code-integration", "design-source-of-truth", "statusline", "bypass-permissions", "fix-claude-code-permissions", "guide"}
	var got []string
	for _, it := range catalog.Items() {
		got = append(got, it.ID)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("catalog.Items() = %v, want %v", got, want)
	}
}

var channels = []string{"stable", "development", "experimental"}

// listed is the ids of the items the channel lists.
func listed(channel string) []string {
	defer catalog.SetChannel(channel)()
	var ids []string
	for _, it := range catalog.Items() {
		ids = append(ids, it.ID)
	}
	return ids
}

// TestPRDAndSprintAreStable pins prd and sprint as ordinary items: every channel lists them, stable included.
func TestPRDAndSprintAreStable(t *testing.T) {
	for _, id := range []string{"prd", "sprint"} {
		it, ok := catalog.Lookup(id)
		if !ok {
			t.Fatalf("catalog.Lookup(%q) found nothing", id)
		}
		if got := it.EffectiveMaturity(); got != catalog.MaturityStable {
			t.Errorf("%s maturity = %q, want %q", id, got, catalog.MaturityStable)
		}
	}
	for _, channel := range channels {
		ids := listed(channel)
		for _, id := range []string{"prd", "sprint"} {
			if !slices.Contains(ids, id) {
				t.Errorf("channel %s does not list %s", channel, id)
			}
		}
	}
}

// TestGuideShips pins the guide as a stable, user-only item that only this agi has.
func TestGuideShips(t *testing.T) {
	it, ok := catalog.Lookup("guide")
	if !ok {
		t.Fatal(`catalog.Lookup("guide") found nothing`)
	}
	if !it.UserOnly || it.Maturity != "" || it.EffectiveMaturity() != catalog.MaturityStable {
		t.Errorf("UserOnly = %v, Maturity = %q", it.UserOnly, it.Maturity)
	}
	if !slices.Contains(catalog.GoOnly, "guide") {
		t.Errorf("catalog.GoOnly = %v, without guide", catalog.GoOnly)
	}
	for _, channel := range channels {
		if !slices.Contains(listed(channel), "guide") {
			t.Errorf("channel %s does not list guide", channel)
		}
	}
}

// maxWhenToUse is the longest line, in bytes, that says when to use an item.
const maxWhenToUse = 70

// whenToUseProblem says what is wrong with the item's line, "" when nothing is.
func whenToUseProblem(item catalog.Item) string {
	switch line := item.WhenToUse; {
	case strings.TrimSpace(line) == "":
		return item.ID + ": WhenToUse is blank"
	case strings.ContainsAny(line, "\r\n"):
		return item.ID + ": WhenToUse has a line break"
	case len(line) > maxWhenToUse:
		return fmt.Sprintf("%s: WhenToUse is %d bytes, over %d", item.ID, len(line), maxWhenToUse)
	}
	return ""
}

func TestWhenToUse(t *testing.T) {
	for _, item := range catalog.All() {
		if p := whenToUseProblem(item); p != "" {
			t.Error(p)
		}
	}
}

func TestWhenToUseProblem(t *testing.T) {
	for _, c := range []struct{ line, want string }{
		{"", "x: WhenToUse is blank"},
		{"  ", "x: WhenToUse is blank"},
		{strings.Repeat("a", 70), ""},
		{strings.Repeat("a", 71), "x: WhenToUse is 71 bytes, over 70"},
		{"one\ntwo", "x: WhenToUse has a line break"},
	} {
		if got := whenToUseProblem(catalog.Item{ID: "x", WhenToUse: c.line}); got != c.want {
			t.Errorf("whenToUseProblem(%q) = %q, want %q", c.line, got, c.want)
		}
	}
}
