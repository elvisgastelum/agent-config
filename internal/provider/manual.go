package provider

import (
	"context"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/products"
)

// OpenCommand is the shell command that opens n by hand in the checkout, or "" when this agi has none
// for the tool.
func (f *Forge) OpenCommand(n NewPR) string { return openCommand(f.Kind, f.Repo, n) }

// OpenCommand is Forge.OpenCommand for when Connect failed. It is "" when neither hosts nor the host
// itself says which tool serves the origin remote of the repo in dir. It starts no tool of a server.
func OpenCommand(ctx context.Context, r InputRunner, dir string, hosts map[string]planrepo.Provider, n NewPR) string {
	if r == nil {
		r = ExecRunner{}
	}
	remote, err := originURL(ctx, r, dir)
	if err != nil {
		return ""
	}
	repo := parseRepo(remote)
	kindOf := func(host string) planrepo.Provider {
		if kind, ok := hosts[host]; ok {
			return kind
		}
		return publicHosts[host]
	}
	kind := kindOf(repo.Host)
	if name := sshName(remote); name != "" && publicHosts[repo.Host] == "" {
		// The tools need the real host. As in connect, what is set for the alias itself comes first, and
		// the alias may be no host name.
		if key, ok := products.RemoteKey(remote); ok {
			host := sshHostname(ctx, r, dir, name)
			// A host that is set and looks like a server can have another name for ssh alone.
			server := kind != "" && strings.Contains(repo.Host, ".") && kindOf(host) == ""
			if host != "" && !server {
				_, path, _ := strings.Cut(key, "/")
				repo = parseRepo("ssh://" + host + "/" + path)
				if kind == "" {
					kind = kindOf(repo.Host)
				}
			}
		}
	}
	if repo.Host == "" {
		return ""
	}
	repo.Port = webPort(remote)
	return openCommand(kind, repo, n)
}

func openCommand(kind planrepo.Provider, repo Repo, n NewPR) string {
	// With the markers, UpdateBody can update the pull request later.
	body := blockStart + "\n" + n.Body + "\n" + blockEnd
	// Without --repo, gh and glab may pick the parent of a fork.
	var args []string
	switch kind {
	case planrepo.ProviderGitHub:
		args = []string{"gh", "pr", "create", "--repo", repo.Host + "/" + repo.Path,
			"--head", n.Head, "--base", n.Base, "--title", n.Title, "--body", body}
	case planrepo.ProviderGitLab:
		host := repo.Host
		if repo.Port != "" {
			host += ":" + repo.Port
		}
		args = []string{"glab", "mr", "create", "--repo", "https://" + host + "/" + repo.Path,
			"--source-branch", n.Head, "--target-branch", n.Base, "--title", n.Title, "--description", body, "--yes"}
	case planrepo.ProviderGitea:
		args = []string{"tea", "pulls", "create",
			"--head", n.Head, "--base", n.Base, "--title", n.Title, "--description", body}
	default:
		return ""
	}
	for i, a := range args {
		args[i] = ShellWord(a)
	}
	return strings.Join(args, " ")
}

// ShellWord is s as one word of a shell command, quoted only when it needs it.
func ShellWord(s string) string {
	plain := s != "" && strings.IndexFunc(s, func(r rune) bool {
		return !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_./:@%+,", r)
	}) < 0
	if plain {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
