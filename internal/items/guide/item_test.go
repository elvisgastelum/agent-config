package guide_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/content"
	guidetext "github.com/elvisgastelum/agent-config/internal/guide"
	"github.com/elvisgastelum/agent-config/internal/items/guide"
	"github.com/elvisgastelum/agent-config/internal/ops"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

func TestMain(m *testing.M) {
	catalog.Register(guide.Item())
	os.Exit(m.Run())
}

type env struct {
	a    *app.App
	home string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	home := t.TempDir()
	p := paths.New(map[string]string{"HOME": home}, paths.Posix(), func() string { return home })
	a := app.New(p)
	a.Cwd = t.TempDir()
	return &env{a: a, home: home}
}

func cfgFor(rts ...tiers.Runtime) config.Config {
	c := config.Default()
	c.Catalog = []config.Entry{{Item: guide.ID, Runtimes: rts}}
	return c
}

func (e *env) plan(t *testing.T, cfg config.Config) app.Plan {
	t.Helper()
	p, err := e.a.BuildPlan(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func (e *env) install(t *testing.T, cfg config.Config) {
	t.Helper()
	res, err := e.a.Apply(cfg, e.plan(t, cfg))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) != 0 {
		t.Fatalf("apply errors: %v", res.Errors)
	}
}

func (e *env) uninstall(t *testing.T, force bool, rts ...tiers.Runtime) app.UninstallOutcome {
	t.Helper()
	sel := app.Selection{Key: catalog.EntryKey(guide.ID, ""), Runtimes: rts}
	out, err := e.a.UninstallSelection(sel, force)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.RestoreErrors) != 0 {
		t.Fatalf("restore errors: %v", out.RestoreErrors)
	}
	return out
}

func (e *env) where(rt tiers.Runtime) catalog.Layout {
	return catalog.LayoutFor(e.a.Paths(), rt, "")
}

