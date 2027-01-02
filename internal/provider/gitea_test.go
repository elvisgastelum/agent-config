package provider

import (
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
		{name: "empty body", pulls: "\n", user: signedIn, failed: "the server gave no reason"},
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

// giteaFixture is tea on top of a fakeForge. Any argv it does not expect fails the test.
type giteaFixture struct {
	t      *testing.T
	forge  *fakeForge
	asked  string // the path of origin, which differs from forge.path after a rename
	server string // the URL of the login
	filter bool   // the server knows the head filter

	fail  map[string]error  // by call: "logins", "repo", "find", "user", "POST" or "PATCH"
	reply map[string]string // stdout instead of the model's, by the same names

	calls     []string // the names of the calls
	endpoints []string
	payloads  []map[string]string
}

func newGiteaFixture(t *testing.T, forge *fakeForge) *giteaFixture {
	return &giteaFixture{t: t, forge: forge, asked: forge.path, server: "https://gitea.com",
		fail: map[string]error{}, reply: map[string]string{}}
}

func (g *giteaFixture) Run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	return g.RunInput(ctx, dir, "", name, args...)
}

func (g *giteaFixture) unexpected(name string, args []string) ([]byte, error) {
	g.t.Errorf("unexpected call: %s %q", name, args)
	return nil, errors.New("unexpected call")
}

func (g *giteaFixture) answer(call string, reply any) ([]byte, error) {
	g.calls = append(g.calls, call)
	if err := g.fail[call]; err != nil {
		return nil, err
	}
	if out, ok := g.reply[call]; ok {
		return []byte(out), nil
	}
	return json.Marshal(reply)
}

func (g *giteaFixture) RunInput(_ context.Context, _, stdin, name string, args ...string) ([]byte, error) {
	for _, a := range args {
		if strings.Contains(a, "$(x)") || strings.Contains(a, "agi:plan") || strings.Contains(a, "\n") {
			g.t.Errorf("text of the user in argv: %q", a)
		}
	}
	if name != "tea" {
		return g.unexpected(name, args)
	}
	if reflect.DeepEqual(args, []string{"logins", "list", "--output", "json"}) && stdin == "" {
		u, err := url.Parse(g.server)
		if err != nil {
			g.t.Fatal(err)
		}
		return g.answer("logins", []map[string]string{teaLogin("me", g.server, u.Host, "true")})
	}
	if len(args) < 3 || args[0] != "api" || args[1] != "--login=me" {
		return g.unexpected(name, args)
	}
	endpoint := args[len(args)-1]
	g.endpoints = append(g.endpoints, endpoint)
	repo := "repos/" + g.forge.path

	if len(args) == 3 && stdin == "" {
		switch endpoint {
		case "user":
			return g.answer("user", map[string]string{"login": "al"})
		case "repos/" + g.asked:
			return g.answer("repo", map[string]string{"full_name": g.forge.path})
		}
		query, ok := strings.CutPrefix(endpoint, repo+"/pulls?state=all&limit=50&head=")
		escaped, number, paged := strings.Cut(query, "&page=")
		head, err := url.QueryUnescape(escaped)
		page, numberErr := strconv.Atoi(number)
		if !ok || !paged || err != nil || numberErr != nil || page < 1 || strings.ContainsAny(escaped, "&/#") {
			return g.unexpected(name, args)
		}
		listed := slices.Clone(g.forge.pulls)
		slices.SortFunc(listed, func(a, b fakePull) int { return b.Number - a.Number })
		if g.filter {
			listed = slices.DeleteFunc(listed, func(p fakePull) bool { return p.Head != head })
		}
		pulls := []any{}
		for i := (page - 1) * 2; i < min(page*2, len(listed)); i++ {
			pulls = append(pulls, g.pull(listed[i]))
		}
		return g.answer("find", pulls)
	}

	if len(args) != 5 || args[3] != "--data=@-" {
		return g.unexpected(name, args)
	}
	var payload map[string]string
	if err := json.Unmarshal([]byte(stdin), &payload); err != nil {
		g.t.Errorf("stdin %q: %v", stdin, err)
	}
	g.payloads = append(g.payloads, payload)
	keys := strings.Join(slices.Sorted(maps.Keys(payload)), ",")
	injected := func(call string) bool {
		_, ok := g.reply[call]
		return ok || g.fail[call] != nil
	}
	switch {
	case args[2] == "--method=POST" && endpoint == repo+"/pulls" && keys == "base,body,head,title":
		if injected("POST") {
			return g.answer("POST", nil)
		}
		return g.answer("POST", g.pull(g.forge.open(payload["head"], payload["base"], payload["title"], payload["body"])))
	case args[2] == "--method=PATCH" && keys == "body":
		for i, p := range g.forge.pulls {
			if endpoint == fmt.Sprintf("%s/pulls/%d", repo, p.Number) {
				if !injected("PATCH") {
					g.forge.pulls[i].Body = payload["body"]
					g.forge.writes++
				}
				return g.answer("PATCH", g.pull(g.forge.pulls[i]))
			}
		}
	}
	return g.unexpected(name, args)
}

