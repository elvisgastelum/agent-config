package cli

import (
	"bytes"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/macfix"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/version"
)

const cliFakeBinary = "fake/bin/claude"

type fixCall struct {
	cmd     string
	args    []string
	input   *string
	timeout time.Duration
}

// cliFakeMac is a minimal Mac: the launch hangs until sudo killall succeeds.
type cliFakeMac struct {
	calls  []fixCall
	binary string
	healed bool
}

func (m *cliFakeMac) Run(cmd string, args []string, o macfix.RunOptions) macfix.RunResult {
	m.calls = append(m.calls, fixCall{cmd, args, o.Input, o.Timeout})
	zero := 0
	ok := func(out, errOut string) macfix.RunResult {
		return macfix.RunResult{Status: &zero, Stdout: out, Stderr: errOut}
	}
	switch {
	case cmd == "zsh":
		return ok(cliFakeBinary+"\n", "")
	case cmd == "codesign" && args[0] == "-dv":
		return ok("", "TeamIdentifier="+macfix.AnthropicTeamID+"\n")
	case cmd == "pgrep":
		return ok("505\n", "")
	case cmd == "ps":
		return ok("00:23\n", "")
	case cmd == "sudo":
		if len(args) > 0 && args[0] == "-n" {
			one := 1
			return macfix.RunResult{Status: &one, Stderr: "sudo: a password is required"}
		}
		m.healed = true
		return ok("", "")
	case cmd == m.binary || cmd == cliFakeBinary:
		if m.healed {
			return ok("2.1.314 (Claude Code)\n", "")
		}
		return macfix.RunResult{TimedOut: true}
	}
	return ok("", "")
}
func (m *cliFakeMac) IsFile(p string) bool {
	return p == cliFakeBinary || (m.binary != "" && p == m.binary)
}
func (m *cliFakeMac) Realpath(p string) (string, error) { return p, nil }
func (m *cliFakeMac) Home() string                      { return "home/user" }
func (m *cliFakeMac) Env(string) (string, bool)         { return "", false }
func (m *cliFakeMac) Sleep(time.Duration)               {}

func (m *cliFakeMac) sudo() []fixCall {
	var out []fixCall
	for _, c := range m.calls {
		if c.cmd == "sudo" {
			out = append(out, c)
		}
	}
	return out
}

type cliFakeSSH struct {
	probes, execs []fixCall
	version       string
	// runStatus and runList answer a bare `agi run`, the second probe.
	runStatus int
	runList   string
	status    *int
}

func (s *cliFakeSSH) Probe(args []string) (macfix.RunResult, error) {
	s.probes = append(s.probes, fixCall{args: args})
	if args[len(args)-1] == macfix.RemoteRunProbe {
		return macfix.RunResult{Status: &s.runStatus, Stdout: s.runList}, nil
	}
	zero := 0
	return macfix.RunResult{Status: &zero, Stdout: s.version}, nil
}

func (s *cliFakeSSH) Exec(args []string, input *string) (macfix.RunResult, error) {
	s.execs = append(s.execs, fixCall{args: args, input: input})
	return macfix.RunResult{Status: s.status}, nil
}

// failingReader fails the test when anything reads it.
type failingReader struct{ t *testing.T }

func (r failingReader) Read([]byte) (int, error) {
	r.t.Helper()
	r.t.Error("stdin was read")
	return 0, io.EOF
}

// fixEnv replaces the fixer's side effects and returns the fakes.
type fixEnv struct {
	mac       *cliFakeMac
	ssh       *cliFakeSSH
	questions []string
	reply     string
	replyErr  error
}

