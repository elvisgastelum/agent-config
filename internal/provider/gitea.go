package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

// giteaLimit is the most pull requests that are listed, as many as gh is asked for.
const giteaLimit = 1000

func init() {
	register(planrepo.ProviderGitea, Tool{
		Name:         "tea",
		SignIn:       "tea login add",
		PullRequests: giteaPRs,
		Publisher: &Publisher{
			HasLogin: giteaHasLogin,
			Find:     giteaFind,
			Open:     giteaOpen,
			SetBody:  giteaSetBody,
		},
	})
}

// giteaPRs lists at most 1000 pull requests of the repository on the server of repo.Host.
func giteaPRs(_ context.Context, run Run, repo Repo) ([]PR, error) {
	login, err := giteaLoginFor(run, repo.Host)
	if err != nil {
		return nil, err
	}
	path, err := giteaRepoPath(login.URL, repo.Path)
	if err != nil {
		return nil, err
	}
	var prs []PR
	seen := map[int]bool{}
	// The server caps the page size at a value that is not known here, so a short page is not the
	// last one: only a page without a new pull request is.
	for page := 1; ; page++ {
		endpoint := "repos/" + path + "/pulls?state=all&limit=50&page=" + strconv.Itoa(page)
		raw, err := giteaPage(run, login.Name, endpoint)
		if err != nil {
			return nil, err
		}
		added := false
		for _, p := range raw {
			// A pull request opened between two reads shifts the pages, so one may come twice.
			if seen[p.Number] {
				continue
			}
			seen[p.Number], added = true, true
			pr, err := p.pr()
			if err != nil {
				return nil, err
			}
			if prs = append(prs, pr); len(prs) == giteaLimit {
				return prs, nil
			}
		}
		if !added {
			return prs, nil
		}
	}
}

// giteaLogin is an account that tea is signed in with. tea prints every value as a string.
type giteaLogin struct {
	Name    string `json:"name"`
	URL     string `json:"url"`
	SSHHost string `json:"ssh_host"`
	Default string `json:"default"`
}

var errGiteaNoLogin = errors.New("no tea login has this host as its URL or its SSH host")

// giteaLoginFor is the login for host. It is always named to tea, which otherwise may silently use a
// login of another host.
func giteaLoginFor(run Run, host string) (giteaLogin, error) {
	out, err := run("logins", "list", "--output", "json")
	if err != nil {
		return giteaLogin{}, fmt.Errorf("tea logins list: %w", err)
	}
	var logins []giteaLogin
	if err := json.Unmarshal(out, &logins); err != nil {
		return giteaLogin{}, fmt.Errorf("parse tea logins list: %w", err)
	}
	var found giteaLogin
	matches := 0
	for _, l := range logins {
		if !l.serves(host) {
			continue
		}
		matches++
		switch {
		case matches == 1:
			found = l
		case !strings.EqualFold(strings.TrimRight(l.URL, "/"), strings.TrimRight(found.URL, "/")):
			return giteaLogin{}, Unavailable{errors.New("tea has logins for different servers on this host, " +
				"and agi cannot tell which one to use because it compares a host without its port")}
		case l.Default == "true" && found.Default != "true":
			found = l
		}
	}
	if matches == 0 {
		return giteaLogin{}, Unavailable{errGiteaNoLogin}
	}
	// tea looks a login up by its name in any case and takes the first. Without a name it chooses itself.
	named := 0
	for _, l := range logins {
		if strings.EqualFold(l.Name, found.Name) {
			named++
		}
	}
	if found.Name == "" || named > 1 {
		return giteaLogin{}, Unavailable{errors.New("the tea login of this host needs a name that no other login has")}
	}
	return found, nil
}

