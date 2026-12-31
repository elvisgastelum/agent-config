package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/hookfixtures"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planrepotest"
)

// guardCase is one case of testdata/hooks/prd-guard.json or sprint-guard.json, Go-only suites with
// their own schema: {sandbox} stands for the sandbox folder, {prds} for the PRD folder of the
// product app and {sprints} for the folder of the sprint pages wherever they appear.
type guardCase struct {
	Name       string            `json:"name"`
	Transcript []json.RawMessage `json:"transcript"`
	Cwd        string            `json:"cwd"`
	ToolName   string            `json:"tool_name"`
	ToolInput  map[string]any    `json:"tool_input"`
	Decision   string            `json:"decision"`
	Reason     string            `json:"reason"`
}

func loadPRDGuardCases(t *testing.T) ([]json.RawMessage, int) {
	t.Helper()
	return loadGuardCases(t, "prd-guard", 207)
}

// loadGuardCases reads testdata/hooks/<suite>.json, which must have want cases.
func loadGuardCases(t *testing.T, suite string, want int) ([]json.RawMessage, int) {
	t.Helper()
	dir, err := hookfixtures.Dir()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, suite+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Name  string            `json:"name"`
		Cases []json.RawMessage `json:"cases"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	if file.Name != suite {
		t.Fatalf("suite name %q", file.Name)
	}
	if len(file.Cases) != want {
		t.Fatalf("%d %s cases, want %d", len(file.Cases), suite, want)
	}
	return file.Cases, want
}

// gitSetup runs git in dir with the user's and the system's git config out of the way.
func gitSetup(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(paths.FromOS().Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// prdSandbox connects a code repo to the plan repo and returns the folder that holds it and
// other, a plain repository, and theirs, one connected to another plan repo, and the PRD folder of the product app, which holds a.md and b.md.
func prdSandbox(t *testing.T) (sandbox, prds string) {
	t.Helper()
	r := planrepotest.New(t)
	code := r.A.Connect(r)
	sandbox = filepath.Dir(code.Dir)
	r.A.Git("init", "-q", filepath.Join(sandbox, "other"))
	theirs := filepath.Join(sandbox, "theirs")
	r.A.Git("init", "-q", theirs)
	settings := readFile(t, filepath.Join(code.Dir, ".plans", "settings.json"))
	planrepotest.WriteText(t, filepath.Join(theirs, ".plans", "settings.json"), strings.Replace(settings, "team/plans", "team/other", 1), 0o644)
	r.A.Git("-C", theirs, "add", ".")
	r.A.Git("-C", theirs, "commit", "-q", "-m", "connect")
	if err := os.MkdirAll(filepath.Join(code.Dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	prds = filepath.Join(code.Clone.Root, planrepo.PRDsDir, "app")
	for _, name := range []string{"a.md", "b.md"} {
		planrepotest.WriteText(t, filepath.Join(prds, name), "x\n", 0o644)
	}
	return sandbox, prds
}

// TestHookReplaysPRDGuard replays testdata/hooks/prd-guard.json through `agi run hook prd-guard`
// in process: one sandbox holds a code repo connected to a plan repo, each case has its own
// transcript, and stdout, stderr and the exit code are checked. The cases only judge calls, so
// none changes the sandbox.
func TestHookReplaysPRDGuard(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the prd-guard fixtures use POSIX paths and commands")
	}
	raws, _ := loadPRDGuardCases(t)
	sandbox, prds := prdSandbox(t)
	replayGuardCases(t, "prd-guard", raws, map[string]string{"{sandbox}": sandbox, "{prds}": prds})
}

// replayGuardCases replays each case through `agi run hook <guard>`, with the placeholders of
// values filled in.
func replayGuardCases(t *testing.T, guard string, raws []json.RawMessage, values map[string]string) {
	t.Helper()
	var pairs []string
	for placeholder, value := range values {
		quoted, _ := json.Marshal(value)
		pairs = append(pairs, placeholder, strings.Trim(string(quoted), `"`))
	}
	fill := strings.NewReplacer(pairs...)
	for _, raw := range raws {
		var name struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(raw, &name); err != nil {
			t.Fatal(err)
		}
		t.Run(name.Name, func(t *testing.T) {
			var c guardCase
			if err := json.Unmarshal([]byte(fill.Replace(string(raw))), &c); err != nil {
				t.Fatal(err)
			}

			var lines []string
			for _, e := range c.Transcript {
				var line bytes.Buffer
				if err := json.Compact(&line, e); err != nil {
					t.Fatal(err)
				}
				lines = append(lines, line.String())
			}
			transcript := filepath.Join(t.TempDir(), "transcript.jsonl")
			if err := os.WriteFile(transcript, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			stdin, err := json.Marshal(map[string]any{
				"session_id": "s", "transcript_path": transcript, "cwd": c.Cwd,
				"hook_event_name": "PreToolUse", "tool_name": c.ToolName, "tool_input": c.ToolInput,
			})
			if err != nil {
				t.Fatal(err)
			}

			t.Chdir(c.Cwd)
			withStdin(t, string(stdin))
			code, out, errs := run("run", "hook", guard)
			want := ""
			if c.Decision == "deny" {
				// The hook writes < and > as they are, so the expected JSON does too.
				var buf bytes.Buffer
				enc := json.NewEncoder(&buf)
				enc.SetEscapeHTML(false)
				_ = enc.Encode(c.Reason)
				reason := bytes.TrimRight(buf.Bytes(), "\n")
				want = `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":` + string(reason) + `}}`
			} else if c.Decision != "allow" {
				t.Fatalf("decision %q", c.Decision)
			}
			if code != 0 || errs != "" || out != want {
				t.Errorf("got code %d stdout %q stderr %q\nwant code 0 stdout %q stderr \"\"", code, out, errs, want)
			}
		})
	}
}
