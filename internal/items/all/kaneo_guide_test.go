package all_test

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/cli"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/items/guide"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/startup"
	"github.com/elvisgastelum/agent-config/internal/tiers"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// guideSkills is where the guide's skill goes for the user.
var guideSkills = map[tiers.Runtime]string{
	tiers.Claude:   "HOME/.claude/skills/agi/SKILL.md",
	tiers.OpenCode: "HOME/.config/opencode/skills/agi/SKILL.md",
	tiers.Codex:    "HOME/.codex/skills/agi/SKILL.md",
	tiers.Pi:       "HOME/.pi/agent/skills/agi/SKILL.md",
}

// newGuidedKaneoBox is a newKaneoBox for a release after v0.36.0 that ships the guide.
func newGuidedKaneoBox(t *testing.T) *kaneoBox {
	t.Helper()
	b := newKaneoBox(t)
	old := version.Version
	app.DefaultItem, version.Version = config.GuideItem, "0.99.0"
	t.Cleanup(func() { app.DefaultItem, version.Version = "", old })
	return b
}

// onlyProject takes the user's items out, as if v0.36.0 had installed the kaneo item in the repository alone.
func (b *kaneoBox) onlyProject() {
	b.t.Helper()
	b.setConfig(func(cfg map[string]any) { cfg["catalog"] = cfg["catalog"].([]any)[2:] })
	path := filepath.Join(b.home, ".local", "state", "agent-config", "manifest.json")
	var m map[string]any
	if err := json.Unmarshal([]byte(readText(b.t, path)), &m); err != nil {
		b.t.Fatal(err)
	}
	m["records"] = slices.DeleteFunc(m["records"].([]any), func(r any) bool {
		return r.(map[string]any)["item"] != "kaneo@"+b.project
	})
	text, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		b.t.Fatal(err)
	}
	writeText(b.t, path, string(text)+"\n")
	for _, name := range []string{".claude", ".claude.json", ".codex", ".pi", ".config/opencode"} {
		if err := os.RemoveAll(filepath.Join(b.home, name)); err != nil {
			b.t.Fatal(err)
		}
	}
}

// start is the silent re-apply at the start of agi, and what it says.
func (b *kaneoBox) start() string {
	b.t.Helper()
	var out bytes.Buffer
	if err := startup.Reapply(app.New(paths.FromOS()), &out); err != nil {
		b.t.Fatal(err)
	}
	return out.String()
}

// wantGuide checks the saved entry of the guide and its skills: for these runtimes, or none.
func (b *kaneoBox) wantGuide(rts ...tiers.Runtime) {
	b.t.Helper()
	var got []config.Entry
	for _, e := range b.config().Catalog {
		if e.Item == guide.ID {
			got = append(got, e)
		}
	}
	switch {
	case len(rts) == 0:
		if len(got) != 0 {
			b.t.Errorf("guide entries = %+v, want none", got)
		}
	case len(got) != 1 || got[0].Project != "" || !got[0].Automatic || !slices.Equal(got[0].Runtimes, rts):
		b.t.Errorf("guide entries = %+v, want an automatic one for %v", got, rts)
	}
	files := b.files()
	for rt, name := range guideSkills {
		if _, has := files[name]; has != slices.Contains(rts, rt) {
			b.t.Errorf("%s: there = %v", name, has)
		}
	}
}

// updates are the ways a new agi re-applies what v0.36.0 saved. Each returns what it printed.
var updates = map[string]func(*kaneoBox) string{
	"start-up": (*kaneoBox).start,
	// The child of self-update re-applies at its start, and then as the install that it is.
	"self-update": func(b *kaneoBox) string {
		if needed, err := startup.ForceReapply(paths.FromOS()); err != nil || !needed {
			b.t.Fatalf("needed = %v, %v", needed, err)
		}
		b.t.Setenv(startup.EnvRefresh, "1")
		return b.agi(cli.ExitOK, "install", "--yes") + b.stderr
	},
}

