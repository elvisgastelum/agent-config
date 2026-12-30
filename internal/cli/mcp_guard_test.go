package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/items/planning"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// TestGuardsDenyWriteTools: in a session of /planning, /prd or /sprint the hook as it is installed gets every call of a
// tool of agi's MCP server, and lets only those pass that are known to only read. An install of an agi that did not know
// the server gets there with the next one.
func TestGuardsDenyWriteTools(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	for _, k := range []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME", "CLAUDE_CONFIG_DIR"} {
		t.Setenv(k, "")
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Chdir(project)
	items := []string{"planning", "prd", "sprint"}
	install := func() map[string][]string { // by hook, its matchers
		t.Helper()
		p := paths.New(map[string]string{"HOME": home, "USERPROFILE": home}, paths.Current(), nil)
		a, cfg := app.New(p), config.Default()
		for _, item := range items {
			cfg.Catalog = append(cfg.Catalog, config.Entry{Item: item, Runtimes: []tiers.Runtime{tiers.Claude}})
		}
		plan, err := a.BuildPlan(cfg, nil)
		if err != nil {
			t.Fatal(err)
		}
		if res, err := a.Apply(cfg, plan); err != nil || len(res.Errors) > 0 {
			t.Fatal(err, res.Errors)
		}
		data, err := os.ReadFile(filepath.Join(p.ClaudeDir(), "settings.json"))
		if err != nil {
			t.Fatal(err)
		}
		var settings struct {
			Hooks map[string][]struct {
				Matcher string `json:"matcher"`
				Hooks   []struct {
					Args []string `json:"args"`
				} `json:"hooks"`
			} `json:"hooks"`
		}
		if err := json.Unmarshal(data, &settings); err != nil {
			t.Fatal(err)
		}
		out := map[string][]string{}
		for _, group := range settings.Hooks["PreToolUse"] {
			for _, h := range group.Hooks {
				name := h.Args[len(h.Args)-1]
				out[name] = append(out[name], group.Matcher)
			}
		}
		return out
	}

	now := planning.PlanningGuardMatcher
	before := strings.Replace(now, "|mcp__agi__.*", "", 1)
	if before == now {
		t.Fatalf("no tool of agi in %s", now)
	}
	planning.PlanningGuardMatcher = before
	defer func() { planning.PlanningGuardMatcher = now }()
	if got := install()["planning-guard"]; !slices.Equal(got, []string{before}) {
		t.Fatalf("the older install has %v", got)
	}
	planning.PlanningGuardMatcher = now
	installed := install()

	for _, item := range items {
		hook := item + "-guard"
		if !slices.Equal(installed[hook], []string{now}) { // the older entry is gone
			t.Fatalf("%s has the matchers %v", hook, installed[hook])
		}
		matcher := regexp.MustCompile(installed[hook][0])
		transcript := filepath.Join(project, item+".jsonl")
		line := `{"type":"user","message":{"role":"user","content":"<command-name>/` + item + `</command-name>"}}` + "\n"
		if err := os.WriteFile(transcript, []byte(line), 0o600); err != nil {
			t.Fatal(err)
		}
		tools := append(content.MCPReadTools(), content.MCPWriteTools()...)
		for _, tool := range append(tools, "added_later") {
			name := "mcp__" + content.MCPServer + "__" + tool
			if !matcher.MatchString(name) {
				t.Errorf("%s does not run for %s", hook, name)
			}
			stdin, err := json.Marshal(map[string]any{"hook_event_name": "PreToolUse", "tool_name": name, "tool_input": map[string]any{}, "transcript_path": transcript, "cwd": project})
			if err != nil {
				t.Fatal(err)
			}
			withStdin(t, string(stdin))
			code, out, errs := run("run", "hook", hook)
			if denied := strings.Contains(out, `"deny"`) && strings.Contains(out, "agi tool "+tool); code != 0 || errs != "" || denied == slices.Contains(content.MCPReadTools(), tool) {
				t.Errorf("%s, %s: exit %d, %q, %q", hook, name, code, out, errs)
			}
		}
		if other := "mcp__agix__claim"; matcher.MatchString(other) {
			t.Errorf("%s runs for %s", hook, other)
		}
	}
}
