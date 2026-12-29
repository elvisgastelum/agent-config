package provider

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"
)

type exitError int

func (e exitError) Error() string { return fmt.Sprintf("exit status %d", int(e)) }
func (e exitError) ExitCode() int { return int(e) }

func TestGitHubFailures(t *testing.T) {
	for _, tc := range []struct {
		name    string
		out     string
		err     error
		missing bool
	}{
		{"not installed", "", fmt.Errorf("gh: %w", exec.ErrNotFound), true},
		{"expired token", "", errors.New("gh: exit status 1: HTTP 401: Bad credentials Try authenticating with: gh auth login"), true},
		{"unknown host", "", errors.New("gh: exit status 1: none of the git remotes configured for this repository point to a known GitHub host. " +
			"To tell gh about a new GitHub host, please use `gh auth login`"), true},
		{"other GH_HOST", "", errors.New("gh: exit status 1: none of the git remotes configured for this repository " +
			"correspond to the GH_HOST environment variable. Try adding a matching remote or unsetting the variable"), true},
		{"no remotes", "", errors.New("gh: exit status 1: no git remotes found"), true},
		{"exit 4", "", fmt.Errorf("gh: %w", exitError(4)), true},
		{"server error", "", fmt.Errorf("gh: %w: HTTP 502", exitError(1)), false},
		{"invalid JSON", "not json", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeRunner{url: "https://github.com/o/r", out: tc.out, err: tc.err}
			prs, missing, err := PullRequests(context.Background(), f, t.TempDir(), nil)
			if prs != nil {
				t.Errorf("prs = %v", prs)
			}
			if tc.missing {
				if err != nil || !strings.Contains(missing, "gh auth login") {
					t.Errorf("missing=%q err=%v", missing, err)
				}
				if !errors.Is(tc.err, exec.ErrNotFound) && !strings.Contains(missing, tc.err.Error()) {
					t.Errorf("missing=%q lacks what gh said", missing)
				}
				return
			}
			if err == nil || missing != "" || tc.err != nil && !errors.Is(err, tc.err) {
				t.Errorf("missing=%q err=%v", missing, err)
			}
		})
	}
}