func newFixEnv(t *testing.T, supported bool) *fixEnv {
	t.Helper()
	// A fresh home, so the start-up check for a TypeScript install never reads the developer's.
	sandbox(t)
	for _, name := range paths.FromOS().LegacySettings() {
		t.Setenv(name, "")
	}
	saveInstalls(t, "", "fix-claude-code-permissions")
	list, _ := listing("fix-claude-code-permissions")
	zero := 0
	e := &fixEnv{mac: &cliFakeMac{}, ssh: &cliFakeSSH{version: "0.36.0\n", runList: list, status: &zero}, reply: "hunter2"}
	oldSys, oldSup, oldSSH, oldPrompt := fixSystem, fixSupported, fixSSH, fixPrompt
	t.Cleanup(func() { fixSystem, fixSupported, fixSSH, fixPrompt = oldSys, oldSup, oldSSH, oldPrompt })
	fixSystem, fixSupported = func() macfix.System { return e.mac }, supported
	fixSSH = func(io.Writer, io.Writer) macfix.SSH { return e.ssh }
	fixPrompt = func(q string, _ io.Reader, _ io.Writer) (string, error) {
		e.questions = append(e.questions, q)
		return e.reply, e.replyErr
	}
	return e
}

func (e *fixEnv) run(stdin io.Reader, args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := executeWith(args, stdin, &out, &errb)
	return code, out.String(), errb.String()
}

// noSecret fails when secret shows in the output or in any recorded command.
func (e *fixEnv) noSecret(t *testing.T, secret, out, errs string) {
	t.Helper()
	if strings.Contains(out, secret) || strings.Contains(errs, secret) {
		t.Errorf("%q leaked into the output: %q %q", secret, out, errs)
	}
	all := append(append([]fixCall{}, e.mac.calls...), append(e.ssh.probes, e.ssh.execs...)...)
	for _, c := range all {
		for _, a := range append([]string{c.cmd}, c.args...) {
			if strings.Contains(a, secret) {
				t.Errorf("%q leaked into %s %q", secret, c.cmd, c.args)
			}
		}
	}
}

func TestFixClaudeCodeUnsupportedSystem(t *testing.T) {
	e := newFixEnv(t, false)
	code, out, errs := e.run(failingReader{t}, "run", "fix-claude-code", "fix", "--password-stdin")
	if code != ExitUsage {
		t.Errorf("code = %d", code)
	}
	if want := "  FAIL " + macfix.UnsupportedMessage + "\n"; out != want {
		t.Errorf("stdout = %q", out)
	}
	if errs != "" || len(e.mac.calls) != 0 {
		t.Errorf("stderr %q, calls %v", errs, e.mac.calls)
	}
}

func TestFixClaudeCodeFixPasswordFromStdin(t *testing.T) {
	e := newFixEnv(t, true)
	code, out, errs := e.run(strings.NewReader("hunter2\nignored\n"), "run", "fix-claude-code", "fix", "--password-stdin")
	if code != ExitOK {
		t.Fatalf("code = %d\n%s%s", code, out, errs)
	}
	sudo := e.mac.sudo()
	if len(sudo) != 1 || !reflect.DeepEqual(sudo[0].args, []string{"-S", "-p", "", "killall", "syspolicyd"}) ||
		sudo[0].input == nil || *sudo[0].input != "hunter2\n" {
		t.Errorf("sudo = %v", sudo)
	}
	e.noSecret(t, "hunter2", out, errs)
	e.noSecret(t, "ignored", out, errs)
}

func TestFixClaudeCodeFixPasswordFromFile(t *testing.T) {
	e := newFixEnv(t, true)
	file := t.TempDir() + "/pw"
	writeFile(t, file, "hunter2\nignored\n")
	code, out, errs := e.run(failingReader{t}, "run", "fix-claude-code", "fix", "--password-file", file)
	if code != ExitOK {
		t.Fatalf("code = %d\n%s%s", code, out, errs)
	}
	sudo := e.mac.sudo()
	if len(sudo) != 1 || !reflect.DeepEqual(sudo[0].args, []string{"-S", "-p", "", "killall", "syspolicyd"}) ||
		sudo[0].input == nil || *sudo[0].input != "hunter2\n" {
		t.Errorf("sudo = %v", sudo)
	}
	e.noSecret(t, "hunter2", out, errs)
}

