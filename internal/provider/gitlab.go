package provider

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"regexp"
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
		Publisher: &Publisher{
			HasLogin: gitlabHasLogin,
			Find:     gitlabFind,
			Open:     gitlabOpen,
			SetBody:  gitlabSetBody,
		},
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
// host. glab names `glab auth login` for a login without a token and, unless a remote looks like an
// ssh_host, for remotes on hosts it does not know. The others are a rejected token, an expired or revoked login, a GITLAB_HOST that no
// remote is on, and a project that is private: GitLab answers 404 to everybody who may not see it,
// and glab asks without an account when it has none.
func gitlabUnavailable(err error) bool {
	for _, s := range []string{
		"`glab auth login", "known GitLab host", ": 401 ", "invalid_grant",
		"correspond to the GITLAB_HOST environment variable", "404 Not Found", "no git remotes found",
	} {
		if strings.Contains(err.Error(), s) {
			return true
		}
	}
	return false
}

// What glab prints for publishing was checked with glab 1.134.0 too. Merge requests are published with
// the REST API and an explicit project, not with `glab mr`, which may pick another remote than origin
// and asks for the target of a fork.

func gitlabHasLogin(run RunInput, host string) (bool, error) {
	has, known, err := gitlabLogin(run, host)
	if err == nil && !known {
		return gitlabHasPortLogin(run, host)
	}
	return has, err
}

// gitlabLogin reports whether glab has a token for host itself, and whether it knows the host. glab
// answers for a host that it does not know without a request to it. It also knows gitlab.com before
// any login, and then has no token.
func gitlabLogin(run RunInput, host string) (has, known bool, err error) {
	out, err := run.NoInput("auth", "status", "--hostname", host, "--output", "json")
	if err == nil {
		var status struct {
			Hosts []struct {
				Host        string `json:"host"`
				TokenSource string `json:"token_source"`
			} `json:"hosts"`
		}
		if err := json.Unmarshal(out, &status); err != nil {
			return false, false, fmt.Errorf("parse glab auth status: %w", err)
		}
		for _, h := range status.Hosts {
			if strings.EqualFold(h.Host, host) && h.TokenSource != "none" {
				return true, true, nil
			}
		}
		return false, true, nil
	}
	switch text := err.Error(); {
	case errors.Is(err, exec.ErrNotFound):
		return false, false, err
	case strings.Contains(text, "unknown flag"):
		return false, false, fmt.Errorf("a newer glab is needed: %w", err)
	case strings.Contains(text, "has not been authenticated with glab"),
		strings.Contains(text, "no GitLab instances have been authenticated"):
		return false, false, nil
	}
	// glab fails for a login that does not work, and says why on stderr only without JSON.
	_, err = run.NoInput("auth", "status", "--hostname", host)
	switch {
	case err == nil:
		return true, true, nil
	case strings.Contains(err.Error(), "No token found"):
		return false, true, nil
	case strings.Contains(err.Error(), " "+host+": "):
		return true, true, nil
	}
	return false, false, fmt.Errorf("glab auth status: %w", err)
}

// gitlabHasPortLogin reports whether glab has a login for a server on another port of host. glab keeps
// it under host:port, which a Publisher does not know, but glab finds it by the remotes of the checkout.
// Without such a login it sends nothing to host.
func gitlabHasPortLogin(run RunInput, host string) (bool, error) {
	project, err := gitlabFromRemotes(run)
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return false, err
	case err != nil:
		// The request that failed names the server.
		return regexp.MustCompile(`(?i)://` + regexp.QuoteMeta(host) + `:[0-9]+/`).MatchString(err.Error()), nil
	}
	u, err := url.Parse(project.WebURL)
	return err == nil && strings.EqualFold(u.Hostname(), host) && webPort(project.WebURL) != "", nil
}

type gitlabProject struct {
	ID     int64  `json:"id"`
	WebURL string `json:"web_url"`
}

// at reports whether the web address of p is the one of repo: the host, the port and the path.
func (p gitlabProject) at(repo Repo) bool {
	u, err := url.Parse(p.WebURL)
	return err == nil && strings.EqualFold(u.Hostname(), repo.Host) && webPort(p.WebURL) == repo.Port &&
		strings.EqualFold(strings.Trim(u.Path, "/"), repo.Path)
}

