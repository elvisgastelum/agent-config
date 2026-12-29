package provider

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

// fakeRunner answers `git remote get-url origin` with url and every other program with out and err.
type fakeRunner struct {
	url   string
	out   string
	err   error
	calls [][]string // the program and its arguments
}

func (f *fakeRunner) Run(_ context.Context, _, name string, args ...string) ([]byte, error) {
	call := append([]string{name}, args...)
	f.calls = append(f.calls, call)
	if reflect.DeepEqual(call, []string{"git", "remote", "get-url", "origin"}) {
		return []byte(f.url + "\n"), nil
	}
	return []byte(f.out), f.err
}

// toolCalls are the calls of programs other than git.
func (f *fakeRunner) toolCalls() [][]string {
	var calls [][]string
	for _, c := range f.calls {
		if c[0] != "git" {
			calls = append(calls, c)
		}
	}
	return calls
}

func TestProviderChoice(t *testing.T) {
	for _, tc := range []struct {
		name    string
		url     string
		hosts   map[string]planrepo.Provider
		gh      bool
		missing bool
	}{
		{"github.com unlisted", "https://github.com/o/r.git", nil, true, false},
		{"enterprise unlisted", "git@ghe.example.com:o/r.git", nil, true, false},
		{"plain git", "https://git.example.com/o/r", map[string]planrepo.Provider{"git.example.com": planrepo.ProviderGit}, false, true},
		{"no tool", "https://git.example.com/o/r", map[string]planrepo.Provider{"git.example.com": planrepo.Provider("other")}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeRunner{url: tc.url, out: "[]"}
			prs, missing, err := PullRequests(context.Background(), f, t.TempDir(), tc.hosts)
			if err != nil || len(prs) != 0 || (missing != "") != tc.missing {
				t.Fatalf("prs=%v missing=%q err=%v", prs, missing, err)
			}
			calls := f.toolCalls()
			if tc.gh != (len(calls) == 1 && calls[0][0] == "gh") || !tc.gh && len(calls) != 0 {
				t.Errorf("tool calls = %v", calls)
			}
		})
	}
}

func TestRemoteForms(t *testing.T) {
	forms := []string{
		"https://user:TOKEN@git.example.com/o/r.git",
		"https://GIT.example.com:8443/o/r",
		"http://user:TOKEN@git.example.com:3000/o/r",
		"ssh://git@git.example.com:22/o/r.git",
		"git@git.example.com:o/r.git",
	}
	want := parseRepo(forms[0])
	if want.Host != "git.example.com" || want.Path == "" {
		t.Fatalf("repo = %+v", want)
	}
	for _, url := range forms {
		t.Run(url, func(t *testing.T) {
			if got := parseRepo(url); got != want {
				t.Errorf("repo = %+v, want %+v", got, want)
			}
			for _, kind := range []planrepo.Provider{planrepo.ProviderGit, planrepo.ProviderGitHub} {
				f := &fakeRunner{url: url, out: "[]"}
				_, missing, err := PullRequests(context.Background(), f, t.TempDir(), map[string]planrepo.Provider{want.Host: kind})
				if err != nil || (missing != "") != (kind == planrepo.ProviderGit) {
					t.Fatalf("%s: missing=%q err=%v", kind, missing, err)
				}
				seen := missing
				for _, c := range f.toolCalls() {
					seen += " " + strings.Join(c, " ")
				}
				if strings.Contains(seen, "TOKEN") || strings.Contains(seen, "user") {
					t.Errorf("%s: credentials in %q", kind, seen)
				}
			}
		})
	}
}

func TestParseRepoRejects(t *testing.T) {
	for _, url := range []string{
		"",
		"git@-oProxyCommand=x:o/r",
		"ssh://-oProxyCommand=x/o/r",
		"https://host.example.com/-x/r",
		"git@host.example.com:-x/r",
		"file:///srv/r.git",
		"/srv/r.git",
		"../r.git",
		"C:/repos/r",
		`C:\repos\r`,
	} {
		if got := parseRepo(url); got != (Repo{}) {
			t.Errorf("parseRepo(%q) = %+v, want none", url, got)
		}
	}
}

func TestPullRequestsPrintable(t *testing.T) {
	out, err := json.Marshal([]map[string]any{{
		"number": 1,
		"title":  "a\x1b[31mb\u202ec",
		"url":    "https://example.com/\x1b]8;;\u202e1",
		"author": map[string]string{"login": "al\u202eic\x1be"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeRunner{url: "https://github.com/o/r", out: string(out)}
	prs, _, err := PullRequests(context.Background(), f, t.TempDir(), nil)
	if err != nil || len(prs) != 1 {
		t.Fatalf("prs=%v err=%v", prs, err)
	}
	got := []string{prs[0].Title, prs[0].URL, prs[0].Author}
	want := []string{"a[31mbc", "https://example.com/]8;;1", "alice"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestRegisterPanics(t *testing.T) {
	for _, tc := range []struct {
		name string
		kind planrepo.Provider
	}{
		{"duplicate", planrepo.ProviderGitHub},
		{"plain git", planrepo.ProviderGit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Error("register did not panic")
				}
			}()
			register(tc.kind, Tool{Name: "x"})
		})
	}
}

func TestPullRequestsRemoteError(t *testing.T) {
	boom := errors.New("boom")
	_, _, err := PullRequests(context.Background(), errRunner{boom}, t.TempDir(), nil)
	if !errors.Is(err, boom) {
		t.Errorf("err = %v", err)
	}
}

type errRunner struct{ err error }

func (e errRunner) Run(context.Context, string, string, ...string) ([]byte, error) { return nil, e.err }
