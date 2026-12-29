package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

// teaRunner answers `git remote get-url origin` with url, `tea logins list` with logins and
// `tea api` with api.
type teaRunner struct {
	url       string
	logins    []map[string]string
	loginsErr error
	api       func(endpoint string) (string, error)
	calls     [][]string // the arguments of tea
}

func (f *teaRunner) Run(_ context.Context, _, name string, args ...string) ([]byte, error) {
	if name == "git" {
		return []byte(f.url + "\n"), nil
	}
	f.calls = append(f.calls, args)
	switch {
	case args[0] == "logins":
		if f.loginsErr != nil {
			return nil, f.loginsErr
		}
		out, err := json.Marshal(f.logins)
		return out, err
	case args[0] == "api" && len(args) == 3:
		out, err := f.api(args[2])
		return []byte(out), err
	}
	return nil, fmt.Errorf("unexpected tea %v", args)
}

// endpoints are the endpoints that were read.
func (f *teaRunner) endpoints() []string {
	var endpoints []string
	for _, c := range f.calls {
		if c[0] == "api" {
			endpoints = append(endpoints, c[2])
		}
	}
	return endpoints
}

func (f *teaRunner) read(t *testing.T) ([]PR, string, error) {
	t.Helper()
	hosts := map[string]planrepo.Provider{parseRepo(f.url).Host: planrepo.ProviderGitea}
	return PullRequests(context.Background(), f, t.TempDir(), hosts)
}

func teaLogin(name, url, sshHost, isDefault string) map[string]string {
	return map[string]string{"name": name, "url": url, "ssh_host": sshHost, "user": "u", "default": isDefault}
}

// newTea is a teaRunner for h.test/o/r with one login and the given api.
func newTea(api func(string) (string, error)) *teaRunner {
	return &teaRunner{url: "https://h.test/o/r.git", logins: []map[string]string{teaLogin("me", "https://h.test", "h.test", "true")}, api: api}
}

// giteaPulls is the JSON of open pull requests with the numbers from to to.
func giteaPulls(from, to int) string {
	pulls := []map[string]any{}
	for n := from; n <= to; n++ {
		pulls = append(pulls, map[string]any{"number": n, "state": "open"})
	}
	out, err := json.Marshal(pulls)
	if err != nil {
		panic(err)
	}
	return string(out)
}

func pageOf(endpoint string) int {
	_, s, _ := strings.Cut(endpoint, "&page=")
	n, err := strconv.Atoi(s)
	if err != nil {
		panic(err)
	}
	return n
}

// onePage answers the first page with body and every other with an empty one.
func onePage(body string) func(string) (string, error) {
	return func(endpoint string) (string, error) {
		if pageOf(endpoint) == 1 {
			return body, nil
		}
		return "[]", nil
	}
}

func TestGiteaPullRequests(t *testing.T) {
	f := newTea(onePage(`[
		{"number":1,"title":"one","html_url":"https://h.test/o/r/pulls/1","state":"open","body":"text","user":{"login":"al"},"head":{"ref":"a","label":"a"}},
		{"number":2,"state":"closed","head":{"label":"b"}},
		{"number":3,"state":"closed","merged":true,"head":{"ref":"refs/pull/3/head","label":"IPT-1/x"}},
		{"number":4,"state":"open","draft":true,"head":{"label":"d"}}
	]`))
	f.logins = append([]map[string]string{teaLogin("other", "https://other.example.com", "other.example.com", "true")}, f.logins...)
	f.logins[1]["default"] = "false"
	prs, missing, err := f.read(t)
	if err != nil || missing != "" {
		t.Fatalf("missing=%q err=%v", missing, err)
	}
	want := []PR{
		{Number: 1, Title: "one", URL: "https://h.test/o/r/pulls/1", State: StateOpen, HeadRefName: "a", Body: "text", Author: "al"},
		{Number: 2, State: StateClosed, HeadRefName: "b"},
		{Number: 3, State: StateMerged, HeadRefName: "IPT-1/x"},
		{Number: 4, State: StateOpen, HeadRefName: "d", IsDraft: true},
	}
	if !reflect.DeepEqual(prs, want) {
		t.Errorf("prs = %+v, want %+v", prs, want)
	}
	calls := [][]string{
		{"logins", "list", "--output", "json"},
		{"api", "--login=me", "repos/o/r/pulls?state=all&limit=50&page=1"},
		{"api", "--login=me", "repos/o/r/pulls?state=all&limit=50&page=2"},
	}
	if !reflect.DeepEqual(f.calls, calls) {
		t.Errorf("calls = %q, want %q", f.calls, calls)
	}
}

