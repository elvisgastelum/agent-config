package provider

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"unicode"
)

func TestMessage(t *testing.T) {
	for _, tc := range []struct{ name, in string }{
		{"user and password", "fatal: https://u:SECRET@h/x failed"},
		{"token alone", "fatal: https://SECRET@h/x failed"},
		{"slash in password", "fatal: https://u:SEC/RET@h/x failed"},
		{"at in password", "fatal: https://u:SEC@RET@h/x failed"},
		{"quote in password", "fatal: 'https://u:SEC'RET@h/x' failed"},
		{"scp form", "fatal: oauth2:SECRET@host:path failed"},
		{"query", "fatal: https://h/x?private_token=SECRET failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := message(tc.in)
			for _, s := range []string{"SEC", "RET", "private_token"} {
				if strings.Contains(got, s) {
					t.Errorf("message(%q) = %q", tc.in, got)
				}
			}
		})
	}

	const denied = "git@host: Permission denied (publickey)."
	if got := message(denied); got != denied {
		t.Errorf("message(%q) = %q", denied, got)
	}
	got := message("a\x1b[31m\r\nb\u202ec\x00")
	if got != "a[31m bc" || strings.ContainsFunc(got, func(r rune) bool { return !unicode.IsPrint(r) }) {
		t.Errorf("control characters: %q", got)
	}
	if got := message(strings.Repeat("x", maxStderr+50)); got != strings.Repeat("x", maxStderr)+"..." {
		t.Errorf("long text has %d characters", len(got))
	}
}

// TestExecRunnerHidesCredentials reaches for a closed local port only, so it needs no network.
func TestExecRunnerHidesCredentials(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("NO_PROXY", "127.0.0.1")
	t.Setenv("no_proxy", "127.0.0.1")
	_, err := ExecRunner{}.Run(context.Background(), t.TempDir(), "git", "ls-remote", "https://user:TOKEN@127.0.0.1:1/o/r.git")
	if err == nil {
		t.Fatal("ls-remote of a closed port succeeded")
	}
	if s := err.Error(); strings.Contains(s, "TOKEN") || strings.Contains(s, "user:") {
		t.Errorf("credentials in %q", s)
	}
}

func TestExecRunnerRunInput(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	out, err := ExecRunner{}.RunInput(context.Background(), t.TempDir(), "hello\n", "git", "hash-object", "--stdin")
	if err != nil || strings.TrimSpace(string(out)) != "ce013625030ba8dba906f756967f9e9ca394464a" {
		t.Errorf("out=%q err=%v", out, err)
	}
}
