package provider

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"unicode"

	"github.com/elvisgastelum/agent-config/internal/gitsafe"
	"github.com/elvisgastelum/agent-config/internal/paths"
)

// maxStderr is how many characters of a program's stderr an error repeats.
const maxStderr = 1000

// Runner runs a command in dir and returns its stdout. On failure the error includes the stderr.
type Runner interface {
	Run(ctx context.Context, dir, name string, args ...string) ([]byte, error)
}

// InputRunner is a Runner that can also give a program text on its stdin, where the text of the user
// goes: it has no length limit there and cannot pass for an option.
type InputRunner interface {
	Runner
	RunInput(ctx context.Context, dir, stdin, name string, args ...string) ([]byte, error)
}

// ExecRunner is the Runner that starts real processes.
type ExecRunner struct {
	Warned func(text string) // gets the stderr of a program that succeeded, on one line; nil for nobody
}

// Run runs name with args for dir, in the folder gitsafe allows: the provider tools run git too. The
// environment cannot redirect git, messages are in English, and nothing prompts. The stderr in an
// error is one line that is safe to print and has no credentials of a remote URL.
func (r ExecRunner) Run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	return r.RunInput(ctx, dir, "", name, args...)
}

// RunInput is Run with stdin as the input of the program. An empty stdin gives it none.
func (r ExecRunner) RunInput(ctx context.Context, dir, stdin, name string, args ...string) ([]byte, error) {
	folder, err := gitsafe.Folder(dir)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	if name == "git" {
		if cmd, err = gitsafe.Command(ctx, name, folder, args...); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	cmd.Dir = folder
	var env []string
	for _, kv := range paths.FromOS().Environ() {
		switch strings.ToUpper(strings.SplitN(kv, "=", 2)[0]) {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE":
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "LC_ALL=C", "LANGUAGE=", "GIT_TERMINAL_PROMPT=0")
	for _, t := range tools {
		if t.Name == name {
			env = append(env, t.Env...)
		}
	}
	cmd.Env = env
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("%s: %w: %s", name, err, message(stderr.String()))
	}
	if r.Warned != nil && stderr.Len() > 0 {
		r.Warned(message(stderr.String()))
	}
	return stdout.Bytes(), nil
}

var (
	// The userinfo patterns reach to the last "@" of the word, because a password may hold a slash, a
	// quote or an "@". That may cut a path too, which only makes the message shorter.
	urlUserinfo = regexp.MustCompile(`://\S*@`)
	urlQuery    = regexp.MustCompile(`(://[^\s'"?#]*)[?#][^\s'"]*`)
	// scpUserinfo is the user:password@ of a remote without a scheme. A plain user, as in
	// git@host:path, stays.
	scpUserinfo = regexp.MustCompile(`[^\s'"@:/]+:\S*@`)
)

// message is what a program printed, for an error: without credentials, on one line and not long.
func message(s string) string {
	s = oneLine(s)
	if r := []rune(s); len(r) > maxStderr {
		s = string(r[:maxStderr]) + "..."
	}
	return s
}

// oneLine is s without credentials and on one printable line.
func oneLine(s string) string {
	s = urlUserinfo.ReplaceAllString(s, "://")
	s = urlQuery.ReplaceAllString(s, "$1")
	s = scpUserinfo.ReplaceAllString(s, "")
	return printable(strings.Join(strings.Fields(s), " "))
}

// printable is s without the characters that do not print, such as line breaks, terminal escapes and
// text direction marks.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s)
}