// gitlabFromRemotes is the project that glab picks by the remotes of the checkout.
func gitlabFromRemotes(run RunInput) (gitlabProject, error) {
	var p gitlabProject
	out, err := run.NoInput("repo", "view", "--output", "json")
	if err != nil {
		return p, fmt.Errorf("glab repo view: %w", err)
	}
	if err := json.Unmarshal(out, &p); err != nil {
		return p, fmt.Errorf("parse glab repo view: %w", err)
	}
	return p, nil
}

// gitlabTarget is the project that merge requests are published in.
type gitlabTarget struct {
	run      RunInput
	host     []string // the arguments that pick the server; without any, glab uses the remotes
	endpoint string
	id       int64
}

// call is githubAPI for glab.
func (g gitlabTarget) call(method, endpoint string, payload, reply any) error {
	args := append([]string{"api"}, g.host...)
	var stdin []byte
	if method != "" {
		var err error
		if stdin, err = json.Marshal(payload); err != nil {
			return err
		}
		args = append(args, "--method", method, "--input", "-")
	}
	out, err := g.run(string(stdin), append(args, endpoint)...)
	path, _, _ := strings.Cut(endpoint, "?")
	if err != nil {
		if gitlabUnavailable(err) || strings.Contains(err.Error(), "HTTP 401") {
			return Unavailable{err}
		}
		return fmt.Errorf("glab api %s: %w", path, err)
	}
	if err := json.Unmarshal(out, reply); err != nil {
		return fmt.Errorf("parse glab api %s: %w", path, err)
	}
	return nil
}

// gitlabOn finds the project of repo on the server that glab knows as repo.Host. The endpoint has the
// ID, because a renamed project answers only reads under its old name.
func gitlabOn(run RunInput, repo Repo) (gitlabTarget, gitlabProject, error) {
	g := gitlabTarget{run: run, host: []string{"--hostname", repo.Host}}
	var p gitlabProject
	err := g.call("", "projects/"+url.QueryEscape(repo.Path), nil, &p)
	switch {
	case err != nil && strings.Contains(err.Error(), "HTTP 404"):
		err = Unavailable{fmt.Errorf("the account cannot see %s, or %s does not have it: %w", repo.Path, repo.Host, err)}
	case err != nil && !strings.Contains(repo.Host, ".") && strings.Contains(err.Error(), "lookup "+repo.Host):
		err = Unavailable{fmt.Errorf("%s looks like an ssh alias, which does not show the server: %w", repo.Host, err)}
	case err == nil && p.ID <= 0:
		err = fmt.Errorf("glab reported no ID for %s", repo.Path)
	}
	g.endpoint, g.id = fmt.Sprintf("projects/%d", p.ID), p.ID
	return g, p, err
}

// gitlabOrigins finds the project of origin. glab api --hostname takes no port, so a server on another
// port is found by the remotes, or under its host when the login has the port in its api_host. Both may
// lead to another server or another remote, so there only the project at the address of origin is used.
func gitlabOrigins(run RunInput, repo Repo) (gitlabTarget, error) {
	if repo.Port == "" {
		// The login may be only for another port, which does not show the server of this origin. glab
		// would ask the usual port without an account.
		switch has, _, err := gitlabLogin(run, repo.Host); {
		case err != nil:
			return gitlabTarget{}, err
		case !has:
			return gitlabTarget{}, Unavailable{fmt.Errorf("glab has no login for %s without a port", repo.Host)}
		}
		g, _, err := gitlabOn(run, repo)
		return g, err
	}
	p, err := gitlabFromRemotes(run)
	switch {
	case err == nil && p.ID > 0 && p.at(repo):
		// The path, unlike the ID, can never be another project on another server.
		return gitlabTarget{run: run, endpoint: "projects/" + url.QueryEscape(repo.Path), id: p.ID}, nil
	case err == nil:
		err = fmt.Errorf("the remotes lead to %q, which is not the project of origin", p.WebURL)
	case !gitlabUnavailable(err):
		return gitlabTarget{}, err
	}
	g, p, hostErr := gitlabOn(run, repo)
	if hostErr == nil && p.at(repo) {
		return g, nil
	}
	if hostErr != nil && strings.Contains(err.Error(), "known GitLab host") {
		// glab has no login for the port, so the one for the host is the only one. Without an answer
		// it may lead to the usual port, where nothing listens.
		if !strings.Contains(hostErr.Error(), `Get "http`) {
			return gitlabTarget{}, hostErr
		}
		err = hostErr
	}
	return gitlabTarget{}, Unavailable{fmt.Errorf("glab does not surely reach port %s of origin: %w", repo.Port, err)}
}

