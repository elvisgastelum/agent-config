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

// glabRunner answers `git remote get-url origin` with url and every glab call with glab.
type glabRunner struct {
	url   string
	glab  func(args []string) ([]byte, error)
	calls [][]string // the arguments of the glab calls
}

func (g *glabRunner) Run(_ context.Context, _, name string, args ...string) ([]byte, error) {
	if name == "git" {
		return []byte(g.url + "\n"), nil
	}
	if name != "glab" {
		return nil, fmt.Errorf("unexpected program %q", name)
	}
	g.calls = append(g.calls, args)
	return g.glab(args)
}

func (g *glabRunner) list(t *testing.T, host string) ([]PR, string, error) {
	t.Helper()
	return PullRequests(context.Background(), g, t.TempDir(), map[string]planrepo.Provider{host: planrepo.ProviderGitLab})
}

func glabListArgs(page int, extra ...string) []string {
	return append([]string{"mr", "list", "--all", "--order", "created_at", "--sort", "desc", "--output", "json",
		"--per-page", "100", "--page", strconv.Itoa(page)}, extra...)
}

// glabPage is a page of n merge requests with the iids from first on.
func glabPage(first, n int) []byte {
	mrs := make([]string, n)
	for i := range mrs {
		mrs[i] = fmt.Sprintf(`{"iid":%d,"state":"opened"}`, first+i)
	}
	return []byte("[" + strings.Join(mrs, ",") + "]")
}

func TestGitLabMergeRequests(t *testing.T) {
	states := []struct{ in, want string }{
		{"opened", StateOpen}, {"closed", StateClosed}, {"merged", StateMerged}, {"locked", StateOpen}, {"future", StateOpen},
	}
	var raw []map[string]any
	var want []PR
	for i, s := range states {
		url := fmt.Sprintf("https://gitlab.example.com/g/sub/r/-/merge_requests/%d", i+1)
		raw = append(raw, map[string]any{
			"iid": i + 1, "title": "T " + s.in, "web_url": url, "state": s.in, "source_branch": "b/" + s.in,
			"description": "D " + s.in, "draft": i == 0, "author": map[string]string{"username": "alice"},
		})
		want = append(want, PR{
			Number: i + 1, Title: "T " + s.in, URL: url, State: s.want, HeadRefName: "b/" + s.in,
			Body: "D " + s.in, Author: "alice", IsDraft: i == 0,
		})
	}
	out, err := json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, url := range []string{
		"ssh://git@gitlab.example.com:22/g/sub/r.git",
		"https://user:TOKEN@gitlab.example.com/g/sub/r.git",
		"git@gitlab.example.com:g/sub/r.git",
	} {
		t.Run(url, func(t *testing.T) {
			g := &glabRunner{url: url, glab: func([]string) ([]byte, error) { return out, nil }}
			prs, missing, err := g.list(t, "gitlab.example.com")
			if err != nil || missing != "" || !reflect.DeepEqual(prs, want) {
				t.Errorf("prs=%+v missing=%q err=%v", prs, missing, err)
			}
			calls := [][]string{glabListArgs(1, "--repo", "https://gitlab.example.com/g/sub/r")}
			if !reflect.DeepEqual(g.calls, calls) {
				t.Errorf("calls = %q, want %q", g.calls, calls)
			}
		})
	}
}

func TestGitLabNoMergeRequests(t *testing.T) {
	g := &glabRunner{url: "https://gitlab.example.com/g/r", glab: func([]string) ([]byte, error) { return []byte("[]"), nil }}
	prs, missing, err := g.list(t, "gitlab.example.com")
	if err != nil || missing != "" || len(prs) != 0 {
		t.Errorf("prs=%v missing=%q err=%v", prs, missing, err)
	}
}

func TestGitLabPaging(t *testing.T) {
	boom := errors.New("glab: exit status 1: boom")
	for _, tc := range []struct {
		name  string
		page  func(page int) ([]byte, error)
		calls int
		prs   int
		err   error
	}{
		{"short second page", func(p int) ([]byte, error) {
			if p == 1 {
				return glabPage(1, 100), nil
			}
			return glabPage(101, 3), nil
		}, 2, 103, nil},
		{"bound", func(p int) ([]byte, error) { return glabPage((p-1)*100+1, 100), nil }, 10, 1000, nil},
		{"overlap", func(p int) ([]byte, error) {
			if p == 1 {
				return glabPage(1, 100), nil
			}
			return glabPage(100, 2), nil
		}, 2, 101, nil},
		{"error on page 2", func(p int) ([]byte, error) {
			if p == 1 {
				return glabPage(1, 100), nil
			}
			return nil, boom
		}, 2, 0, boom},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := &glabRunner{url: "https://gitlab.example.com/g/r"}
			g.glab = func([]string) ([]byte, error) { return tc.page(len(g.calls)) }
			prs, missing, err := g.list(t, "gitlab.example.com")
			if missing != "" || !errors.Is(err, tc.err) || len(prs) != tc.prs || tc.err != nil && prs != nil {
				t.Fatalf("len=%d missing=%q err=%v", len(prs), missing, err)
			}
			if len(g.calls) != tc.calls {
				t.Fatalf("calls = %d, want %d", len(g.calls), tc.calls)
			}
			for i, c := range g.calls {
				if want := glabListArgs(i+1, "--repo", "https://gitlab.example.com/g/r"); !reflect.DeepEqual(c, want) {
					t.Errorf("call %d = %q, want %q", i, c, want)
				}
			}
			seen := map[int]bool{}
			for _, p := range prs {
				if seen[p.Number] {
					t.Errorf("%d is repeated", p.Number)
				}
				seen[p.Number] = true
			}
		})
	}
}