func (e *env) skill(rt tiers.Runtime) string {
	return filepath.Join(e.where(rt).Skills, "agi", "SKILL.md")
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// installed checks that the runtime has the skill and exactly one block.
func (e *env) installed(t *testing.T, rt tiers.Runtime) {
	t.Helper()
	if got := read(t, e.skill(rt)); got != guidetext.Text() {
		t.Errorf("%s skill differs from the guide text", rt)
	}
	text := read(t, e.where(rt).Instructions)
	markers := catalog.BlockMarkers(guide.ID, false)
	if n := strings.Count(text, markers[0]); n != 1 {
		t.Errorf("%s: %d blocks, want 1", rt, n)
	}
	if !strings.Contains(text, guide.InstructionsBlock()) {
		t.Errorf("%s instructions lack the block: %q", rt, text)
	}
}

// removed checks that the runtime has neither the skill nor the block.
func (e *env) removed(t *testing.T, rt tiers.Runtime) {
	t.Helper()
	if exists(e.skill(rt)) {
		t.Errorf("%s skill remains", rt)
	}
	p := e.where(rt).Instructions
	if exists(p) && strings.Contains(read(t, p), catalog.BlockMarkers(guide.ID, false)[0]) {
		t.Errorf("%s block remains", rt)
	}
}

func TestInstallAndUninstallPerRuntime(t *testing.T) {
	const user = "# My notes\n\nKeep this.\n"
	for _, rt := range tiers.Runtimes {
		t.Run(string(rt), func(t *testing.T) {
			e := newEnv(t)
			instructions := e.where(rt).Instructions
			put(t, instructions, user)
			e.install(t, cfgFor(rt))
			e.installed(t, rt)

			text := read(t, instructions)
			if !strings.Contains(text, user[:len(user)-1]) {
				t.Errorf("user text lost: %q", text)
			}
			markers := catalog.BlockMarkers(guide.ID, false)
			begin, end := strings.Index(text, markers[0]), strings.Index(text, markers[1])
			if begin < 0 || end < begin {
				t.Fatalf("no block in %q", text)
			}
			block := guide.InstructionsBlock()
			for name, s := range map[string]string{"text": block, "block with markers": text[begin : end+len(markers[1])]} {
				if len(s) > 400 {
					t.Errorf("%s is %d bytes, over 400", name, len(s))
				}
			}
			for _, want := range []string{"installed here", "no loaded skill", "`agi guide`", "`agi --help`"} {
				if !strings.Contains(block, want) {
					t.Errorf("block lacks %q", want)
				}
			}

			p := e.plan(t, cfgFor(rt))
			if len(p.Ops) != 2 {
				t.Errorf("%d ops, want 2", len(p.Ops))
			}
			for _, o := range p.Ops {
				if o.Action != ops.ActionUnchanged {
					t.Errorf("%s: action = %s, want unchanged", o.Op.Label, o.Action)
				}
			}

			e.uninstall(t, false)
			e.removed(t, rt)
			if got := read(t, instructions); got != user {
				t.Errorf("instructions = %q, want %q", got, user)
			}
		})
	}
}

func TestPaths(t *testing.T) {
	cases := []struct {
		rt                  tiers.Runtime
		skill, instructions string
	}{
		{tiers.Claude, ".claude/skills/agi/SKILL.md", ".claude/CLAUDE.md"},
		{tiers.OpenCode, ".config/opencode/skills/agi/SKILL.md", ".config/opencode/AGENTS.md"},
		{tiers.Codex, ".codex/skills/agi/SKILL.md", ".codex/AGENTS.md"},
		{tiers.Pi, ".pi/agent/skills/agi/SKILL.md", ".pi/agent/AGENTS.md"},
	}
	for _, c := range cases {
		t.Run(string(c.rt), func(t *testing.T) {
			e := newEnv(t)
			e.install(t, cfgFor(c.rt))
			for _, rel := range []string{c.skill, c.instructions} {
				if p := filepath.Join(e.home, filepath.FromSlash(rel)); !exists(p) {
					t.Errorf("%s not written", rel)
				}
			}
		})
	}
}

func TestItemFields(t *testing.T) {
	it := guide.Item()
	if it.ID != "guide" || !it.UserOnly || it.Maturity != "" || it.EffectiveMaturity() != catalog.MaturityStable || len(it.Settings) != 0 {
		t.Errorf("item = %+v", it)
	}
	for _, rt := range tiers.Runtimes {
		if !it.Supports(rt) {
			t.Errorf("%s not supported", rt)
		}
	}
	if w := it.WhenToUse; w == "" || strings.Contains(w, "\n") || len(w) > 70 {
		t.Errorf("WhenToUse = %q (%d bytes)", w, len(w))
	}
}

func TestOutputs(t *testing.T) {
	if err := content.CheckOutputs("guide", guide.Outputs()); err != nil {
		t.Fatal(err)
	}
}

// backedUp says whether some backup file holds exactly text.
func (e *env) backedUp(t *testing.T, text string) bool {
	t.Helper()
	found := false
	err := filepath.WalkDir(e.a.Paths().StatePaths().Backups, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		found = found || read(t, p) == text
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestUserSkillFolderIsRestored(t *testing.T) {
	const mine, notes = "my own agi skill\n", "my notes\n"
	for _, rt := range tiers.Runtimes {
		t.Run(string(rt), func(t *testing.T) {
			e := newEnv(t)
			skill := e.skill(rt)
			other := filepath.Join(filepath.Dir(skill), "notes.md")
			put(t, skill, mine)
			put(t, other, notes)

			e.install(t, cfgFor(rt))
			e.installed(t, rt)
			if !e.backedUp(t, mine) {
				t.Error("no backup of the user's skill")
			}
			if got := read(t, other); got != notes {
				t.Errorf("notes.md = %q", got)
			}

			e.uninstall(t, false)
			if got := read(t, skill); got != mine {
				t.Errorf("skill = %q, want %q", got, mine)
			}
			if got := read(t, other); got != notes {
				t.Errorf("notes.md = %q", got)
			}
		})
	}
}

func TestUninstallOneRuntime(t *testing.T) {
	for _, gone := range tiers.Runtimes {
		t.Run(string(gone), func(t *testing.T) {
			e := newEnv(t)
			e.install(t, cfgFor(tiers.Runtimes...))
			e.uninstall(t, false, gone)
			for _, rt := range tiers.Runtimes {
				if rt == gone {
					e.removed(t, rt)
				} else {
					e.installed(t, rt)
				}
			}
			e.uninstall(t, false)
			for _, rt := range tiers.Runtimes {
				e.removed(t, rt)
			}
		})
	}
}

func TestEditedSkillIsKeptUntilForce(t *testing.T) {
	for _, rt := range tiers.Runtimes {
		t.Run(string(rt), func(t *testing.T) {
			e := newEnv(t)
			e.install(t, cfgFor(rt))
			put(t, e.skill(rt), "edited\n")

			if out := e.uninstall(t, false); len(out.Kept()) == 0 {
				t.Error("no file kept")
			}
			if got := read(t, e.skill(rt)); got != "edited\n" {
				t.Errorf("skill = %q", got)
			}
			e.uninstall(t, true)
			e.removed(t, rt)

			e.install(t, cfgFor(rt))
			e.installed(t, rt)
		})
	}
}