// serves reports whether host is the host of the login's URL or its SSH host, which is where a user
// puts an ssh alias. Ports do not count, because Repo.Host has none.
func (l giteaLogin) serves(host string) bool {
	if host == "" {
		return false
	}
	if u, err := url.Parse(l.URL); err == nil && strings.EqualFold(u.Hostname(), host) {
		return true
	}
	return strings.EqualFold((&url.URL{Host: l.SSHHost}).Hostname(), host)
}

// giteaRepoPath is the escaped owner/name of the path of a remote. A server may sit under a path of
// its host, such as /gitea: an https remote has that prefix and an ssh remote does not.
func giteaRepoPath(server, path string) (string, error) {
	if u, err := url.Parse(server); err == nil {
		if prefix := strings.Trim(u.Path, "/"); prefix != "" {
			if rest, ok := strings.CutPrefix(path, prefix+"/"); ok && strings.Contains(rest, "/") {
				path = rest
			}
		}
	}
	parts := strings.Split(path, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", fmt.Errorf("the path of origin, %q, is not owner/name", path)
	}
	return url.PathEscape(parts[0]) + "/" + url.PathEscape(parts[1]), nil
}

// giteaPull is a pull request as the API reports it.
type giteaPull struct {
	Number  int    `json:"number"`
	Title   string `json:"title"`
	HTMLURL string `json:"html_url"`
	State   string `json:"state"`
	Body    string `json:"body"`
	Draft   bool   `json:"draft"`
	Merged  bool   `json:"merged"`
	User    struct {
		Login string `json:"login"`
	} `json:"user"`
	Head struct {
		// Not ref: after the branch is deleted ref becomes refs/pull/N/head, while label keeps the
		// name of the branch.
		Label  string `json:"label"`
		RepoID int64  `json:"repo_id"`
	} `json:"head"`
	Base struct {
		Ref    string `json:"ref"`
		RepoID int64  `json:"repo_id"`
	} `json:"base"`
	MergeCommitSHA string `json:"merge_commit_sha"`
}

func (p giteaPull) pr() (PR, error) {
	var state string
	switch {
	case p.Merged:
		state = StateMerged
	case p.State == "open":
		state = StateOpen
	case p.State == "closed":
		state = StateClosed
	default:
		return PR{}, fmt.Errorf("tea api: pull request %d has the unknown state %q", p.Number, p.State)
	}
	return PR{
		Number: p.Number, Title: p.Title, URL: p.HTMLURL, State: state,
		HeadRefName: p.Head.Label, Body: p.Body, Author: p.User.Login, IsDraft: p.Draft,
	}, nil
}

// forgePR is pr with what only a Forge reports.
func (p giteaPull) forgePR() (PR, error) {
	pr, err := p.pr()
	if err != nil {
		return PR{}, err
	}
	pr.BaseRefName = p.Base.Ref
	if pr.State == StateMerged {
		pr.MergeCommit = p.MergeCommitSHA
	}
	return pr, nil
}

// giteaServerError is an error the server answered with. `tea api` exits 0 for it and prints the body.
type giteaServerError struct{ message string }

func (e giteaServerError) Error() string {
	if e.message == "" {
		return "the server gave no reason"
	}
	return e.message
}

// giteaAPI reads endpoint with the login.
func giteaAPI(run Run, login, endpoint string) ([]byte, error) {
	out, err := run("api", "--login="+login, endpoint)
	if err != nil {
		return nil, fmt.Errorf("tea api: %w", err)
	}
	return giteaReply(out)
}

// giteaReply is out, or a giteaServerError when the body is empty, as for a refused edit, null, as for
// some 404s, or an object with a message.
func giteaReply(out []byte) ([]byte, error) {
	if len(bytes.TrimSpace(out)) == 0 {
		return nil, giteaServerError{}
	}
	var body any
	if err := json.Unmarshal(out, &body); err != nil {
		return nil, giteaParseError(err)
	}
	var text string
	switch v := body.(type) {
	case nil:
	case map[string]any:
		s, ok := v["message"].(string)
		if !ok {
			return out, nil
		}
		text = s
	default:
		return out, nil
	}
	return nil, giteaServerError{message(text)}
}

