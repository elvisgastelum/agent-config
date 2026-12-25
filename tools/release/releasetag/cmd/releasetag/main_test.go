package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// linear is a history c1 <- c2 <- c3 <- c4.
func linear(a, b string) (bool, error) {
	if a < "c1" || a > "c4" || b < "c1" || b > "c4" {
		return false, errors.New("unknown commit")
	}
	return a <= b, nil
}

func TestRun(t *testing.T) {
	var out, errb bytes.Buffer
	args := []string{"-ref", "refs/heads/next", "-tag", "v0.31.0-dev", "-repo", "o/r", "-sha", "c2", "-tags-file", "-"}
	stdin := strings.NewReader("c1\trefs/tags/v0.31.0-dev.1\n")
	if code := run(args, stdin, &out, &errb, linear); code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errb.String())
	}
	want := "tag=v0.31.0-dev.2\ncreate=true\nidentity=https://github.com/o/r/.github/workflows/release.yml@refs/heads/next\nskip=false\n"
	if out.String() != want {
		t.Fatalf("stdout = %q, want %q", out.String(), want)
	}

	out.Reset()
	errb.Reset()
	args = []string{"-ref", "refs/heads/feature", "-tag", "v0.30.0", "-repo", "o/r"}
	if code := run(args, strings.NewReader(""), &out, &errb, linear); code != 1 {
		t.Fatalf("code = %d, want 1", code)
	}
	if want := "releasetag: release.yml runs only from main, next or gueyp, got: refs/heads/feature\n"; errb.String() != want || out.Len() != 0 {
		t.Fatalf("stderr = %q stdout = %q", errb.String(), out.String())
	}

	out.Reset()
	errb.Reset()
	args = []string{"-ref", "refs/heads/gueyp", "-repo", "o/r", "-sha", "c1", "-tags-file", "-"}
	if code := run(args, strings.NewReader("c1\trefs/tags/v0.30.0\n"), &out, &errb, linear); code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errb.String())
	}
	want = "tag=v0.30.0-gueyp.exp.1\ncreate=true\nidentity=https://github.com/o/r/.github/workflows/release.yml@refs/heads/gueyp\nskip=false\n"
	if out.String() != want {
		t.Fatalf("stdout = %q, want %q", out.String(), want)
	}
}

const gueypTags = "c1\trefs/tags/v0.30.0\nc1\trefs/tags/v0.30.0-gueyp.exp.1\nc3\trefs/tags/v0.30.0-gueyp.exp.2\n"

// TestRunStale covers runs that execute out of commit order: a commit the
// tag on its line already contains is skipped, not published.
func TestRunStale(t *testing.T) {
	identity := "identity=https://github.com/o/r/.github/workflows/release.yml@refs/heads/gueyp\n"
	tests := []struct {
		name, sha, stdout, stderr string
	}{
		{"older commit", "c2",
			"tag=v0.30.0-gueyp.exp.3\ncreate=false\n" + identity + "skip=true\nlatest=v0.30.0-gueyp.exp.2\n",
			"releasetag: c2 is already in v0.30.0-gueyp.exp.2 (c3), a tag on its line; skipping: nothing to publish\n"},
		{"same commit", "c3",
			"tag=v0.30.0-gueyp.exp.3\ncreate=false\n" + identity + "skip=true\nlatest=v0.30.0-gueyp.exp.2\n",
			"releasetag: c3 is already in v0.30.0-gueyp.exp.2 (c3), a tag on its line; skipping: nothing to publish\n"},
		{"newer commit", "c4",
			"tag=v0.30.0-gueyp.exp.3\ncreate=true\n" + identity + "skip=false\n", ""},
	}
	for _, tt := range tests {
		var out, errb bytes.Buffer
		args := []string{"-ref", "refs/heads/gueyp", "-repo", "o/r", "-sha", tt.sha, "-tags-file", "-"}
		if code := run(args, strings.NewReader(gueypTags), &out, &errb, linear); code != 0 {
			t.Fatalf("%s: code = %d, stderr = %q", tt.name, code, errb.String())
		}
		if out.String() != tt.stdout || errb.String() != tt.stderr {
			t.Errorf("%s: stdout = %q stderr = %q, want %q and %q", tt.name, out.String(), errb.String(), tt.stdout, tt.stderr)
		}
	}
}

