package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	var out, errb bytes.Buffer
	args := []string{"-ref", "refs/heads/next", "-tag", "v0.31.0-dev", "-repo", "o/r", "-tags-file", "-"}
	stdin := strings.NewReader("aaa\trefs/tags/v0.31.0-dev.1\n")
	if code := run(args, stdin, &out, &errb); code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errb.String())
	}
	want := "tag=v0.31.0-dev.2\ncreate=true\nidentity=https://github.com/o/r/.github/workflows/release.yml@refs/heads/next\n"
	if out.String() != want {
		t.Fatalf("stdout = %q, want %q", out.String(), want)
	}

	out.Reset()
	errb.Reset()
	args = []string{"-ref", "refs/heads/feature", "-tag", "v0.30.0", "-repo", "o/r"}
	if code := run(args, strings.NewReader(""), &out, &errb); code != 1 {
		t.Fatalf("code = %d, want 1", code)
	}
	if want := "releasetag: release.yml runs only from main, next or gueyp, got: refs/heads/feature\n"; errb.String() != want || out.Len() != 0 {
		t.Fatalf("stderr = %q stdout = %q", errb.String(), out.String())
	}

	out.Reset()
	errb.Reset()
	args = []string{"-ref", "refs/heads/gueyp", "-repo", "o/r", "-tags-file", "-"}
	if code := run(args, strings.NewReader("aaa\trefs/tags/v0.30.0\n"), &out, &errb); code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, errb.String())
	}
	want = "tag=v0.30.0-gueyp.exp.1\ncreate=true\nidentity=https://github.com/o/r/.github/workflows/release.yml@refs/heads/gueyp\n"
	if out.String() != want {
		t.Fatalf("stdout = %q, want %q", out.String(), want)
	}
}
