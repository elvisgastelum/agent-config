package provider

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"sync"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/products"
)

// publicHosts are the servers whose kind needs no setting.
var publicHosts = map[string]planrepo.Provider{
	"github.com": planrepo.ProviderGitHub,
	"gitlab.com": planrepo.ProviderGitLab,
	"gitea.com":  planrepo.ProviderGitea,
}

// setKindHint says where the kind of a host is set.
const setKindHint = "set the kind of the host under hosts in .plans/settings.json"

// Connect picks the tool that opens pull requests for the origin remote of the repo in dir. hosts is
// as for PullRequests. The kind of a host comes from hosts, then from publicHosts, then from the one
// tool that has a login for it; without any, GitHub is tried. An ssh alias stands for the host that ssh
// connects to, but what is set for the alias itself comes first.
//
// An Unavailable says why no tool can be used and what the user can do. A nil r uses ExecRunner.
func Connect(ctx context.Context, r InputRunner, dir string, hosts map[string]planrepo.Provider) (*Forge, error) {
	if r == nil {
		r = ExecRunner{}
	}
	f, err := connect(ctx, r, dir, hosts)
	if err != nil {
		return nil, cleaned(err)
	}
	return f, nil
}

func unavailable(format string, args ...any) error {
	return Unavailable{fmt.Errorf(format, args...)}
}

// login is what a tool answered about a host.
type login struct {
	has     bool
	missing bool // the program is not installed
	err     error
}

// logins asks each tool only once about a host.
type logins struct {
	run     func(name string) RunInput
	answers map[string]login // by program and host
}

func (l logins) ask(t Tool, host string) login {
	key := t.Name + " " + host
	answer, ok := l.answers[key]
	if !ok {
		answer.has, answer.err = t.Publisher.HasLogin(l.run(t.Name), host)
		if errors.Is(answer.err, exec.ErrNotFound) {
			answer = login{missing: true}
		}
		l.answers[key] = answer
	}
	return answer
}

// publishers are the kinds that can open pull requests, in the order they are asked.
func publishers() []planrepo.Provider {
	kinds := []planrepo.Provider{planrepo.ProviderGitHub, planrepo.ProviderGitLab, planrepo.ProviderGitea}
	var others []planrepo.Provider
	for kind := range tools {
		if !slices.Contains(kinds, kind) {
			others = append(others, kind)
		}
	}
	slices.Sort(others)
	return slices.DeleteFunc(append(kinds, others...), func(k planrepo.Provider) bool { return tools[k].Publisher == nil })
}

