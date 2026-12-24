package prd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/items/planning"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// The package leaves registration to internal/items/all; the tests register the composer here.
func TestMain(m *testing.M) {
	catalog.RegisterComposer(Composer)
	os.Exit(m.Run())
}

// planningGoldenFiles are the goldens of the planning action composed with prd installed.
var planningGoldenFiles = map[tiers.Runtime]string{
	tiers.Claude:   "claude/planning-SKILL.md",
	tiers.OpenCode: "opencode/planning.md",
	tiers.Codex:    "codex/planning-SKILL.md",
	tiers.Pi:       "pi/planning.md",
}

// planningText renders the planning action's text for a runtime with the given catalog.
func planningText(t *testing.T, cfg config.Config, rt tiers.Runtime) string {
	t.Helper()
	home := t.TempDir()
	p := paths.New(map[string]string{"HOME": home}, paths.Posix(), func() string { return home })
	ctx := catalog.Context{Config: cfg, Paths: p}
	for _, op := range planning.Item().Ops(ctx, config.Entry{Item: planning.Planning}, rt) {
		if op.Kind != manifest.KindFile {
			continue
		}
		base := filepath.Base(op.Path)
		if base == "planning.md" || (base == "SKILL.md" && filepath.Base(filepath.Dir(op.Path)) == planning.Planning) {
			return op.Content
		}
	}
	t.Fatalf("%s: no planning action op", rt)
	return ""
}

func TestPlanningGoldenPRD(t *testing.T) {
	for rt, file := range planningGoldenFiles {
		cfg := config.Default()
		cfg.Catalog = append(cfg.Catalog, config.Entry{Item: PRD, Runtimes: []tiers.Runtime{rt}})
		got := planningText(t, cfg, rt)
		for _, want := range []string{
			"## PRD input",
			"agent-config prd find <PRD id|url>",
			"`ready` or `building`",
			"When it is `draft`, stop",
			"When it is `shipped`, stop",
			"When it is `archived`, stop",
			"Never write, move or commit the PRD file",
			"`prd:<id>#rN`",
			"cites its R#",
			"**Coverage check.**",
			"While a live R# has no story, the draft fails",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: composed planning text lacks %q", rt, want)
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

// planning repeats the prd id to pick its hint, since it cannot import this package.
func TestPlanningPRDItemID(t *testing.T) {
	if planning.PRDItem != PRD {
		t.Errorf("planning.PRDItem is %q, the prd item is %q", planning.PRDItem, PRD)
	}
}

// With prd installed, the hint of the runtimes that show one names the optional PRD argument.
func TestPlanningHintPRD(t *testing.T) {
	for _, rt := range []tiers.Runtime{tiers.Claude, tiers.Pi} {
		cfg := config.Default()
		cfg.Catalog = append(cfg.Catalog, config.Entry{Item: PRD, Runtimes: []tiers.Runtime{rt}})
		got := planningText(t, cfg, rt)
		want := "argument-hint: \"[fix | ticket | feat | epic | project] <what to plan> | <PRD id|url>\"\n"
		if !strings.Contains(got, want) {
			t.Errorf("%s: planning with prd lacks the hint %q", rt, want)
		}
	}
}

// Without prd installed, the hint stays as before.
func TestPlanningHintWithoutPRD(t *testing.T) {
	for _, rt := range []tiers.Runtime{tiers.Claude, tiers.Pi} {
		got := planningText(t, config.Default(), rt)
		want := "argument-hint: \"[fix | ticket | feat | epic | project] <what to plan>\"\n"
		if !strings.Contains(got, want) {
			t.Errorf("%s: planning without prd lacks the hint %q", rt, want)
		}
		if strings.Contains(got, "PRD id|url") {
			t.Errorf("%s: planning without prd names the PRD argument", rt)
		}
	}
}

// Without prd installed at the scope, planning carries no PRD input section.
func TestPlanningWithoutPRD(t *testing.T) {
	for rt := range planningGoldenFiles {
		cfg := config.Default()
		got := planningText(t, cfg, rt)
		if got != planning.PlanningMarkdown(rt, planningModels(cfg, rt)) {
			t.Errorf("%s: planning without prd differs from the plain planning text", rt)
		}
		if strings.Contains(got, "## PRD input") {
			t.Errorf("%s: planning without prd has the PRD input section", rt)
		}
	}
}

// A prd entry at another scope does not reach planning (catalog.Compose's same-scope rule).
func TestPlanningPRDOtherScope(t *testing.T) {
	cfg := config.Default()
	cfg.Catalog = append(cfg.Catalog, config.Entry{Item: PRD, Project: "/tmp/other", Runtimes: []tiers.Runtime{tiers.Claude}})
	got := planningText(t, cfg, tiers.Claude)
	if strings.Contains(got, "## PRD input") {
		t.Error("a project-scope prd entry added its section to user-scope planning")
	}
	if strings.Contains(got, "PRD id|url") {
		t.Error("a project-scope prd entry changed the user-scope planning hint")
	}
}

// planningModels are the models planning's ops render with, built as planningOps builds them.
func planningModels(cfg config.Config, rt tiers.Runtime) content.Models {
	tm := cfg.Tiers[rt]
	return content.Models{
		Fast:     catalog.ModelName(rt, tm, "", tiers.Fast),
		Balanced: catalog.ModelName(rt, tm, tm[tiers.Balanced].Effort, tiers.Balanced),
		Deep:     catalog.ModelName(rt, tm, tm[tiers.Deep].Effort, tiers.Deep),
	}
}
