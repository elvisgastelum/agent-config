package all_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/content"
	_ "github.com/elvisgastelum/agent-config/internal/items/all"
	"github.com/elvisgastelum/agent-config/internal/jsonc"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// TestCatalogOrder pins the registry to the 0.26 catalog: every item once, in CATALOG order.
func TestCatalogOrder(t *testing.T) {
	want := []string{"model-ladder", "kaneo", "commit", "continue", "brief", "planning", "prd", "sprint", "track", "mcp-server", "t3-code-integration", "design-source-of-truth", "statusline", "bypass-permissions", "fix-claude-code-permissions"}
	var got []string
	for _, it := range catalog.Items() {
		got = append(got, it.ID)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("catalog.Items() = %v, want %v", got, want)
	}
}

// TestPRDAndSprintAreStable pins prd and sprint as ordinary items: every channel lists them, stable included.
func TestPRDAndSprintAreStable(t *testing.T) {
	for _, id := range []string{"prd", "sprint"} {
		it, ok := catalog.Lookup(id)
		if !ok {
			t.Fatalf("catalog.Lookup(%q) found nothing", id)
		}
		if got := it.EffectiveMaturity(); got != catalog.MaturityStable {
			t.Errorf("%s maturity = %q, want %q", id, got, catalog.MaturityStable)
		}
	}
	listed := func(channel string) []string {
		defer catalog.SetChannel(channel)()
		var ids []string
		for _, it := range catalog.Items() {
			ids = append(ids, it.ID)
		}
		return ids
	}
	for _, channel := range []string{"stable", "development", "experimental"} {
		ids := listed(channel)
		for _, id := range []string{"prd", "sprint"} {
			if !slices.Contains(ids, id) {
				t.Errorf("channel %s does not list %s", channel, id)
			}
		}
	}
}

// TestNoWriteToolIsApproved: no item allows a tool of agi's MCP server that writes in advance, in any form in which a
// runtime takes an approval. Only the entries of the guards, which deny them, and the texts for the agent name one.
func TestNoWriteToolIsApproved(t *testing.T) {
	server := regexp.QuoteMeta(content.MCPServer)
	names := regexp.MustCompile(`mcp__` + server + `(__|\b)|\b` + server + `[_./](` + strings.Join(content.MCPWriteTools(), "|") + `|\*)`)
	approves := regexp.MustCompile(`(?m)^\s*(approval_mode|default_tools_approval_mode|enabled_tools|autoApprove|alwaysAllow)\b`)
	home := t.TempDir()
	p := paths.New(map[string]string{"HOME": home, "USERPROFILE": home}, paths.Current(), nil)
	checked := 0
	for _, it := range catalog.Items() {
		for _, project := range []string{"", t.TempDir()} {
			if project != "" && it.UserOnly {
				continue
			}
			for _, rt := range tiers.Runtimes {
				if !it.Supports(rt) {
					continue
				}
				entry := config.Entry{Item: it.ID, Project: project, Runtimes: []tiers.Runtime{rt}}
				cfg := config.Default()
				cfg.Catalog = []config.Entry{entry}
				for _, op := range it.Ops(catalog.Context{Paths: p, Config: cfg}, entry, rt) {
					checked++
					text := op.Content
					if op.Value != nil {
						text += "\n" + jsonc.Marshal(op.Value)
					}
					if op.Kind == manifest.KindJSONHook {
						if op.Event == "PreToolUse" && !strings.HasSuffix(op.Args[len(op.Args)-1], "-guard") {
							t.Errorf("%s: a hook that is no guard runs before a tool: %v", it.ID, op.Args)
						}
						continue
					}
					if m := names.FindString(text); m != "" {
						t.Errorf("%s for %s: %s names %s", it.ID, rt, op.Label, m)
					}
					if it.ID == "mcp-server" && approves.MatchString(text) {
						t.Errorf("%s for %s approves tools: %s", it.ID, rt, text)
					}
				}
			}
		}
	}
	if checked < 50 {
		t.Errorf("only %d entries", checked)
	}
	// What a text is made of can also be there for a setting that is off here.
	err := fs.WalkDir(os.DirFS("../../.."), "content", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		text, err := os.ReadFile(filepath.Join("..", "..", "..", filepath.FromSlash(path)))
		if m := names.FindString(string(text)); m != "" {
			t.Errorf("%s names %s", path, m)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestActionsForbidWriteTools: only Claude Code has the guards, so the text of each action that plans names the tools.
func TestActionsForbidWriteTools(t *testing.T) {
	for _, id := range []string{"planning", "prd", "sprint"} {
		text, err := os.ReadFile(filepath.Join("..", "..", "..", "content", id, id+".md.tmpl"))
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(text), "\n") {
			if strings.HasPrefix(line, "- **No team writes over MCP.** Never call") {
				for _, tool := range append(content.MCPReadTools(), content.MCPWriteTools()...) {
					if !strings.Contains(line, "`"+tool+"`") {
						t.Errorf("%s does not name %s", id, tool)
					}
				}
				id = ""
			}
		}
		if id != "" {
			t.Errorf("the text of %s does not forbid the tools", id)
		}
	}
}
