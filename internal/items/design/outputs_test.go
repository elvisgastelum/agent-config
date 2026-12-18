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

// The skill shows the migration SQL and the three sections show the migration line (ACG-28).
func TestMigrationTexts(t *testing.T) {
	s := Resolved{Modes: DefaultModes, HumanReview: []string{"design-led"}}
	skill := SkillMarkdown(s)
	for _, want := range []string{MigrationSQL(), MigrationCheck, BackupSuffix} {
		if !strings.Contains(skill, want) {
			t.Errorf("skill lacks %q", want)
		}
	}
	for name, got := range map[string]string{"planning": PlanningSection(s), "brief": BriefSection(s), "continue": ContinueSection(s)} {
		if !strings.Contains(got, MigrationLine+"\n") {
			t.Errorf("%s section lacks the migration line", name)
		}
		if strings.Contains(got, "figma_") && !strings.Contains(got, MigrationLine) {
			t.Errorf("%s section still names a figma_ table outside the migration line", name)
		}
	}
	for _, n := range []string{"figma_tracks", "figma_designs", "figma_elements", "figma_states", "figma_requirements", "figma_trace", "figma_gates", "figma_gaps"} {
		for name, got := range map[string]string{"planning": PlanningSection(s), "brief": BriefSection(s), "continue": ContinueSection(s)} {
			if strings.Contains(strings.ReplaceAll(got, MigrationLine, ""), n) {
				t.Errorf("%s section names %s", name, n)
			}
		}
	}
}
