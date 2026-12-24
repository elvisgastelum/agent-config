package design_test

import (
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
	return home, a, oldInstallIn(t, a, home, "", ver)
}

// oldInstallIn is oldInstall at the scope whose skills are under root: the user's home, or
// project. others are saved and installed beside it.
func oldInstallIn(t *testing.T, a *app.App, root, project, ver string, others ...config.Entry) config.Config {
	t.Helper()
	installOnly(t, a, cfgOf(append([]config.Entry{entry(design.DesignItem, project, "frontend", "required")}, others...)...))

	skills := filepath.Join(root, ".claude", "skills")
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
	old := entry(design.DesignItem, project, "frontend", "required")
	raw := []byte(strings.Replace(string(cfgOf(append([]config.Entry{old}, others...)...).Marshal()),
		`"`+design.DesignItem+`"`, `"`+oldDesignItem+`"`, 1))
	if err := os.WriteFile(cfgFile, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	loaded, err := a.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Catalog) != 1+len(others) || loaded.Catalog[0].Item != design.DesignItem {
		t.Fatalf("catalog = %+v", loaded.Catalog)
	}
	return loaded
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

// The old item installed in a project moves to the new one there, and its actions keep one
// design section each; the user's scope is left alone.
func TestRenamedAtProjectScope(t *testing.T) {
	for name, apply := range map[string]func(*testing.T, *app.App, config.Config, string){
		"full re-apply": func(t *testing.T, a *app.App, cfg config.Config, _ string) { install(t, a, cfg) },
		"install of the new item": func(t *testing.T, a *app.App, cfg config.Config, project string) {
			installOnly(t, a, cfg, figmaKey(project))
		},
	} {
		t.Run(name, func(t *testing.T) {
			home, project := t.TempDir(), t.TempDir()
			a := newApp(home)
			installOnly(t, a, cfgOf(actionEntries("")...), actionKeys("")...)
			user := map[string]string{}
			for _, item := range actionItems {
				user[item] = readFile(t, actionPath(home, item))
			}

			cfg := oldInstallIn(t, a, project, project, "", actionEntries(project)...)
			apply(t, a, cfg, project)

			if !fileExists(skillPath(project)) {
				t.Error("the renamed skill is not installed")
			}
			checkOnlyRenamed(t, project, a)
			for _, item := range actionItems {
				if n := strings.Count(readFile(t, actionPath(project, item)), section); n != 1 {
					t.Errorf("%s holds the design section %d times", item, n)
				}
				if readFile(t, actionPath(home, item)) != user[item] {
					t.Errorf("user %s changed", item)
				}
			}
			if fileExists(skillPath(home)) {
				t.Error("the skill was installed at user scope")
			}
		})
	}
}

// bothInstalled leaves the files and records of the old and the new item at user scope, and
// saves an entry for each.
func bothInstalled(t *testing.T) (string, *app.App) {
	t.Helper()
	home, a, cfg := oldInstall(t, "")
	file := a.Paths().StatePaths().Manifest
	before, err := manifest.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	oldSkill := readFile(t, oldSkillFile(home))
	install(t, a, cfg)
	m, err := manifest.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range before.Records {
		if r.Item != nil && strings.HasPrefix(*r.Item, oldDesignItem+"@") {
			m.Records = append(m.Records, r)
		}
	}
	if err := manifest.Save(file, m); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(oldSkillFile(home)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldSkillFile(home), []byte(oldSkill), 0o644); err != nil {
		t.Fatal(err)
	}
	current := entry(design.DesignItem, "", "frontend", "required")
	both := strings.Replace(string(cfgOf(current, current).Marshal()),
		`"`+design.DesignItem+`"`, `"`+oldDesignItem+`"`, 1)
	if err := os.WriteFile(a.Paths().ConfigPath(), []byte(both), 0o644); err != nil {
		t.Fatal(err)
	}
	return home, a
}

func TestBothNamesInstalled(t *testing.T) {
	t.Run("full re-apply", func(t *testing.T) {
		home, a := bothInstalled(t)
		cfg, err := a.LoadConfig()
		if err != nil {
			t.Fatal(err)
		}
		install(t, a, cfg)
		if !fileExists(skillPath(home)) {
			t.Error("the renamed skill is not installed")
		}
		checkOnlyRenamed(t, home, a)
		saved, err := a.LoadConfig()
		if err != nil {
			t.Fatal(err)
		}
		if len(saved.Catalog) != 1 || saved.Catalog[0].Item != design.DesignItem {
			t.Errorf("catalog = %+v", saved.Catalog)
		}
	})
	t.Run("uninstall", func(t *testing.T) {
		home, a := bothInstalled(t)
		uninstall(t, a, figmaKey(""))
		if fileExists(skillPath(home)) || fileExists(oldSkillFile(home)) {
			t.Error("a skill file remains")
		}
		m, err := manifest.Load(a.Paths().StatePaths().Manifest)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range m.Records {
			if r.Item != nil && strings.Contains(*r.Item, "source-of-truth@") {
				t.Errorf("record remains: %s %s", *r.Item, r.Path)
			}
		}
		saved, err := a.LoadConfig()
		if err != nil {
			t.Fatal(err)
		}
		if len(saved.Catalog) != 0 {
			t.Errorf("catalog = %+v", saved.Catalog)
		}
	})
}

func TestUninstallKeepsEditedOldFile(t *testing.T) {
	home, a, _ := oldInstall(t, "")
	const edited = "edited by the user\n"
	if err := os.WriteFile(oldSkillFile(home), []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := a.UninstallSelection(app.Selection{Key: figmaKey("")}, false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(out.Kept(), func(r ops.UndoResult) bool { return r.Record.Path == oldSkillFile(home) }) {
		t.Errorf("kept = %+v", out.Kept())
	}
	if got := readFile(t, oldSkillFile(home)); got != edited {
		t.Errorf("old skill = %q", got)
	}
	cfg, err := a.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Catalog) != 1 || cfg.Catalog[0].Item != design.DesignItem {
		t.Fatalf("catalog = %+v", cfg.Catalog)
	}
	install(t, a, cfg)
	if got := readFile(t, oldSkillFile(home)); got != edited {
		t.Errorf("old skill after re-apply = %q", got)
	}
}

func TestRenamedRecordsAreNotUnknown(t *testing.T) {
	_, a, _ := oldInstall(t, "")
	unknown, err := a.UnknownItems()
	if err != nil {
		t.Fatal(err)
	}
	if len(unknown) != 0 {
		t.Errorf("unknown = %+v", unknown)
	}
	m, err := manifest.Load(a.Paths().StatePaths().Manifest)
	if err != nil {
		t.Fatal(err)
	}
	var old int
	for _, r := range m.Records {
		if r.Item != nil && *r.Item == oldDesignItem+"@user" {
			old++
			if !(app.Selection{Key: figmaKey("")}).Matches(r) {
				t.Errorf("selection misses %s", r.Path)
			}
		}
	}
	if old == 0 {
		t.Error("no record under the old id")
	}
	for _, scope := range []string{"", t.TempDir()} {
		if got := catalog.CurrentKey(catalog.EntryKey(oldDesignItem, scope)); got != figmaKey(scope) {
			t.Errorf("CurrentKey = %q, want %q", got, figmaKey(scope))
		}
	}
}
