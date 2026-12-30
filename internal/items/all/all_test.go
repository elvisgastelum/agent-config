package all_test

import (
	"fmt"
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
	want := []string{"model-ladder", "kaneo", "commit", "continue", "brief", "planning", "prd", "sprint", "track", "mcp-server", "t3-code-integration", "design-source-of-truth", "statusline", "bypass-permissions", "fix-claude-code-permissions", "guide"}
	var got []string
	for _, it := range catalog.Items() {
		got = append(got, it.ID)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("catalog.Items() = %v, want %v", got, want)
	}
}

var channels = []string{"stable", "development", "experimental"}

// listed is the ids of the items the channel lists.
func listed(channel string) []string {
	defer catalog.SetChannel(channel)()
	var ids []string
	for _, it := range catalog.Items() {
		ids = append(ids, it.ID)
	}
	return ids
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
	for _, channel := range channels {
		ids := listed(channel)
		for _, id := range []string{"prd", "sprint"} {
			if !slices.Contains(ids, id) {
				t.Errorf("channel %s does not list %s", channel, id)
			}
		}
	}
}

// TestGuideShips pins the guide as a stable, user-only item that only this agi has.
func TestGuideShips(t *testing.T) {
	it, ok := catalog.Lookup("guide")
	if !ok {
		t.Fatal(`catalog.Lookup("guide") found nothing`)
	}
	if !it.UserOnly || it.Maturity != "" || it.EffectiveMaturity() != catalog.MaturityStable {
		t.Errorf("UserOnly = %v, Maturity = %q", it.UserOnly, it.Maturity)
	}
	if !slices.Contains(catalog.GoOnly, "guide") {
		t.Errorf("catalog.GoOnly = %v, without guide", catalog.GoOnly)
	}
	for _, channel := range channels {
		if !slices.Contains(listed(channel), "guide") {
			t.Errorf("channel %s does not list guide", channel)
		}
	}
}

// maxWhenToUse is the longest line, in bytes, that says when to use an item.
const maxWhenToUse = 70

// whenToUseProblem says what is wrong with the item's line, "" when nothing is.
func whenToUseProblem(item catalog.Item) string {
	switch line := item.WhenToUse; {
	case strings.TrimSpace(line) == "":
		return item.ID + ": WhenToUse is blank"
	case strings.ContainsAny(line, "\r\n"):
		return item.ID + ": WhenToUse has a line break"
	case len(line) > maxWhenToUse:
		return fmt.Sprintf("%s: WhenToUse is %d bytes, over %d", item.ID, len(line), maxWhenToUse)
	}
	return ""
}

func TestWhenToUse(t *testing.T) {
	for _, item := range catalog.All() {
		if p := whenToUseProblem(item); p != "" {
			t.Error(p)
		}
	}
}

func TestWhenToUseProblem(t *testing.T) {
	for _, c := range []struct{ line, want string }{
		{"", "x: WhenToUse is blank"},
		{"  ", "x: WhenToUse is blank"},
		{strings.Repeat("a", 70), ""},
		{strings.Repeat("a", 71), "x: WhenToUse is 71 bytes, over 70"},
		{"one\ntwo", "x: WhenToUse has a line break"},
	} {
		if got := whenToUseProblem(catalog.Item{ID: "x", WhenToUse: c.line}); got != c.want {
			t.Errorf("whenToUseProblem(%q) = %q, want %q", c.line, got, c.want)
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
