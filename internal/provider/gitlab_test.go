package provider

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"os/exec"
	"reflect"
	"slices"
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

// gitlabFixture is glab on top of a fakeForge. Any argv it does not expect fails the test.
type gitlabFixture struct {
	t     *testing.T
	forge *fakeForge
	asked string // the path of origin, which differs from forge.path after a rename
	id    int64
	login string // the host glab has a login for

	view    string // web_url of the project of the remotes; empty when glab knows no remote
	project string // web_url of the project that --hostname gives

	fail  map[string]error  // by call: "auth", "auth2", "view", "project", "find", "POST" or "PUT"
	reply map[string]string // stdout instead of the model's, by the same names

	endpoints []string // of glab api, each after its --hostname and a space
	payloads  []map[string]any
}

func newGitLabFixture(t *testing.T, forge *fakeForge) *gitlabFixture {
	return &gitlabFixture{t: t, forge: forge, asked: forge.path, id: 5, login: "gitlab.com",
		project: "https://gitlab.com/" + forge.path, fail: map[string]error{}, reply: map[string]string{}}
}

func glabSaid(s string) error { return errors.New("glab: exit status 1: " + s) }

const glabNoRemote = "ERROR none of the git remotes configured for this repository point to a known GitLab host. " +
	"Please use `glab auth login` to authenticate and configure a new host for glab."

func (g *gitlabFixture) Run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	return g.RunInput(ctx, dir, "", name, args...)
}

func (g *gitlabFixture) unexpected(name string, args []string) ([]byte, error) {
	g.t.Errorf("unexpected call: %s %q", name, args)
	return nil, errors.New("unexpected call")
}

func (g *gitlabFixture) answer(call string, reply any) ([]byte, error) {
	if err := g.fail[call]; err != nil {
		return nil, err
	}
	if out, ok := g.reply[call]; ok {
		return []byte(out), nil
	}
	return json.Marshal(reply)
}

func (g *gitlabFixture) RunInput(_ context.Context, _, stdin, name string, args ...string) ([]byte, error) {
	for _, a := range args {
		if strings.Contains(a, "$(x)") || strings.Contains(a, "agi:plan") || strings.Contains(a, "\n") {
			g.t.Errorf("text of the user in argv: %q", a)
		}
	}
	if name != "glab" {
		return g.unexpected(name, args)
	}
	if stdin == "" && len(args) >= 4 && reflect.DeepEqual(args[:3], []string{"auth", "status", "--hostname"}) {
		return g.auth(args)
	}
	if stdin == "" && reflect.DeepEqual(args, []string{"repo", "view", "--output", "json"}) {
		if g.view == "" && g.fail["view"] == nil && g.reply["view"] == "" {
			return nil, glabSaid(glabNoRemote)
		}
		return g.answer("view", map[string]any{"id": g.id, "web_url": g.view})
	}
	if len(args) < 2 || args[0] != "api" {
		return g.unexpected(name, args)
	}

	rest, host := args[1:], ""
	if len(rest) > 2 && rest[0] == "--hostname" {
		host, rest = rest[1], rest[2:]
		if host != g.login {
			return g.unexpected(name, args)
		}
	}
	endpoint := rest[len(rest)-1]
	g.endpoints = append(g.endpoints, host+" "+endpoint)
	byPath := "projects/" + url.QueryEscape(g.asked)
	if len(rest) == 1 && stdin == "" && host != "" && endpoint == byPath {
		return g.answer("project", map[string]any{"id": g.id, "web_url": g.project})
	}
	// Without --hostname the project is named by its path, with it by its ID.
	base := byPath + "/merge_requests"
	if host != "" {
		base = fmt.Sprintf("projects/%d/merge_requests", g.id)
	}
	if len(rest) == 1 && stdin == "" {
		query, ok := strings.CutPrefix(endpoint, base+"?state=all&scope=all&order_by=created_at&sort=desc&per_page=100&page=")
		number, escaped, found := strings.Cut(query, "&source_branch=")
		page, errPage := strconv.Atoi(number)
		head, err := url.QueryUnescape(escaped)
		if !ok || !found || errPage != nil || page < 1 || err != nil || strings.ContainsAny(escaped, "&/:") {
			return g.unexpected(name, args)
		}
		// Forks are listed too, to check that the caller drops them.
		pulls := slices.Clone(g.forge.pulls)
		slices.SortFunc(pulls, func(a, b fakePull) int { return b.Number - a.Number })
		mrs := []any{}
		for _, p := range pulls {
			if p.Head == head {
				mrs = append(mrs, g.mr(p))
			}
		}
		from := min((page-1)*100, len(mrs))
		return g.answer("find", mrs[from:min(from+100, len(mrs))])
	}

	if len(rest) != 5 || rest[0] != "--method" || rest[2] != "--input" || rest[3] != "-" {
		return g.unexpected(name, args)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(stdin), &payload); err != nil {
		g.t.Errorf("stdin %q: %v", stdin, err)
	}
	g.payloads = append(g.payloads, payload)
	keys := strings.Join(slices.Sorted(maps.Keys(payload)), ",")
	text := func(key string) string { s, _ := payload[key].(string); return s }
	switch method := rest[1]; {
	case method == "POST" && endpoint == base && keys == "description,source_branch,target_branch,target_project_id,title":
		if payload["target_project_id"] != float64(g.id) {
			g.t.Errorf("target_project_id = %v", payload["target_project_id"])
		}
		if g.fail[method] != nil || g.reply[method] != "" {
			return g.answer(method, nil)
		}
		return g.answer(method, g.mr(g.forge.open(text("source_branch"), text("target_branch"), text("title"), text("description"))))
	case method == "PUT" && keys == "description":
		for i, p := range g.forge.pulls {
			if endpoint == fmt.Sprintf("%s/%d", base, p.Number) {
				if g.fail[method] == nil {
					g.forge.pulls[i].Body = text("description")
					g.forge.writes++
				}
				return g.answer(method, g.mr(g.forge.pulls[i]))
			}
		}
	}
	return g.unexpected(name, args)
}