// giteaParseError is for output that is not what the API sends, such as the help text of an old tea.
func giteaParseError(err error) error {
	return fmt.Errorf("parse tea api, which needs tea 0.12.0 or newer: %w", err)
}

// giteaPage is one page of pull requests.
func giteaPage(run Run, login, endpoint string) ([]giteaPull, error) {
	out, err := giteaAPI(run, login, endpoint)
	var server giteaServerError
	if errors.As(err, &server) {
		return nil, giteaRefusal(run, login, endpoint, server)
	}
	if err != nil {
		return nil, err
	}
	var page []giteaPull
	if err := json.Unmarshal(out, &page); err != nil {
		return nil, giteaParseError(err)
	}
	return page, nil
}

// giteaRefusal is the error for what the server answered to a call of endpoint.
func giteaRefusal(run Run, login, endpoint string, server giteaServerError) error {
	path, _, _ := strings.Cut(endpoint, "?")
	return giteaRefused(run, login, fmt.Errorf("tea api %s: %w", path, server))
}

// giteaRefused is the error for a call that the server refused. It is Unavailable when the token
// lacks a scope, and when the server also refuses to say who the user is, because the token is then
// expired, revoked or missing. That refusal has a message. A server that fails on every read sends
// none, and that is no sign-in problem.
func giteaRefused(run Run, login string, refused error) error {
	if strings.Contains(refused.Error(), "required scope") {
		return Unavailable{refused}
	}
	_, err := giteaAPI(run, login, "user")
	var server giteaServerError
	if errors.As(err, &server) && server.message != "" {
		return Unavailable{refused}
	}
	return refused
}

// Publishing was checked in the source of tea v0.13.0 and v0.16.0 (cmd/api.go, modules/context,
// modules/print) and of Gitea v1.25.0 and v29.0.0. `tea api` exists since tea 0.12.0, its --data since
// tea 0.13.0. It exits 0 for every HTTP status and prints the body.
//
// A renamed repository, or an http login URL of a server that moved to https, answers 301. The redirect
// is followed as a GET without body, so a write then only reads: its reply must show what it did.
const giteaRedirected = "a redirect may have turned the write into a read; " +
	"check the URL of the tea login against the address of the server"

func giteaHasLogin(run RunInput, host string) (bool, error) {
	_, err := giteaLoginFor(run.NoInput, host)
	if errors.Is(err, errGiteaNoLogin) {
		return false, nil
	}
	return err == nil, err
}

// giteaHidden matches what servers answer for a repository that the account cannot see. Gitea v1.25.0
// names only the failed lookup when the owner does not exist.
var giteaHidden = regexp.MustCompile(`(?i)not found|couldn't be found|^GetUserByName$|limited to public repos`)

// giteaRepo is the login for repo and the endpoint of the repository under its current name, which
// writes need.
func giteaRepo(run RunInput, repo Repo) (login, endpoint string, err error) {
	found, err := giteaLoginFor(run.NoInput, repo.Host)
	if err != nil {
		return "", "", err
	}
	path, err := giteaRepoPath(found.URL, repo.Path)
	if err != nil {
		return "", "", err
	}
	out, err := giteaAPI(run.NoInput, found.Name, "repos/"+path)
	var server giteaServerError
	if errors.As(err, &server) {
		err = giteaRefusal(run.NoInput, found.Name, "repos/"+path, server)
		var u Unavailable
		if !errors.As(err, &u) && giteaHidden.MatchString(server.message) {
			err = Unavailable{fmt.Errorf("the account cannot see %s, or %s does not have it: %w", repo.Path, repo.Host, err)}
		}
	}
	if err != nil {
		return "", "", err
	}
	var reply struct {
		FullName string `json:"full_name"`
	}
	if err := json.Unmarshal(out, &reply); err != nil {
		return "", "", giteaParseError(err)
	}
	if path, err = giteaRepoPath("", reply.FullName); err != nil {
		return "", "", fmt.Errorf("tea reported no name for %s", repo.Path)
	}
	return found.Name, "repos/" + path, nil
}

