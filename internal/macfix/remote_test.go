package macfix_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/macfix"
)

type sshCall struct {
	args  []string
	input *string
}

// fakeSSH records every Probe and Exec. probe answers the version probe, run the `agi run` probe
// and exec the command.
type fakeSSH struct {
	probes, execs []sshCall
	probe, run    macfix.RunResult
	exec          macfix.RunResult
}

func (f *fakeSSH) Probe(args []string) (macfix.RunResult, error) {
	f.probes = append(f.probes, sshCall{args: args})
	if args[len(args)-1] == macfix.RemoteRunProbe {
		return f.run, nil
	}
	return f.probe, nil
}

func (f *fakeSSH) Exec(args []string, input *string) (macfix.RunResult, error) {
	f.execs = append(f.execs, sshCall{args, input})
	return f.exec, nil
}

// runList is what a bare `agi run` prints on a Mac with the item installed.
const runList = "Commands of your installed items (`agi run <command> --help` shows the options of one):\n" +
	"  fix-claude-code  diagnose and repair a Claude Code binary that macOS blocks\n"

func newFakeSSH(version string) *fakeSSH {
	return &fakeSSH{
		probe: macfix.RunResult{Status: statusPtr(0), Stdout: version},
		run:   macfix.RunResult{Status: statusPtr(0), Stdout: runList},
		exec:  macfix.RunResult{Status: statusPtr(0)},
	}
}

func TestRunRemoteRejectsAnInvalidHostWithoutCallingSSH(t *testing.T) {
	ssh := newFakeSSH("0.36.0\n")
	_, err := macfix.RunRemote(ssh, macfix.RemoteOptions{Host: "-oProxyCommand=evil", Mode: macfix.ModeDiagnose})
	if err == nil || !strings.Contains(err.Error(), "invalid host") {
		t.Errorf("err = %v", err)
	}
	if len(ssh.probes)+len(ssh.execs) != 0 {
		t.Errorf("ssh was called: %v %v", ssh.probes, ssh.execs)
	}
}

func TestRunRemoteUnreachableHost(t *testing.T) {
	ssh := newFakeSSH("")
	ssh.probe.Status = statusPtr(255)
	_, err := macfix.RunRemote(ssh, macfix.RemoteOptions{Host: "mac", Mode: macfix.ModeFix})
	if err == nil || !strings.Contains(err.Error(), "could not reach") {
		t.Errorf("err = %v", err)
	}
	if len(ssh.execs) != 0 {
		t.Errorf("Exec called")
	}
}

// Nothing after a probe that found a problem: no command, and so no password.
func TestRunRemoteStopsAtTheRunProbe(t *testing.T) {
	const unknown = "error: unknown command \"run\"\nRun agent-config --help for usage.\n"
	for _, c := range []struct {
		name, version string
		run           macfix.RunResult
		want          string
	}{
		{"the last release without agi run", "0.35.0\n", macfix.RunResult{Status: statusPtr(2), Stdout: unknown},
			"agent-config 0.35.0 on mac is too old: it has no `agi run fix-claude-code`; update it there (`agi self-update`, or re-run its install.sh), then retry"},
		{"TypeScript", "0.26.0\n", macfix.RunResult{Status: statusPtr(2), Stdout: unknown}, "agent-config 0.26.0 on mac is too old"},
		{"a newer number without agi run", "0.36.0-gueyp.exp.1\n", macfix.RunResult{Status: statusPtr(2), Stdout: unknown}, "is too old"},
		{"the item is not installed", "0.36.0\n", macfix.RunResult{Status: statusPtr(0), Stdout: "No installed item has commands.\n"},
			"which is not installed on mac: run `agi install fix-claude-code-permissions` there"},
		{"another failure", "0.35.0\n", macfix.RunResult{Status: statusPtr(1), Stdout: "error: old layout\n  fix: \x1b[31mmove it\r\n"},
			"`agi run` failed on mac (exit 1): error: old layout fix: [31mmove it"},
		{"no exit code", "0.36.0\n", macfix.RunResult{}, "`agi run` did not finish on mac"},
		{"ssh fails", "0.36.0\n", macfix.RunResult{Status: statusPtr(255)}, "could not reach mac over ssh"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ssh := newFakeSSH(c.version)
			ssh.run = c.run
			pw := "s3cret"
			_, err := macfix.RunRemote(ssh, macfix.RemoteOptions{Host: "mac", Mode: macfix.ModeFix, Password: &pw})
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want %q", err, c.want)
			}
			if len(ssh.execs) != 0 {
				t.Errorf("Exec called: %v", ssh.execs)
			}
		})
	}
}

