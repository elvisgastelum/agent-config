package all_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	_ "github.com/elvisgastelum/agent-config/internal/items/all"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// composeInstall plans and applies keys the way the CLI install does: with the composed items added.
func composeInstall(t *testing.T, a *app.App, cfg config.Config, keys ...string) {
	t.Helper()
	plan, err := a.BuildPlan(cfg, catalog.WithComposed(cfg, keys))
	if err != nil {
		t.Fatal(err)
	}
	res, err := a.Apply(cfg, plan)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) != 0 {
		t.Fatalf("apply errors: %v", res.Errors)
	}
}

func readSprint(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func kaneoEntry(project string) config.Entry {
	e := config.Entry{Item: "track", MigratedFrom: "kaneo", Project: project, Runtimes: []tiers.Runtime{tiers.Claude}}
	e.Settings.Set("url", "https://kaneo.example.com")
	return e
}

// Kaneo adds nothing to the action: the tally reads the plan repo and no tracker.
func TestSprintHasNoKaneoSection(t *testing.T) {
	home := t.TempDir()
	p := paths.New(map[string]string{"HOME": home}, paths.Posix(), func() string { return home })
	a := app.New(p)
	file := filepath.Join(home, ".claude", "skills", "sprint", "SKILL.md")
	cfg := config.Default()

	cfg.Catalog = append(cfg.Catalog, config.Entry{Item: "sprint", Runtimes: []tiers.Runtime{tiers.Claude}})
	composeInstall(t, a, cfg, catalog.EntryKey("sprint", ""))
	plain := readSprint(t, file)
	if strings.Contains(plain, "## Kaneo") {
		t.Error("sprint alone has a ## Kaneo section")
	}

	cfg.Catalog = append(cfg.Catalog, kaneoEntry(""))
	composeInstall(t, a, cfg, catalog.EntryKey("track", ""))
	if got := readSprint(t, file); got != plain {
		t.Error("installing kaneo changed the sprint text")
	}

	if _, err := a.UninstallSelection(app.Selection{Key: catalog.EntryKey("track", "")}, false); err != nil {
		t.Fatal(err)
	}
	if got := readSprint(t, file); got != plain {
		t.Error("uninstalling kaneo changed the sprint text")
	}
}

// An installed action of before has a Kaneo section, which the next apply takes out.
func TestSprintReplacesOldKaneoSection(t *testing.T) {
	home := t.TempDir()
	p := paths.New(map[string]string{"HOME": home}, paths.Posix(), func() string { return home })
	a := app.New(p)
	file := filepath.Join(home, ".claude", "skills", "sprint", "SKILL.md")
	cfg := config.Default()
	cfg.Catalog = append(cfg.Catalog, config.Entry{Item: "sprint", Runtimes: []tiers.Runtime{tiers.Claude}}, kaneoEntry(""))
	keys := []string{catalog.EntryKey("sprint", ""), catalog.EntryKey("track", "")}
	composeInstall(t, a, cfg, keys...)
	plain := readSprint(t, file)

	old := plain + "\n## Kaneo\n\nRead the status changes with `list_task_activity`.\n"
	if err := os.WriteFile(file, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	composeInstall(t, a, cfg, keys...)
	if got := readSprint(t, file); got != plain {
		t.Errorf("the apply left the old text:\n%s", got)
	}
}