func TestFixClaudeCodeDiagnoseNeverReadsStdin(t *testing.T) {
	e := newFixEnv(t, true)
	code, out, errs := e.run(failingReader{t}, "run", "fix-claude-code", "diagnose", "--password-stdin")
	if code != ExitFailure {
		t.Errorf("code = %d\n%s%s", code, out, errs)
	}
	if len(e.mac.sudo()) != 0 {
		t.Errorf("sudo ran")
	}
}

func TestFixClaudeCodeFixWithoutPasswordRunsSudoNonInteractively(t *testing.T) {
	e := newFixEnv(t, true)
	code, out, errs := e.run(failingReader{t}, "run", "fix-claude-code", "fix")
	if code != ExitFailure {
		t.Errorf("code = %d\n%s%s", code, out, errs)
	}
	sudo := e.mac.sudo()
	if len(sudo) != 1 || sudo[0].args[0] != "-n" || sudo[0].input != nil {
		t.Errorf("sudo = %v", sudo)
	}
}

func TestFixClaudeCodeTimeoutAndBinary(t *testing.T) {
	e := newFixEnv(t, true)
	code, out, errs := e.run(failingReader{t}, "run", "fix-claude-code", "fix", "--timeout", "0x10", "--binary", cliFakeBinary)
	if code != ExitFailure {
		t.Errorf("code = %d\n%s%s", code, out, errs)
	}
	launches := 0
	for _, c := range e.mac.calls {
		if c.cmd == cliFakeBinary {
			launches++
			if c.timeout != 16*time.Second {
				t.Errorf("launch timeout = %v", c.timeout)
			}
		}
	}
	if launches == 0 {
		t.Error("no launch test ran")
	}
}

func TestFixClaudeCodeRemoteFixPromptsForThePassword(t *testing.T) {
	e := newFixEnv(t, true)
	code, out, errs := e.run(failingReader{t}, "run", "fix-claude-code", "remote", "mac", "fix")
	if code != ExitOK {
		t.Fatalf("code = %d\n%s%s", code, out, errs)
	}
	if !reflect.DeepEqual(e.questions, []string{"Admin password: "}) {
		t.Errorf("questions = %q", e.questions)
	}
	if len(e.ssh.execs) != 1 || e.ssh.execs[0].input == nil || *e.ssh.execs[0].input != "hunter2\n" {
		t.Fatalf("execs = %v", e.ssh.execs)
	}
	if len(e.mac.calls) != 0 {
		t.Errorf("remote ran locally: %v", e.mac.calls)
	}
	e.noSecret(t, "hunter2", out, errs)
}

func TestFixClaudeCodeRemoteCancelledPrompt(t *testing.T) {
	e := newFixEnv(t, true)
	e.replyErr = macfix.ErrCancelled
	code, out, errs := e.run(failingReader{t}, "run", "fix-claude-code", "remote", "mac", "fix")
	if code != ExitCancelled || errs != "" {
		t.Errorf("code = %d, stderr = %q", code, errs)
	}
	if len(e.ssh.execs) != 0 {
		t.Errorf("ssh ran after cancel")
	}
	e.noSecret(t, "hunter2", out, errs)
}

func TestFixClaudeCodeRemoteDiagnoseNeverPrompts(t *testing.T) {
	e := newFixEnv(t, true)
	code, out, errs := e.run(failingReader{t}, "run", "fix-claude-code", "remote", "mac", "diagnose")
	if code != ExitOK {
		t.Fatalf("code = %d\n%s%s", code, out, errs)
	}
	if len(e.questions) != 0 {
		t.Errorf("prompted: %q", e.questions)
	}
	if len(e.ssh.execs) != 1 || e.ssh.execs[0].input != nil {
		t.Errorf("execs = %v", e.ssh.execs)
	}
}

