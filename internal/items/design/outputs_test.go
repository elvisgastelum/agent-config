package design

import (
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/content"
)

func TestOutputs(t *testing.T) {
	outs := Outputs()
	if err := content.CheckOutputs("design", outs); err != nil {
		t.Fatal(err)
	}
	if len(outs) != 4 {
		t.Errorf("got %d outputs, want 4", len(outs))
	}
}

// The skill keeps the note about a store made before the rename, and no section names a
// figma_ table (ACG-28).
func TestMigrationTexts(t *testing.T) {
	s := Resolved{Modes: DefaultModes, HumanReview: []string{"design-led"}}
	skill := SkillMarkdown(s)
	for _, want := range []string{"A store made before the rename", BackupSuffix} {
		if !strings.Contains(skill, want) {
			t.Errorf("skill lacks %q", want)
		}
	}
	names := []string{"figma_"}
	for _, table := range Tables() {
		names = append(names, table.Legacy)
	}
	for name, got := range map[string]string{"planning": PlanningSection(s), "brief": BriefSection(s), "continue": ContinueSection(s)} {
		for _, n := range names {
			if strings.Contains(got, n) {
				t.Errorf("%s section names %s", name, n)
			}
		}
	}
}