func (g *giteaFixture) pull(p fakePull) map[string]any {
	headRepo, ref, state := 1, p.Head, "open"
	if p.Fork {
		headRepo = 2
	}
	if p.State != StateOpen {
		ref, state = fmt.Sprintf("refs/pull/%d/head", p.Number), "closed"
	}
	reply := map[string]any{
		"number": p.Number, "title": p.Title, "body": p.Body, "draft": false, "state": state,
		"html_url": fmt.Sprintf("%s/%s/pulls/%d", g.server, g.forge.path, p.Number),
		"merged":   p.State == StateMerged, "merge_commit_sha": nil,
		"user": map[string]any{"login": "alice"},
		"head": map[string]any{"label": p.Head, "ref": ref, "repo_id": headRepo},
		"base": map[string]any{"label": p.Base, "ref": p.Base, "repo_id": 1},
	}
	if p.State == StateMerged {
		reply["merge_commit_sha"] = p.MergeCommit
	}
	return reply
}

func TestGiteaForgeContract(t *testing.T) {
	for _, filter := range []bool{false, true} {
		t.Run(fmt.Sprintf("filter %v", filter), func(t *testing.T) {
			testForgeContract(t, func(m *fakeForge) InputRunner {
				g := newGiteaFixture(t, m)
				g.filter = filter
				return g
			}, "git@gitea.com:o/r.git", planrepo.ProviderGitea)
		})
	}
}

func connectGitea(t *testing.T, g *giteaFixture, originURL string) *Forge {
	t.Helper()
	hosts := map[string]planrepo.Provider{"h.test": planrepo.ProviderGitea}
	f, err := Connect(context.Background(), originRunner{g, originURL}, t.TempDir(), hosts)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// otherTools answers for gh, which has no account, and for no other tool than tea.
type otherTools struct{ *giteaFixture }

func (o otherTools) Run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	return o.RunInput(ctx, dir, "", name, args...)
}

func (o otherTools) RunInput(ctx context.Context, dir, stdin, name string, args ...string) ([]byte, error) {
	switch {
	case name == "tea":
		return o.giteaFixture.RunInput(ctx, dir, stdin, name, args...)
	case name == "gh" && reflect.DeepEqual(args, []string{"auth", "status", "--json", "hosts"}):
		return []byte(`{"hosts":{}}`), nil
	case name == "gh":
		return o.unexpected(name, args)
	}
	return nil, fmt.Errorf("%s: %w", name, exec.ErrNotFound)
}

