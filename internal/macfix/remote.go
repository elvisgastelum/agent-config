package macfix

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/elvisgastelum/agent-config/internal/commands"
)

// RemoteOptions configures RunRemote.
type RemoteOptions struct {
	Host   string
	Mode   Mode
	Binary string
	// LaunchTimeoutSec is forwarded as --timeout when set.
	LaunchTimeoutSec *float64
	// Password is sent over ssh's stdin, and only in fix mode.
	Password *string
}

// SSH runs ssh. Tests replace it to see every argument and byte of stdin.
type SSH interface {
	// Probe runs ssh with stdin closed, stdout captured and stderr discarded. An error means
	// ssh could not start.
	Probe(args []string) (RunResult, error)
	// Exec runs ssh with input (nil for none) on stdin and its stdout and stderr passed through.
	Exec(args []string, input *string) (RunResult, error)
}

// ShellQuote single-quotes value for a POSIX shell.
func ShellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

var safeHostRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.@:%-]*$`)

// IsSafeHost reports whether host is an ssh alias or user@host. Anything starting with '-'
// would be parsed as an ssh option.
func IsSafeHost(host string) bool { return safeHostRe.MatchString(host) }

// Launcher is the shell code that sets L to the agent-config on the remote Mac: a TypeScript
// install at ${AGENT_CONFIG_BIN_DIR:-$HOME/.local/bin}/agent-config comes first, then agent-config
// or agi on the remote PATH widened with Homebrew's /opt/homebrew/bin and /usr/local/bin, which a
// non-interactive ssh shell lacks. The password is never part of it: the remote reads it from
// stdin.
const Launcher = `L="${AGENT_CONFIG_BIN_DIR:-$HOME/.local/bin}/agent-config"; ` +
	`[ -x "$L" ] || L="$(PATH="${AGENT_CONFIG_BIN_DIR:-$HOME/.local/bin}:$PATH:/opt/homebrew/bin:/usr/local/bin"; ` +
	`command -v agent-config || command -v agi)" || L=agent-config; "$L"`

// runFix is what follows the program name to run this tool.
const runFix = commands.Run + " " + FixCommand

// RemoteRunProbe asks the agent-config on the remote Mac which item commands it can run; see
// RemoteRunProblem.
const RemoteRunProbe = Launcher + " " + commands.Run + " 2>&1"

// Exit codes a probe tells apart: ssh's own failure, and a command that agent-config does not know.
const (
	sshFailed      = 255
	unknownCommand = 2
)

// RemoteCommand is the command run on the remote Mac.
func RemoteCommand(mode Mode, binary string, launchTimeoutSec *float64, stdinPassword bool) string {
	parts := []string{Launcher, runFix, string(mode)}
	if binary != "" {
		parts = append(parts, "--binary", ShellQuote(binary))
	}
	if launchTimeoutSec != nil {
		parts = append(parts, "--timeout", FormatNumber(*launchTimeoutSec))
	}
	if stdinPassword {
		parts = append(parts, "--password-stdin")
	}
	return strings.Join(parts, " ")
}

const jsWS = `[\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]`

var (
	sshHostRe  = regexp.MustCompile(`^` + jsWS + `*[Hh][Oo][Ss][Tt]` + jsWS + `*(?:=|` + jsWS + `)` + jsWS + `*([^\n\r\x{2028}\x{2029}]+?)` + jsWS + `*$`)
	jsWSRunRe  = regexp.MustCompile(jsWS + `+`)
	patternsRe = regexp.MustCompile(`[*?!]`)
)

// SSHHostsFrom lists the concrete host aliases an ssh config names, in file order and without
// duplicates. Wildcard and negated patterns (*, ?, !) name no single machine and are skipped;
// Include files are not followed.
func SSHHostsFrom(config string) []string {
	hosts := []string{}
	for _, line := range strings.Split(config, "\n") {
		m := sshHostRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		for _, alias := range jsWSRunRe.Split(m[1], -1) {
			if !patternsRe.MatchString(alias) && IsSafeHost(alias) && !slices.Contains(hosts, alias) {
				hosts = append(hosts, alias)
			}
		}
	}
	return hosts
}

// SSHHosts lists the host aliases in ~/.ssh/config; none when it is missing or unreadable.
func SSHHosts(home string) []string {
	data, err := os.ReadFile(filepath.Join(home, ".ssh", "config"))
	if err != nil {
		return []string{}
	}
	return SSHHostsFrom(string(data))
}