// auth is `auth status --hostname H`, with or without `--output json`.
func (g *gitlabFixture) auth(args []string) ([]byte, error) {
	host := args[3]
	switch {
	case len(args) == 4:
		return nil, g.fail["auth2"]
	case len(args) != 6 || args[4] != "--output" || args[5] != "json":
		return g.unexpected("glab", args)
	case g.fail["auth"] == nil && g.reply["auth"] == "" && host != g.login:
		return nil, glabSaid("ERROR x " + host + " has not been authenticated with glab; run `glab auth login --hostname " +
			host + "` to authenticate.")
	}
	return g.answer("auth", map[string]any{"hosts": []map[string]string{
		{"host": host, "state": "success", "token_source": "config_file"},
	}})
}

func (g *gitlabFixture) mr(p fakePull) map[string]any {
	source := g.id
	if p.Fork {
		source++
	}
	reply := map[string]any{
		"iid": p.Number, "title": p.Title, "description": p.Body, "draft": false,
		"web_url": fmt.Sprintf("https://gitlab.com/%s/-/merge_requests/%d", g.forge.path, p.Number),
		"state":   "opened", "source_branch": p.Head, "target_branch": p.Base, "source_project_id": source,
		"sha": strings.Repeat("f", 40), "merge_commit_sha": p.MergeCommit, "squash_commit_sha": nil,
		"author": map[string]any{"username": "alice"},
	}
	switch p.State {
	case StateClosed:
		reply["state"] = "closed"
	case StateMerged:
		reply["state"] = "merged"
	}
	if p.Body == "" {
		reply["description"] = nil
	}
	return reply
}

// gitlabOthers adds the other programs that Connect may start to glab: gh without any login, ssh
// with hostname as the host of every alias, and nothing else.
type gitlabOthers struct {
	*gitlabFixture
	hostname string
}

func (o gitlabOthers) Run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	return o.RunInput(ctx, dir, "", name, args...)
}

func (o gitlabOthers) RunInput(ctx context.Context, dir, stdin, name string, args ...string) ([]byte, error) {
	switch {
	case name == "glab":
		return o.gitlabFixture.RunInput(ctx, dir, stdin, name, args...)
	case name == "gh" && reflect.DeepEqual(args, []string{"auth", "status", "--json", "hosts"}):
		return []byte(`{"hosts":{}}`), nil
	case name == "gh":
		return o.unexpected(name, args)
	case name == "ssh" && o.hostname != "" && len(args) == 3 && args[0] == "-G" && args[1] == "--":
		return []byte("hostname " + o.hostname + "\n"), nil
	}
	return nil, fmt.Errorf("%s: %w", name, exec.ErrNotFound)
}

func TestGitLabForgeContract(t *testing.T) {
	testForgeContract(t, func(m *fakeForge) InputRunner { return newGitLabFixture(t, m) },
		"git@gitlab.com:o/r.git", planrepo.ProviderGitLab)
}

