package all_test

import (
	"slices"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	_ "github.com/elvisgastelum/agent-config/internal/items/all"
)

// TestCatalogOrder pins the registry to the 0.26 catalog: every item once, in CATALOG order.
func TestCatalogOrder(t *testing.T) {
	want := []string{"model-ladder", "kaneo", "commit", "continue", "brief", "planning", "prd", "sprint", "t3-code-integration", "design-source-of-truth", "statusline", "bypass-permissions", "fix-claude-code-permissions"}
	var got []string
	for _, it := range catalog.Items() {
		got = append(got, it.ID)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("catalog.Items() = %v, want %v", got, want)
	}
}

// TestPRDAndSprintAreExperimental pins prd and sprint as experimental (ACG-35): a stable build
// hides them from the catalog, an experimental build lists them.
func TestPRDAndSprintAreExperimental(t *testing.T) {
	for _, id := range []string{"prd", "sprint"} {
		it, ok := catalog.Lookup(id)
		if !ok {
			t.Fatalf("catalog.Lookup(%q) found nothing", id)
		}
		if got := it.EffectiveMaturity(); got != catalog.MaturityExperimental {
			t.Errorf("%s maturity = %q, want %q", id, got, catalog.MaturityExperimental)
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
	for _, c := range []struct {
		channel string
		want    bool
	}{{"stable", false}, {"development", false}, {"experimental", true}} {
		ids := listed(c.channel)
		for _, id := range []string{"prd", "sprint"} {
			if got := slices.Contains(ids, id); got != c.want {
				t.Errorf("channel %s lists %s = %v, want %v", c.channel, id, got, c.want)
			}
		}
	}
}