// Without the "--" the argument parser itself refuses -oProxyCommand=x as an unknown option.
func TestFixClaudeCodeRemoteRejectsAnOptionLookingHost(t *testing.T) {
	e := newFixEnv(t, true)
	code, out, errs := e.run(failingReader{t}, "run", "fix-claude-code", "remote", "--", "-oProxyCommand=x")
	if code != ExitFailure || errs != "error: invalid host '-oProxyCommand=x'\n" {
		t.Errorf("code = %d, stderr = %q, stdout = %q", code, errs, out)
	}
	if len(e.ssh.probes)+len(e.ssh.execs) != 0 {
		t.Errorf("ssh was called")
	}
}

// The remote shell hands the words after the launcher of macfix.RemoteCommand to this CLI.
func TestFixClaudeCodeRunsTheRemoteCommand(t *testing.T) {
	e := newFixEnv(t, true)
	e.mac.binary = "it's here/claude"
	code, out, errs := e.run(strings.NewReader("pw\n"),
		"run", "fix-claude-code", "fix", "--binary", "it's here/claude", "--timeout", "30", "--password-stdin")
	if code != ExitOK {
		t.Fatalf("code = %d\n%s%s", code, out, errs)
	}
	launched := false
	for _, c := range e.mac.calls {
		if c.cmd == "it's here/claude" {
			launched = true
			if c.timeout != 30*time.Second {
				t.Errorf("launch timeout = %v", c.timeout)
			}
		}
	}
	if !launched {
		t.Errorf("the binary was not launched: %v", e.mac.calls)
	}
	sudo := e.mac.sudo()
	if len(sudo) != 1 || sudo[0].input == nil || *sudo[0].input != "pw\n" {
		t.Errorf("sudo = %v", sudo)
	}
}

func TestFixClaudeCodeVersionSatisfiesTheRemoteProbe(t *testing.T) {
	code, out, errs := run("--version")
	if code != ExitOK || errs != "" {
		t.Fatalf("code = %d, stderr = %q", code, errs)
	}
	zero := 0
	if p := macfix.RemoteVersionProblem("mac", &zero, out); p != "" {
		t.Errorf("%q: %s", out, p)
	}
}

// An agi without `agi run` is refused before the password leaves this machine.
func TestFixClaudeCodeRemoteOldAgi(t *testing.T) {
	e := newFixEnv(t, true)
	e.ssh.version, e.ssh.runStatus, e.ssh.runList = "0.35.0\n", ExitUsage, `error: unknown command "run"`+runUsageTail
	code, out, errs := e.run(failingReader{t}, "run", "fix-claude-code", "remote", "mac", "fix")
	want := "error: agent-config 0.35.0 on mac is too old: it has no `agi run fix-claude-code`; " +
		"update it there (`agi self-update`, or re-run its install.sh), then retry\n"
	if code != ExitFailure || out != "" || errs != want {
		t.Errorf("code = %d, stdout = %q, stderr = %q", code, out, errs)
	}
	if len(e.ssh.execs) != 0 {
		t.Errorf("execs = %v", e.ssh.execs)
	}
	e.noSecret(t, "hunter2", out, errs)
}

// What a real bare `agi run` answers is what RemoteRunProblem reads.
func TestFixClaudeCodeRunListAnswersTheRemoteProbe(t *testing.T) {
	probe := func() string {
		code, out, errs := run("run")
		return macfix.RemoteRunProblem("mac", version.Version, &code, out+errs)
	}
	contentEnv(t)
	const missing = "`agi run fix-claude-code` needs the item fix-claude-code-permissions, which is not installed on mac: " +
		"run `agi install fix-claude-code-permissions` there, then retry"
	if p := probe(); p != missing {
		t.Errorf("nothing installed: %q", p)
	}
	saveInstalls(t, "", "sprint")
	if p := probe(); p != missing {
		t.Errorf("another item installed: %q", p)
	}
	saveInstalls(t, "", "fix-claude-code-permissions")
	if p := probe(); p != "" {
		t.Errorf("installed: %q", p)
	}
	breakConfig(t)
	if p := probe(); p != "" {
		t.Errorf("unreadable configuration: %q", p)
	}
}