func TestGiteaLoginChoice(t *testing.T) {
	for _, tc := range []struct {
		name   string
		url    string
		logins []map[string]string
		want   string // the login that is used; empty when tea cannot be used
	}{
		{"https with port", "https://h.example.com:3000/o/r", []map[string]string{teaLogin("a", "https://h.example.com:3000", "", "false")}, "a"},
		{"ssh alias", "git@alias:o/r.git", []map[string]string{teaLogin("a", "https://h.example.com", "alias", "false")}, "a"},
		{"ssh host with port", "git@alias:o/r.git", []map[string]string{teaLogin("a", "https://h.example.com", "alias:2222", "false")}, "a"},
		{"default account", "https://h.test/o/r", []map[string]string{
			teaLogin("a", "https://h.test", "h.test", "false"), teaLogin("b", "https://h.test/", "h.test", "true"),
		}, "b"},
		{"first account", "https://h.test/o/r", []map[string]string{
			teaLogin("a", "https://h.test", "h.test", "false"), teaLogin("b", "https://H.TEST", "h.test", "false"),
		}, "a"},
		{"case", "https://h.example.com/o/r", []map[string]string{teaLogin("a", "https://H.Example.com", "", "false")}, "a"},
		{"two servers", "https://h.test/o/r", []map[string]string{
			teaLogin("a", "https://h.test:3000", "h.test", "true"), teaLogin("b", "https://h.test:4000", "h.test", "false"),
		}, ""},
		{"no name", "https://h.test/o/r", []map[string]string{teaLogin("", "https://h.test", "h.test", "true")}, ""},
		{"name of another login", "https://h.test/o/r", []map[string]string{
			teaLogin("Work", "https://other.example.com", "other.example.com", "false"), teaLogin("work", "https://h.test", "h.test", "true"),
		}, ""},
		{"no match", "https://h.test/o/r", []map[string]string{teaLogin("a", "https://other", "other", "true")}, ""},
		{"no logins", "https://h.test/o/r", []map[string]string{}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &teaRunner{url: tc.url, logins: tc.logins, api: onePage("[]")}
			_, missing, err := f.read(t)
			if err != nil || (missing != "") != (tc.want == "") {
				t.Fatalf("missing=%q err=%v", missing, err)
			}
			if tc.want == "" {
				if len(f.endpoints()) != 0 {
					t.Errorf("calls = %q", f.calls)
				}
			} else if len(f.calls) < 2 || f.calls[1][1] != "--login="+tc.want {
				t.Errorf("calls = %q, want the login %s", f.calls, tc.want)
			}
		})
	}
}

func TestGiteaNotInstalled(t *testing.T) {
	f := newTea(onePage("[]"))
	f.loginsErr = fmt.Errorf("tea: %w", exec.ErrNotFound)
	_, missing, err := f.read(t)
	if err != nil || !strings.Contains(missing, "tea is not installed") || !strings.Contains(missing, "tea login add") {
		t.Errorf("missing=%q err=%v", missing, err)
	}
}

