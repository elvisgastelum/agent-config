package mcp_test

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/hookcmd"
	"github.com/elvisgastelum/agent-config/internal/items/mcp"
	"github.com/elvisgastelum/agent-config/internal/jsonc"
	"github.com/elvisgastelum/agent-config/internal/ops"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

func TestOutputs(t *testing.T) {
	if err := content.CheckOutputs("mcp", mcp.Outputs()); err != nil {
		t.Fatal(err)
	}
}

// files is the text of every file below the folders, without agi's own configuration, records and backups.
func files(t *testing.T, own string, dirs ...string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, dir := range dirs {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && path == own {
				return fs.SkipDir
			}
			if d.Type().IsRegular() {
				text, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				out[path] = string(text)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// TestInstall: every runtime gets the server at both scopes, a second install changes nothing, and uninstall leaves
// what was there before.
func TestInstall(t *testing.T) {
	const mine = "# Mine\n"
	for _, scope := range []string{"user", "project"} {
		for _, rt := range tiers.Runtimes {
			t.Run(scope+" "+string(rt), func(t *testing.T) {
				root := t.TempDir()
				home, project, own := filepath.Join(root, "home"), "", filepath.Join(root, "own")
				repo := filepath.Join(root, "repo")
				for _, dir := range []string{home, repo} {
					if err := os.MkdirAll(dir, 0o755); err != nil {
						t.Fatal(err)
					}
				}
				p := paths.New(map[string]string{"HOME": home, "USERPROFILE": home, "XDG_CONFIG_HOME": own, "XDG_STATE_HOME": own}, paths.Current(), nil)
				command := hookcmd.ShimPath(p)
				if scope == "project" {
					project, command = repo, "agi"
				}
				a := app.New(p)
				path := map[tiers.Runtime][2]string{
					tiers.Claude:   {p.ClaudeJSONPath(), ".mcp.json"},
					tiers.OpenCode: {filepath.Join(p.OpencodeDir(), "opencode.json"), "opencode.json"},
					tiers.Codex:    {filepath.Join(p.CodexDir(), "config.toml"), ".codex/config.toml"},
					tiers.Pi:       {filepath.Join(p.PiDir(), "mcp.json"), ".pi/mcp.json"},
				}[rt]
				file := path[0]
				if project != "" {
					file = filepath.Join(project, filepath.FromSlash(path[1]))
				}
				had := "{\n  \"x\": 1\n}\n"
				if rt == tiers.Codex {
					had = "x = 1\n"
				}
				if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(file, []byte(had), 0o600); err != nil {
					t.Fatal(err)
				}
				instructions := catalog.LayoutFor(p, rt, project).Instructions
				if err := os.MkdirAll(filepath.Dir(instructions), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(instructions, []byte(mine), 0o600); err != nil {
					t.Fatal(err)
				}
				before := files(t, own, home, repo)

				cfg := config.Default()
				cfg.Catalog = []config.Entry{{Item: mcp.ID, Project: project, Runtimes: []tiers.Runtime{rt}}}
				plan, err := a.BuildPlan(cfg, nil)
				if err != nil {
					t.Fatal(err)
				}
				if res, err := a.Apply(cfg, plan); err != nil || len(res.Errors) > 0 {
					t.Fatal(err, res.Errors)
				}
				text, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				q := jsonc.Marshal(jsonc.NewString(command))
				want := map[tiers.Runtime]string{
					tiers.Claude:   `{"type":"stdio","command":` + q + `,"args":["run","mcp"]}`,
					tiers.OpenCode: `{"enabled":true,"type":"local","command":[` + q + `,"run","mcp"]}`,
					tiers.Codex:    "[mcp_servers.agi]\ncommand = " + q + "\nargs = [\"run\",\"mcp\"]\nenv_vars = [\"T3CODE_THREAD_ID\",",
					tiers.Pi:       `{"command":` + q + `,"args":["run","mcp"]}`,
				}[rt]
				got := string(text)
				if rt != tiers.Codex {
					root, _ := jsonc.Parse(got, nil)
					key := "mcpServers"
					if rt == tiers.OpenCode {
						key = "mcp"
					}
					v, ok := jsonc.GetAt(root, []string{key, "agi"})
					if !ok {
						t.Fatalf("no server in %s", got)
					}
					got = jsonc.Marshal(v)
				}
				if !strings.Contains(got, want) {
					t.Errorf("server = %s, want %s", got, want)
				}
				memory, _ := os.ReadFile(instructions)
				if told := strings.Contains(string(memory), "`inbox` tool"); told != (rt != tiers.Claude) {
					t.Errorf("instructions: %s", memory)
				}
				if runtime.GOOS != "windows" { // the shim there comes with the release
					if _, err := os.Stat(hookcmd.ShimPath(p)); (err == nil) != (project == "") {
						t.Errorf("shim: %v", err)
					}
				}

				again, err := a.BuildPlan(cfg, nil)
				if err != nil {
					t.Fatal(err)
				}
				for _, o := range again.Ops {
					if o.Action != ops.ActionUnchanged {
						t.Errorf("a second install would %s %s", o.Action, o.Op.Path)
					}
				}
				if _, err := a.UninstallSelection(app.Selection{Key: catalog.EntryKey(mcp.ID, project)}, false); err != nil {
					t.Fatal(err)
				}
				if after := files(t, own, home, repo); !maps.Equal(before, after) {
					t.Errorf("after uninstall %v, before %v", after, before)
				}
			})
		}
	}
}
