package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/hookfixtures"
	"github.com/elvisgastelum/agent-config/internal/hooks/planningguard"
	"github.com/elvisgastelum/agent-config/internal/paths"
)

// planningGuardDeny is what the planning guard prints to deny with detail.
func planningGuardDeny(detail string) string {
	var out bytes.Buffer
	planningguard.WriteDeny(&out, planningguard.BlockMessage(detail))
	return out.String()
}

func planningGuardFixtures(t testing.TB) (string, []hookfixtures.Case) {
	t.Helper()
	dir, err := hookfixtures.Dir()
	if err != nil {
		t.Fatal(err)
	}
	suite, err := hookfixtures.Load(dir, "planning-guard")
	if err != nil {
		t.Fatal(err)
	}
	over, err := hookfixtures.LoadOverrides(dir, planningguard.Name)
	if err != nil {
		t.Fatal(err)
	}
	var cases []hookfixtures.Case
	for _, c := range suite.Cases {
		if c.Hook != nil {
			if o, ok := over[c.Name]; ok {
				// The recorded result changed on purpose (planning-guard-overrides.json).
				hook := *c.Hook
				hook.Stdout = planningGuardDeny(o.Detail)
				c.Hook = &hook
			}
			cases = append(cases, c)
		}
	}
	if len(cases) != 248 {
		t.Fatalf("%d planning-guard hook runs recorded, want 248", len(cases))
	}
	return dir, cases
}

// TestHookReplaysPlanningGuard runs every recorded planning-guard hook run through `agi run hook
// planning-guard` in process (the cobra command) with the recorded environment and working
// directory, and checks stdout, stderr and the exit code, and that the run wrote nothing under
// HOME: no preflight, notice or config write.
func TestHookReplaysPlanningGuard(t *testing.T) {
	dir, cases := planningGuardFixtures(t)
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			sandbox := hookfixtures.Sandbox(t, dir, c.Tree)
			h := c.Hook
			for k, v := range h.Env {
				t.Setenv(k, hookfixtures.Expand(v, sandbox))
			}
			for _, k := range []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME", "CLAUDE_CONFIG_DIR"} {
				t.Setenv(k, "")
			}
			t.Chdir(hookfixtures.Expand(h.Cwd, sandbox))
			withStdin(t, hookfixtures.Expand(h.Stdin, sandbox))
			code, out, errs := run("run", "hook", "planning-guard")
			if want := hookfixtures.Expand(h.Stdout, sandbox); code != h.ExitCode || out != want || errs != h.Stderr {
				t.Errorf("%s: %s\ngot code %d stdout %q stderr %q\nwant code %d stdout %q stderr %q",
					c.Src, c.Assert, code, out, errs, h.ExitCode, want, h.Stderr)
			}
			if entries, err := os.ReadDir(filepath.Join(sandbox, "home")); err != nil || len(entries) != 0 {
				t.Errorf("hook wrote under HOME: %v %v", entries, err)
			}
		})
	}
}

// TestHookBinaryReplaysPlanningGuard runs every recorded planning-guard hook run through the
// built agi binary, with the recorded environment (plus PATH, which the recording leaves out
// and git needs) and working directory, and checks stdout, stderr and the process exit code.
func TestHookBinaryReplaysPlanningGuard(t *testing.T) {
	bin := builtAgi(t)
	dir, cases := planningGuardFixtures(t)
	path := "PATH=" + paths.FromOS().Var("PATH")
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			sandbox := hookfixtures.Sandbox(t, dir, c.Tree)
			h := c.Hook
			env := append(hookfixtures.ExpandEnv(h.Env, sandbox), path)
			code, out, errs := runAgiHook(t, bin, "planning-guard", hookfixtures.Expand(h.Stdin, sandbox),
				hookfixtures.Expand(h.Cwd, sandbox), env)
			if want := hookfixtures.Expand(h.Stdout, sandbox); code != h.ExitCode || out != want || errs != h.Stderr {
				t.Errorf("%s: %s\ngot code %d stdout %q stderr %q\nwant code %d stdout %q stderr %q",
					c.Src, c.Assert, code, out, errs, h.ExitCode, want, h.Stderr)
			}
		})
	}
}

