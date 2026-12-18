package design_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/items/design"
	"github.com/elvisgastelum/agent-config/internal/manifest"
)

// A config saved before ACG-27 names the item figma-source-of-truth: it loads as the renamed
// item, and a re-apply retires the old skill folder the previous install made.
func TestFigmaSourceOfTruthRenamed(t *testing.T) {
	home := t.TempDir()
	a := newApp(home)
	cfg := cfgOf(entry(design.DesignItem, "", "frontend", "required"))
	installOnly(t, a, cfg, figmaKey(""))

	// Make the install look like the old item's: its folder and its records carry the old id.
	skills := filepath.Join(home, ".claude", "skills")
	if err := os.Rename(filepath.Join(skills, design.DesignItem), filepath.Join(skills, "figma-source-of-truth")); err != nil {
		t.Fatal(err)
	}
	file := a.Paths().StatePaths().Manifest
	m, err := manifest.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range m.Records {
		if r.Item != nil && strings.HasPrefix(*r.Item, design.DesignItem+"@") {
			s := "figma-source-of-truth" + (*r.Item)[len(design.DesignItem):]
			r.Item = &s
			r.Path = strings.Replace(r.Path, filepath.FromSlash("/skills/"+design.DesignItem+"/"), filepath.FromSlash("/skills/figma-source-of-truth/"), 1)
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
		"item":     "figma-source-of-truth",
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

	install(t, a, loaded)
	if !fileExists(skillPath(home)) {
		t.Error("the renamed skill is not installed")
	}
	err = filepath.WalkDir(filepath.Join(skills, "figma-source-of-truth"), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			t.Errorf("old skill file remains: %s", p)
		}
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	m, err = manifest.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range m.Records {
		if r.Item != nil && strings.HasPrefix(*r.Item, "figma-source-of-truth@") {
			t.Errorf("old record remains: %s %s", *r.Item, r.Path)
		}
	}
}