func TestGiteaUnlistedHost(t *testing.T) {
	ctx := context.Background()
	g := newGiteaFixture(t, &fakeForge{path: "o/r", pulls: []fakePull{{Number: 1, State: StateOpen, Head: "x", Base: "main"}}})
	g.server = "https://git.example.com"
	f, err := Connect(ctx, originRunner{otherTools{g}, "https://git.example.com/o/r.git"}, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if pr, err := f.Find(ctx, "x"); f.Kind != planrepo.ProviderGitea || err != nil || pr == nil || pr.Number != 1 {
		t.Errorf("kind=%s pr=%+v err=%v", f.Kind, pr, err)
	}
}

func TestGiteaUntrustedWrite(t *testing.T) {
	ctx := context.Background()
	replies := []string{
		`{"message":"no"}`, "", `{"message":""}`, "null", "[]", "<html>", "{}", `{"state":"open"}`,
	}
	for _, out := range append(replies, `{"number":1,"state":"open"}`) {
		g := newGiteaFixture(t, &fakeForge{path: "o/r"})
		f := connectGitea(t, g, "https://gitea.com/o/r.git")
		g.reply["POST"] = out
		if pr, err := f.Open(ctx, NewPR{Head: "x", Base: "main", Title: "t"}); err == nil {
			t.Errorf("POST %q opened %+v", out, pr)
		} else if (out == "[]" || out == "<html>") && !strings.Contains(err.Error(), "redirect") {
			t.Errorf("POST %q: %v", out, err)
		}
	}
	old := fakePull{Number: 1, State: StateOpen, Head: "x", Base: "main", Body: inBlock("old")}
	unchanged, err := json.Marshal(newGiteaFixture(t, &fakeForge{path: "o/r"}).pull(old))
	if err != nil {
		t.Fatal(err)
	}
	other := fmt.Sprintf(`{"number":2,"state":"open","body":%q}`, inBlock("new"))
	for _, out := range append(replies, string(unchanged), other) {
		g := newGiteaFixture(t, &fakeForge{path: "o/r", pulls: []fakePull{old}})
		f := connectGitea(t, g, "https://gitea.com/o/r.git")
		g.reply["PATCH"] = out
		updated, err := f.UpdateBody(ctx, PR{Number: 1, HeadRefName: "x"}, "new")
		if err == nil || updated || len(g.payloads) != 1 {
			t.Errorf("PATCH %q: updated=%v err=%v", out, updated, err)
		} else if out == string(unchanged) && !strings.Contains(err.Error(), "did not change the body; a redirect") {
			t.Errorf("PATCH %q: %v", out, err)
		}
	}
}

func TestGiteaPublishFailures(t *testing.T) {
	const rejected = `{"message":"invalid username, password or token"}`
	const ambiguous = `[{"name":"a","url":"https://gitea.com:1"},{"name":"b","url":"https://gitea.com:2"}]`
	const scope = `{"message":"token does not have at least one of required scope(s), required=[write:repository]"}`
	offline := errors.New("dial tcp: no route to host")
	missing := fmt.Errorf("tea: %w", exec.ErrNotFound)
	oldTea := errors.New("tea: exit status 1: Incorrect Usage: flag provided but not defined: -data")
	for _, tc := range []struct {
		name, call  string
		out         string
		err         error
		unavailable bool
		want        string // part of the text
	}{
		{"not installed", "logins", "", missing, true, "not installed"},
		{"no login", "logins", "[]", nil, true, "login"},
		{"ambiguous logins", "logins", ambiguous, nil, true, "different servers"},
		{"token at repo", "repo", rejected, nil, true, "invalid username"},
		{"token at find", "find", rejected, nil, true, "invalid username"},
		{"token at POST", "POST", rejected, nil, true, "invalid username"},
		{"no write scope", "POST", scope, nil, true, "required scope"},
		{"not found", "repo", `{"message":"not found"}`, nil, true, "cannot see o/r"},
		{"not found on an old server", "repo", `{"message":"The target couldn't be found."}`, nil, true, "cannot see o/r"},
		{"no owner", "repo", `{"message":"GetUserByName","errors":["user redirect does not exist"]}`, nil, true, "cannot see o/r"},
		{"public token", "repo", `{"message":"token scope is limited to public repos"}`, nil, true, "cannot see o/r"},
		{"exists", "POST", `{"message":"pull request already exists"}`, nil, false, "tea api repos/o/r/pulls: pull request already exists"},
		{"500", "find", `{"message":""}`, nil, false, "tea api repos/o/r/pulls: the server gave no reason"},
		{"403", "POST", "", nil, false, "the server gave no reason"},
		{"network", "repo", "", offline, false, "no route to host"},
		{"network at POST", "POST", "", offline, false, "no route to host"},
		{"old tea", "POST", "", oldTea, false, "tea 0.13.0"},
	} {
		// What the logins cause is seen by Connect too, unless it changes after it.
		for _, atConnect := range []bool{false, true} {
			if atConnect && tc.call != "logins" {
				continue
			}
			t.Run(fmt.Sprintf("%s, at connect %v", tc.name, atConnect), func(t *testing.T) {
				ctx := context.Background()
				g := newGiteaFixture(t, &fakeForge{path: "o/r"})
				inject := func() {
					if tc.err != nil {
						g.fail[tc.call] = tc.err
						return
					}
					g.reply[tc.call] = tc.out
					if tc.out == rejected {
						g.reply["user"] = rejected
					}
				}
				var err error
				if atConnect {
					inject()
					_, err = Connect(ctx, originRunner{g, "https://gitea.com/o/r.git"}, t.TempDir(), nil)
				} else {
					f := connectGitea(t, g, "https://gitea.com/o/r.git")
					inject()
					if tc.call == "POST" {
						_, err = f.Open(ctx, NewPR{Head: "x", Base: "main", Title: "t"})
					} else {
						_, err = f.Find(ctx, "x")
					}
				}
				var u Unavailable
				if err == nil || errors.As(err, &u) != tc.unavailable {
					t.Fatalf("err = %v", err)
				}
				wanted := []string{tc.want}
				if tc.unavailable {
					wanted = append(wanted, "tea", "gitea.com", "tea login add")
				}
				for _, s := range wanted {
					if !strings.Contains(err.Error(), s) {
						t.Errorf("%q lacks %q", err, s)
					}
				}
				if !tc.unavailable && tc.err != nil && !errors.Is(err, tc.err) {
					t.Errorf("%v does not wrap %v", err, tc.err)
				}
			})
		}
	}
}

func TestGiteaServerPrefix(t *testing.T) {
	for _, origin := range []string{"https://h.test/gitea/o/r.git", "git@h.test:o/r.git"} {
		ctx := context.Background()
		g := newGiteaFixture(t, &fakeForge{path: "o/r"})
		g.server = "https://h.test/gitea"
		f := connectGitea(t, g, origin)
		if _, err := f.Open(ctx, NewPR{Head: "x", Base: "main", Title: "t"}); err != nil {
			t.Fatal(err)
		}
		if pr, err := f.Find(ctx, "x"); err != nil || pr == nil {
			t.Errorf("%s: pr=%+v err=%v", origin, pr, err)
		}
	}
}

func TestGiteaPublishesAfterRename(t *testing.T) {
	ctx := context.Background()
	g := newGiteaFixture(t, &fakeForge{path: "new/name"})
	g.asked = "o/r"
	f := connectGitea(t, g, "https://gitea.com/o/r.git")
	pr, err := f.Open(ctx, NewPR{Head: "x", Base: "main", Title: "t", Body: "old"})
	if err != nil {
		t.Fatal(err)
	}
	if updated, err := f.UpdateBody(ctx, pr, "new"); err != nil || !updated {
		t.Fatalf("updated=%v err=%v", updated, err)
	}
	if got := g.payloads[len(g.payloads)-1]; !reflect.DeepEqual(got, map[string]string{"body": inBlock("new")}) {
		t.Errorf("update payload = %q", got)
	}
	for _, e := range g.endpoints {
		if e != "repos/o/r" && !strings.HasPrefix(e, "repos/new/name/") {
			t.Errorf("endpoint %q", e)
		}
	}
}

func TestGiteaFind(t *testing.T) {
	const branch = "a/b&c#d"
	match := fakePull{Number: 1, State: StateOpen, Head: branch, Base: "main"}
	other := func(n int) fakePull { return fakePull{Number: n, State: StateOpen, Head: "other", Base: "main"} }
	for _, tc := range []struct {
		name  string
		pulls []fakePull
		reply string // every page, instead of the model's
		want  int
	}{
		{"later page", []fakePull{match, other(2), other(3), other(4)}, "", 1},
		{"fork", []fakePull{match, other(2), {Number: 9, State: StateOpen, Head: branch, Base: "main", Fork: true}}, "", 1},
		{"deleted fork", nil, `[{"number":2,"state":"open","head":{"label":"a/b&c#d","repo_id":-1},"base":{"repo_id":1}},` +
			`{"number":3,"state":"open","head":{"label":"a/b&c#d","repo_id":-1},"base":{"repo_id":-1}}]`, 0},
		{"same page again", nil, `[{"number":2,"state":"open","head":{"label":"other","repo_id":1},"base":{"repo_id":1}}]`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newGiteaFixture(t, &fakeForge{path: "o/r", pulls: tc.pulls})
			if tc.reply != "" {
				g.reply["find"] = tc.reply
			}
			pr, err := connectGitea(t, g, "https://gitea.com/o/r.git").Find(context.Background(), branch)
			var got int
			if pr != nil {
				got = pr.Number
			}
			if err != nil || got != tc.want {
				t.Errorf("pr=%+v err=%v, want %d", pr, err, tc.want)
			}
		})
	}
}

func TestGiteaHasLogin(t *testing.T) {
	for _, tc := range []struct {
		host      string
		err       error
		want, bad bool
	}{
		{host: "gitea.com", want: true},
		{host: "other.test"},
		{host: "gitea.com", err: errors.New("broken"), bad: true},
	} {
		g := newGiteaFixture(t, &fakeForge{path: "o/r"})
		g.fail["logins"] = tc.err
		run := bind(context.Background(), g, "", "tea")
		got, err := giteaHasLogin(run, tc.host)
		if got != tc.want || (err != nil) != tc.bad || !reflect.DeepEqual(g.calls, []string{"logins"}) {
			t.Errorf("%s: got=%v err=%v calls=%q", tc.host, got, err, g.calls)
		}
	}
}