type gitlabMR struct {
	IID             int    `json:"iid"`
	Title           string `json:"title"`
	WebURL          string `json:"web_url"`
	State           string `json:"state"`
	SourceBranch    string `json:"source_branch"`
	TargetBranch    string `json:"target_branch"`
	SourceProjectID int64  `json:"source_project_id"`
	Description     string `json:"description"`
	Draft           bool   `json:"draft"`
	SHA             string `json:"sha"`
	MergeCommitSHA  string `json:"merge_commit_sha"`
	SquashCommitSHA string `json:"squash_commit_sha"`
	Author          struct {
		Username string `json:"username"`
	} `json:"author"`
}

func (m gitlabMR) pr() PR {
	pr := PR{
		Number: m.IID, Title: m.Title, URL: m.WebURL, State: gitlabState(m.State), Body: m.Description,
		Author: m.Author.Username, IsDraft: m.Draft, HeadRefName: m.SourceBranch, BaseRefName: m.TargetBranch,
	}
	if pr.State == StateMerged {
		// A fast-forward merge has no merge commit: the squashed commit, or else the head itself, is
		// what came on the target branch.
		pr.MergeCommit = cmp.Or(m.MergeCommitSHA, m.SquashCommitSHA, m.SHA)
	}
	return pr
}

func gitlabFind(run RunInput, repo Repo, head string) (*PR, error) {
	g, err := gitlabOrigins(run, repo)
	if err != nil {
		return nil, err
	}
	// GitLab cannot leave out the merge requests of forks, so they may fill a page.
	for page := 1; page <= gitlabMaxPages; page++ {
		var mrs []gitlabMR
		query := fmt.Sprintf("/merge_requests?state=all&scope=all&order_by=created_at&sort=desc&per_page=%d&page=%d&source_branch=%s",
			gitlabPageSize, page, url.QueryEscape(head))
		if err := g.call("", g.endpoint+query, nil, &mrs); err != nil {
			return nil, err
		}
		var newest *gitlabMR
		for i, m := range mrs {
			if m.SourceProjectID == g.id && m.SourceBranch == head && (newest == nil || m.IID > newest.IID) {
				newest = &mrs[i]
			}
		}
		if newest != nil {
			pr := newest.pr()
			return &pr, nil
		}
		if len(mrs) < gitlabPageSize {
			return nil, nil
		}
	}
	return nil, fmt.Errorf("glab lists more than %d merge requests of forks from %s", gitlabMaxPages*gitlabPageSize, head)
}

func gitlabOpen(run RunInput, repo Repo, n NewPR) (PR, error) {
	g, err := gitlabOrigins(run, repo)
	if err != nil {
		return PR{}, err
	}
	var reply gitlabMR
	payload := map[string]any{
		"title": n.Title, "source_branch": n.Head, "target_branch": n.Base, "description": n.Body,
		"target_project_id": g.id, // never the parent of a fork
	}
	if err := g.call("POST", g.endpoint+"/merge_requests", payload, &reply); err != nil {
		return PR{}, err
	}
	return reply.pr(), nil
}

func gitlabSetBody(run RunInput, repo Repo, number int, body string) error {
	g, err := gitlabOrigins(run, repo)
	if err != nil {
		return err
	}
	var reply gitlabMR
	return g.call("PUT", fmt.Sprintf("%s/merge_requests/%d", g.endpoint, number), map[string]string{"description": body}, &reply)
}
