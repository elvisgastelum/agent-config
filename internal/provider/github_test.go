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
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

type exitError int

func (e exitError) Error() string { return fmt.Sprintf("exit status %d", int(e)) }
func (e exitError) ExitCode() int { return int(e) }

func TestGitHubFailures(t *testing.T) {
	for _, tc := range []struct {
		name    string
		out     string
		err     error
		missing bool
	}{
		{"not installed", "", fmt.Errorf("gh: %w", exec.ErrNotFound), true},
		{"expired token", "", errors.New("gh: exit status 1: HTTP 401: Bad credentials Try authenticating with: gh auth login"), true},
		{"unknown host", "", errors.New("gh: exit status 1: none of the git remotes configured for this repository point to a known GitHub host. " +
			"To tell gh about a new GitHub host, please use `gh auth login`"), true},
		{"other GH_HOST", "", errors.New("gh: exit status 1: none of the git remotes configured for this repository " +
			"correspond to the GH_HOST environment variable. Try adding a matching remote or unsetting the variable"), true},
		{"no remotes", "", errors.New("gh: exit status 1: no git remotes found"), true},
		{"exit 4", "", fmt.Errorf("gh: %w", exitError(4)), true},
		{"server error", "", fmt.Errorf("gh: %w: HTTP 502", exitError(1)), false},
		{"invalid JSON", "not json", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeRunner{url: "https://github.com/o/r", out: tc.out, err: tc.err}
			prs, missing, err := PullRequests(context.Background(), f, t.TempDir(), nil)
			if prs != nil {
				t.Errorf("prs = %v", prs)
			}
			if tc.missing {
				if err != nil || !strings.Contains(missing, "gh auth login") {
					t.Errorf("missing=%q err=%v", missing, err)
				}
				if !errors.Is(tc.err, exec.ErrNotFound) && !strings.Contains(missing, tc.err.Error()) {
					t.Errorf("missing=%q lacks what gh said", missing)
				}
				return
			}
			if err == nil || missing != "" || tc.err != nil && !errors.Is(err, tc.err) {
				t.Errorf("missing=%q err=%v", missing, err)
			}
		})
	}
}

// githubFixture is gh on top of a fakeForge. Any argv it does not expect fails the test.
type githubFixture struct {
	t      *testing.T
	forge  *fakeForge
	asked  string // the path of origin, which differs from forge.path after a rename
	parent string // the repository forge is a fork of

	fail  map[string]error  // by call: "auth", "repo", "find", "POST" or "PATCH"
	reply map[string]string // stdout instead of the model's, by the same names

	endpoints []string
	payloads  []map[string]string
}

func newGitHubFixture(t *testing.T, forge *fakeForge) *githubFixture {
	return &githubFixture{t: t, forge: forge, asked: forge.path, fail: map[string]error{}, reply: map[string]string{}}
}

func (g *githubFixture) Run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	return g.RunInput(ctx, dir, "", name, args...)
}

func (g *githubFixture) unexpected(name string, args []string) ([]byte, error) {
	g.t.Errorf("unexpected call: %s %q", name, args)
	return nil, errors.New("unexpected call")
}

func (g *githubFixture) answer(call string, reply any) ([]byte, error) {
	if err := g.fail[call]; err != nil {
		return nil, err
	}
	if out, ok := g.reply[call]; ok {
		return []byte(out), nil
	}
	return json.Marshal(reply)
}

