package planningguard

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestGitWritesOrRuns(t *testing.T) {
	for name, tc := range map[string]struct {
		sub  string
		rest []string
		want bool
	}{
		"output":             {"log", []string{"--output=x"}, true},
		"output separate":    {"diff", []string{"--output", "x"}, true},
		"output abbrev":      {"show", []string{"--outp=x"}, true},
		"grep -O":            {"grep", []string{"-Oless", "x"}, true},
		"grep cluster":       {"grep", []string{"-nOless", "x"}, true},
		"grep open files":    {"grep", []string{"--open-files-in-pager=less", "x"}, true},
		"grep plain":         {"grep", []string{"-n", "--only-matching", "x"}, false},
		"log oneline":        {"log", []string{"--oneline"}, false},
		"non grep uppercase": {"log", []string{"-O"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := gitWritesOrRuns(tc.sub, tc.rest); got != tc.want {
				t.Errorf("gitWritesOrRuns = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestPushAllowed(t *testing.T) {
	for name, tc := range map[string]struct {
		rest []string
		want bool
	}{
		"no operand":     {nil, false},
		"only option":    {[]string{"-u"}, false},
		"origin":         {[]string{"origin"}, true},
		"origin branch":  {[]string{"-u", "origin", "main"}, true},
		"other remote":   {[]string{"upstream"}, false},
		"force refspec":  {[]string{"origin", "+main"}, false},
		"delete refspec": {[]string{"origin", ":main"}, false},
		"force option":   {[]string{"--force", "origin"}, false},
	} {
		t.Run(name, func(t *testing.T) {
			if got := PushAllowed(tc.rest); got != tc.want {
				t.Errorf("PushAllowed = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestGitCall: the folder and the subcommand git would run, and no global option but the plain ones.
func TestGitCall(t *testing.T) {
	root := gitRepo(t)
	g := New(testHost(root, nil))
	for command, want := range map[string]string{
		"status -s":                    root + " status",
		"-C src log":                   filepath.Join(root, "src") + " log",
		"-C src -C .. --no-pager diff": root + " diff",
		"-C":                           "refused",
		"-Csrc log":                    "refused",
		"-c a.b=c status":              "refused",
		"--git-dir=x status":           "refused",
		"--attr-source status init x":  "refused",
		"--shallow-file status push":   "refused",
		"--literal-pathspecs status":   "refused",
		"--version":                    root + " ",
	} {
		folder, sub, _, detail := g.GitCall(strings.Fields(command), root)
		got := folder + " " + sub
		if detail != "" {
			got = "refused"
		}
		if got != want {
			t.Errorf("git %s: got %q, want %q", command, got, want)
		}
	}
}