func connectGitLab(t *testing.T, r InputRunner, origin string, hosts map[string]planrepo.Provider) *Forge {
	t.Helper()
	f, err := Connect(context.Background(), originRunner{r, origin}, t.TempDir(), hosts)
	if err != nil {
		t.Fatal(err)
	}
	if f.Kind != planrepo.ProviderGitLab {
		t.Fatalf("forge = %+v", f)
	}
	return f
}

func TestGitLabPublishesInOrigin(t *testing.T) {
	for _, tc := range []struct{ name, path string }{
		{"fork", "o/r"},
		{"renamed", "new/name"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			g := newGitLabFixture(t, &fakeForge{path: tc.path})
			g.asked = "o/r"
			g.reply["project"] = fmt.Sprintf(`{"id":5,"web_url":"https://gitlab.com/%s","forked_from_project":{"id":1}}`, tc.path)
			f := connectGitLab(t, g, "https://gitlab.com/o/r.git", nil)
			pr, err := f.Open(ctx, NewPR{Head: "x", Base: "main", Title: "t", Body: "old"})
			if err != nil {
				t.Fatal(err)
			}
			if updated, err := f.UpdateBody(ctx, pr, "new"); err != nil || !updated {
				t.Fatalf("updated=%v err=%v", updated, err)
			}
			if got := g.payloads[len(g.payloads)-1]; !reflect.DeepEqual(got, map[string]any{"description": inBlock("new")}) {
				t.Errorf("update payload = %q", got)
			}
			for _, e := range g.endpoints {
				if e != "gitlab.com projects/o%2Fr" && !strings.HasPrefix(e, "gitlab.com projects/5/") {
					t.Errorf("endpoint %q", e)
				}
			}
		})
	}
}

func TestGitLabMergeCommit(t *testing.T) {
	merge, squash, head := strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("c", 40)
	for _, tc := range []struct{ name, state, merge, squash, wantState, want string }{
		{"merge commit", "merged", merge, squash, StateMerged, merge},
		{"squash", "merged", "", squash, StateMerged, squash},
		{"fast-forward", "merged", "", "", StateMerged, head},
		{"locked", "locked", merge, squash, StateOpen, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newGitLabFixture(t, &fakeForge{path: "o/r"})
			g.reply["find"] = fmt.Sprintf(`[{"iid":1,"state":%q,"source_branch":"x","source_project_id":5,`+
				`"merge_commit_sha":%q,"squash_commit_sha":%q,"sha":%q}]`, tc.state, tc.merge, tc.squash, head)
			pr, err := connectGitLab(t, g, "https://gitlab.com/o/r", nil).Find(context.Background(), "x")
			if err != nil || pr == nil || pr.State != tc.wantState || pr.MergeCommit != tc.want {
				t.Errorf("pr=%+v err=%v", pr, err)
			}
		})
	}
}

func TestGitLabFindPages(t *testing.T) {
	for _, tc := range []struct {
		name         string
		forks, pages int
		own          bool
	}{
		{"own on page 2", 100, 2, true},
		{"only forks", 1000, 10, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &fakeForge{path: "o/r"}
			if tc.own {
				m.pulls = append(m.pulls, fakePull{Number: 1, State: StateOpen, Head: "x"})
			}
			for i := range tc.forks {
				m.pulls = append(m.pulls, fakePull{Number: i + 2, State: StateOpen, Head: "x", Fork: true})
			}
			g := newGitLabFixture(t, m)
			pr, err := connectGitLab(t, g, "https://gitlab.com/o/r", nil).Find(context.Background(), "x")
			if tc.own && (err != nil || pr == nil || pr.Number != 1) || !tc.own && (err == nil || pr != nil) {
				t.Errorf("pr=%+v err=%v", pr, err)
			}
			if got := len(g.endpoints) - 1; got != tc.pages { // the first one reads the project
				t.Errorf("pages = %d, want %d", got, tc.pages)
			}
		})
	}
}