func TestGitLabFailures(t *testing.T) {
	const api = "https://gitlab.example.com/api/v4/projects/g%2Fr/merge_requests"
	said := func(s string) error { return errors.New("glab: exit status 1: " + s) }
	for _, tc := range []struct {
		name    string
		out     string
		err     error
		missing bool
		calls   int
	}{
		{"not installed", "", fmt.Errorf("glab: %w", exec.ErrNotFound), true, 1},
		{"rejected token", "", said("ERROR GET " + api + ": 401 {message: 401 Unauthorized}."), true, 1},
		{"private project", "", said("ERROR 404 Not Found."), true, 1},
		{"revoked login", "", said(`ERROR oauth2: "invalid_grant" "The provided authorization grant is invalid, expired, revoked".`), true, 1},
		{"login without token", "", said(`ERROR OAuth2 authentication is configured for "gitlab.example.com" but no access or refresh token was found ` +
			"(the stored credentials may be missing or incomplete); run `glab auth login --hostname gitlab.example.com` to re-authenticate."), true, 1},
		{"server error", "", said("ERROR GET " + api + ": 500 {message: 500 Internal Server Error}."), false, 1},
		{"forbidden", "", said("ERROR GET " + api + ": 403 {message: 403 Forbidden}."), false, 1},
		{"invalid JSON", "not json", nil, false, 1},
		// The second call, without --repo, fails in the same way.
		{"no network", "", said(`ERROR Get "` + api + `?page=1": dial tcp: lookup gitlab.example.com: no such host.`), false, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := &glabRunner{url: "https://gitlab.example.com/g/r", glab: func([]string) ([]byte, error) { return []byte(tc.out), tc.err }}
			prs, missing, err := g.list(t, "gitlab.example.com")
			if prs != nil {
				t.Errorf("prs = %v", prs)
			}
			if len(g.calls) != tc.calls {
				t.Errorf("calls = %q, want %d", g.calls, tc.calls)
			}
			if tc.missing {
				if err != nil || !strings.Contains(missing, "glab auth login") {
					t.Errorf("missing=%q err=%v", missing, err)
				}
				// The message drops the final period of what glab said.
				if !errors.Is(tc.err, exec.ErrNotFound) && !strings.Contains(missing, strings.TrimRight(tc.err.Error(), ".")) {
					t.Errorf("missing=%q lacks what glab said", missing)
				}
				return
			}
			if err == nil || missing != "" || tc.err != nil && !errors.Is(err, tc.err) {
				t.Errorf("missing=%q err=%v", missing, err)
			}
		})
	}
}

// glab cannot reach an ssh alias or a server on another port by the URL of origin, so it reads the
// repository from the remotes. Merge requests that may be of another project are not used.
func TestGitLabFromRemotes(t *testing.T) {
	const (
		alias = "git@work:g/r.git"
		port  = "https://gitlab.example.com:8443/g/r.git"
	)
	mr := func(project string) string {
		return `[{"iid":7,"state":"merged","web_url":"` + project + `/-/merge_requests/7"}]`
	}
	for _, tc := range []struct {
		name   string
		origin string
		reason string // why the host of origin is unreachable
		out    string
		err    error
		prs    int
	}{
		{"alias", alias, "lookup work: no such host", mr("https://gitlab.example.com/g/r"), nil, 1},
		{"other port", port, "connect: connection refused", mr("https://gitlab.example.com:8443/G/r"), nil, 1},
		{"other project", alias, "lookup work: no such host", mr("https://gitlab.example.com/other/r"), nil, 0},
		{"path suffix", alias, "lookup work: no such host", mr("https://gitlab.example.com/top/g/r"), nil, 0},
		{"mirror on another host", port, "connect: connection refused", mr("https://gitlab.com/g/r"), nil, 0},
		{"no URL", alias, "lookup work: no such host", `[{"iid":7,"state":"merged"}]`, nil, 0},
		{"nothing to check", alias, "lookup work: no such host", "[]", nil, 0},
		{"unknown host", alias, "lookup work: no such host", "", errors.New("glab: exit status 1: none of the git remotes configured for this repository " +
			"point to a known GitLab host. Please use `glab auth login` to authenticate and configure a new host for glab."), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host := parseRepo(tc.origin).Host
			g := &glabRunner{url: tc.origin}
			g.glab = func([]string) ([]byte, error) {
				if len(g.calls) == 1 {
					return nil, fmt.Errorf(`glab: exit status 1: ERROR Get "https://%s/api/v4/projects/g%%2Fr/merge_requests?page=1": dial tcp: %s.`, host, tc.reason)
				}
				return []byte(tc.out), tc.err
			}
			prs, missing, err := g.list(t, host)
			if err != nil || len(prs) != tc.prs || (missing != "") != (tc.prs == 0) || tc.prs == 0 && prs != nil {
				t.Errorf("prs=%v missing=%q err=%v", prs, missing, err)
			}
			if tc.prs == 0 && tc.err == nil && !strings.Contains(missing, tc.reason) {
				t.Errorf("missing=%q lacks why the host is unreachable", missing)
			}
			calls := [][]string{glabListArgs(1, "--repo", "https://"+host+"/g/r"), glabListArgs(1)}
			if !reflect.DeepEqual(g.calls, calls) {
				t.Errorf("calls = %q, want %q", g.calls, calls)
			}
		})
	}
}
