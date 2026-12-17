package sprint

import (
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/paths"
	sprintpages "github.com/elvisgastelum/agent-config/internal/sprint"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

var update = flag.Bool("update", false, "rewrite testdata")

// The package leaves registration to internal/items/all; the tests register the composer here.
func TestMain(m *testing.M) {
	catalog.RegisterComposer(Composer)
	os.Exit(m.Run())
}

var goldenFiles = map[tiers.Runtime]string{
	tiers.Claude:   "claude/SKILL.md",
	tiers.OpenCode: "opencode/sprint.md",
	tiers.Codex:    "codex/SKILL.md",
	tiers.Pi:       "pi/sprint.md",
}

// kaneoFile is the golden of the action composed with kaneo installed.
func kaneoFile(file string) string {
	ext := filepath.Ext(file)
	return strings.TrimSuffix(file, ext) + "-kaneo" + ext
}

func checkGolden(t *testing.T, file, got string) {
	t.Helper()
	path := filepath.Join("testdata", file)
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != got {
		t.Errorf("%s differs from the rendered text; run go test -update", path)
	}
}

func TestGolden(t *testing.T) {
	for rt, file := range goldenFiles {
		got := SprintMarkdown(rt)
		if strings.Contains(got, "Kaneo") {
			t.Errorf("%s: plain text mentions Kaneo", rt)
		}
		checkGolden(t, file, got)
	}
}

func TestGoldenKaneo(t *testing.T) {
	home := t.TempDir()
	p := paths.New(map[string]string{"HOME": home}, paths.Posix(), func() string { return home })
	for rt, file := range goldenFiles {
		cfg := config.Default()
		cfg.Catalog = append(cfg.Catalog, config.Entry{Item: content.KaneoItem, Runtimes: []tiers.Runtime{rt}})
		ctx := catalog.Context{Config: cfg, Paths: p}
		ops := fileOps(Item().Ops(ctx, config.Entry{Item: Sprint}, rt))
		got := ops[0].Content
		for _, want := range []string{"## Kaneo", "list_task_activity"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: composed text lacks %q", rt, want)
			}
		}
		checkGolden(t, kaneoFile(file), got)
	}
}

// fileOps drops the hook ops: hook_test.go pins them.
func fileOps(ops []manifest.Op) []manifest.Op {
	var out []manifest.Op
	for _, op := range ops {
		if op.Kind != manifest.KindJSONHook {
			out = append(out, op)
		}
	}
	return out
}

func TestInstall(t *testing.T) {
	home := t.TempDir()
	p := paths.New(map[string]string{"HOME": home}, paths.Posix(), func() string { return home })
	ctx := catalog.Context{Config: config.Default(), Paths: p}
	want := map[tiers.Runtime][]string{
		tiers.Claude:   {filepath.Join(p.ClaudeDir(), "skills", "sprint", "SKILL.md")},
		tiers.OpenCode: {filepath.Join(p.OpencodeDir(), "commands", "sprint.md")},
		tiers.Codex: {
			filepath.Join(p.CodexDir(), "skills", "sprint", "SKILL.md"),
			filepath.Join(p.CodexDir(), "skills", "sprint", "agents", "openai.yaml"),
		},
		tiers.Pi: {filepath.Join(p.PiDir(), "prompts", "sprint.md")},
	}
	for rt, paths := range want {
		ops := fileOps(Item().Ops(ctx, config.Entry{Item: Sprint}, rt))
		if len(ops) != len(paths) {
			t.Fatalf("%s: %d ops, want %d", rt, len(ops), len(paths))
		}
		for i, op := range ops {
			if op.Path != paths[i] {
				t.Errorf("%s op %d path = %s, want %s", rt, i, op.Path, paths[i])
			}
		}
	}
}

