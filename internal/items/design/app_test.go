package design_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/items/design"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/ops"
)

const oldDesignItem = "figma-source-of-truth"

// oldInstall makes home look like an install made before ACG-27: the skill folder and its
// records carry the old id figma-source-of-truth, recorded by version ver when it is not "",
// and the saved entry names the old id. It returns the app and the configuration it loads,
// which names the renamed item.
func oldInstall(t *testing.T, ver string) (string, *app.App, config.Config) {
	t.Helper()
	home := t.TempDir()
	a := newApp(home)
	installOnly(t, a, cfgOf(entry(design.DesignItem, "", "frontend", "required")), figmaKey(""))

	skills := filepath.Join(home, ".claude", "skills")
	if err := os.Rename(filepath.Join(skills, design.DesignItem), filepath.Join(skills, oldDesignItem)); err != nil {
		t.Fatal(err)
	}
	file := a.Paths().StatePaths().Manifest
	m, err := manifest.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range m.Records {
		if r.Item != nil && strings.HasPrefix(*r.Item, design.DesignItem+"@") {
			s := oldDesignItem + (*r.Item)[len(design.DesignItem):]
			r.Item = &s
			r.Path = strings.Replace(r.Path, filepath.FromSlash("/skills/"+design.DesignItem+"/"), filepath.FromSlash("/skills/"+oldDesignItem+"/"), 1)
			if ver != "" {
				v := ver
				r.Version = &v
			}
		}
	}
	if err := manifest.Save(file, m); err != nil {
		t.Fatal(err)
	}

	cfgFile := a.Paths().ConfigPath()
	if err := os.MkdirAll(filepath.Dir(cfgFile), 0o755); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]any{"version": 1, "catalog": []any{map[string]any{
		"item":     oldDesignItem,
		"runtimes": []string{"claude"},
		"settings": map[string]string{"frontend": "required"},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgFile, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := a.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Catalog) != 1 || loaded.Catalog[0].Item != design.DesignItem {
		t.Fatalf("catalog = %+v", loaded.Catalog)
	}
	return home, a, loaded
}

// oldSkillFile is the SKILL.md the old item wrote.
func oldSkillFile(home string) string {
	return filepath.Join(home, ".claude", "skills", oldDesignItem, "SKILL.md")
}

// checkOnlyRenamed fails unless the old skill folder holds no file, no record names the old
// item, and every record is ok.
func checkOnlyRenamed(t *testing.T, home string, a *app.App) {
	t.Helper()
	err := filepath.WalkDir(filepath.Join(home, ".claude", "skills", oldDesignItem), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			t.Errorf("old skill file remains: %s", p)
		}
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	status, err := a.Status()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range status {
		if s.Record.Item != nil && strings.HasPrefix(*s.Record.Item, oldDesignItem+"@") {
			t.Errorf("old record remains: %s %s", *s.Record.Item, s.Record.Path)
		}
		if s.State != ops.StateOK {
			t.Errorf("status %s: %s", s.Record.Path, s.State)
		}
	}
}

// A config saved before ACG-27 names the item figma-source-of-truth: it loads as the renamed
// item, and a re-apply retires the old skill folder the previous install made.
func TestFigmaSourceOfTruthRenamed(t *testing.T) {
	// "" is a record with no version; 99.0.0 one recorded by a build that sorts above this one,
	// such as a stable release before a switch to a prerelease channel: a renamed item is
	// retired whatever version recorded it.
	for _, ver := range []string{"", "99.0.0"} {
		t.Run("full re-apply, version "+ver, func(t *testing.T) {
			home, a, cfg := oldInstall(t, ver)
			install(t, a, cfg)
			if !fileExists(skillPath(home)) {
				t.Error("the renamed skill is not installed")
			}
			checkOnlyRenamed(t, home, a)
		})
	}
	t.Run("install of the new item", func(t *testing.T) {
		home, a, cfg := oldInstall(t, "")
		installOnly(t, a, cfg, figmaKey(""))
		if !fileExists(skillPath(home)) {
			t.Error("the renamed skill is not installed")
		}
		checkOnlyRenamed(t, home, a)
	})
	t.Run("a modified old file follows the conflict rules", func(t *testing.T) {
		home, a, cfg := oldInstall(t, "")
		if err := os.WriteFile(oldSkillFile(home), []byte("edited by the user\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		plan, err := a.BuildPlan(cfg, nil)
		if err != nil {
			t.Fatal(err)
		}
		var planned bool
		for _, o := range plan.Ops {
			if o.Op.Item == oldDesignItem+"@user" && o.Op.Path == oldSkillFile(home) && o.Action == ops.ActionRemove {
				planned = true
			}
		}
		if !planned {
			t.Fatal("the old skill is not planned for removal")
		}
		res, err := a.Apply(cfg, plan)
		if err != nil {
			t.Fatal(err)
		}
		// As for any removal on apply, the changed file is left in place, said so, and no
		// longer managed.
		if len(res.Errors) != 0 {
			t.Errorf("apply errors: %v", res.Errors)
		}
		if !slices.ContainsFunc(res.Notes, func(n string) bool {
			return strings.Contains(n, oldSkillFile(home)) && strings.Contains(n, "left as you changed it")
		}) {
			t.Errorf("notes = %v", res.Notes)
		}
		if got := readFile(t, oldSkillFile(home)); got != "edited by the user\n" {
			t.Errorf("modified old skill = %q", got)
		}
	})
}

// `uninstall figma-source-of-truth` names the renamed item, and removes both its records and
// the ones the old item left.
func TestUninstallOldID(t *testing.T) {
	home, a, cfg := oldInstall(t, "")
	install(t, a, cfg)
	item, project, err := a.CatalogTarget(oldDesignItem, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if item.ID != design.DesignItem || project != "" {
		t.Fatalf("target = %s %q", item.ID, project)
	}
	uninstall(t, a, catalog.EntryKey(item.ID, project))
	if fileExists(skillPath(home)) {
		t.Error("the renamed skill is still installed")
	}
	checkOnlyRenamed(t, home, a)
	status, err := a.Status()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range status {
		if s.Record.Item != nil && strings.HasPrefix(*s.Record.Item, design.DesignItem+"@") {
			t.Errorf("record remains: %s %s", *s.Record.Item, s.Record.Path)
		}
	}
}

// The old item's records left by an install made before ACG-27 go with an uninstall of the
// renamed item that never re-applied.
func TestUninstallRetiresOldRecords(t *testing.T) {
	home, a, _ := oldInstall(t, "")
	item, _, err := a.CatalogTarget(oldDesignItem, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	uninstall(t, a, catalog.EntryKey(item.ID, ""))
	checkOnlyRenamed(t, home, a)
}
