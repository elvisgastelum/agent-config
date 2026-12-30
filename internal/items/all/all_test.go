package all_test

import (
	"slices"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	_ "github.com/elvisgastelum/agent-config/internal/items/all"
)

// TestCatalogOrder pins the registry to the 0.26 catalog: every item once, in CATALOG order.
func TestCatalogOrder(t *testing.T) {
	want := []string{"model-ladder", "kaneo", "commit", "continue", "brief", "planning", "prd", "sprint", "track", "mcp-server", "t3-code-integration", "design-source-of-truth", "statusline", "bypass-permissions", "fix-claude-code-permissions"}
	var got []string
	for _, it := range catalog.Items() {
		got = append(got, it.ID)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("catalog.Items() = %v, want %v", got, want)
	}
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
	listed := func(channel string) []string {
		defer catalog.SetChannel(channel)()
		var ids []string
		for _, it := range catalog.Items() {
			ids = append(ids, it.ID)
		}
		return ids
	}
	for _, channel := range []string{"stable", "development", "experimental"} {
		ids := listed(channel)
		for _, id := range []string{"prd", "sprint"} {
			if !slices.Contains(ids, id) {
				t.Errorf("channel %s does not list %s", channel, id)
			}
		}
	}
}
