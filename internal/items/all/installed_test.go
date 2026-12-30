package all_test

import (
	"testing"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/gitsafe/planttest"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// TestCommittedInstallCounts: every item installed in a project, for any one runtime, counts as
// installed for a teammate who has only the files, and no other item does.
func TestCommittedInstallCounts(t *testing.T) {
	newApp := func() *app.App {
		home := t.TempDir()
		return app.New(paths.New(map[string]string{"HOME": home, "USERPROFILE": home}, paths.Current(), nil))
	}
	for _, item := range catalog.All() {
		if item.UserOnly {
			continue
		}
		for _, rt := range tiers.Runtimes {
			if !item.Supports(rt) {
				continue
			}
			project := t.TempDir()
			planttest.Git(t, project, "init", "-q")
			owner := newApp()
			cfg := config.Default()
			cfg.Catalog = []config.Entry{{Item: item.ID, Project: project, Runtimes: []tiers.Runtime{rt}}}
			cfg.RepoTracking = map[string]string{project: "git"} // the setting that the track item writes
			plan, err := owner.BuildPlan(cfg, nil)
			if err != nil {
				t.Fatal(err)
			}
			if res, err := owner.Apply(cfg, plan); err != nil || len(res.Errors) > 0 {
				t.Fatalf("%s for %s: %v %v", item.ID, rt, err, res.Errors)
			}
			check := newApp().Installs(project, nil)
			for _, other := range catalog.All() {
				in, err := check.Find([]string{other.ID})
				if err != nil {
					t.Fatal(err)
				}
				scope := app.InstallScope("")
				if other.ID == item.ID {
					scope = app.InstalledCommitted
				}
				if in.Scope != scope {
					t.Errorf("%s installed for %s: %s has scope %q, want %q", item.ID, rt, other.ID, in.Scope, scope)
				}
			}
		}
	}
}