func connect(ctx context.Context, r InputRunner, dir string, hosts map[string]planrepo.Provider) (*Forge, error) {
	remote, err := originURL(ctx, r, dir)
	if err != nil {
		return nil, err
	}
	name := sshName(remote)
	realHost := sync.OnceValue(func() string {
		if name == "" {
			return ""
		}
		return sshHostname(ctx, r, dir, name)
	})
	repo := parseRepo(remote)
	if repo.Host == "" {
		// ssh allows aliases that are no host names, such as git_work.
		if key, ok := products.RemoteKey(remote); ok && realHost() != "" {
			_, path, _ := strings.Cut(key, "/")
			repo = parseRepo("ssh://" + realHost() + "/" + path)
		}
	}
	if repo.Host == "" {
		return nil, unavailable("origin is not the URL of a server")
	}
	written := repo.Host                // the host in the URL of origin, which may be an ssh alias
	host, where := repo.Host, repo.Host // where is host for messages
	known := logins{
		run:     func(name string) RunInput { return bind(ctx, r, dir, name) },
		answers: map[string]login{},
	}

	kind, listed := hosts[host]
	candidates := []string{host}
	if !listed && publicHosts[host] == "" {
		if real := realHost(); real != "" && real != host {
			where = fmt.Sprintf("%s (ssh alias of %s)", host, real)
			candidates = append(candidates, real)
			if _, ok := hosts[real]; ok || publicHosts[real] != "" {
				host, repo.Host = real, real
				kind, listed = hosts[real]
			}
		}
	}

	var asked []string // the tools that were asked which of them serves the host
	switch {
	case kind == planrepo.ProviderGit:
		return nil, unavailable("%s is set to plain git, so agi opens no pull request there; push the branch and open the pull request by hand, "+
			"or set another kind for the host under hosts in .plans/settings.json", where)
	case listed:
		if _, ok := tools[kind]; !ok {
			return nil, unavailable("this agi cannot open pull requests on %s (%s)", kind, where)
		}
	case publicHosts[host] != "":
		kind = publicHosts[host]
	default:
		kind = planrepo.ProviderGitHub
		for _, candidate := range candidates {
			var found []planrepo.Provider
			var names []string
			asked = nil
			for _, k := range publishers() {
				t := tools[k]
				answer := known.ask(t, candidate)
				switch {
				case answer.err != nil:
					return nil, unavailable("agi cannot tell which tool serves %s: %s: %w; %s",
						where, t.Name, answer.err, setKindHint)
				case answer.missing:
					asked = append(asked, t.Name+" (not installed)")
					continue
				case answer.has:
					found = append(found, k)
					names = append(names, t.Name)
				}
				asked = append(asked, t.Name)
			}
			if len(found) > 1 {
				return nil, unavailable("%s all have a login for %s; %s",
					strings.Join(names, ", "), where, setKindHint)
			}
			if len(found) == 1 {
				kind, host, repo.Host = found[0], candidate, candidate
				break
			}
		}
	}

	t := tools[kind]
	if t.Publisher == nil {
		return nil, unavailable("this agi cannot open pull requests with %s (%s)", t.Name, where)
	}
	answer := known.ask(t, host)
	if answer.err == nil && !answer.missing && !answer.has {
		// The kind may come from the alias and the login from its real host, or the other way round.
		if real := realHost(); real != "" && real != written {
			where = fmt.Sprintf("%s (ssh alias of %s)", written, real)
			other := real
			if host == real {
				other = written
			}
			if answer = known.ask(t, other); answer.has {
				repo.Host = other
			}
		}
	}

	tried := t.Name
	if len(asked) > 0 {
		tried = strings.Join(asked, ", ")
	}
	switch {
	case answer.err != nil:
		return nil, unavailable("%s cannot tell whether it has a login for %s: %w; sign in with `%s`",
			t.Name, where, answer.err, t.SignIn)
	case answer.missing:
		return nil, unavailable("%s is not installed; install it and sign in with `%s` (host %s, tried %s)",
			t.Name, t.SignIn, where, tried)
	case !answer.has:
		hint := ""
		if len(asked) > 0 {
			hint = ", or " + setKindHint
		}
		return nil, unavailable("no login for %s (tried %s); sign in with `%s`%s", where, tried, t.SignIn, hint)
	}
	repo.Port = webPort(remote)
	return &Forge{Kind: kind, Tool: t.Name, Repo: repo, runner: r, dir: dir, tool: t}, nil
}

// sshName is the host of an ssh remote as it is written there, or "" for another remote. Repo.Host is
// in lower case, but ssh compares the names in its config by case. remote has passed parseRepo.
func sshName(remote string) string {
	var host string
	if rest, ok := strings.CutPrefix(remote, "ssh://"); ok {
		host, _, _ = strings.Cut(rest, "/")
		host, _, _ = strings.Cut(host[strings.LastIndexByte(host, '@')+1:], ":")
	} else if !strings.Contains(remote, "://") {
		host, _, _ = strings.Cut(remote, ":")
		host = host[strings.LastIndexByte(host, '@')+1:]
	}
	return host
}

// sshHostname is the host that ssh connects to for alias, or "" when ssh does not say.
func sshHostname(ctx context.Context, r Runner, dir, alias string) string {
	out, err := r.Run(ctx, dir, "ssh", "-G", "--", alias)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		key, value, _ := strings.Cut(strings.TrimSpace(line), " ")
		if key != "hostname" {
			continue
		}
		host := strings.ToLower(value)
		if products.ValidateHost(host) != nil {
			return ""
		}
		// The names for ssh over port 443.
		switch host {
		case "ssh.github.com":
			return "github.com"
		case "altssh.gitlab.com":
			return "gitlab.com"
		}
		return host
	}
	return ""
}