// The kaneo item of the user moves into track and the guide comes beside it, for the same agents and in the same files.
func TestKaneoMigrationBringsTheGuide(t *testing.T) {
	for name, update := range updates {
		t.Run(name, func(t *testing.T) {
			b := newGuidedKaneoBox(t)
			before := b.files()
			out := update(b)
			if n := strings.Count(out, "guide was added too"); n != 1 {
				t.Errorf("the guide is named %d times: %q", n, out)
			}
			b.wantGuide(tiers.Runtimes...)
			if e := b.entry(""); e == nil || e.MigratedFrom != "" || e.Automatic || b.config().Plans.Tracking != "kaneo" {
				t.Errorf("track entry %+v, tracking %q", e, b.config().Plans.Tracking)
			}
			if e := b.entry(b.project); e == nil || e.MigratedFrom != "kaneo" {
				t.Errorf("project entry %+v", e)
			}
			if !b.hasKaneo(false) || !b.hasKaneo(true) {
				t.Error("the Kaneo install is gone")
			}
			want := slices.Sorted(maps.Values(guideSkills))
			want = append(want, userInstructions...)
			slices.Sort(want)
			if got := changed(before, b.files()); !slices.Equal(got, want) {
				t.Errorf("changed %v, want %v", got, want)
			}
			after := b.files()
			for _, name := range userInstructions {
				for _, block := range []string{"BEGIN agent-config:kaneo", "BEGIN agent-config:guide"} {
					if n := strings.Count(after[name], block); n != 1 {
						t.Errorf("%s has %q %d times", name, block, n)
					}
				}
			}
			if out := b.start(); out != "" {
				t.Errorf("the next start says %q", out)
			}
			b.reapplied()

			// Without the guide, an update brings neither it nor the kaneo item back.
			b.agi(cli.ExitOK, "uninstall", "guide", "--yes")
			version.Version = "0.99.1"
			b.start()
			b.reapplied()
			b.wantGuide()
			if !b.hasKaneo(false) || !b.hasKaneo(true) || b.entry("") == nil {
				t.Error("removing the guide took the Kaneo install along")
			}
		})
	}
}

