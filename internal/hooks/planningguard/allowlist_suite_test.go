package planningguard

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/hookfixtures"
)

// probeCase is one case of testdata/hooks/planning-guard-allowlist.json, a Go-only suite with
// its own schema (documented in the suite's note field).
type probeCase struct {
	Name     string `json:"name"`
	Tool     string `json:"tool"`
	Command  string `json:"command"`
	Path     string `json:"path"`
	Cwd      string `json:"cwd"`
	Goos     string `json:"goos"`
	NotOn    string `json:"not_on"`
	OnlyOn   string `json:"only_on"`
	Decision string `json:"decision"`
	Detail   string `json:"detail"`
}

// TestAllowListProbes replays the allow-list probes: every interpreter, path-named command,
// wrapper, assignment and store trick the allow-list closes, and the forms that must still pass.
func TestAllowListProbes(t *testing.T) {
	dir, err := hookfixtures.Dir()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "planning-guard-allowlist.json"))
	if err != nil {
		t.Fatal(err)
	}
	var suite struct {
		Name  string      `json:"name"`
		Note  string      `json:"note"`
		Cases []probeCase `json:"cases"`
	}
	if err := json.Unmarshal(data, &suite); err != nil {
		t.Fatal(err)
	}
	if suite.Name != "planning-guard-allowlist" || suite.Note == "" || len(suite.Cases) == 0 {
		t.Fatalf("suite %q has %d cases and note %q", suite.Name, len(suite.Cases), suite.Note)
	}
	parent := t
	seen := map[string]bool{}
	for _, c := range suite.Cases {
		if seen[c.Name] {
			t.Fatalf("duplicate case %q", c.Name)
		}
		seen[c.Name] = true
		t.Run(c.Name, func(t *testing.T) { runProbe(t, parent, c) })
	}
}

// runProbe runs one case. Its folders come from the suite's test, not the case's: a temp folder
// named after a case such as "cd x && touch" would put shell syntax in the paths.
func runProbe(t, suite *testing.T, c probeCase) {
	t.Helper()
	if c.NotOn == runtime.GOOS || c.OnlyOn != "" && c.OnlyOn != runtime.GOOS {
		t.Skipf("not run on %s", runtime.GOOS)
	}
	root := gitRepo(suite)
	outside, err := filepath.EvalSymlinks(suite.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for path, text := range map[string]string{
		".plans/x/plan.sqlite": "", ".plans/x/plan.md": "# plan\n", "src/a": "a\n",
	} {
		full := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	expand := strings.NewReplacer("{repo}", root, "{outside}", outside).Replace
	// Git Bash drops an unquoted backslash, so a command holds the folders with slashes.
	expandCommand := strings.NewReplacer("{repo}", filepath.ToSlash(root), "{outside}", filepath.ToSlash(outside)).Replace
	tool, cwd := c.Tool, expand(c.Cwd)
	if tool == "" {
		tool = "Bash"
	}
	if cwd == "" {
		cwd = root
	}
	toolInput := map[string]any{}
	if c.Command != "" {
		toolInput["command"] = expandCommand(c.Command)
	}
	if c.Path != "" {
		toolInput["file_path"] = expand(c.Path)
	}
	input := map[string]any{
		"tool_name":       tool,
		"cwd":             cwd,
		"transcript_path": writeTranscript(t, suite.TempDir(), planningLine),
		"tool_input":      toolInput,
	}
	if c.Goos != "" {
		setGOOS(t, c.Goos)
	}
	reason, denied := New(testHost(root, nil)).Decide(input, Rules)
	switch c.Decision {
	case "allow":
		if denied {
			t.Errorf("denied: %s", reason)
		}
	case "deny":
		if want := BlockMessage(expand(c.Detail)); !denied || reason != want {
			t.Errorf("denied %v\ngot  %q\nwant %q", denied, reason, want)
		}
	default:
		t.Fatalf("decision %q", c.Decision)
	}
}