// When the other Mac cannot read what is installed, `agi run` runs the command anyway, so this does.
func TestRunRemoteIncompleteListRunsTheCommand(t *testing.T) {
	ssh := newFakeSSH("0.36.0\n")
	ssh.run.Stdout = "agent-config: warning: " + macfix.IncompleteList + ": broken\n"
	if code, err := macfix.RunRemote(ssh, macfix.RemoteOptions{Host: "mac", Mode: macfix.ModeFix}); err != nil || code != 0 || len(ssh.execs) != 1 {
		t.Errorf("code %d, err %v, execs %v", code, err, ssh.execs)
	}
}

func TestRunRemoteFixSendsPasswordOnStdinOnly(t *testing.T) {
	ssh := newFakeSSH("0.36.0\n")
	pw := "hunter2"
	code, err := macfix.RunRemote(ssh, macfix.RemoteOptions{Host: "mac", Mode: macfix.ModeFix, Password: &pw})
	if err != nil || code != 0 {
		t.Fatalf("code %d, err %v", code, err)
	}
	if len(ssh.execs) != 1 || ssh.execs[0].input == nil || *ssh.execs[0].input != "hunter2\n" {
		t.Fatalf("execs = %v", ssh.execs)
	}
	if last := ssh.execs[0].args[len(ssh.execs[0].args)-1]; !strings.HasSuffix(last, " run fix-claude-code fix --password-stdin") {
		t.Errorf("command = %q", last)
	}
	for _, c := range append(append([]sshCall{}, ssh.probes...), ssh.execs...) {
		for _, a := range c.args {
			if strings.Contains(a, "hunter2") {
				t.Errorf("password in ssh argument %q", a)
			}
		}
	}
	for _, c := range ssh.probes {
		if c.input != nil {
			t.Errorf("probe got input")
		}
	}
}

func TestRunRemoteDiagnoseNeverSendsAPassword(t *testing.T) {
	ssh := newFakeSSH("0.36.0\n")
	pw := "hunter2"
	if _, err := macfix.RunRemote(ssh, macfix.RemoteOptions{Host: "mac", Mode: macfix.ModeDiagnose, Password: &pw}); err != nil {
		t.Fatal(err)
	}
	if len(ssh.execs) != 1 || ssh.execs[0].input != nil {
		t.Fatalf("execs = %v", ssh.execs)
	}
	for _, a := range ssh.execs[0].args {
		if strings.Contains(a, "--password") || strings.Contains(a, "hunter2") {
			t.Errorf("argument %q", a)
		}
	}
}

func TestRunRemoteExitCodes(t *testing.T) {
	ssh := newFakeSSH("0.36.0\n")
	ssh.exec = macfix.RunResult{}
	if code, err := macfix.RunRemote(ssh, macfix.RemoteOptions{Host: "mac", Mode: macfix.ModeDiagnose}); err != nil || code != 255 {
		t.Errorf("nil status: %d, %v", code, err)
	}
	ssh.exec = macfix.RunResult{Status: statusPtr(3)}
	if code, err := macfix.RunRemote(ssh, macfix.RemoteOptions{Host: "mac", Mode: macfix.ModeDiagnose}); err != nil || code != 3 {
		t.Errorf("status 3: %d, %v", code, err)
	}
}

func TestRunRemoteForwardsBinaryAndTimeout(t *testing.T) {
	ssh := newFakeSSH("0.36.0\n")
	sec := 30.0
	_, err := macfix.RunRemote(ssh, macfix.RemoteOptions{Host: "mac", Mode: macfix.ModeDiagnose, Binary: "b/claude", LaunchTimeoutSec: &sec})
	if err != nil {
		t.Fatal(err)
	}
	if want := macfix.SSHArgs("mac", macfix.RemoteCommand(macfix.ModeDiagnose, "b/claude", &sec, false)); !reflect.DeepEqual(ssh.execs[0].args, want) {
		t.Errorf("args = %q", ssh.execs[0].args)
	}
	if want := macfix.SSHArgs("mac", macfix.Launcher+" --version"); !reflect.DeepEqual(ssh.probes[0].args, want) {
		t.Errorf("probe args = %q", ssh.probes[0].args)
	}
	if want := macfix.SSHArgs("mac", macfix.Launcher+" run 2>&1"); !reflect.DeepEqual(ssh.probes[1].args, want) {
		t.Errorf("run probe args = %q", ssh.probes[1].args)
	}
}