func TestRunStaleErrors(t *testing.T) {
	// Numbering a new tag needs the commit to check.
	var out, errb bytes.Buffer
	args := []string{"-ref", "refs/heads/gueyp", "-repo", "o/r", "-tags-file", "-"}
	if code := run(args, strings.NewReader(gueypTags), &out, &errb, linear); code != 1 || out.Len() != 0 {
		t.Fatalf("no -sha: code = %d stdout = %q, want 1 and nothing", code, out.String())
	}
	if want := "releasetag: -sha is required to number a new tag\n"; errb.String() != want {
		t.Errorf("no -sha: stderr = %q, want %q", errb.String(), want)
	}

	// A failed ancestry check fails the run: nothing on stdout.
	out.Reset()
	errb.Reset()
	args = []string{"-ref", "refs/heads/gueyp", "-repo", "o/r", "-sha", "c9", "-tags-file", "-"}
	if code := run(args, strings.NewReader(gueypTags), &out, &errb, linear); code != 1 || out.Len() != 0 || !strings.HasPrefix(errb.String(), "releasetag: ") {
		t.Errorf("unknown commit: code = %d stdout = %q stderr = %q", code, out.String(), errb.String())
	}

	// An existing full tag is released as asked, with no ancestry check.
	out.Reset()
	errb.Reset()
	never := func(a, b string) (bool, error) { t.Fatalf("isAncestor called for an existing tag"); return false, nil }
	args = []string{"-ref", "refs/heads/gueyp", "-tag", "v0.30.0-gueyp.exp.1", "-repo", "o/r", "-tags-file", "-"}
	if code := run(args, strings.NewReader(gueypTags), &out, &errb, never); code != 0 {
		t.Fatalf("existing tag: code = %d stderr = %q", code, errb.String())
	}
	if want := "tag=v0.30.0-gueyp.exp.1\ncreate=false\nidentity=https://github.com/o/r/.github/workflows/release.yml@refs/heads/gueyp\nskip=false\n"; out.String() != want {
		t.Errorf("existing tag: stdout = %q, want %q", out.String(), want)
	}
}

// TestGitIsAncestor runs the real git: exit 0 is yes, 1 is no, anything else
// (an unknown commit) is an error, never a no.
func TestGitIsAncestor(t *testing.T) {
	dir := t.TempDir()
	for k, v := range map[string]string{
		"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_SYSTEM": os.DevNull,
		"GIT_AUTHOR_NAME": "t", "GIT_AUTHOR_EMAIL": "t@example.com",
		"GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.com",
	} {
		t.Setenv(k, v)
	}
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	git("commit", "-q", "--allow-empty", "-m", "one")
	one := git("rev-parse", "HEAD")
	git("commit", "-q", "--allow-empty", "-m", "two")
	two := git("rev-parse", "HEAD")
	t.Chdir(dir)

	for _, tt := range []struct {
		a, b string
		want bool
	}{{one, two, true}, {two, two, true}, {two, one, false}} {
		got, err := gitIsAncestor(tt.a, tt.b)
		if err != nil || got != tt.want {
			t.Errorf("gitIsAncestor(%s, %s) = %v, %v, want %v", tt.a, tt.b, got, err, tt.want)
		}
	}
	if got, err := gitIsAncestor("0123456789012345678901234567890123456789", two); err == nil || got {
		t.Errorf("unknown commit: got %v, %v, want an error", got, err)
	}
}

// TestRunMain covers a stable release from main: it needs no -sha, runs no
// ancestry check and prints main's identity.
func TestRunMain(t *testing.T) {
	never := func(a, b string) (bool, error) {
		t.Errorf("a stable release must not check ancestry, got %s %s", a, b)
		return false, nil
	}
	for _, attest := range []bool{false, true} {
		var out, errb bytes.Buffer
		args := []string{"-ref", "refs/heads/main", "-tag", "v0.31.0", "-repo", "o/r"}
		if attest {
			args = append(args, "-attest-only")
		} else {
			args = append(args, "-tags-file", "-")
		}
		stdin := strings.NewReader("c4\trefs/tags/v0.31.0\nc4\trefs/tags/v0.31.0-dev.1\n")
		if code := run(args, stdin, &out, &errb, never); code != 0 {
			t.Fatalf("attest=%v: code = %d, stderr = %q", attest, code, errb.String())
		}
		want := "tag=v0.31.0\ncreate=false\nidentity=https://github.com/o/r/.github/workflows/release.yml@refs/heads/main\nskip=false\n"
		if out.String() != want || errb.Len() != 0 {
			t.Errorf("attest=%v: stdout = %q stderr = %q, want %q and nothing", attest, out.String(), errb.String(), want)
		}
	}
}
