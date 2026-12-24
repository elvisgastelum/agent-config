package version

import "strings"

// branchBuild starts the build metadata of a build from a git branch.
const branchBuild = "branch.g"

// ShortCommitLen is how much of a commit hash a branch build's version and messages carry.
const ShortCommitLen = 12

// IsCommit reports whether s is a full lower-case git commit hash (SHA-1 or SHA-256).
func IsCommit(s string) bool {
	return (len(s) == 40 || len(s) == 64) && isLowerHex(s)
}

func isLowerHex(s string) bool {
	for i := 0; i < len(s); i++ {
		if (s[i] < '0' || s[i] > '9') && (s[i] < 'a' || s[i] > 'f') {
			return false
		}
	}
	return s != ""
}

// BranchVersion is the version of a build of commit from a git branch, where base is the newest
// release in its history: X.Y.Z[-pre]+branch.g<12 hex digits>. It never classifies as a release, so
// CurrentChannel is experimental. It is "" when base does not parse or commit is no full hash.
func BranchVersion(base, commit string) string {
	v, err := Parse(base)
	if err != nil || !IsCommit(commit) {
		return ""
	}
	v.Build = branchBuild + commit[:ShortCommitLen]
	return v.String()
}

// BranchCommit is the short commit hash in v, the version of a branch build; ok is false for the
// version of any other build.
func BranchCommit(v string) (commit string, ok bool) {
	sv, err := Parse(v)
	if err != nil {
		return "", false
	}
	commit, ok = strings.CutPrefix(sv.Build, branchBuild)
	if !ok || len(commit) != ShortCommitLen || !isLowerHex(commit) {
		return "", false
	}
	return commit, true
}
