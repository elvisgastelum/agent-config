package design_test

import (
	"testing"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/items/design"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// A composer adds its lines to the design skill only at its own scope: a user-scope composer
// does not reach a project's committed skill, and a project-scope one leaves the user's alone.
func TestComposerAddsToSkillOnlyAtSameScope(t *testing.T) {
	const item, line = "test-design-composer", "composed by the test composer"
	defer catalog.RegisterTemporary(catalog.Item{ID: item,
		Ops: func(catalog.Context, config.Entry, tiers.Runtime) []manifest.Op { return nil }})()
	defer catalog.RegisterComposerTemporary(catalog.Composer{Item: item, Targets: []string{design.DesignItem},
		Section: func(catalog.Context, config.Entry, string, tiers.Runtime) (string, bool) { return line, true }})()
	for _, at := range []string{"project", "user"} {
		t.Run(at, func(t *testing.T) {
			home, project := t.TempDir(), t.TempDir()
			same, other := project, home
			scope := project
			if at == "user" {
				same, other, scope = home, project, ""
			}
			a := newApp(home)
			cfg := cfgOf(entry(design.DesignItem, ""), entry(design.DesignItem, project), entry(item, scope))
			installOnly(t, a, cfg, figmaKey(""), figmaKey(project))
			contains(t, "same-scope skill", readFile(t, skillPath(same)), line)
			notContains(t, "other-scope skill", readFile(t, skillPath(other)), line)
		})
	}
}