// With the kaneo item in a repository alone, no update writes anything for the user: no guide, no tracking, no file.
func TestKaneoMigrationInAProjectAlone(t *testing.T) {
	for name, update := range updates {
		t.Run(name, func(t *testing.T) {
			b := newGuidedKaneoBox(t)
			b.onlyProject()
			// The start-up re-apply saves a configuration that still has retired names.
			b.setConfig(func(cfg map[string]any) {
				cfg["components"] = config.Components
				delete(cfg, "reviewTiers")
			})
			// An agent on the PATH is no reason to add the guide either.
			bin := t.TempDir()
			if err := os.WriteFile(filepath.Join(bin, "claude"), []byte("#!/bin/sh\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin)
			before := b.files()
			if out := update(b); strings.Contains(out, "guide") {
				t.Errorf("it says %q", out)
			}
			after := b.files()
			if got := changed(before, after); len(got) != 0 {
				t.Errorf("changed %v", got)
			}
			const saved = "HOME/.config/agent-config/config.json"
			if name == "start-up" && before[saved] != after[saved] {
				t.Errorf("the configuration was saved:\n%s", after[saved])
			}
			b.wantGuide()
			cfg := b.config()
			if len(cfg.Catalog) != 1 || cfg.Catalog[0].Project != b.project || cfg.Catalog[0].MigratedFrom != "kaneo" || cfg.Plans.Tracking != "" {
				t.Errorf("catalog %+v, tracking %q", cfg.Catalog, cfg.Plans.Tracking)
			}
			if !b.hasKaneo(true) {
				t.Error("the Kaneo install is gone")
			}
			version.Version = "0.99.1"
			if out := b.start(); out != "" || len(changed(before, b.files())) != 0 {
				t.Errorf("the next version says %q and changed %v", out, changed(before, b.files()))
			}
		})
	}
}

// A guide that the user removed stays away while the kaneo item moves over. The configuration of v0.36.0 holds the
// removal after a self-update --restore.
func TestKaneoMigrationKeepsTheGuideRemoved(t *testing.T) {
	for _, c := range []struct {
		name    string
		removed []any
		want    []tiers.Runtime
	}{
		{"from all agents", []any{"claude", "opencode", "codex", "pi"}, nil},
		{"from one", []any{"codex"}, []tiers.Runtime{tiers.Claude, tiers.OpenCode, tiers.Pi}},
	} {
		for name, update := range updates {
			t.Run(c.name+", "+name, func(t *testing.T) {
				b := newGuidedKaneoBox(t)
				b.setConfig(func(cfg map[string]any) { cfg[config.GuideRemovedKey] = c.removed })
				out := update(b)
				if got := strings.Contains(out, "guide was added too"); got != (c.want != nil) {
					t.Errorf("it says %q", out)
				}
				b.wantGuide(c.want...)
				if e := b.entry(""); e == nil || b.config().Plans.Tracking != "kaneo" || !b.hasKaneo(false) {
					t.Errorf("track entry %+v, tracking %q", e, b.config().Plans.Tracking)
				}
				if got := len(b.config().GuideRemoved); got != len(c.removed) {
					t.Errorf("%d removals are remembered, want %d", got, len(c.removed))
				}
				b.reapplied()
			})
		}
	}
}

// An entry that waits for a choice of the user stays as it is, and the guide comes all the same.
func TestKaneoMigrationUndecidedBringsTheGuide(t *testing.T) {
	for name, update := range updates {
		t.Run(name, func(t *testing.T) {
			b := newGuidedKaneoBox(t)
			b.setConfig(func(cfg map[string]any) { cfg["plans"] = map[string]any{"tracking": "git"} })
			before := b.files()
			out := update(b)
			// The child of self-update names the choice at its start and again as a warning of the install.
			if n := strings.Count(out, "guide was added too"); n != 1 || !strings.Contains(out, "track (user) was left as it is") {
				t.Errorf("the guide is named %d times: %q", n, out)
			}
			b.wantGuide(tiers.Runtimes...)
			if e := b.entry(""); e == nil || e.MigratedFrom != "kaneo" || b.config().Plans.Tracking != "git" || !b.hasKaneo(false) {
				t.Errorf("track entry %+v, tracking %q", e, b.config().Plans.Tracking)
			}
			after := b.files()
			for _, name := range userInstructions {
				start, _, _ := strings.Cut(before[name], "<!-- END agent-config:kaneo")
				if !strings.Contains(after[name], start) {
					t.Errorf("the Kaneo rules changed in %s", name)
				}
			}
		})
	}
}

// The old name of the item works as any other install: it brings the guide for the user, and none in a repository.
func TestKaneoByItsOldNameAndTheGuide(t *testing.T) {
	b := newGuidedKaneoBox(t)
	for _, dir := range []string{b.home, b.project} {
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	install := []string{"install", "kaneo", "--url", "https://kaneo.example.com", "--runtime", "claude", "--yes"}
	b.agi(cli.ExitOK, append(install, "--project", b.project)...)
	b.wantGuide()
	if !b.hasKaneo(true) || b.hasKaneo(false) {
		t.Error("the install in the repository is not there alone")
	}
	b.agi(cli.ExitOK, install...)
	b.wantGuide(tiers.Claude)
	if e := b.entry(""); e == nil || e.MigratedFrom != "" || b.config().Plans.Tracking != "kaneo" || !b.hasKaneo(false) {
		t.Errorf("track entry %+v, tracking %q", e, b.config().Plans.Tracking)
	}
	b.agi(cli.ExitOK, "uninstall", "kaneo", "--project", b.project, "--yes")
	if out := b.agi(cli.ExitOK, "uninstall", "kaneo", "--yes") + b.stderr; !strings.Contains(out, "agi uninstall guide") {
		t.Errorf("it does not say that the guide stays: %q", out)
	}
	b.wantGuide(tiers.Claude)
	if b.hasKaneo(false) || b.hasKaneo(true) {
		t.Error("the Kaneo install is still there")
	}
}
