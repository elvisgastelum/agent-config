package prd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/items/design"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// designGoldenFiles are the goldens of the design-source-of-truth skill composed with prd installed.
var designGoldenFiles = map[tiers.Runtime]string{
	tiers.Claude:   "claude/design-SKILL.md",
	tiers.OpenCode: "opencode/design.md",
	tiers.Codex:    "codex/design-SKILL.md",
	tiers.Pi:       "pi/design.md",
}

// designText renders the design skill's text for a runtime with the given catalog.
func designText(t *testing.T, cfg config.Config, rt tiers.Runtime) string {
	t.Helper()
	home := t.TempDir()
	p := paths.New(map[string]string{"HOME": home}, paths.Posix(), func() string { return home })
	ctx := catalog.Context{Config: cfg, Paths: p}
	for _, op := range design.Item().Ops(ctx, config.Entry{Item: design.DesignItem}, rt) {
		if op.Kind == manifest.KindFile && filepath.Base(op.Path) == "SKILL.md" {
			return op.Content
		}
	}
	t.Fatalf("%s: no design skill op", rt)
	return ""
}

func TestDesignGoldenPRD(t *testing.T) {
	for rt, file := range designGoldenFiles {
		cfg := config.Default()
		cfg.Catalog = append(cfg.Catalog, config.Entry{Item: PRD, Runtimes: []tiers.Runtime{rt}})
		got := designText(t, cfg, rt)
		for _, want := range []string{
			"## PRD rules",
			"agent-config prd find",
			"agent-config products list --json",
			"design_root",
			"prd:<id>#rN",
			"`" + gueypactionCmd(rt) + "`",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: composed design text lacks %q", rt, want)
			}
		}
		path := filepath.Join("testdata", file)
		if *update {
			if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(want) != got {
			t.Errorf("%s differs from the rendered text; run go test -update", path)
		}
	}
}

// gueypactionCmd is the runtime's /prd command form, as the section renders it.
func gueypactionCmd(rt tiers.Runtime) string {
	switch rt {
	case tiers.Codex:
		return "$prd"
	}
	return "/prd"
}

// Without prd installed at the scope, the design skill is unchanged.
func TestDesignWithoutPRD(t *testing.T) {
	for rt := range designGoldenFiles {
		cfg := config.Default()
		got := designText(t, cfg, rt)
		if got != design.SkillMarkdown(design.Settings(nil)) {
			t.Errorf("%s: design skill without prd differs from the plain skill text", rt)
		}
	}
}

// A prd entry at another scope does not reach the design skill.
func TestDesignPRDOtherScope(t *testing.T) {
	cfg := config.Default()
	cfg.Catalog = append(cfg.Catalog, config.Entry{Item: PRD, Project: "/tmp/other", Runtimes: []tiers.Runtime{tiers.Claude}})
	if strings.Contains(designText(t, cfg, tiers.Claude), "## PRD rules") {
		t.Error("a project-scope prd entry added its section to the user-scope design skill")
	}
}
