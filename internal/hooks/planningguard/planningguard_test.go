package planningguard

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/hookfixtures"
	"github.com/elvisgastelum/agent-config/internal/paths"
)

// hostOf is the host a recorded run had: its environment (sandbox placeholder expanded) plus
// this process's PATH, which the recording leaves out and git needs, and the process cwd.
func hostOf(env map[string]string, sandbox string) Host {
	return Host{
		Env: func(name string) string { return hookfixtures.Expand(env[name], sandbox) },
		Environ: func() []string {
			return append(hookfixtures.ExpandEnv(env, sandbox), "PATH="+paths.FromOS().Var("PATH"))
		},
		Getwd: os.Getwd,
	}
}

// decodeArgs decodes a recorded argument list after replacing the sandbox placeholder.
func decodeArgs(t *testing.T, raw json.RawMessage, sandbox string) []json.RawMessage {
	t.Helper()
	var args []json.RawMessage
	// The sandbox is a temp path, so it needs no JSON escaping.
	if err := json.Unmarshal([]byte(hookfixtures.Expand(string(raw), sandbox)), &args); err != nil {
		t.Fatal(err)
	}
	return args
}

func decodeString(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func decodeInput(t *testing.T, raw json.RawMessage) any {
	t.Helper()
	v, ok := parseJSON(raw)
	if !ok {
		t.Fatalf("input %s is not JSON", raw)
	}
	return v
}

// denyAll is the test's own rule: it denies every call.
func denyAll(*Guard, any) string { return "this call is denied." }

// TestRecordedCases replays every case of tests/planning-guard.test.ts recorded in
// testdata/hooks/planning-guard.json: each exported call against its Go function, and each hook
// run (every spawn and plain-JSON decide) through Run.
func TestRecordedCases(t *testing.T) {
	dir, err := hookfixtures.Dir()
	if err != nil {
		t.Fatal(err)
	}
	suite, err := hookfixtures.Load(dir, Name)
	if err != nil {
		t.Fatal(err)
	}
	src, err := hookfixtures.LoadSource(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(suite.Cases) != src.Cases[Name] || len(suite.Cases) != 317 {
		t.Fatalf("%d cases, source.json says %d, the ticket 317", len(suite.Cases), src.Cases[Name])
	}
	over, err := hookfixtures.LoadOverrides(dir, Name)
	if err != nil {
		t.Fatal(err)
	}
	hooks, used := 0, map[string]bool{}
	for _, c := range suite.Cases {
		t.Run(c.Name, func(t *testing.T) {
			sandbox := hookfixtures.Sandbox(t, dir, c.Tree)
			o, overridden := over[c.Name]
			used[c.Name] = overridden
			detail := ""
			if overridden {
				detail = o.Detail
			}
			if c.Kind == hookfixtures.KindCall {
				checkCall(t, c, sandbox, detail)
			}
			if c.Hook != nil {
				hooks++
				checkHook(t, c.Hook, sandbox, detail)
			}
		})
	}
	if hooks != 248 {
		t.Errorf("%d hook runs replayed, want 248", hooks)
	}
	for name := range over {
		if _, exists := used[name]; !exists {
			t.Errorf("override names the case %q, which does not exist", name)
		}
	}
}

// denyOutput is what the hook prints to deny with BlockMessage(detail).
func denyOutput(detail string) string {
	var out bytes.Buffer
	WriteDeny(&out, BlockMessage(detail))
	return out.String()
}

func checkCall(t *testing.T, c hookfixtures.Case, sandbox, override string) {
	t.Helper()
	t.Chdir(hookfixtures.Expand(c.Cwd, sandbox))
	g := New(hostOf(c.Env, sandbox))
	args := decodeArgs(t, c.Args, sandbox)
	var got string
	switch c.Func {
	case "blockMessage":
		got = BlockMessage(decodeString(t, args[0]))
	case "writerAgentDetail":
		got = WriterAgentDetail(decodeString(t, args[0]))
	case "t3LaunchDetail":
		got = T3LaunchDetail(decodeString(t, args[0]))
	case "repoRoot":
		got = g.RepoRoot(decodeString(t, args[0]))
	case "fileWriteRule":
		got = FileWriteRule(g, decodeInput(t, args[0]))
	case "writerAgentRule":
		got = WriterAgentRule(g, decodeInput(t, args[0]))
	case "decide":
		rules := Rules
		if len(args) > 1 {
			var fns []map[string]string
			if json.Unmarshal(args[1], &fns) != nil || len(fns) != 1 || fns[0]["$function"] != "denyAll" {
				t.Fatalf("unknown rules %s", args[1])
			}
			rules = []Rule{denyAll}
		}
		got, _ = g.Decide(decodeInput(t, args[0]), rules)
	default:
		t.Fatalf("no Go port for call %s", c.Func)
	}
	if c.Throws != "" {
		t.Fatalf("%s: recorded throw %q", c.Src, c.Throws)
	}
	want := ""
	if !c.IsUndefined() {
		s, ok := c.ResultString()
		if !ok {
			t.Fatalf("%s: result %s is not a string", c.Src, c.Result)
		}
		want = hookfixtures.Expand(s, sandbox)
	}
	if override != "" {
		if c.Func != "decide" {
			t.Fatalf("override on %s: only decide calls can change", c.Func)
		}
		if want == BlockMessage(override) {
			t.Fatalf("override %q: the recorded result already is that", override)
		}
		want = BlockMessage(override)
	}
	if got != want {
		t.Errorf("%s: %s\ngot  %q\nwant %q", c.Src, c.Assert, got, want)
	}
}

func checkHook(t *testing.T, h *hookfixtures.HookRun, sandbox, override string) {
	t.Helper()
	t.Chdir(hookfixtures.Expand(h.Cwd, sandbox))
	var out bytes.Buffer
	code := Run(strings.NewReader(hookfixtures.Expand(h.Stdin, sandbox)), &out, hostOf(h.Env, sandbox))
	want := hookfixtures.Expand(h.Stdout, sandbox)
	if override != "" {
		if want == denyOutput(override) {
			t.Fatalf("override %q: the recorded output already is that", override)
		}
		want = denyOutput(override)
	}
	if code != h.ExitCode || out.String() != want || h.Stderr != "" {
		t.Errorf("hook run: code %d stdout %q\nwant code %d stdout %q stderr %q", code, out.String(), h.ExitCode, want, h.Stderr)
	}
}

// TestAgiCommands: the agent-config CLI passes for query, hook, statusline and the plan
// subcommands that stay inside .plans/, under every spelling and wrapper; the rest denies.
func TestAgiCommands(t *testing.T) {
	root := gitRepo(t)
	g := New(testHost(root, nil))
	spellings := []string{"agi", "agent-config", "model-ladder", "/usr/local/bin/agi", "~/.local/bin/agent-config"}
	allowedAgi := []string{
		`query "SELECT 1"`, `plan new feat x "req"`, `plan export`,
		`plan export --plan x --out .plans/x/e.sqlite`, `plan import`, `plan progress`,
		`hook planning-guard`, `statusline`, `--version`, `-v`, `--help`, `-h`,
		`--json query "select 1"`, `--project . plan progress`,
		`plan new feat x r --project .`, `query --project . "select 1"`, `plan export --project=.`,
	}
	deniedAgi := []string{
		``, `install`, `install model-ladder`, `apply`, `i`, `uninstall`, `update`, `u`,
		`self-update`, `finish-upgrade`, `fix-claude-code`, `delegate edit x`, `status`, `doctor`,
		`config`, `catalog`, `help`, `bogus`, `plan`, `plan publish`, `plan publish --to origin`,
		`plan bogus`, `plan export --out /tmp/x.sqlite`, `plan export --out=/tmp/x.sqlite`,
		`plan --out /tmp/x.sqlite export`, `--dry-run install`, `--runtime claude plan progress`,
		`-- install`, `plan -- publish`, `plan --plan`,
		`--project /tmp plan progress`, `plan new feat x r --project /tmp`, `plan import --project=/tmp`,
		`query --project /tmp "UPDATE x"`, `query --project`, `--project ~ query x`,
	}
	type agiCase struct{ command, want string }
	var cases []agiCase
	for _, sp := range spellings {
		for _, a := range allowedAgi {
			cases = append(cases, agiCase{strings.TrimSpace(sp + " " + a), ""})
		}
		for _, d := range deniedAgi {
			cases = append(cases, agiCase{strings.TrimSpace(sp + " " + d), ShellWriteDetail})
		}
	}
	for _, c := range []string{
		`agi query "x" && agi plan progress`, `agi query x; agi plan export`, `agi query x | cat`,
		`(agi plan progress)`, `FOO=1 agi query x`, `env FOO=1 agi plan new feat x r`,
		`sh -c 'agi query x'`, `echo $(agi query x)`, `cd .plans && agi plan progress`,
		`GIT_PAGER=cat git log`, `agi query "select 1"`,
		// GIT_* cannot move the CLI's repo root (internal/gitroot strips every GIT_* variable).
		`GIT_DIR=/x agi plan new feat x r`,
		`GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=core.worktree GIT_CONFIG_VALUE_0=/other agi query x`,
		`export GIT_WORK_TREE=/o; agi plan progress`, `env GIT_DIR=/x agi query x`,
		`GIT_DIR=/x sh -c 'agi query x'`,
		`GIT_DIR+=/x agi plan new feat x r`, `read GIT_DIR <<< /x; export GIT_DIR; agi plan new feat x r`,
		`printf -v GIT_DIR /x; export GIT_DIR; agi plan new feat x r`, `eval 'GIT''_DIR=/x agi plan new feat x r'`,
	} {
		cases = append(cases, agiCase{c, ""})
	}
	for _, c := range []string{
		`agi query x && agi install`, `agi query x; agent-config update`,
		`agi query x | agi plan publish`, `(agi install)`, `{ agi install; }`, `FOO=1 agi install`,
		`sudo agi install`, `env -u X agi install`, `timeout 5 agi update`, `sh -c 'agi install'`,
		`bash -c "agi plan publish"`, `eval agi install`, `echo $(agi install)`,
		"echo `agi install`", `echo x | xargs agi`, `find . -exec agi install \;`, `agi $CMD`,
		`agi plan $SUB`,
		`cd "$X" && agi plan new feat x r`, `cd ~/x && agi query "UPDATE t SET a=1"`, `cd - && agi plan progress`,
	} {
		cases = append(cases, agiCase{c, ShellWriteDetail})
	}
	for _, c := range cases {
		input := map[string]any{"tool_name": "Bash", "cwd": root, "tool_input": map[string]any{"command": c.command}}
		if got := ShellWriteRule(g, input); got != c.want {
			t.Errorf("%q: got %q, want %q", c.command, got, c.want)
		}
	}
}

// TestAgiCommandsWindows: on Windows the agi names match with any directory, case and .exe.
func TestAgiCommandsWindows(t *testing.T) {
	setGOOS(t, "windows")
	root := gitRepo(t)
	g := New(testHost(root, nil))
	for command, want := range map[string]string{
		`agi.exe install`: ShellWriteDetail, `AGI.EXE plan publish`: ShellWriteDetail,
		`C:\\bin\\agent-config.exe update`: ShellWriteDetail, `model-ladder.exe self-update`: ShellWriteDetail,
		`agi.exe query x`: "", `AGI.EXE plan progress`: "", `agi --project . plan progress`: "",
		`agi query --project /c/other x`: ShellWriteDetail,
	} {
		if got := ShellWriteRule(g, bashInput(root, command)); got != want {
			t.Errorf("%q: got %q, want %q", command, got, want)
		}
	}
}