// installScript writes an executable shell script at dir/name that prints version for
// --version, lists the fix command for a bare run (on stderr, which the probe must capture too),
// and otherwise records its arguments, one per line, and its stdin.
func installScript(t *testing.T, dir, name, version, argsFile, stdinFile string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\n" +
		"if [ \"$1\" = \"--version\" ]; then echo '" + version + "'; exit 0; fi\n" +
		"if [ \"$*\" = run ]; then echo '  fix-claude-code  x' >&2; exit 0; fi\n" +
		"for a in \"$@\"; do printf '%s\\n' \"$a\"; done > '" + argsFile + "'\n" +
		"cat > '" + stdinFile + "'\n" +
		"exit 0\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
}

func shRun(t *testing.T, home string, pathDirs []string, binDir, command string) string {
	t.Helper()
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	env := []string{"HOME=" + home, "PATH=" + strings.Join(append(pathDirs, "/usr/bin", "/bin"), ":")}
	if binDir != "" {
		env = append(env, "AGENT_CONFIG_BIN_DIR="+binDir)
	}
	c := exec.Command(sh, "-c", command)
	c.Env = env
	c.Stdin = strings.NewReader("pw\n")
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("sh -c failed: %v\n%s", err, out)
	}
	return string(out)
}

// crossMachine runs the version probe and the fix command the way ssh would on the remote.
func crossMachine(t *testing.T, home string, pathDirs []string, binDir, wantVersion, argsFile, stdinFile string) {
	t.Helper()
	out := shRun(t, home, pathDirs, binDir, macfix.Launcher+" --version")
	if p := macfix.RemoteVersionProblem("mac", statusPtr(0), out); p != "" {
		t.Fatalf("version %q: %s", out, p)
	}
	if strings.TrimSpace(out) != wantVersion {
		t.Fatalf("version = %q", out)
	}
	list := shRun(t, home, pathDirs, binDir, macfix.RemoteRunProbe)
	if p := macfix.RemoteRunProblem("mac", wantVersion, statusPtr(0), list); p != "" {
		t.Fatalf("list %q: %s", list, p)
	}
	sec := 30.0
	shRun(t, home, pathDirs, binDir, macfix.RemoteCommand(macfix.ModeFix, "it's here/claude", &sec, true))
	args, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatal(err)
	}
	if want := "run\nfix-claude-code\nfix\n--binary\nit's here/claude\n--timeout\n30\n--password-stdin\n"; string(args) != want {
		t.Errorf("args = %q", args)
	}
	if in, _ := os.ReadFile(stdinFile); string(in) != "pw\n" {
		t.Errorf("stdin = %q", in)
	}
}

func skipWithoutSh(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh")
	}
}

func TestGoFixesAMachineInstalledInLocalBin(t *testing.T) {
	skipWithoutSh(t)
	home, scratch := t.TempDir(), t.TempDir()
	argsFile, stdinFile := filepath.Join(scratch, "args"), filepath.Join(scratch, "stdin")
	installScript(t, filepath.Join(home, ".local", "bin"), "agent-config", "0.36.0", argsFile, stdinFile)
	crossMachine(t, home, nil, "", "0.36.0", argsFile, stdinFile)
}

func TestGoFixesAGoMachineInstalledOffLocalBin(t *testing.T) {
	skipWithoutSh(t)
	home, scratch, other := t.TempDir(), t.TempDir(), t.TempDir()
	argsFile, stdinFile := filepath.Join(scratch, "args"), filepath.Join(scratch, "stdin")
	installScript(t, other, "agi", "0.30.0-dev", argsFile, stdinFile)
	crossMachine(t, home, []string{other}, "", "0.30.0-dev", argsFile, stdinFile)
}

func TestAgentConfigBinDirWinsOverPath(t *testing.T) {
	skipWithoutSh(t)
	home, scratch, binDir, other := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	argsFile, stdinFile := filepath.Join(scratch, "args"), filepath.Join(scratch, "stdin")
	installScript(t, binDir, "agent-config", "0.27.0", argsFile, stdinFile)
	installScript(t, other, "agi", "0.30.0-dev", filepath.Join(scratch, "other-args"), filepath.Join(scratch, "other-stdin"))
	crossMachine(t, home, []string{other}, binDir, "0.27.0", argsFile, stdinFile)
	if _, err := os.Stat(filepath.Join(scratch, "other-args")); err == nil {
		t.Error("the PATH install ran")
	}
}
