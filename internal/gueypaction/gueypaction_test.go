package gueypaction

import (
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

func TestActionCommand(t *testing.T) {
	if got := ActionCommand(tiers.Codex, "prd"); got != "$prd" {
		t.Errorf("codex = %q", got)
	}
	if got := ActionCommand(tiers.Claude, "prd"); got != "/prd" {
		t.Errorf("claude = %q", got)
	}
}

func TestActionFrontmatter(t *testing.T) {
	fm := ActionFrontmatter(tiers.Claude, "prd", "Sum.", "[x]")
	for _, want := range []string{"name: prd", "disable-model-invocation: true", `argument-hint: "[x]"`, "run with /prd."} {
		if !strings.Contains(fm, want) {
			t.Errorf("claude frontmatter lacks %q: %s", want, fm)
		}
	}
	if strings.Contains(ActionFrontmatter(tiers.Codex, "prd", "S.", "[x]"), "argument-hint") {
		t.Error("codex frontmatter has an argument hint")
	}
}

func TestActionOpsPaths(t *testing.T) {
	p := paths.New(map[string]string{"HOME": "/h"}, paths.Posix(), func() string { return "/h" })
	for rt, want := range map[tiers.Runtime]int{tiers.Claude: 1, tiers.OpenCode: 1, tiers.Codex: 2, tiers.Pi: 1} {
		if got := len(ActionOps(p, rt, "", "prd", "text", "prd")); got != want {
			t.Errorf("%s: %d ops, want %d", rt, got, want)
		}
	}
	if ops := ActionOps(p, tiers.Codex, "", "prd", "t", "prd"); ops[1].Content != CodexPolicy {
		t.Errorf("codex policy op = %q", ops[1].Content)
	}
}
