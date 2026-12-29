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

// giteaLimit is the most pull requests that are listed, as many as gh is asked for.
const giteaLimit = 1000

// What tea and the API do here was read in the source of tea v0.16.0 (cmd/api.go, modules/context,
// modules/print) and of Gitea v1.25.0. `tea api` exists since tea 0.12.0.
func init() {
	register(planrepo.ProviderGitea, Tool{
		Name:         "tea",
		SignIn:       "tea login add",
		PullRequests: giteaPRs,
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
		return giteaLogin{}, Unavailable{errors.New("no tea login has this host as its URL or its SSH host")}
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
		Label string `json:"label"`
	} `json:"head"`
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

// giteaServerError is an error the server answered with. `tea api` exits 0 for it and prints the body.
type giteaServerError struct{ message string }

func (e giteaServerError) Error() string {
	if e.message == "" {
		return "the server gave no reason"
	}
	return e.message
}

// giteaAPI reads endpoint with the login. The result is a giteaServerError when the body is null, as
// for some 404s, or an object with a message.
func giteaAPI(run Run, login, endpoint string) ([]byte, error) {
	out, err := run("api", "--login="+login, endpoint)
	if err != nil {
		return nil, fmt.Errorf("tea api: %w", err)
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
		path, _, _ := strings.Cut(endpoint, "?")
		return nil, giteaRefused(run, login, fmt.Errorf("tea api %s: %w", path, server))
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

// giteaRefused is the error for a read that the server refused. It is Unavailable when the server
// also refuses to say who the user is, because the token is then expired, revoked or missing. That
// refusal has a message. A server that fails on every read sends none, and that is no sign-in problem.
func giteaRefused(run Run, login string, refused error) error {
	_, err := giteaAPI(run, login, "user")
	var server giteaServerError
	if errors.As(err, &server) && server.message != "" {
		return Unavailable{refused}
	}
	return refused
}
