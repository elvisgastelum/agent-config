// Package provider reads the pull requests of a repository from the git server that holds it. It is
// the only code that knows one git server from another: everything else in agi, the sync of a plan
// repo included, uses plain git.
//
// Each kind of server has a file of its own that registers a Tool in its init function, as github.go
// does. To add one, add such a file for its planrepo.Provider; nothing else changes. The kind
// planrepo.ProviderGit never gets a Tool: it is the fallback without pull requests.
package provider

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/products"
)

// The states of a PR. A Tool translates the words of its server to these.
const (
	StateOpen   = "OPEN"
	StateClosed = "CLOSED"
	StateMerged = "MERGED"
)

// PR is a pull request, or a merge request, as its server reports it. The text in it was written by
// other people. PullRequests and Forge make Title, URL and Author safe to print; HeadRefName,
// BaseRefName and Body are as the server sent them.
type PR struct {
	Number      int
	Title       string
	URL         string
	State       string // StateOpen, StateClosed or StateMerged
	HeadRefName string // the source branch
	Body        string
	Author      string // the author's login
	IsDraft     bool
	BaseRefName string // the target branch; only set by Forge
	MergeCommit string // the commit that put a merged PR on its base branch; only set by Forge
}

// Repo is the repository a Tool reads. Host and Path come from the origin remote by
// the rules of products.RemoteKey, so they hold no credentials. Both are empty when the remote is not a URL of a
// plain host and path. Neither starts with "-", so neither can pass for an option.
type Repo struct {
	Host string // lower case, without a port
	Path string // such as owner/name
	Port string // of an origin over http or https when it is not the default one; only set by Forge
}

// Tool is the command-line tool of one kind of git server.
type Tool struct {
	Name   string   // the program
	SignIn string   // the command that signs in, for messages
	Env    []string // extra environment that keeps the program from prompting
	// PullRequests lists the newest pull requests in every state. run starts the program in the
	// checkout. What the program prints is untrusted. Return the error of run in an Unavailable
	// when the user is not signed in or the tool does not know the host; a program that is not
	// installed is handled by the caller.
	PullRequests func(ctx context.Context, run Run, repo Repo) ([]PR, error)
	Publisher    *Publisher // nil: this agi cannot open pull requests with the tool
}

// Run starts a Tool's program with args and returns its stdout.
type Run func(args ...string) ([]byte, error)

// RunInput starts a Tool's program with args and stdin and returns its stdout.
type RunInput func(stdin string, args ...string) ([]byte, error)

// NoInput starts the program without input. As a method value it is a Run.
func (r RunInput) NoInput(args ...string) ([]byte, error) { return r("", args...) }

// NewPR is a pull request to open.
type NewPR struct {
	Head  string // the source branch
	Base  string // the target branch
	Title string
	Body  string
}

// Publisher is how a Tool opens and updates pull requests; Connect picks it and Forge calls it.
//
// Text of the user goes to the program through stdin or arguments, never through a shell. What the
// program prints is untrusted. Return the error of run in an Unavailable when the user is not signed
// in, the tool does not know the host or the account cannot see the repository. The context is bound
// to run, so no function takes one.
type Publisher struct {
	// HasLogin reports whether the user has an account for exactly this host, also when its token
	// was rejected. It never sends a token to a host that the tool has no login for.
	HasLogin func(run RunInput, host string) (bool, error)
	// Find returns the newest pull request whose head branch is head in the repository itself, or
	// nil when there is none. Pull requests from forks are ignored.
	Find func(run RunInput, repo Repo, head string) (*PR, error)
	// Open opens a pull request in repo itself, never in the repository it is a fork of.
	Open func(run RunInput, repo Repo, pr NewPR) (PR, error)
	// SetBody replaces the body of a pull request and nothing else.
	SetBody func(run RunInput, repo Repo, number int, body string) error
}