func TestGitLabPublishFailures(t *testing.T) {
	for _, tc := range []struct {
		name, call  string
		err         error
		reply       string
		unavailable bool
		reason      string // part of the text
	}{
		{"not installed", "project", fmt.Errorf("glab: %w", exec.ErrNotFound), "", true, "not installed"},
		{"401", "find", glabSaid("glab: 401 Unauthorized (HTTP 401)"), "", true, "HTTP 401"},
		{"404", "project", glabSaid("glab: 404 Project Not Found (HTTP 404)"), "", true, "cannot see o/r"},
		{"revoked login", "project", glabSaid(`ERROR oauth2: "invalid_grant" "revoked".`), "", true, "invalid_grant"},
		{"no token in keyring", "find", glabSaid("ERROR no access token was found; run `glab auth login --hostname gitlab.com` " +
			"to re-authenticate."), "", true, "no access token"},
		{"409", "POST", glabSaid("glab: map[message:[Another open merge request already exists]]"), "", false, "already exists"},
		{"502", "find", glabSaid("glab: HTTP 502"), "", false, "HTTP 502"},
		{"no network", "project", glabSaid(`ERROR Get "https://gitlab.com/api/v4/projects/o%2Fr": dial tcp: lookup gitlab.com: ` +
			"no such host."), "", false, "no such host"},
		{"403", "find", glabSaid("glab: 403 Forbidden (HTTP 403)"), "", false, "HTTP 403"},
		{"invalid JSON", "find", nil, "not json", false, "parse glab api"},
		{"project without ID", "project", nil, `{"web_url":"https://gitlab.com/o/r"}`, false, "no ID"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newGitLabFixture(t, &fakeForge{path: "o/r"})
			f := connectGitLab(t, g, "https://gitlab.com/o/r", nil)
			if tc.err != nil {
				g.fail[tc.call] = tc.err
			} else {
				g.reply[tc.call] = tc.reply
			}
			var err error
			if tc.call == "POST" {
				_, err = f.Open(context.Background(), NewPR{Head: "x", Base: "main", Title: "t"})
			} else {
				_, err = f.Find(context.Background(), "x")
			}
			if err == nil || tc.err != nil && !errors.Is(err, tc.err) {
				t.Fatalf("err = %v", err)
			}
			var u Unavailable
			if got := errors.As(err, &u); got != tc.unavailable {
				t.Fatalf("unavailable = %v: %v", got, err)
			}
			want := []string{tc.reason}
			if tc.unavailable {
				want = append(want, "glab", "gitlab.com", "glab auth login")
			}
			for _, s := range want {
				if !strings.Contains(err.Error(), s) {
					t.Errorf("%q lacks %q", err, s)
				}
			}
		})
	}
}

func TestGitLabHasLogin(t *testing.T) {
	const host = "git.example.com"
	status := func(name, source string) string {
		return fmt.Sprintf(`{"hosts":[{"host":%q,"state":"success","token_source":%q}]}`, name, source)
	}
	failed := glabSaid("")
	why := func(token string) error {
		return glabSaid(host + " x " + host + ": API call failed: GET https://" + host +
			"/api/v4/user: 401 {message: 401 Unauthorized} ✓ ... " + token)
	}
	missing := fmt.Errorf("glab: %w", exec.ErrNotFound)
	http500 := glabSaid("GET https://" + host + ":8443/api/v4/projects/g%2Fr: 500 {message: 500 boom}")
	for _, tc := range []struct {
		name  string
		reply string
		fail  map[string]error
		view  string
		want  bool
		err   bool
	}{
		{name: "token", reply: status(host, "config_file"), want: true},
		{name: "no token", reply: status(host, "none")},
		{name: "other host listed", reply: status("other.example.com", "config_file")},
		{name: "rejected token", fail: map[string]error{"auth": failed,
			"auth2": why("✓ Token found in configuration file (plaintext): ***")}, want: true},
		{name: "login fails without token", fail: map[string]error{"auth": failed,
			"auth2": why("! No token found (checked config file, keyring, and environment variables).")}},
		{name: "unknown flag", fail: map[string]error{"auth": glabSaid("unknown flag: --output")}, err: true},
		{name: "unlisted, no known remote"},
		{name: "unlisted, unknown project", fail: map[string]error{"view": glabSaid("404 Not Found.")}},
		{name: "port login", view: "https://" + host + ":8443/g/r", want: true},
		{name: "port of another host", view: "https://other.example.com:8443/g/r"},
		{name: "default port", view: "https://" + host + "/g/r"},
		{name: "port server fails", fail: map[string]error{"view": http500}, want: true},
		{name: "not installed", fail: map[string]error{"auth": missing}, err: true},
		{name: "not installed at repo view", fail: map[string]error{"view": missing}, err: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newGitLabFixture(t, &fakeForge{path: "g/r"})
			g.view = tc.view
			maps.Copy(g.fail, tc.fail)
			if tc.reply != "" {
				g.reply["auth"] = tc.reply
			}
			got, err := gitlabHasLogin(bind(context.Background(), g, t.TempDir(), "glab"), host)
			if got != tc.want || (err != nil) != tc.err {
				t.Errorf("got=%v err=%v", got, err)
			}
			if errors.Is(tc.fail["auth"], exec.ErrNotFound) || errors.Is(tc.fail["view"], exec.ErrNotFound) {
				if !errors.Is(err, exec.ErrNotFound) {
					t.Errorf("err = %v", err)
				}
			}
		})
	}
}

