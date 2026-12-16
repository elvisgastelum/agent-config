package prd

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

var update = flag.Bool("update", false, "rewrite testdata")

var goldenFiles = map[tiers.Runtime]string{
	tiers.Claude:   "claude/SKILL.md",
	tiers.OpenCode: "opencode/prd.md",
	tiers.Codex:    "codex/SKILL.md",
	tiers.Pi:       "pi/prd.md",
}

func TestGolden(t *testing.T) {
	for rt, file := range goldenFiles {
		path := filepath.Join("testdata", file)
		got := PRDMarkdown(rt)
		if *update {
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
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

func TestInstall(t *testing.T) {
	home := t.TempDir()
	p := paths.New(map[string]string{"HOME": home}, paths.Posix(), func() string { return home })
	ctx := catalog.Context{Config: config.Default(), Paths: p}
	want := map[tiers.Runtime][]string{
		tiers.Claude: {
			filepath.Join(p.ClaudeDir(), "skills", "prd", "SKILL.md"),
			filepath.Join(p.ClaudeDir(), "settings.json"),
		},
		tiers.OpenCode: {filepath.Join(p.OpencodeDir(), "commands", "prd.md")},
		tiers.Codex: {
			filepath.Join(p.CodexDir(), "skills", "prd", "SKILL.md"),
			filepath.Join(p.CodexDir(), "skills", "prd", "agents", "openai.yaml"),
		},
		tiers.Pi: {filepath.Join(p.PiDir(), "prompts", "prd.md")},
	}
	for rt, paths := range want {
		ops := Item().Ops(ctx, config.Entry{Item: PRD}, rt)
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
		tiers.Claude: {
			filepath.Join(skills(tiers.Claude), "prd", "SKILL.md"),
			filepath.Join(project, ".claude", "settings.json"),
		},
		tiers.OpenCode: {filepath.Join(project, ".opencode", "commands", "prd.md")},
		tiers.Codex: {
			filepath.Join(skills(tiers.Codex), "prd", "SKILL.md"),
			filepath.Join(skills(tiers.Codex), "prd", "agents", "openai.yaml"),
		},
		tiers.Pi: {filepath.Join(project, ".pi", "prompts", "prd.md")},
	}
	for rt, paths := range want {
		ops := Item().Ops(ctx, config.Entry{Item: PRD, Project: project}, rt)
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

func TestTemplate(t *testing.T) {
	tpl := Template()
	for _, want := range []string{"### R1\n**", "draft: true", "slices: []"} {
		if !strings.Contains(tpl, want) {
			t.Errorf("template lacks %q", want)
		}
	}
	doc, err := os.ReadFile("../../../docs/prd-template.md")
	if err != nil {
		t.Fatal(err)
	}
	const marker = "(frontmatter de 6.3)\n---\n"
	d := string(doc)
	i := strings.Index(d, marker)
	j := strings.LastIndex(d, "```")
	if i < 0 || j < i {
		t.Fatal("docs/prd-template.md has no fenced template")
	}
	docBody := d[i+len(marker) : j]
	k := strings.Index(tpl, "\n---\n\n")
	if k < 0 {
		t.Fatal("template has no frontmatter end")
	}
	if tplBody := tpl[k+len("\n---\n"):]; tplBody != docBody {
		t.Errorf("template body differs from docs/prd-template.md")
	}
}

func TestActionText(t *testing.T) {
	for _, rt := range tiers.Runtimes {
		text := PRDMarkdown(rt)
		ready := strings.Index(text, "Only then set the status to ready")
		review := strings.Index(text, "planner-deep")
		check := strings.Index(text, "agent-config prd check")
		if ready < 0 || review < 0 || check < 0 || review > ready || check > ready {
			t.Errorf("%s: review (%d) and check (%d) must come before ready (%d)", rt, review, check, ready)
		}
		for _, want := range []string{"agent-config products list --json", "prd_path", "agent-config prd id"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s: text lacks %q", rt, want)
			}
		}
	}
}

func TestCheckOutputs(t *testing.T) {
	if err := content.CheckOutputs("prd", Outputs()); err != nil {
		t.Error(err)
	}
}
