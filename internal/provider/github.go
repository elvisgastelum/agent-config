package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

func init() {
	register(planrepo.ProviderGitHub, Tool{
		Name:         "gh",
		SignIn:       "gh auth login",
		Env:          []string{"GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1"},
		PullRequests: githubPRs,
	})
}

// githubPRs lists at most the newest 1000 pull requests. gh picks the repository from the remotes of
// the checkout, as it does for the user: it follows ssh aliases and reads a fork's parent.
func githubPRs(_ context.Context, run Run, _ Repo) ([]PR, error) {
	out, err := run("pr", "list", "--state", "all", "--limit", "1000",
		"--json", "number,title,url,state,headRefName,body,author,isDraft")
	if err != nil {
		if githubUnavailable(err) {
			err = fmt.Errorf("%w: %w", ErrUnavailable, err)
		}
		return nil, fmt.Errorf("gh pr list: %w", err)
	}
	var raw []struct {
		Number      int    `json:"number"`
		Title       string `json:"title"`
		URL         string `json:"url"`
		State       string `json:"state"`
		HeadRefName string `json:"headRefName"`
		Body        string `json:"body"`
		IsDraft     bool   `json:"isDraft"`
		Author      struct {
			Login string `json:"login"`
		} `json:"author"`
	}
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("parse gh pr list: %w", err)
	}
	prs := make([]PR, 0, len(raw))
	for _, p := range raw {
		prs = append(prs, PR{
			Number: p.Number, Title: p.Title, URL: p.URL, State: p.State,
			HeadRefName: p.HeadRefName, Body: p.Body, Author: p.Author.Login, IsDraft: p.IsDraft,
		})
	}
	return prs, nil
}

// githubUnavailable reports whether gh failed because it has no valid account for the repository's
// host. gh exits 4 without any account. With one it exits 1, and names `gh auth login` both for an
// expired token and for remotes on hosts it does not know. The other messages are for a GH_HOST that
// no remote is on, and for an origin that is not a URL of a server.
func githubUnavailable(err error) bool {
	var exit interface{ ExitCode() int }
	if errors.As(err, &exit) && exit.ExitCode() == 4 {
		return true
	}
	for _, s := range []string{"gh auth login", "correspond to the GH_HOST environment variable", "no git remotes found"} {
		if strings.Contains(err.Error(), s) {
			return true
		}
	}
	return false
}