// SSHArgs runs command on host non-interactively, ending option parsing before the host.
func SSHArgs(host, command string) []string {
	return []string{"-o", "BatchMode=yes", "-o", "ConnectTimeout=15", "--", host, command}
}

// remoteVersionRe accepts the bare version both CLIs print: x.y.z, with a pre-release such as
// Go's 0.30.0-dev, and build metadata.
var remoteVersionRe = regexp.MustCompile(`^\d+\.\d+\.\d+(?:-[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$`)

// updateHint is how to update the agent-config of another Mac.
const updateHint = "update it there (`agi self-update`, or re-run its install.sh), then retry"

// IncompleteList is in the warning `agi run` prints when it could not read which items are
// installed. The list then proves nothing about an item it lacks.
const IncompleteList = "this list may be incomplete"

// RemoteVersionProblem says what to tell the user when there is no working agent-config on the
// other Mac, or "" when there is one. output is what its --version printed there. Which commands
// it has is for RemoteRunProblem to say.
func RemoteVersionProblem(host string, status *int, output string) string {
	if status != nil && *status == sshFailed {
		return fmt.Sprintf("could not reach %s over ssh (key-based login is required)", host)
	}
	if status == nil || *status != 0 || !remoteVersionRe.MatchString(jsTrim(output)) {
		return fmt.Sprintf("agent-config does not run on %s: install it there first (its install.sh)", host)
	}
	return ""
}

// RemoteRunProblem says what to tell the user when the agent-config on the other Mac cannot run
// `agi run fix-claude-code`, or "" when it can, or when its list is incomplete and does not say.
// status and output are of a bare `agi run` there, stderr included. A version without `agi run`
// answers it as an unknown command, with exit 2, and a version with it lists the commands of the
// installed items and exits 0. The version number cannot tell them apart: a development or branch
// build carries the number of an older release. Any other status is a failure of its own, such as a
// layout that agi refuses, so the message quotes it.
func RemoteRunProblem(host, version string, status *int, output string) string {
	switch {
	case status == nil:
		return fmt.Sprintf("`agi run` did not finish on %s", host)
	case *status == sshFailed:
		return fmt.Sprintf("could not reach %s over ssh (key-based login is required)", host)
	case *status == unknownCommand:
		return fmt.Sprintf("agent-config %s on %s is too old: it has no `agi %s`; %s", version, host, runFix, updateHint)
	case *status != 0:
		return fmt.Sprintf("`agi run` failed on %s (exit %d): %s", host, *status, oneLine(output))
	case strings.Contains(output, IncompleteList):
		return ""
	}
	for _, line := range strings.Split(output, "\n") {
		if f := strings.Fields(line); len(f) > 0 && f[0] == FixCommand {
			return ""
		}
	}
	_, c, _, _ := commands.Find([]string{FixCommand})
	return fmt.Sprintf("`agi %s` needs the item %s, which is not installed on %s: run `agi install %s` there, then retry",
		runFix, c.Owners[0], host, c.Owners[0])
}

// oneLine is remote output as one line, without the control characters that could move the cursor.
func oneLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

// RunRemote runs the fix on another Mac over ssh and returns the remote exit code (255 when
// ssh itself fails). The password, in fix mode only, goes over ssh's stdin, and only after both
// probes found nothing wrong with the agent-config there.
func RunRemote(ssh SSH, o RemoteOptions) (int, error) {
	if !IsSafeHost(o.Host) {
		return 0, fmt.Errorf("invalid host '%s'", o.Host)
	}
	probe, err := ssh.Probe(SSHArgs(o.Host, Launcher+" --version"))
	if err != nil {
		return 0, err
	}
	if problem := RemoteVersionProblem(o.Host, probe.Status, probe.Stdout); problem != "" {
		return 0, errors.New(problem)
	}
	version := jsTrim(probe.Stdout)
	probe, err = ssh.Probe(SSHArgs(o.Host, RemoteRunProbe))
	if err != nil {
		return 0, err
	}
	if problem := RemoteRunProblem(o.Host, version, probe.Status, probe.Stdout); problem != "" {
		return 0, errors.New(problem)
	}
	stdinPassword := o.Mode == ModeFix && o.Password != nil
	var input *string
	if stdinPassword {
		in := *o.Password + "\n"
		input = &in
	}
	r, err := ssh.Exec(SSHArgs(o.Host, RemoteCommand(o.Mode, o.Binary, o.LaunchTimeoutSec, stdinPassword)), input)
	if err != nil {
		return 0, err
	}
	if r.Status == nil {
		return sshFailed, nil
	}
	return *r.Status, nil
}