func (g *githubFixture) RunInput(_ context.Context, _, stdin, name string, args ...string) ([]byte, error) {
	for _, a := range args {
		if strings.Contains(a, "$(x)") || strings.Contains(a, "agi:plan") || strings.Contains(a, "\n") {
			g.t.Errorf("text of the user in argv: %q", a)
		}
	}
	if name != "gh" {
		return g.unexpected(name, args)
	}
	if reflect.DeepEqual(args, []string{"auth", "status", "--json", "hosts"}) && stdin == "" {
		return g.answer("auth", map[string]any{"hosts": map[string]any{
			"github.com": []map[string]string{{"state": "success"}},
		}})
	}
	if len(args) < 4 || args[0] != "api" || args[1] != "--hostname" || args[2] != "github.com" {
		return g.unexpected(name, args)
	}
	rest := args[3:]
	endpoint := rest[len(rest)-1]
	g.endpoints = append(g.endpoints, endpoint)
	repo := "repos/" + g.forge.path

	if len(rest) == 1 && stdin == "" {
		if endpoint == "repos/"+g.asked {
			reply := map[string]any{"full_name": g.forge.path}
			if g.parent != "" {
				reply["parent"] = map[string]any{"full_name": g.parent}
			}
			return g.answer("repo", reply)
		}
		owner, _, _ := strings.Cut(g.forge.path, "/")
		prefix := repo + "/pulls?state=all&sort=created&direction=desc&per_page=100&head=" + owner + "%3A"
		escaped, ok := strings.CutPrefix(endpoint, prefix)
		head, err := url.QueryUnescape(escaped)
		if !ok || err != nil || strings.ContainsAny(escaped, "&/:") {
			return g.unexpected(name, args)
		}
		// Forks are listed too, to check that the caller drops them.
		pulls := []any{}
		for _, p := range g.forge.pulls {
			if p.Head == head {
				pulls = append(pulls, g.pull(p))
			}
		}
		return g.answer("find", pulls)
	}

	if len(rest) != 5 || rest[0] != "--method" || rest[2] != "--input" || rest[3] != "-" {
		return g.unexpected(name, args)
	}
	var payload map[string]string
	if err := json.Unmarshal([]byte(stdin), &payload); err != nil {
		g.t.Errorf("stdin %q: %v", stdin, err)
	}
	g.payloads = append(g.payloads, payload)
	keys := strings.Join(slices.Sorted(maps.Keys(payload)), ",")
	switch method := rest[1]; {
	case method == "POST" && endpoint == repo+"/pulls" && keys == "base,body,head,title":
		if g.fail[method] != nil || g.reply[method] != "" {
			return g.answer(method, nil)
		}
		return g.answer(method, g.pull(g.forge.open(payload["head"], payload["base"], payload["title"], payload["body"])))
	case method == "PATCH" && keys == "body":
		for i, p := range g.forge.pulls {
			if endpoint == fmt.Sprintf("%s/pulls/%d", repo, p.Number) {
				if g.fail[method] == nil {
					g.forge.pulls[i].Body = payload["body"]
					g.forge.writes++
				}
				return g.answer(method, g.pull(g.forge.pulls[i]))
			}
		}
	}
	return g.unexpected(name, args)
}

func (g *githubFixture) pull(p fakePull) map[string]any {
	headRepo := 1
	if p.Fork {
		headRepo = 2
	}
	reply := map[string]any{
		"number": p.Number, "title": p.Title, "body": p.Body, "draft": false,
		"html_url": fmt.Sprintf("https://github.com/%s/pull/%d", g.forge.path, p.Number),
		"state":    "open", "merged_at": nil, "merge_commit_sha": p.MergeCommit,
		"user": map[string]any{"login": "alice"},
		"head": map[string]any{"ref": p.Head, "repo": map[string]any{"id": headRepo}},
		"base": map[string]any{"ref": p.Base, "repo": map[string]any{"id": 1}},
	}
	if p.State != StateOpen {
		reply["state"] = "closed"
	}
	if p.State == StateMerged {
		reply["merged_at"] = "2026-01-01T00:00:00Z"
	}
	if p.Body == "" {
		reply["body"] = nil
	}
	return reply
}

func TestGitHubForgeContract(t *testing.T) {
	testForgeContract(t, func(m *fakeForge) InputRunner { return newGitHubFixture(t, m) },
		"git@github.com:o/r.git", planrepo.ProviderGitHub)
}

func connectGitHub(t *testing.T, g *githubFixture) *Forge {
	t.Helper()
	f, err := Connect(context.Background(), originRunner{g, "https://github.com/" + g.asked + ".git"}, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestGitHubPublishesInOrigin(t *testing.T) {
	for _, tc := range []struct{ name, path, asked, parent string }{
		{"fork", "o/r", "o/r", "up/stream"},
		{"renamed", "new/name", "o/r", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			g := newGitHubFixture(t, &fakeForge{path: tc.path})
			g.asked, g.parent = tc.asked, tc.parent
			f := connectGitHub(t, g)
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
				if strings.Contains(e, "up/stream") || e != "repos/"+tc.asked && !strings.HasPrefix(e, "repos/"+tc.path+"/") {
					t.Errorf("endpoint %q", e)
				}
			}
		})
	}
}

