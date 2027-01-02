package provider

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

func TestShellWord(t *testing.T) {
	for in, want := range map[string]string{
		"":                  "''",
		"plan/12-2026-demo": "plan/12-2026-demo",
		"github.com/o/r":    "github.com/o/r",
		"--head":            "--head",
		"a b":               "'a b'",
		`say "hi"`:          `'say "hi"'`,
		"it's":              `'it'\''s'`,
		"$(x)":              "'$(x)'",
		"`x`":               "'`x`'",
		"a;rm":              "'a;rm'",
		"a&b|c":             "'a&b|c'",
		"a\nb":              "'a\nb'",
		"~/x":               "'~/x'",
		"*":                 "'*'",
	} {
		if got := ShellWord(in); got != want {
			t.Errorf("ShellWord(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestOpenCommand(t *testing.T) {
	const (
		github = planrepo.ProviderGitHub
		gitlab = planrepo.ProviderGitLab
		gitea  = planrepo.ProviderGitea
		host   = "git.example.com"
		body   = "'" + blockStart + "\nthe body\n" + blockEnd + "'"
	)
	n := NewPR{Head: "plan/x", Base: "main", Title: "plan: $(x); it's", Body: "the body"}
	const title = `'plan: $(x); it'\''s'`
	gh := func(repo string) string {
		return "gh pr create --repo " + repo + " --head plan/x --base main --title " + title + " --body " + body
	}
	glab := "glab mr create --repo https://gitlab.com/o/r --source-branch plan/x --target-branch main --title " + title + " --description " + body + " --yes"
	tea := "tea pulls create --head plan/x --base main --title " + title + " --description " + body
	for _, tc := range []struct {
		name     string
		url      string
		hosts    map[string]planrepo.Provider
		hostname string
		sshErr   error
		want     string
		ssh      bool
	}{
		{name: "github.com", url: "https://github.com/o/r.git", want: gh("github.com/o/r")},
		{name: "gitlab.com", url: "https://gitlab.com/o/r.git", want: glab},
		{name: "gitea.com", url: "https://gitea.com/o/r.git", want: tea},
		{name: "host in hosts", url: "https://git.example.com/o/r.git", hosts: map[string]planrepo.Provider{host: gitea}, want: tea},
		{name: "setting beats github.com", url: "https://github.com/o/r", hosts: map[string]planrepo.Provider{"github.com": gitlab},
			want: strings.Replace(glab, "gitlab.com", "github.com", 1)},
		{name: "plain git", url: "https://git.example.com/o/r.git", hosts: map[string]planrepo.Provider{host: planrepo.ProviderGit}},
		{name: "unknown host", url: "https://git.example.com/o/r.git"},
		{name: "ssh alias", url: "git@work:o/r.git", hostname: "github.com", want: gh("github.com/o/r"), ssh: true},
		{name: "ssh alias that is no host name", url: "git@git_work:o/r.git", hostname: "github.com", want: gh("github.com/o/r"), ssh: true},
		{name: "ssh alias of a set host", url: "git@work:o/r.git", hosts: map[string]planrepo.Provider{host: github},
			hostname: host, want: gh(host + "/o/r"), ssh: true},
		{name: "ssh alias with its own setting", url: "git@work:o/r.git", hosts: map[string]planrepo.Provider{"work": github},
			hostname: "github.com", want: gh("github.com/o/r"), ssh: true},
		{name: "set server with another ssh host", url: "git@git.example.com:o/r.git", hosts: map[string]planrepo.Provider{host: gitlab},
			hostname: "ssh.example.com", want: strings.Replace(glab, "gitlab.com", host, 1), ssh: true},
		{name: "port", url: "https://git.example.com:8443/o/r.git", hosts: map[string]planrepo.Provider{host: gitlab},
			want: strings.Replace(glab, "gitlab.com", host+":8443", 1)},
		{name: "ssh fails", url: "git@work:o/r.git", hostname: "github.com", sshErr: errors.New("no ssh"), ssh: true},
		{name: "credentials", url: "https://user:TOKEN@github.com/o/r.git", want: gh("github.com/o/r")},
		{name: "ssh credentials", url: "ssh://user:TOKEN@github.com/o/r.git", want: gh("github.com/o/r")},
		{name: "credentials on an unknown host", url: "https://user:TOKEN@git.example.com/o/r.git"},
		{name: "no server URL", url: "/srv/repo.git"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &sshRunner{url: tc.url, hostname: tc.hostname, err: tc.sshErr}
			got := OpenCommand(context.Background(), r, t.TempDir(), tc.hosts, n)
			if got != tc.want {
				t.Errorf("command = %q, want %q", got, tc.want)
			}
			if strings.Contains(got, "TOKEN") || strings.Contains(got, "user") {
				t.Errorf("credentials in %q", got)
			}
			if tc.ssh != (len(r.ssh) == 1) || len(r.ssh) > 1 {
				t.Errorf("ssh calls = %v", r.ssh)
			}
			if len(r.ssh) == 1 && !reflect.DeepEqual(r.ssh[0], []string{"-G", "--", sshName(tc.url)}) {
				t.Errorf("ssh args = %v", r.ssh[0])
			}
		})
	}
	t.Run("no origin", func(t *testing.T) {
		got := OpenCommand(context.Background(), failingRunner{errRunner{errors.New("no origin")}}, t.TempDir(), nil, n)
		if got != "" {
			t.Errorf("command = %q", got)
		}
	})
	t.Run("forge", func(t *testing.T) {
		repo := Repo{Host: "github.com", Path: "o/r"}
		for kind, want := range map[planrepo.Provider]string{github: gh("github.com/o/r"), gitlab: strings.Replace(glab, "gitlab.com", "github.com", 1), gitea: tea, planrepo.ProviderGit: ""} {
			if got := (&Forge{Kind: kind, Repo: repo}).OpenCommand(n); got != want {
				t.Errorf("%s: command = %q, want %q", kind, got, want)
			}
		}
	})
}
