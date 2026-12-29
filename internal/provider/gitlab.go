package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

// What glab prints and how it picks the repository were checked with glab 1.134.0.

func init() {
	register(planrepo.ProviderGitLab, Tool{
		Name:         "glab",
		SignIn:       "glab auth login",
		Env:          []string{"GLAB_NO_PROMPT=true", "GLAB_CHECK_UPDATE=false", "GLAB_SEND_TELEMETRY=false", "NO_COLOR=1"},
		PullRequests: gitlabPRs,
	})
}

const (
	gitlabPageSize = 100 // the most GitLab returns at once
	gitlabMaxPages = 10
)

// gitlabPRs lists at most the newest 1000 merge requests of repo. glab gets the full URL of the
// repository: it reads host/path without a scheme as a path on its default host when it does not
// know the host.
//
// The URL does not work for an ssh alias or for a server on another port. When glab cannot reach the
// host, it picks the repository from the remotes of the checkout instead, which handles both. It may
// then pick another remote than origin, so only merge requests that are surely origin's are used.
func gitlabPRs(_ context.Context, run Run, repo Repo) ([]PR, error) {
	if repo.Host == "" {
		return nil, Unavailable{errors.New("origin is not the URL of a server")}
	}
	prs, err := gitlabList(run, "--repo", "https://"+repo.Host+"/"+repo.Path)
	if err != nil && strings.Contains(err.Error(), `Get "https://`) {
		// Only a request without an answer has the quoted URL. An HTTP error has it without quotes.
		unreachable := err
		prs, err = gitlabList(run)
		if err == nil && !gitlabOrigin(prs, repo, unreachable) {
			return nil, Unavailable{fmt.Errorf("the remotes do not lead to the project of origin either: %w", unreachable)}
		}
	}
	switch {
	case err != nil && gitlabUnavailable(err):
		return nil, Unavailable{err}
	case err != nil:
		return nil, fmt.Errorf("glab mr list: %w", err)
	}
	return prs, nil
}

// gitlabOrigin reports whether prs are of the project repo, by their URLs. The host in them differs
// from the one of an ssh alias, so another host is right only when unreachable, the error of the
// request to repo.Host, says that the name does not resolve. Without prs nothing shows the project.
func gitlabOrigin(prs []PR, repo Repo, unreachable error) bool {
	alias := strings.Contains(unreachable.Error(), "lookup "+repo.Host)
	for _, p := range prs {
		u, err := url.Parse(p.URL)
		if err != nil {
			return false
		}
		path, _, _ := strings.Cut(strings.TrimPrefix(u.Path, "/"), "/-/")
		if !strings.EqualFold(path, repo.Path) || !alias && !strings.EqualFold(u.Hostname(), repo.Host) {
			return false
		}
	}
	return len(prs) > 0
}

// gitlabList reads the pages of glab mr list, with extra arguments.
func gitlabList(run Run, extra ...string) ([]PR, error) {
	prs := []PR{}
	seen := map[int]bool{}
	for page := 1; page <= gitlabMaxPages; page++ {
		args := []string{"mr", "list", "--all", "--order", "created_at", "--sort", "desc", "--output", "json",
			"--per-page", strconv.Itoa(gitlabPageSize), "--page", strconv.Itoa(page)}
		out, err := run(append(args, extra...)...)
		if err != nil {
			return nil, err
		}
		var raw []struct {
			IID          int    `json:"iid"`
			Title        string `json:"title"`
			WebURL       string `json:"web_url"`
			State        string `json:"state"`
			SourceBranch string `json:"source_branch"`
			Description  string `json:"description"`
			Draft        bool   `json:"draft"`
			Author       struct {
				Username string `json:"username"`
			} `json:"author"`
		}
		if err := json.Unmarshal(out, &raw); err != nil {
			return nil, fmt.Errorf("parse the output: %w", err)
		}
		for _, m := range raw {
			// A merge request opened between two pages moves the last one of a page to the next.
			if seen[m.IID] {
				continue
			}
			seen[m.IID] = true
			prs = append(prs, PR{
				Number: m.IID, Title: m.Title, URL: m.WebURL, State: gitlabState(m.State),
				HeadRefName: m.SourceBranch, Body: m.Description, Author: m.Author.Username, IsDraft: m.Draft,
			})
		}
		if len(raw) < gitlabPageSize {
			break
		}
	}
	return prs, nil
}

// gitlabState translates opened, closed, merged and locked. A merge request is locked for the moment
// that its merge runs, which can still fail, so it counts as open, like any state added later.
func gitlabState(s string) string {
	switch s {
	case "merged":
		return StateMerged
	case "closed":
		return StateClosed
	}
	return StateOpen
}

// gitlabUnavailable reports whether glab failed because it has no valid account for the repository's
// host. glab names `glab auth login` for a remote on a host it does not know and for a login without
// a token. The others are a rejected token, an expired or revoked login, a GITLAB_HOST that no
// remote is on, and a project that is private: GitLab answers 404 to everybody who may not see it,
// and glab asks without an account when it has none.
func gitlabUnavailable(err error) bool {
	for _, s := range []string{
		"`glab auth login", ": 401 ", "invalid_grant",
		"correspond to the GITLAB_HOST environment variable", "404 Not Found", "no git remotes found",
	} {
		if strings.Contains(err.Error(), s) {
			return true
		}
	}
	return false
}