// Unavailable means that a tool cannot be used for this repository until the user sets it up. Any
// other error of a Tool is a failed read, which does not fall back to plain git. The user sees Err,
// because the program may name another cause than the sign-in.
type Unavailable struct{ Err error }

func (u Unavailable) Error() string { return u.Err.Error() }
func (u Unavailable) Unwrap() error { return u.Err }

var tools = map[planrepo.Provider]Tool{}

// register adds the tool of a kind of server. Call it from an init function.
func register(kind planrepo.Provider, t Tool) {
	if _, dup := tools[kind]; dup || kind == planrepo.ProviderGit {
		panic(fmt.Sprintf("provider: %q cannot be registered", kind))
	}
	tools[kind] = t
}

// PullRequests lists the pull requests of the repo in dir. hosts maps the host of its origin remote
// to a kind of server (planrepo.Settings.Hosts). A host that is not listed is read with the GitHub
// tool, which refuses a host it has no account for: so github.com, a GitHub Enterprise host and an
// ssh alias of either need no entry.
//
// missing is not empty when plain git is all there is for this repo, because the map says so or the
// tool is not installed, not signed in or does not know the host. It says why, prs is then empty and
// the caller must tell the user. A nil r uses ExecRunner.
func PullRequests(ctx context.Context, r Runner, dir string, hosts map[string]planrepo.Provider) (prs []PR, missing string, err error) {
	if r == nil {
		r = ExecRunner{}
	}
	remote, err := originURL(ctx, r, dir)
	if err != nil {
		return nil, "", err
	}
	repo := parseRepo(remote)
	kind, listed := hosts[repo.Host]
	if !listed {
		kind = planrepo.ProviderGitHub
	}
	if kind == planrepo.ProviderGit {
		return nil, fmt.Sprintf("%s is set to plain git", repo.Host), nil
	}
	tool, ok := tools[kind]
	if !ok {
		return nil, fmt.Sprintf("this agi cannot read pull requests from %s (%s)", kind, repo.Host), nil
	}
	prs, err = tool.PullRequests(ctx, func(args ...string) ([]byte, error) {
		return r.Run(ctx, dir, tool.Name, args...)
	}, repo)
	var unavailable Unavailable
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return nil, fmt.Sprintf("%s is not installed; install it and sign in with `%s`", tool.Name, tool.SignIn), nil
	case errors.As(err, &unavailable):
		host := repo.Host
		if host == "" {
			host = "the host of origin"
		}
		return nil, fmt.Sprintf("%s cannot read %s (%s); if that is a %s server, sign in with `%s`",
			tool.Name, host, strings.TrimRight(unavailable.Error(), ". "), kind, tool.SignIn), nil
	case err != nil:
		return nil, "", err
	}
	for i := range prs {
		printablePR(&prs[i])
	}
	return prs, "", nil
}

// originURL is the URL of the origin remote of the repo in dir. It may hold credentials.
func originURL(ctx context.Context, r Runner, dir string) (string, error) {
	out, err := r.Run(ctx, dir, "git", "remote", "get-url", "origin")
	if err != nil {
		return "", fmt.Errorf("git remote get-url: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// printablePR makes the text of pr that is shown safe to print.
func printablePR(pr *PR) {
	pr.Title, pr.URL, pr.Author = printable(pr.Title), printable(pr.URL), printable(pr.Author)
}

// parseRepo is the Repo of a remote URL, empty when the URL has no key or an unusual host or path.
// http has no key, but a server on a local network may use it, and its host can be in the map.
func parseRepo(url string) Repo {
	if rest, ok := strings.CutPrefix(url, "http://"); ok {
		url = "https://" + rest
	}
	key, ok := products.RemoteKey(url)
	host, path, _ := strings.Cut(key, "/")
	if !ok || products.ValidateHost(host) != nil || strings.HasPrefix(path, "-") || printable(path) != path {
		return Repo{}
	}
	return Repo{Host: host, Path: path}
}
