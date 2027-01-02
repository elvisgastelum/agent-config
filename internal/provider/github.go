package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

func init() {
	register(planrepo.ProviderGitHub, Tool{
		Name:         "gh",
		SignIn:       "gh auth login",
		Env:          []string{"GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1"},
		PullRequests: githubPRs,
		Publisher: &Publisher{
			HasLogin: githubHasLogin,
			Find:     githubFind,
			Open:     githubOpen,
			SetBody:  githubSetBody,
		},
	})
}

// githubPRs lists at most the newest 1000 pull requests. gh picks the repository from the remotes of
// the checkout, as it does for the user: it follows ssh aliases and reads a fork's parent.
func githubPRs(_ context.Context, run Run, _ Repo) ([]PR, error) {
	out, err := run("pr", "list", "--state", "all", "--limit", "1000",
		"--json", "number,title,url,state,headRefName,body,author,isDraft")
	if err != nil {
		if githubUnavailable(err) {
			return nil, Unavailable{err}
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

// What gh prints for publishing was checked with gh 2.106.0; `gh auth status --json` needs gh 2.81.0.
// Pull requests are published with the REST API and an explicit repository, not with `gh pr`, which
// picks the parent of a fork.

// githubHasLogin asks for every host: with --hostname, gh would send GH_ENTERPRISE_TOKEN to any host.
// gh exits 0 also when it has no account at all.
func githubHasLogin(run RunInput, host string) (bool, error) {
	out, err := run.NoInput("auth", "status", "--json", "hosts")
	if err != nil {
		if strings.Contains(err.Error(), "unknown flag") {
			return false, fmt.Errorf("gh 2.81.0 or newer is needed: %w", err)
		}
		return false, fmt.Errorf("gh auth status: %w", err)
	}
	var status struct {
		Hosts map[string][]json.RawMessage `json:"hosts"`
	}
	if err := json.Unmarshal(out, &status); err != nil {
		return false, fmt.Errorf("parse gh auth status: %w", err)
	}
	for name, accounts := range status.Hosts {
		if strings.EqualFold(name, host) && len(accounts) > 0 {
			return true, nil
		}
	}
	return false, nil
}

// githubAPI calls endpoint on host and reads the reply into reply. An empty method reads; otherwise
// payload is sent through stdin.
func githubAPI(run RunInput, host, method, endpoint string, payload, reply any) error {
	args := []string{"api", "--hostname", host}
	var stdin []byte
	if method != "" {
		var err error
		if stdin, err = json.Marshal(payload); err != nil {
			return err
		}
		args = append(args, "--method", method, "--input", "-")
	}
	out, err := run(string(stdin), append(args, endpoint)...)
	path, _, _ := strings.Cut(endpoint, "?")
	if err != nil {
		if githubUnavailable(err) || strings.Contains(err.Error(), "HTTP 401") {
			return Unavailable{err}
		}
		return fmt.Errorf("gh api %s: %w", path, err)
	}
	if err := json.Unmarshal(out, reply); err != nil {
		return fmt.Errorf("parse gh api %s: %w", path, err)
	}
	return nil
}

// githubName splits owner/name.
func githubName(path string) (owner, name string, ok bool) {
	owner, name, _ = strings.Cut(path, "/")
	return owner, name, owner != "" && name != "" && !strings.Contains(name, "/")
}

// githubRepo is the current owner of repo and the endpoint of the repository. A renamed repository
// still answers reads under its old name, but not the head filter or writes.
func githubRepo(run RunInput, repo Repo) (owner, endpoint string, err error) {
	owner, name, ok := githubName(repo.Path)
	if !ok {
		return "", "", fmt.Errorf("%q is not owner/name", repo.Path)
	}
	var reply struct {
		FullName string `json:"full_name"`
	}
	err = githubAPI(run, repo.Host, "", "repos/"+url.PathEscape(owner)+"/"+url.PathEscape(name), nil, &reply)
	if err != nil {
		if strings.Contains(err.Error(), "HTTP 404") {
			err = Unavailable{fmt.Errorf("the account cannot see %s, or %s does not have it: %w", repo.Path, repo.Host, err)}
		}
		return "", "", err
	}
	if owner, name, ok = githubName(reply.FullName); !ok {
		return "", "", fmt.Errorf("gh reported no name for %s", repo.Path)
	}
	return owner, "repos/" + url.PathEscape(owner) + "/" + url.PathEscape(name), nil
}

// githubBranch is one side of a pull request. Repo is nil when a fork was deleted.
type githubBranch struct {
	Ref  string `json:"ref"`
	Repo *struct {
		ID int64 `json:"id"`
	} `json:"repo"`
}

type githubPull struct {
	Number         int          `json:"number"`
	Title          string       `json:"title"`
	HTMLURL        string       `json:"html_url"`
	State          string       `json:"state"`
	Body           string       `json:"body"`
	Draft          bool         `json:"draft"`
	MergedAt       string       `json:"merged_at"`
	MergeCommitSHA string       `json:"merge_commit_sha"`
	Head           githubBranch `json:"head"`
	Base           githubBranch `json:"base"`
	User           struct {
		Login string `json:"login"`
	} `json:"user"`
}

func (p githubPull) pr() (PR, error) {
	pr := PR{
		Number: p.Number, Title: p.Title, URL: p.HTMLURL, Body: p.Body, Author: p.User.Login,
		IsDraft: p.Draft, HeadRefName: p.Head.Ref, BaseRefName: p.Base.Ref,
	}
	switch {
	case p.MergedAt != "":
		// On an open pull request merge_commit_sha is a test merge.
		pr.State, pr.MergeCommit = StateMerged, p.MergeCommitSHA
	case p.State == "open":
		pr.State = StateOpen
	case p.State == "closed":
		pr.State = StateClosed
	default:
		return PR{}, fmt.Errorf("gh reported the unknown state %q", p.State)
	}
	return pr, nil
}

func githubFind(run RunInput, repo Repo, head string) (*PR, error) {
	owner, endpoint, err := githubRepo(run, repo)
	if err != nil {
		return nil, err
	}
	var pulls []githubPull
	query := "/pulls?state=all&sort=created&direction=desc&per_page=100&head=" + url.QueryEscape(owner+":"+head)
	if err := githubAPI(run, repo.Host, "", endpoint+query, nil, &pulls); err != nil {
		return nil, err
	}
	var newest *githubPull
	for i, p := range pulls {
		own := p.Head.Repo != nil && p.Base.Repo != nil && p.Head.Repo.ID == p.Base.Repo.ID
		if own && p.Head.Ref == head && (newest == nil || p.Number > newest.Number) {
			newest = &pulls[i]
		}
	}
	if newest == nil {
		return nil, nil
	}
	pr, err := newest.pr()
	if err != nil {
		return nil, err
	}
	return &pr, nil
}

func githubOpen(run RunInput, repo Repo, n NewPR) (PR, error) {
	_, endpoint, err := githubRepo(run, repo)
	if err != nil {
		return PR{}, err
	}
	var reply githubPull
	payload := map[string]string{"title": n.Title, "head": n.Head, "base": n.Base, "body": n.Body}
	if err := githubAPI(run, repo.Host, "POST", endpoint+"/pulls", payload, &reply); err != nil {
		return PR{}, err
	}
	return reply.pr()
}

func githubSetBody(run RunInput, repo Repo, number int, body string) error {
	_, endpoint, err := githubRepo(run, repo)
	if err != nil {
		return err
	}
	var reply githubPull
	return githubAPI(run, repo.Host, "PATCH", fmt.Sprintf("%s/pulls/%d", endpoint, number), map[string]string{"body": body}, &reply)
}