func TestGitLabConnectByLogin(t *testing.T) {
	g := newGitLabFixture(t, &fakeForge{path: "o/r"})
	g.login = "git.example.com"
	f := connectGitLab(t, gitlabOthers{gitlabFixture: g}, "https://git.example.com/o/r.git", nil)
	if f.Tool != "glab" || f.Repo != (Repo{Host: "git.example.com", Path: "o/r"}) {
		t.Errorf("forge = %+v", f)
	}
}

// A merge request is opened only when the project is surely the one of origin.
func TestGitLabOrigins(t *testing.T) {
	const (
		host   = "gitlab.example.com"
		port   = "https://gitlab.example.com:8443/g/r.git"
		alias  = "git@work:g/r.git"
		right  = "https://gitlab.example.com:8443/g/r"
		usual  = "https://gitlab.example.com/g/r"
		byPath = " projects/g%2Fr/merge_requests" // without --hostname
		byID   = host + " projects/5/merge_requests"
	)
	const (
		opened = iota
		unavailableErr
		plainErr
	)
	for _, tc := range []struct {
		name, origin, login, view, project string
		reply                              map[string]string
		fail                               map[string]error
		want                               int
		post                               string
	}{
		{name: "remotes", view: right, want: opened, post: byPath},
		{name: "remotes in another case", view: "https://GitLab.Example.com:8443/G/R", want: opened, post: byPath},
		{name: "another project", view: "https://gitlab.example.com:8443/other/r", want: unavailableErr},
		{name: "another port", view: "https://gitlab.example.com:9443/g/r", want: unavailableErr},
		{name: "no port", view: usual, want: unavailableErr},
		{name: "another host", view: "https://gitlab.com:8443/g/r", want: unavailableErr},
		{name: "no ID", reply: map[string]string{"view": `{"id":0,"web_url":"` + right + `"}`}, want: unavailableErr},
		{name: "api_host, other remote", view: usual, project: right, want: opened, post: byID},
		{name: "api_host, no known remote", project: right, want: opened, post: byID},
		{name: "login for the host only", want: unavailableErr},
		{name: "usual port unreachable", fail: map[string]error{"project": glabSaid(
			`ERROR Get "https://gitlab.example.com/api/v4/projects/g%2Fr": dial tcp: connect: connection refused.`)},
			want: unavailableErr},
		{name: "server error", fail: map[string]error{"view": glabSaid(
			"GET https://gitlab.example.com:8443/api/v4/projects/g%2Fr: 500 {message: 500 boom}")}, want: plainErr},
		{name: "ssh alias", origin: alias, want: opened, post: byID},
		{name: "ssh with a login for a port only", origin: "git@gitlab.example.com:g/r.git", login: host + ":8443",
			view: right, want: unavailableErr},
		{name: "api_host, remote on an ssh_host", project: right, fail: map[string]error{"view": glabSaid(
			"ERROR none of the git remotes configured for this repository point to a known GitLab host. Set ssh_host for the host.")},
			want: opened, post: byID},
		{name: "login for the alias only", origin: alias, login: "work", fail: map[string]error{"project": glabSaid(
			`ERROR Get "https://work/api/v4/projects/g%2Fr": dial tcp: lookup work: no such host.`)}, want: unavailableErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newGitLabFixture(t, &fakeForge{path: "g/r"})
			g.login, g.view, g.project = cmp.Or(tc.login, host), tc.view, cmp.Or(tc.project, usual)
			maps.Copy(g.reply, tc.reply)
			maps.Copy(g.fail, tc.fail)
			origin := cmp.Or(tc.origin, port)
			var hosts map[string]planrepo.Provider
			if origin == port {
				hosts = map[string]planrepo.Provider{host: planrepo.ProviderGitLab}
			}
			f := connectGitLab(t, gitlabOthers{g, host}, origin, hosts)
			_, err := f.Open(context.Background(), NewPR{Head: "x", Base: "main", Title: "t"})
			if tc.want == opened {
				if err != nil || len(g.payloads) != 1 || g.endpoints[len(g.endpoints)-1] != tc.post {
					t.Errorf("endpoints=%q err=%v", g.endpoints, err)
				}
				if tc.post == byPath && len(g.endpoints) != 1 {
					t.Errorf("endpoints = %q", g.endpoints)
				}
				return
			}
			var u Unavailable
			if err == nil || errors.As(err, &u) != (tc.want == unavailableErr) {
				t.Errorf("err = %v", err)
			}
			if len(g.payloads) != 0 {
				t.Errorf("payloads = %v", g.payloads)
			}
		})
	}
}