func TestGiteaPaging(t *testing.T) {
	// served answers with pages of 30 of total pull requests.
	served := func(total int) func(string) (string, error) {
		return func(endpoint string) (string, error) {
			from := (pageOf(endpoint)-1)*30 + 1
			return giteaPulls(from, min(from+29, total)), nil
		}
	}
	for _, tc := range []struct {
		name         string
		api          func(string) (string, error)
		prs, fetches int
	}{
		{"short pages", served(70), 70, 4},
		{"limit", served(1100), 1000, 34},
		{"same page", func(string) (string, error) { return giteaPulls(1, 30), nil }, 30, 2},
		{"overlap", func(endpoint string) (string, error) {
			switch pageOf(endpoint) {
			case 1:
				return giteaPulls(1, 3), nil
			case 2:
				return giteaPulls(3, 5), nil
			}
			return "[]", nil
		}, 5, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newTea(tc.api)
			prs, missing, err := f.read(t)
			if err != nil || missing != "" || len(prs) != tc.prs || len(f.endpoints()) != tc.fetches {
				t.Fatalf("prs=%d fetches=%d missing=%q err=%v", len(prs), len(f.endpoints()), missing, err)
			}
			seen := map[int]bool{}
			for _, p := range prs {
				if seen[p.Number] {
					t.Fatalf("pull request %d twice", p.Number)
				}
				seen[p.Number] = true
			}
		})
	}
}

func TestGiteaErrors(t *testing.T) {
	const signedIn = `{"login":"al"}`
	const refused = `{"message":"token is required"}`
	offline := errors.New("dial tcp: no route to host")
	for _, tc := range []struct {
		name            string
		pulls, user     string
		pullsErr        error
		userErr         error
		missing, failed string // what missing or err contains
	}{
		{name: "not signed in", pulls: refused, user: refused, missing: "token is required"},
		{name: "not found", pulls: `{"message":"not found"}`, user: signedIn, failed: "tea api repos/o/r/pulls: not found"},
		{name: "null", pulls: "null", user: signedIn, failed: "the server gave no reason"},
		{name: "empty message", pulls: `{"message":""}`, user: signedIn, failed: "the server gave no reason"},
		{name: "server fails on every read", pulls: `{"message":""}`, user: `{"message":""}`, failed: "the server gave no reason"},
		{name: "html", pulls: "<html>", failed: "tea 0.12.0"},
		{name: "object", pulls: `{}`, failed: "tea 0.12.0"},
		{name: "network", pullsErr: offline, failed: "tea api: dial tcp"},
		{name: "unknown state", pulls: `[{"number":7,"state":"odd\n"}]`, failed: `pull request 7 has the unknown state "odd\n"`},
		{name: "probe fails", pulls: refused, userErr: offline, failed: "token is required"},
		{name: "probe is not JSON", pulls: refused, user: "<html>", failed: "token is required"},
		{name: "unsafe message", pulls: `{"message":"bad\u001b\u202e https://al:SECRET@h.test/x\nnow"}`, user: signedIn, failed: "bad https://h.test/x now"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newTea(func(endpoint string) (string, error) {
				if endpoint == "user" {
					return tc.user, tc.userErr
				}
				return tc.pulls, tc.pullsErr
			})
			prs, missing, err := f.read(t)
			if len(prs) != 0 {
				t.Errorf("prs = %+v", prs)
			}
			if tc.missing != "" {
				if err != nil || !strings.Contains(missing, tc.missing) {
					t.Errorf("missing=%q err=%v", missing, err)
				}
			} else if missing != "" || err == nil || !strings.Contains(err.Error(), tc.failed) {
				t.Errorf("missing=%q err=%v, want %q", missing, err, tc.failed)
			}
		})
	}
}

func TestGiteaServerPath(t *testing.T) {
	for _, tc := range []struct {
		name, url, want string // want is empty when the path is refused
	}{
		{"https", "https://h.test/gitea/o/r.git", "repos/o/r/pulls"},
		{"ssh", "git@h.test:o/r.git", "repos/o/r/pulls"},
		{"owner named as the prefix", "git@h.test:gitea/r.git", "repos/gitea/r/pulls"},
		{"three segments", "https://h.test/a/o/r", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newTea(onePage("[]"))
			f.url = tc.url
			f.logins = []map[string]string{teaLogin("me", "https://h.test/gitea/", "h.test", "true")}
			_, missing, err := f.read(t)
			if missing != "" || (err == nil) != (tc.want != "") {
				t.Fatalf("missing=%q err=%v", missing, err)
			}
			var got string
			if e := f.endpoints(); len(e) > 0 {
				got, _, _ = strings.Cut(e[0], "?")
			}
			if got != tc.want {
				t.Errorf("endpoint = %q, want %q", got, tc.want)
			}
		})
	}
}
