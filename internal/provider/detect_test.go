package provider

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/plansettings"
)

// sshRunner answers git with url and ssh with hostname or err. The tools of the tests start nothing.
type sshRunner struct {
	url      string
	hostname string
	err      error
	ssh      [][]string
}

func (s *sshRunner) Run(_ context.Context, _, name string, args ...string) ([]byte, error) {
	switch name {
	case "git":
		return []byte(s.url + "\n"), nil
	case "ssh":
		s.ssh = append(s.ssh, args)
		return []byte("user git\nhostname " + s.hostname + "\nport 22\n"), s.err
	}
	return nil, fmt.Errorf("unexpected program %s", name)
}

func (s *sshRunner) RunInput(ctx context.Context, dir, _, name string, args ...string) ([]byte, error) {
	return s.Run(ctx, dir, name, args...)
}

func TestConnect(t *testing.T) {
	const (
		github = planrepo.ProviderGitHub
		gitlab = planrepo.ProviderGitLab
		gitea  = planrepo.ProviderGitea
		host   = "git.example.com"
		url    = "https://git.example.com/o/r.git"
	)
	type logged = map[planrepo.Provider]string // the host each kind has a login for
	set := func(kind planrepo.Provider) map[string]planrepo.Provider {
		return map[string]planrepo.Provider{"github.com": kind, host: kind}
	}
	for _, tc := range []struct {
		name     string
		url      string
		hosts    map[string]planrepo.Provider
		logins   logged
		errs     map[planrepo.Provider]error
		noPub    planrepo.Provider // has no Publisher
		hostname string
		sshErr   error
		kind     planrepo.Provider // of the Forge; empty for Unavailable
		host     string            // of the Forge
		want     []string          // parts of the error
		ssh      bool
		only     string // the one tool that may be asked; "" for any
	}{
		{name: "setting beats github.com", url: "https://github.com/o/r", hosts: set(gitlab),
			logins: logged{gitlab: "github.com"}, kind: gitlab, host: "github.com"},
		{name: "plain git", url: url, hosts: set(planrepo.ProviderGit), logins: logged{gitlab: host, gitea: host},
			want: []string{host + " is set to plain git", "push the branch and open the pull request by hand",
				"under hosts in .plans/settings.json"}, only: "none"},
		{name: "setting picks gitea of two logins", url: url, hosts: set(gitea), logins: logged{gitlab: host, gitea: host},
			kind: gitea, host: host, only: "tea"},
		{name: "setting picks gitlab of two logins", url: url, hosts: set(gitlab), logins: logged{gitlab: host, gitea: host},
			kind: gitlab, host: host, only: "glab"},
		{name: "unknown kind", url: url, hosts: set("other"), want: []string{"other", host}},
		{name: "github.com", url: "https://github.com/o/r", logins: logged{github: "github.com"}, kind: github, host: "github.com"},
		{name: "gitlab.com", url: "https://gitlab.com/o/r", logins: logged{gitlab: "gitlab.com"}, kind: gitlab, host: "gitlab.com"},
		{name: "gitea.com", url: "https://gitea.com/o/r", logins: logged{gitea: "gitea.com"}, kind: gitea, host: "gitea.com"},
		{name: "no publisher", url: "https://gitlab.com/o/r", noPub: gitlab,
			want: []string{"cannot open pull requests with glab (gitlab.com)"}},
		{name: "self-hosted GitLab", url: url, logins: logged{gitlab: host}, kind: gitlab, host: host},
		{name: "two logins", url: url, logins: logged{gitlab: host, gitea: host},
			want: []string{host, "glab, tea", "set the kind of the host"}},
		{name: "long reason", url: url, errs: map[planrepo.Provider]error{gitlab: errors.New(strings.Repeat("x", maxStderr))},
			want: []string{host, "glab", "set the kind of the host"}},
		{name: "login check fails", url: url, errs: map[planrepo.Provider]error{gitlab: errors.New("broken")},
			want: []string{host, "glab", "broken", "set the kind of the host"}},
		{name: "not installed is skipped", url: url, logins: logged{gitea: host},
			errs: map[planrepo.Provider]error{github: fmt.Errorf("gh: %w", exec.ErrNotFound)}, kind: gitea, host: host},
		{name: "no tool knows the host", url: url, errs: map[planrepo.Provider]error{gitlab: exec.ErrNotFound},
			want: []string{host, "gh, glab (not installed), tea", "gh auth login", "set the kind of the host"}},
		{name: "chosen tool not installed", url: url, errs: map[planrepo.Provider]error{github: exec.ErrNotFound},
			want: []string{"gh is not installed", "gh auth login", host, "gh (not installed), glab, tea"}},
		{name: "host gh refuses", url: url, hosts: set(github), want: []string{host, "tried gh", "gh auth login"}},
		{name: "ssh alias", url: "git@work:o/r.git", logins: logged{github: "github.com"},
			hostname: "GitHub.com", kind: github, host: "github.com", ssh: true},
		{name: "ssh alias with capitals", url: "git@Work:o/r.git", logins: logged{github: "github.com"},
			hostname: "github.com", kind: github, host: "github.com", ssh: true},
		{name: "alias of a host set to plain git", url: "git@work:o/r.git", hosts: set(planrepo.ProviderGit),
			logins: logged{github: "github.com"}, hostname: "github.com",
			want: []string{"work (ssh alias of github.com) is set to plain git"}, ssh: true},
		{name: "alias of a set host", url: "git@work:o/r.git", hosts: set(gitlab), logins: logged{gitlab: host},
			hostname: host, kind: gitlab, host: host, ssh: true},
		{name: "setting of the alias wins", url: "git@work:o/r.git",
			hosts:  map[string]planrepo.Provider{"work": gitea, host: gitlab},
			logins: logged{gitlab: host, gitea: host}, hostname: host, kind: gitea, host: host, ssh: true},
		{name: "alias of gitlab.com", url: "git@work:o/r.git", logins: logged{gitlab: "gitlab.com"},
			hostname: "gitlab.com", kind: gitlab, host: "gitlab.com", ssh: true},
		{name: "alias of a self-hosted GitLab", url: "git@work:o/r.git", logins: logged{gitlab: host},
			hostname: host, kind: gitlab, host: host, ssh: true},
		{name: "login for the alias itself", url: "git@work:o/r.git", logins: logged{gitea: "work"},
			hostname: host, kind: gitea, host: "work", ssh: true},
		{name: "two logins for the host of an alias", url: "git@work:o/r.git", logins: logged{gitlab: host, gitea: host},
			hostname: host, want: []string{"work (ssh alias of " + host + ")", "glab, tea"}, ssh: true},
		{name: "kind from the ssh host, login for the URL host", url: "git@code.example.com:o/r.git", hosts: set(github),
			logins: logged{github: "code.example.com"}, hostname: host, kind: github, host: "code.example.com", ssh: true},
		{name: "GitLab ssh over 443", url: "git@work:o/r.git", logins: logged{gitlab: "gitlab.com"},
			hostname: "altssh.gitlab.com", kind: gitlab, host: "gitlab.com", ssh: true},
		{name: "alias with an underscore", url: "git@git_work:o/r.git", logins: logged{github: "github.com"},
			hostname: "github.com", kind: github, host: "github.com", ssh: true},
		{name: "ssh over 443", url: "ssh://git@work/o/r.git", logins: logged{github: "github.com"},
			hostname: "ssh.github.com", kind: github, host: "github.com", ssh: true},
		{name: "alias without login", url: "git@work:o/r.git", hostname: host,
			want: []string{"work (ssh alias of " + host + ")", "gh auth login"}, ssh: true},
		{name: "https is no alias", url: url, logins: logged{github: "github.com"}, hostname: "github.com",
			want: []string{host}},
		{name: "ssh fails", url: "git@work:o/r.git", logins: logged{github: "github.com"}, hostname: "github.com",
			sshErr: errors.New("no ssh"), want: []string{"no login for work"}, ssh: true},
		{name: "unusable hostname", url: "git@work:o/r.git", hostname: "-oProxyCommand=x",
			want: []string{"no login for work"}, ssh: true},
		{name: "credentials", url: "https://user:TOKEN@git.example.com/o/r.git", want: []string{host}},
		{name: "no URL", url: "/srv/TOKEN.git", want: []string{"origin is not the URL of a server"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			asked := map[string]int{}
			fakes := map[planrepo.Provider]Tool{}
			for kind, name := range map[planrepo.Provider]string{github: "gh", gitlab: "glab", gitea: "tea"} {
				tool := Tool{Name: name, SignIn: name + " auth login"}
				if kind != tc.noPub {
					tool.Publisher = &Publisher{HasLogin: func(_ RunInput, h string) (bool, error) {
						asked[name+" "+h]++
						return tc.logins[kind] == h, tc.errs[kind]
					}}
				}
				fakes[kind] = tool
			}
			saved := tools
			tools = fakes
			t.Cleanup(func() { tools = saved })

			r := &sshRunner{url: tc.url, hostname: tc.hostname, err: tc.sshErr}
			f, err := Connect(context.Background(), r, t.TempDir(), tc.hosts)
			if tc.kind != "" {
				if err != nil {
					t.Fatal(err)
				}
				if f.Kind != tc.kind || f.Tool != fakes[tc.kind].Name || f.Repo != (Repo{Host: tc.host, Path: "o/r"}) {
					t.Errorf("forge = %+v", f)
				}
			} else {
				var u Unavailable
				if f != nil || !errors.As(err, &u) {
					t.Fatalf("forge=%+v err=%v", f, err)
				}
				for _, s := range tc.want {
					if !strings.Contains(u.Error(), s) {
						t.Errorf("%q lacks %q", u.Error(), s)
					}
				}
				if strings.Contains(u.Error(), "TOKEN") || strings.Contains(u.Error(), "user:") {
					t.Errorf("credentials in %q", u.Error())
				}
			}
			for call, n := range asked {
				if name, _, _ := strings.Cut(call, " "); tc.only != "" && name != tc.only {
					t.Errorf("%s asked, only %s may be", call, tc.only)
				}
				if n != 1 {
					t.Errorf("%s asked %d times", call, n)
				}
			}
			if tc.ssh != (len(r.ssh) == 1) || len(r.ssh) > 1 {
				t.Errorf("ssh calls = %v", r.ssh)
			}
			if len(r.ssh) == 1 && !reflect.DeepEqual(r.ssh[0][:2], []string{"-G", "--"}) {
				t.Errorf("ssh args = %v", r.ssh[0])
			}
		})
	}
}

