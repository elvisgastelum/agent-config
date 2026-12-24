package version

import (
	"strings"
	"testing"
)

func TestBranchVersion(t *testing.T) {
	commit := strings.Repeat("0a1b", 10)
	for _, tc := range []struct{ base, commit, want string }{
		{"0.34.0", commit, "0.34.0+branch.g0a1b0a1b0a1b"},
		{"0.35.0-dev.2", commit, "0.35.0-dev.2+branch.g0a1b0a1b0a1b"},
		{"0.34.0+old", commit, "0.34.0+branch.g0a1b0a1b0a1b"},
		{"0.34.0", strings.Repeat("ab", 32), "0.34.0+branch.gabababababab"},
		{"nope", commit, ""},
		{"0.34.0", commit[:12], ""},
		{"0.34.0", strings.ToUpper(commit), ""},
		{"0.34.0", "", ""},
	} {
		got := BranchVersion(tc.base, tc.commit)
		if got != tc.want {
			t.Errorf("BranchVersion(%q, %q) = %q, want %q", tc.base, tc.commit, got, tc.want)
		}
		if got == "" {
			continue
		}
		if short, ok := BranchCommit(got); !ok || short != tc.commit[:12] {
			t.Errorf("BranchCommit(%q) = %q, %v", got, short, ok)
		}
		if _, _, ok := Classify(got); ok {
			t.Errorf("%s classifies as a release", got)
		}
	}
	for _, v := range []string{"0.34.0", "0.34.0+5.g0a1b0a1b0a1b", "0.34.0+branch.g0a1b", "0.34.0+branch.gzzzzzzzzzzzz", "x"} {
		if c, ok := BranchCommit(v); ok {
			t.Errorf("BranchCommit(%q) = %q, want none", v, c)
		}
	}
}