// agiGuardCases are Bash commands run through `agi run hook planning-guard` in a planning session:
// the agent-config CLI passes for query and the plan commands inside .plans/, and denies the rest,
// whichever spelling and however chained. The rules themselves are planningguard.TestAgiCommands.
var agiGuardCases = []struct {
	command string
	deny    bool
}{
	{`agi run query "SELECT 1"`, false},
	{`agent-config run query "SELECT 1"`, false},
	{`agi run plan new feat x "req"`, false},
	{`agent-config run plan new feat x "req"`, false},
	{`agi run plan export --out .plans/x/e.sqlite`, false},
	{`agent-config run plan export --out .plans/x/e.sqlite`, false},
	{`agi run plan publish`, true},
	{`agi --version run plan publish`, true},
	{`agent-config run plan publish`, true},
	{`agi run plan export --out /tmp/x.sqlite`, true},
	{`ls && agi run plan publish`, true},
	{`ls && agent-config run plan publish`, true},
	{`agi run query x && agi run plan progress`, false},
	{`agi run find RAG-7K2MX --json`, false},
	{`agi run inbox`, false},
	{`agi run claim IPT-1`, true},
	{`printf '{}' | agi run mcp`, true},
	{`agi run plan compact`, true},
	{`agi run plan move`, true},
	{`agi run plan repo create`, true},
	{`agi run plan repo connect`, true},
	// The old names, to show how one is judged: as the run form is.
	{`agi query "SELECT 1"`, false},
	{`agi plan publish`, true},
}

// agiGuardInput is a git repository with a .plans folder, a planning transcript, and the hook
// input for command run in it.
func agiGuardInput(t *testing.T, command string) (repo, stdin string) {
	t.Helper()
	repo = t.TempDir()
	gitIn(t, repo, "init", "-q")
	if err := os.MkdirAll(filepath.Join(repo, ".plans", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	transcript := filepath.Join(t.TempDir(), "transcript.jsonl")
	line := `{"type":"user","message":{"content":"` + planningguard.PlanningCommandTag + `"}}` + "\n"
	if err := os.WriteFile(transcript, []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(map[string]any{"tool_name": "Bash", "cwd": repo,
		"transcript_path": transcript, "tool_input": map[string]any{"command": command}})
	if err != nil {
		t.Fatal(err)
	}
	return repo, string(data)
}

func agiGuardWant(deny bool) string {
	if !deny {
		return ""
	}
	reason, _ := json.Marshal(planningguard.BlockMessage(planningguard.ShellWriteDetail))
	return `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"deny","permissionDecisionReason":` +
		string(reason) + `}}`
}

// TestHookPlanningGuardAgiCommands runs the agi cases through the `run hook planning-guard` command
// in process, and checks the allow (no output) or deny decision.
func TestHookPlanningGuardAgiCommands(t *testing.T) {
	for _, c := range agiGuardCases {
		t.Run(c.command, func(t *testing.T) {
			repo, stdin := agiGuardInput(t, c.command)
			t.Chdir(repo)
			withStdin(t, stdin)
			code, out, errs := run("run", "hook", "planning-guard")
			if want := agiGuardWant(c.deny); code != 0 || out != want || errs != "" {
				t.Errorf("got code %d stdout %q stderr %q, want code 0 stdout %q", code, out, errs, want)
			}
		})
	}
}

// TestHookBinaryPlanningGuardAgiCommands runs the same cases through the built agi binary.
func TestHookBinaryPlanningGuardAgiCommands(t *testing.T) {
	bin := builtAgi(t)
	for _, c := range agiGuardCases {
		t.Run(c.command, func(t *testing.T) {
			repo, stdin := agiGuardInput(t, c.command)
			env := []string{"PATH=" + paths.FromOS().Var("PATH"), "HOME=" + t.TempDir()}
			code, out, errs := runAgiHook(t, bin, "planning-guard", stdin, repo, env)
			if want := agiGuardWant(c.deny); code != 0 || out != want || errs != "" {
				t.Errorf("got code %d stdout %q stderr %q, want code 0 stdout %q", code, out, errs, want)
			}
		})
	}
}