func TestConnectHostsOfTheSettings(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, plansettings.Dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, plansettings.RepoFile), []byte(`{"hosts":{"git.example.com":"gitea"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := plansettings.Resolve(plansettings.Layers{RepoRoot: root, MainCheckout: root})
	if err != nil {
		t.Fatal(err)
	}

	saved := tools
	t.Cleanup(func() { tools = saved })
	tools = map[planrepo.Provider]Tool{}
	for kind, name := range map[planrepo.Provider]string{planrepo.ProviderGitLab: "glab", planrepo.ProviderGitea: "tea"} {
		tools[kind] = Tool{Name: name, Publisher: &Publisher{HasLogin: func(RunInput, string) (bool, error) { return true, nil }}}
	}
	f, err := Connect(context.Background(), &sshRunner{url: "https://git.example.com/o/r.git"}, root, s.Hosts)
	if err != nil || f.Kind != planrepo.ProviderGitea {
		t.Fatalf("forge = %+v, err = %v", f, err)
	}
}

func TestSSHName(t *testing.T) {
	for remote, want := range map[string]string{
		"git@Work:o/r.git":                 "Work",
		"Work:o/r.git":                     "Work",
		"ssh://git@Work:2222/o/r.git":      "Work",
		"ssh://u:p@Work/o/r@x.git":         "Work",
		"https://git.example.com/o/r.git":  "",
		"http://u:p@git.example.com:3/o/r": "",
	} {
		if got := sshName(remote); got != want {
			t.Errorf("sshName(%q) = %q, want %q", remote, got, want)
		}
	}
}

func TestPublishersOrder(t *testing.T) {
	saved := tools
	t.Cleanup(func() { tools = saved })
	tools = map[planrepo.Provider]Tool{}
	for _, k := range []planrepo.Provider{"zz", planrepo.ProviderGitea, "aa", planrepo.ProviderGitHub, planrepo.ProviderGitLab} {
		tools[k] = Tool{Publisher: &Publisher{}}
	}
	want := []planrepo.Provider{"github", "gitlab", "gitea", "aa", "zz"}
	if got := publishers(); !slices.Equal(got, want) {
		t.Errorf("publishers = %v", got)
	}
}

func TestConnectRemoteError(t *testing.T) {
	boom := errors.New("git: https://u:SECRET@h/x\nfailed")
	_, err := Connect(context.Background(), failingRunner{errRunner{boom}}, t.TempDir(), nil)
	if !errors.Is(err, boom) || strings.Contains(err.Error(), "SECRET") || strings.Contains(err.Error(), "\n") {
		t.Errorf("err = %v", err)
	}
}

type failingRunner struct{ errRunner }

func (f failingRunner) RunInput(context.Context, string, string, string, ...string) ([]byte, error) {
	return nil, f.err
}
