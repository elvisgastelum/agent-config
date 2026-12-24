package sprint

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// goldenHook is the Claude hook op as the golden records it; the home folder is "~" and the
// project folder "<project>".
type goldenHook struct {
	Scope     string   `json:"scope"`
	Kind      string   `json:"kind"`
	Path      string   `json:"path"`
	Label     string   `json:"label"`
	Event     string   `json:"event"`
	Matcher   string   `json:"matcher"`
	Command   string   `json:"command"`
	Args      []string `json:"args"`
	OnFailure string   `json:"onFailure"`
}

func hookOps(t *testing.T, scope, home, project string) []goldenHook {
	t.Helper()
	p := paths.New(map[string]string{"HOME": home}, paths.Posix(), func() string { return home })
	ctx := catalog.Context{Config: config.Default(), Paths: p}
	var out []goldenHook
	for _, op := range Item().Ops(ctx, config.Entry{Item: Sprint, Project: project}, tiers.Claude) {
		if op.Kind != manifest.KindJSONHook {
			continue
		}
		rel := func(s string) string {
			if project != "" {
				s = strings.ReplaceAll(s, project, "<project>")
			}
			// On Windows the shim path is built with backslashes (hookcmd.ShimPath).
			return filepath.ToSlash(strings.ReplaceAll(s, home, "~"))
		}
		// On Windows the matcher also lists the PowerShell tool after Bash
		// (content.WindowsShellTools); the golden keeps the macOS and Linux text.
		matcher, label := op.Matcher, op.Label
		if runtime.GOOS == "windows" {
			const withPS = "|Bash|PowerShell|"
			if !strings.Contains(matcher, withPS) {
				t.Errorf("%s matcher %q lacks PowerShell on Windows", scope, matcher)
			}
			matcher = strings.Replace(matcher, withPS, "|Bash|", 1)
			label = strings.Replace(label, withPS, "|Bash|", 1)
		}
		// The user-scope command is the shim, which carries ".exe" on Windows (hookcmd.ShimPath).
		command := rel(op.Command)
		if runtime.GOOS == "windows" {
			command = strings.TrimSuffix(command, ".exe")
		}
		out = append(out, goldenHook{
			Scope: scope, Kind: string(op.Kind), Path: rel(op.Path), Label: label, Event: op.Event,
			Matcher: matcher, Command: command, Args: op.Args, OnFailure: op.OnFailure,
		})
	}
	return out
}

func TestGoldenHook(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	got := append(hookOps(t, "user", home, ""), hookOps(t, "project", home, project)...)
	if len(got) != 2 {
		t.Fatalf("%d hook ops, want 2", len(got))
	}
	data, err := json.MarshalIndent(got, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, '\n')
	path := filepath.Join("testdata", "claude", "sprint-guard-hook.json")
	if *update {
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(want) != string(data) {
		w, g := strings.Split(string(want), "\n"), strings.Split(string(data), "\n")
		for i := 0; i < len(w) && i < len(g); i++ {
			if w[i] != g[i] {
				t.Errorf("%s differs from the rendered hook ops at line %d:\nwant %s\ngot  %s\nrun go test -update", path, i+1, w[i], g[i])
				return
			}
		}
		t.Errorf("%s differs from the rendered hook ops (%d vs %d lines); run go test -update", path, len(w), len(g))
	}
}

func TestOtherRuntimesHaveNoHook(t *testing.T) {
	home := t.TempDir()
	p := paths.New(map[string]string{"HOME": home}, paths.Posix(), func() string { return home })
	ctx := catalog.Context{Config: config.Default(), Paths: p}
	for _, rt := range []tiers.Runtime{tiers.OpenCode, tiers.Codex, tiers.Pi} {
		for _, op := range Item().Ops(ctx, config.Entry{Item: Sprint}, rt) {
			if op.Kind == manifest.KindJSONHook {
				t.Errorf("%s has a hook op %q", rt, op.Label)
			}
		}
	}
}