func TestInstallProject(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	p := paths.New(map[string]string{"HOME": home}, paths.Posix(), func() string { return home })
	ctx := catalog.Context{Config: config.Default(), Paths: p}
	skills := func(rt tiers.Runtime) string { return catalog.LayoutFor(p, rt, project).Skills }
	want := map[tiers.Runtime][]string{
		tiers.Claude:   {filepath.Join(skills(tiers.Claude), "sprint", "SKILL.md")},
		tiers.OpenCode: {filepath.Join(project, ".opencode", "commands", "sprint.md")},
		tiers.Codex: {
			filepath.Join(skills(tiers.Codex), "sprint", "SKILL.md"),
			filepath.Join(skills(tiers.Codex), "sprint", "agents", "openai.yaml"),
		},
		tiers.Pi: {filepath.Join(project, ".pi", "prompts", "sprint.md")},
	}
	for rt, paths := range want {
		ops := fileOps(Item().Ops(ctx, config.Entry{Item: Sprint, Project: project}, rt))
		if len(ops) != len(paths) {
			t.Fatalf("%s: %d ops, want %d", rt, len(ops), len(paths))
		}
		for i, op := range ops {
			if op.Path != paths[i] {
				t.Errorf("%s op %d path = %s, want %s", rt, i, op.Path, paths[i])
			}
			if !strings.HasPrefix(op.Path, project) {
				t.Errorf("%s op %d path %s is outside the project", rt, i, op.Path)
			}
		}
	}
}

func TestActionText(t *testing.T) {
	for _, rt := range tiers.Runtimes {
		text := SprintMarkdown(rt)
		for _, want := range []string{
			"PRD frontmatter first", "Sprint page and roadmap second", "Stop on the first rejection",
			"agent-config sprint next", "agent-config sprint tally --json", "sprint-YYYY-01",
			"velocity_done", "velocity_in_progress", "roadmap.md", "Resumen para socios",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("%s: text lacks %q", rt, want)
			}
		}
		if strings.Index(text, "PRD frontmatter first") > strings.Index(text, "Sprint page and roadmap second") {
			t.Errorf("%s: PRD frontmatter must be pushed before the sprint page", rt)
		}
	}
}

func TestTemplates(t *testing.T) {
	cases := []struct {
		name, got, golden string
		want              []string
	}{
		{"page", PageTemplate(), "templates/sprint.md", []string{
			"| Producto | Entregable | Estado | PRD o proyectos |", "velocity_done:",
			"velocity_in_progress:", "### Resumen para socios (al cierre)",
		}},
		{"roadmap", RoadmapTemplate(), "templates/roadmap.md", []string{"## Ahora", "## Siguiente", "## Después"}},
		{"partner summary", PartnerSummaryTemplate(), "templates/partner-summary.md", []string{"- En producción:"}},
	}
	for _, c := range cases {
		for _, want := range c.want {
			if !strings.Contains(c.got, want) {
				t.Errorf("%s template lacks %q", c.name, want)
			}
		}
		if !strings.HasSuffix(c.got, "\n") || strings.HasSuffix(c.got, "\n\n") {
			t.Errorf("%s template must end with exactly one newline", c.name)
		}
		checkGolden(t, c.golden, c.got)
	}
}

// The page template's velocity keys are the ones the sprint page parser reads.
func TestPageFrontmatterRoundTrip(t *testing.T) {
	dir := t.TempDir()
	page := PageTemplate()
	if err := os.WriteFile(filepath.Join(dir, "sprint-2026-01.md"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := sprintpages.ReadPages(dir); err == nil {
		t.Error("the unmodified template parsed; its placeholders are not whole numbers")
	}
	page = regexp.MustCompile(`(?m)^velocity_done: .*$`).ReplaceAllString(page, "velocity_done: 13")
	page = regexp.MustCompile(`(?m)^velocity_in_progress: .*$`).ReplaceAllString(page, "velocity_in_progress: 5")
	if err := os.WriteFile(filepath.Join(dir, "sprint-2026-01.md"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	pages, err := sprintpages.ReadPages(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 1 {
		t.Fatalf("%d pages, want 1", len(pages))
	}
	if d := pages[0].VelocityDone; d == nil || *d != 13 {
		t.Errorf("VelocityDone = %v, want 13", d)
	}
	if p := pages[0].VelocityInProgress; p == nil || *p != 5 {
		t.Errorf("VelocityInProgress = %v, want 5", p)
	}
}

func TestCheckOutputs(t *testing.T) {
	if err := content.CheckOutputs("sprint", Outputs()); err != nil {
		t.Error(err)
	}
}