func TestGitHubPublishFailures(t *testing.T) {
	stderr := func(s string) error { return fmt.Errorf("gh: %w: %s", exitError(1), s) }
	for _, tc := range []struct {
		name, call  string
		err         error
		unavailable string // part of the text; empty for a plain error
	}{
		{"401", "repo", stderr("gh: Bad credentials (HTTP 401)"), "HTTP 401"},
		{"exit 4", "find", fmt.Errorf("gh: %w", exitError(4)), "exit status 4"},
		{"404", "repo", stderr("gh: Not Found (HTTP 404)"), "cannot see o/r"},
		{"not installed", "repo", fmt.Errorf("gh: %w", exec.ErrNotFound), "not installed"},
		{"422", "POST", stderr("gh: Validation Failed (HTTP 422)"), ""},
		{"502", "find", stderr("HTTP 502"), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newGitHubFixture(t, &fakeForge{path: "o/r"})
			f := connectGitHub(t, g)
			g.fail[tc.call] = tc.err
			var err error
			if tc.call == "POST" {
				_, err = f.Open(context.Background(), NewPR{Head: "x", Base: "main", Title: "t"})
			} else {
				_, err = f.Find(context.Background(), "x")
			}
			if !errors.Is(err, tc.err) {
				t.Fatalf("err = %v", err)
			}
			var u Unavailable
			if got := errors.As(err, &u); got != (tc.unavailable != "") {
				t.Fatalf("unavailable = %v: %v", got, err)
			}
			if tc.unavailable == "" {
				if !strings.Contains(err.Error(), "gh api repos/o/r") || strings.Contains(err.Error(), "?") {
					t.Errorf("err = %v", err)
				}
				return
			}
			for _, s := range []string{"gh", "github.com", "gh auth login", tc.unavailable} {
				if !strings.Contains(u.Error(), s) || !strings.Contains(err.Error(), s) {
					t.Errorf("%q lacks %q", u.Error(), s)
				}
			}
		})
	}
}

func TestGitHubOldVersion(t *testing.T) {
	g := newGitHubFixture(t, &fakeForge{path: "o/r"})
	g.fail["auth"] = errors.New("gh: exit status 1: unknown flag: --json")
	_, err := Connect(context.Background(), originRunner{g, "https://github.com/o/r"}, t.TempDir(), nil)
	var u Unavailable
	if !errors.As(err, &u) || !strings.Contains(u.Error(), "gh 2.81.0 or newer") {
		t.Errorf("err = %v", err)
	}
}

func TestGitHubHasLogin(t *testing.T) {
	for _, tc := range []struct {
		out  string
		want bool
	}{
		{`{"hosts":{}}`, false},
		{`{"hosts":{"GitHub.com":[{"state":"error"}]}}`, true},
		{`{"hosts":{"github.com":[]}}`, false},
		{`{"hosts":{"ghe.example.com":[{"state":"success"}]}}`, false},
	} {
		run := RunInput(func(string, ...string) ([]byte, error) { return []byte(tc.out), nil })
		if got, err := githubHasLogin(run, "github.com"); err != nil || got != tc.want {
			t.Errorf("%s: got=%v err=%v", tc.out, got, err)
		}
	}
}

func TestGitHubUntrustedReply(t *testing.T) {
	ctx := context.Background()
	g := newGitHubFixture(t, &fakeForge{path: "o/r"})
	f := connectGitHub(t, g)
	newPR := NewPR{Head: "x", Base: "main", Title: "t"}

	g.reply["POST"] = `{"number":1,"state":"open"}`
	if pr, err := f.Open(ctx, newPR); err == nil {
		t.Errorf("a reply without URL opened %+v", pr)
	}
	g.reply["POST"] = `{"number":1,"state":"open","title":"a\u001b[31m\u202eb",` +
		`"html_url":"https://u:SECRET@github.com/o/r/pull/1?token=SECRET#SECRET","merge_commit_sha":"` + mergeSHA + `"}`
	pr, err := f.Open(ctx, newPR)
	if err != nil || pr.Title != "a[31mb" || pr.URL != "https://github.com/o/r/pull/1" || pr.MergeCommit != "" {
		t.Errorf("pr=%+v err=%v", pr, err)
	}
	g.reply["POST"] = `{"number":1,"state":"open","html_url":"javascript:alert(1)"}`
	if pr, err := f.Open(ctx, newPR); err == nil {
		t.Errorf("opened %+v", pr)
	}
	g.fail["POST"] = errors.New("gh: \x1b[31mno\r\nhttps://u:SECRET@github.com/x?t=SECRET")
	_, err = f.Open(ctx, newPR)
	if err == nil || strings.Contains(err.Error(), "SECRET") || strings.ContainsAny(err.Error(), "\x1b\r\n") {
		t.Errorf("err = %q", err)
	}
}