// giteaWrite sends payload to endpoint. The pull request is empty when the reply is not one.
func giteaWrite(run RunInput, login, method, endpoint string, payload map[string]string) (giteaPull, error) {
	stdin, err := json.Marshal(payload)
	if err != nil {
		return giteaPull{}, err
	}
	out, err := run(string(stdin), "api", "--login="+login, "--method="+method, "--data=@-", endpoint)
	if err != nil {
		if strings.Contains(err.Error(), "flag provided but not defined") {
			return giteaPull{}, fmt.Errorf("tea 0.13.0 or newer is needed: %w", err)
		}
		return giteaPull{}, fmt.Errorf("tea api: %w", err)
	}
	out, err = giteaReply(out)
	var server giteaServerError
	if errors.As(err, &server) {
		return giteaPull{}, giteaRefusal(run.NoInput, login, endpoint, server)
	}
	var pull giteaPull
	if err != nil || json.Unmarshal(out, &pull) != nil {
		return giteaPull{}, nil
	}
	return pull, nil
}

// giteaFind reads the newest pull requests first. A server newer than Gitea v1.25.0 filters them by
// head and an older one ignores that. There is no cap on the pages, which would report none for a pull
// request that exists.
func giteaFind(run RunInput, repo Repo, head string) (*PR, error) {
	login, endpoint, err := giteaRepo(run, repo)
	if err != nil {
		return nil, err
	}
	endpoint += "/pulls?state=all&limit=50&head=" + url.QueryEscape(head) + "&page="
	seen := map[int]bool{}
	for page := 1; ; page++ {
		pulls, err := giteaPage(run.NoInput, login, endpoint+strconv.Itoa(page))
		if err != nil {
			return nil, err
		}
		var newest *giteaPull
		added := false
		for i, p := range pulls {
			if seen[p.Number] {
				continue
			}
			seen[p.Number], added = true, true
			// The label is the plain branch name for a fork too. A deleted fork has the repository -1.
			own := p.Head.RepoID > 0 && p.Head.RepoID == p.Base.RepoID && p.Head.Label == head
			if own && (newest == nil || p.Number > newest.Number) {
				newest = &pulls[i]
			}
		}
		if newest != nil {
			pr, err := newest.forgePR()
			if err != nil {
				return nil, err
			}
			return &pr, nil
		}
		if !added {
			return nil, nil
		}
	}
}

func giteaOpen(run RunInput, repo Repo, n NewPR) (PR, error) {
	login, endpoint, err := giteaRepo(run, repo)
	if err != nil {
		return PR{}, err
	}
	endpoint += "/pulls"
	payload := map[string]string{"title": n.Title, "head": n.Head, "base": n.Base, "body": n.Body}
	pull, err := giteaWrite(run, login, "POST", endpoint, payload)
	if err != nil {
		return PR{}, err
	}
	if pull.Number <= 0 {
		return PR{}, fmt.Errorf("tea api %s: the reply is not a pull request; %s", endpoint, giteaRedirected)
	}
	return pull.forgePR()
}

func giteaSetBody(run RunInput, repo Repo, number int, body string) error {
	login, endpoint, err := giteaRepo(run, repo)
	if err != nil {
		return err
	}
	endpoint += "/pulls/" + strconv.Itoa(number)
	pull, err := giteaWrite(run, login, "PATCH", endpoint, map[string]string{"body": body})
	if err != nil {
		return err
	}
	lf := func(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }
	if pull.Number != number || lf(pull.Body) != lf(body) {
		return fmt.Errorf("tea api %s: the server did not change the body; %s", endpoint, giteaRedirected)
	}
	return nil
}
