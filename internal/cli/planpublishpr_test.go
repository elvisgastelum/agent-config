package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planstore"
	"github.com/elvisgastelum/agent-config/internal/provider"
)

// usePublishForge replaces the runner of the git server tools; tests restore it when they end.
func usePublishForge(t *testing.T, r provider.InputRunner) {
	old := publishForge
	publishForge = r
	t.Cleanup(func() { publishForge = old })
}

type forgeCall struct {
	name  string
	args  []string
	stdin string
}

type fakePull struct {
	number                              int
	head, base, title, body, state, url string
	mergedAt, mergeCommit               string
}

// fakeGH answers git remote get-url, ssh and gh, with the pull requests in memory.
type fakeGH struct {
	t               *testing.T
	origin          string
	login           string // the host gh has a login for, "" for none
	noGH, postFails bool
	pulls           []*fakePull
	calls           []forgeCall
}

func newFakeGH(t *testing.T) *fakeGH {
	f := &fakeGH{t: t, origin: "https://github.com/o/r.git", login: "github.com"}
	usePublishForge(t, f)
	return f
}

func (f *fakeGH) Run(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	return f.RunInput(ctx, dir, "", name, args...)
}

func (f *fakeGH) RunInput(_ context.Context, _, stdin, name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, forgeCall{name, slices.Clone(args), stdin})
	switch {
	case name == "git" && slices.Equal(args, []string{"remote", "get-url", "origin"}):
		return []byte(f.origin + "\n"), nil
	case name == "ssh":
		return nil, errors.New("ssh: exit status 255")
	case name == "gh" && f.noGH, name == "glab", name == "tea":
		return nil, fmt.Errorf("%s: %w", name, exec.ErrNotFound)
	case name == "gh" && slices.Equal(args, []string{"auth", "status", "--json", "hosts"}):
		if f.login == "" {
			return []byte(`{"hosts":{}}`), nil
		}
		return fmt.Appendf(nil, `{"hosts":{%q:[{}]}}`, f.login), nil
	case name == "gh" && len(args) > 3 && args[0] == "api" && args[1] == "--hostname":
		endpoint := args[len(args)-1]
		path, query, _ := strings.Cut(endpoint, "?")
		switch {
		case len(args) == 4 && endpoint == "repos/o/r":
			return []byte(`{"full_name":"o/r"}`), nil
		case len(args) == 4 && path == "repos/o/r/pulls":
			q, err := url.ParseQuery(query)
			if err != nil || !strings.HasPrefix(q.Get("head"), "o:") {
				break
			}
			list := []any{}
			for _, p := range f.pulls {
				if "o:"+p.head == q.Get("head") {
					list = append(list, p.json())
				}
			}
			return json.Marshal(list)
		case endpoint == "repos/o/r/pulls" && slices.Equal(args[3:len(args)-1], []string{"--method", "POST", "--input", "-"}):
			if f.postFails {
				return nil, errors.New("gh: exit status 1: HTTP 500 server broke")
			}
			var n map[string]string
			if err := json.Unmarshal([]byte(stdin), &n); err != nil {
				break
			}
			num := len(f.pulls) + 1
			p := &fakePull{number: num, head: n["head"], base: n["base"], title: n["title"], body: n["body"],
				state: "open", url: fmt.Sprintf("https://github.com/o/r/pull/%d", num)}
			f.pulls = append(f.pulls, p)
			return json.Marshal(p.json())
		}
	}
	f.t.Errorf("unexpected call: %s %q", name, args)
	return nil, errors.New("unexpected call")
}

func (p *fakePull) json() map[string]any {
	repo := map[string]any{"id": 1}
	return map[string]any{
		"number": p.number, "title": p.title, "html_url": p.url, "state": p.state, "body": p.body,
		"merged_at": p.mergedAt, "merge_commit_sha": p.mergeCommit,
		"head": map[string]any{"ref": p.head, "repo": repo},
		"base": map[string]any{"ref": p.base, "repo": repo},
	}
}

func (f *fakeGH) posts() int {
	n := 0
	for _, c := range f.calls {
		if c.name == "gh" && slices.Contains(c.args, "POST") {
			n++
		}
	}
	return n
}

// pushRecorder is git for publish that records the arguments of each push.
type pushRecorder struct {
	pushes [][]string // every argument of the call, options before "push" included
}

func (r *pushRecorder) Git(ctx context.Context, dir string, env []string, stdin []byte, args ...string) ([]byte, error) {
	if slices.Contains(args, "push") {
		r.pushes = append(r.pushes, slices.Clone(args))
	}
	return planstore.ExecGit{}.Git(ctx, dir, env, stdin, args...)
}

type prEnv struct {
	repo, remote, id, branch string
	gh                       *fakeGH
	git                      *pushRecorder
}

// prRepo is publishRepo with shared tracking, a written plan, a fake gh and a push recorder.
func prRepo(t *testing.T) *prEnv {
	t.Helper()
	repo, remote := publishRepo(t)
	usePublishTokens(t, func() ([]string, error) { return nil, nil })
	e := &prEnv{repo: repo, remote: remote, gh: newFakeGH(t), git: &pushRecorder{}}
	old := publishGit
	publishGit = e.git
	t.Cleanup(func() { publishGit = old })

	settings := filepath.Join(repo, ".plans", "settings.json")
	m := map[string]any{}
	if data, err := os.ReadFile(settings); err == nil {
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
	}
	m["tracking"] = "git"
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	writePRFile(t, settings, string(data))
	gitIn(t, repo, "add", ".plans/settings.json")
	gitIn(t, repo, "commit", "-q", "-m", "settings")
	gitIn(t, repo, "push", "-q", "origin", "main")

	dirs, err := filepath.Glob(filepath.Join(repo, ".plans", "*", "demo"))
	if err != nil || len(dirs) != 1 {
		t.Fatalf("plan folders: %v %v", dirs, err)
	}
	month := filepath.Base(filepath.Dir(dirs[0]))
	e.id, e.branch = month+"/demo", "plan/"+month+"-demo"
	e.query(t, "UPDATE plan SET status='written'")
	return e
}

func (e *prEnv) query(t *testing.T, sql string) {
	t.Helper()
	if code, _, errs := run("run", "query", "--project", e.repo, "--plan", e.id, sql); code != ExitOK {
		t.Fatalf("%s: %d %q", sql, code, errs)
	}
}

// publish runs `agi run plan publish --pr --base base` for the checkout dir.
func (e *prEnv) publish(dir, base string) (int, string, string) {
	return run("run", "plan", "publish", "--project", dir, "--plan", e.id, "--pr", "--base", base)
}

func (e *prEnv) mustPublish(t *testing.T) string {
	t.Helper()
	code, out, errs := e.publish(e.repo, "main")
	if code != ExitOK {
		t.Fatalf("publish: code=%d out=%q err=%q", code, out, errs)
	}
	return out
}

// tip is the commit of the branch in dir, "" when there is none.
func (e *prEnv) tip(t *testing.T, dir string) string {
	t.Helper()
	return publishOut(t, dir, "for-each-ref", "--format=%(objectname)", "refs/heads/"+e.branch)
}

// state is all of the checkout dir that publish must leave as it is.
func (e *prEnv) state(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	for _, a := range [][]string{
		{"rev-parse", "HEAD"}, {"symbolic-ref", "HEAD"}, {"ls-files", "-s"},
		{"status", "--porcelain", "--untracked-files=all"},
	} {
		b.WriteString(publishOut(t, dir, a...) + "\n--\n")
	}
	err := filepath.WalkDir(filepath.Join(dir, ".plans", filepath.FromSlash(e.id)), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.Contains(d.Name(), ".sqlite") {
			return err
		}
		data, err := os.ReadFile(path)
		fmt.Fprintf(&b, "%s: %s\n", path, data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func (e *prEnv) unchanged(t *testing.T, dir, before string) {
	t.Helper()
	if after := e.state(t, dir); after != before {
		t.Errorf("checkout changed:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

func writePRFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func prePushHook(t *testing.T, repo, script string) string {
	t.Helper()
	dir := filepath.FromSlash(publishOut(t, repo, "rev-parse", "--git-path", "hooks"))
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(repo, dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "pre-push")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func wantAll(t *testing.T, what, got string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(got, w) {
			t.Errorf("%s lacks %q:\n%s", what, w, got)
		}
	}
}

func TestPlanPublishPRUsageErrors(t *testing.T) {
	e := prRepo(t)
	before := e.state(t, e.repo)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--pr"}, "--pr needs --base"},
		{[]string{"--pr", "--base", ""}, "--pr needs --base"},
		{[]string{"--base", "main"}, "--base needs --pr"},
		{[]string{"--pr", "--base", "main", "--to", "origin"}, "takes no --to"},
	} {
		code, out, errs := run(append([]string{"run", "plan", "publish", "--project", e.repo, "--plan", e.id}, c.args...)...)
		if code != ExitUsage || out != "" || !strings.Contains(errs, c.want) {
			t.Errorf("%q: code=%d out=%q err=%q", c.args, code, out, errs)
		}
	}
	e.unchanged(t, e.repo, before)
	if e.tip(t, e.repo) != "" || len(e.gh.calls) != 0 {
		t.Errorf("plan branch %q, calls %v", e.tip(t, e.repo), e.gh.calls)
	}
}

func TestPlanPublishPROpensAPullRequest(t *testing.T) {
	e := prRepo(t)
	gitIn(t, e.repo, "config", "push.followTags", "true")
	gitIn(t, e.repo, "tag", "-a", "v1", "-m", "v1")
	main := publishOut(t, e.remote, "rev-parse", "main")
	before := e.state(t, e.repo)
	code, out, errs := e.publish(e.repo, "main")
	if code != ExitOK || errs != "" {
		t.Fatalf("code=%d out=%q err=%q", code, out, errs)
	}
	wantAll(t, "stdout", out, "published plan "+e.id, "pushed to origin "+e.branch,
		"opened pull request into main: https://github.com/o/r/pull/1")
	e.unchanged(t, e.repo, before)

	commit := publishOut(t, e.remote, "rev-parse", e.branch)
	if parents := publishOut(t, e.remote, "rev-list", "--parents", "-n", "1", commit); parents != commit+" "+main {
		t.Errorf("parents = %q, main %s", parents, main)
	}
	files := strings.Fields(publishOut(t, e.remote, "diff-tree", "-r", "--name-only", "--no-commit-id", commit))
	for _, f := range files {
		if !strings.HasPrefix(f, ".plans/"+e.id+"/") {
			t.Errorf("not a plan file in the commit: %s", f)
		}
	}
	if !slices.Contains(files, ".plans/"+e.id+"/plan.json") {
		t.Errorf("files = %v", files)
	}
	if got := publishOut(t, e.remote, "for-each-ref", "refs/tags"); got != "" {
		t.Errorf("tags on the remote: %q", got)
	}

	if len(e.gh.pulls) != 1 || e.gh.posts() != 1 {
		t.Fatalf("pulls=%d posts=%d", len(e.gh.pulls), e.gh.posts())
	}
	p := e.gh.pulls[0]
	if p.head != e.branch || p.base != "main" {
		t.Errorf("pull %s into %s", p.head, p.base)
	}
	wantAll(t, "body", p.body, e.id, ".plans/"+e.id)
	for _, line := range strings.Split(p.body, "\n") {
		if strings.HasPrefix(line, "Plan:") {
			t.Errorf("body line %q", line)
		}
	}
	for _, bad := range []string{"Claude", "Generated", "Co-Authored"} {
		if strings.Contains(p.body, bad) {
			t.Errorf("body holds %q", bad)
		}
	}

	if len(e.git.pushes) != 1 {
		t.Fatalf("pushes = %q", e.git.pushes)
	}
	args := e.git.pushes[0]
	at := slices.Index(args, "push")
	if at != 0 && (at != 2 || args[0] != "-c" || !strings.HasPrefix(args[1], "core.hooksPath=")) {
		t.Errorf("options before push: %q", args)
	}
	want := []string{"push", "--no-follow-tags", "--recurse-submodules=no", "origin", "HEAD:refs/heads/" + e.branch}
	if !slices.Equal(args[at:], want) {
		t.Errorf("push args = %q, want %q", args[at:], want)
	}
}

func TestPlanPublishPRLeavesOtherChangesAlone(t *testing.T) {
	e := prRepo(t)
	main := publishOut(t, e.remote, "rev-parse", "main")
	writePRFile(t, filepath.Join(e.repo, "local.txt"), "committed\n")
	gitIn(t, e.repo, "add", "local.txt")
	gitIn(t, e.repo, "commit", "-q", "-m", "not pushed")
	writePRFile(t, filepath.Join(e.repo, "staged.txt"), "staged\n")
	gitIn(t, e.repo, "add", "staged.txt")
	writePRFile(t, filepath.Join(e.repo, "local.txt"), "unstaged\n")
	before := e.state(t, e.repo)
	e.mustPublish(t)
	e.unchanged(t, e.repo, before)
	if data, err := os.ReadFile(filepath.Join(e.repo, "local.txt")); err != nil || string(data) != "unstaged\n" {
		t.Errorf("local.txt = %q %v", data, err)
	}
	commit := publishOut(t, e.remote, "rev-parse", e.branch)
	if got := publishOut(t, e.remote, "rev-parse", commit+"^"); got != main {
		t.Errorf("parent %s, want origin main %s", got, main)
	}
	files := publishOut(t, e.remote, "ls-tree", "-r", "--name-only", commit)
	if strings.Contains(files, "local.txt") || strings.Contains(files, "staged.txt") {
		t.Errorf("other files in the plan branch: %s", files)
	}
}

func TestPlanPublishPRTracking(t *testing.T) {
	e := prRepo(t)
	settings := filepath.Join(e.repo, ".plans", "settings.json")
	refused := func(t *testing.T, dir string) {
		t.Helper()
		before := e.state(t, dir)
		calls := len(e.gh.calls)
		code, out, errs := e.publish(dir, "main")
		if code != ExitFailure || out != "" || !strings.Contains(errs, "refusing to publish plan "+e.id) {
			t.Errorf("code=%d out=%q err=%q", code, out, errs)
		}
		e.unchanged(t, dir, before)
		if e.tip(t, e.repo) != "" || len(e.gh.calls) != calls || len(e.git.pushes) != 0 {
			t.Errorf("plan branch %q, calls %v, pushes %q", e.tip(t, e.repo), e.gh.calls, e.git.pushes)
		}
	}
	for name, content := range map[string]string{
		"local": `{"tracking":"local"}`,
		"none":  `{}`,
		// The settings alone name the plan repo: the plan stays in the repository.
		"plan-repo": `{"tracking":"plan-repo"}`,
	} {
		t.Run(name, func(t *testing.T) {
			writePRFile(t, settings, content)
			refused(t, e.repo)
		})
	}
	t.Run("personal local from a linked worktree", func(t *testing.T) {
		writePRFile(t, settings, `{"tracking":"git"}`)
		wt := e.worktree(t)
		personal := filepath.Join(e.repo, ".plans", "settings.local.json")
		writePRFile(t, personal, `{"tracking":"local"}`)
		t.Cleanup(func() { _ = os.Remove(personal) })
		refused(t, wt)
	})
	t.Run("kaneo publishes", func(t *testing.T) {
		writePRFile(t, settings, `{"tracking":"kaneo","kaneo":{"url":"https://kaneo.example.com","project":"ABC"}}`)
		before := e.state(t, e.repo)
		out := e.mustPublish(t)
		wantAll(t, "stdout", out, "opened pull request into main")
		e.unchanged(t, e.repo, before)
	})
}

// worktree adds a linked worktree that holds a copy of the plan files.
func (e *prEnv) worktree(t *testing.T) string {
	t.Helper()
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, e.repo, "worktree", "add", "-q", "-b", "wt", wt)
	rel := filepath.Join(".plans", filepath.FromSlash(e.id))
	if err := os.CopyFS(filepath.Join(wt, rel), os.DirFS(filepath.Join(e.repo, rel))); err != nil {
		t.Fatal(err)
	}
	return wt
}

func TestPlanPublishPRWhenTheServerCannotBeUsed(t *testing.T) {
	const unknown = "https://git.example.com/o/r.git"
	for _, c := range []struct {
		name  string
		setup func(t *testing.T, e *prEnv)
		fix   func(t *testing.T, e *prEnv)
		step  func(e *prEnv) []string
	}{
		{"gh not installed",
			func(_ *testing.T, e *prEnv) { e.gh.noGH = true },
			func(_ *testing.T, e *prEnv) { e.gh.noGH = false }, nil},
		{"no login",
			func(_ *testing.T, e *prEnv) { e.gh.login = "" },
			func(_ *testing.T, e *prEnv) { e.gh.login = "github.com" }, nil},
		{"unknown host",
			func(_ *testing.T, e *prEnv) { e.gh.origin = unknown },
			func(_ *testing.T, e *prEnv) { e.gh.login = "git.example.com" }, manualStep},
		{"plain git host",
			func(t *testing.T, e *prEnv) {
				e.gh.origin = unknown
				writePRFile(t, filepath.Join(e.repo, ".plans", "settings.json"), `{"tracking":"git","hosts":{"git.example.com":"git"}}`)
			},
			func(t *testing.T, e *prEnv) {
				writePRFile(t, filepath.Join(e.repo, ".plans", "settings.json"), `{"tracking":"git"}`)
				e.gh.login = "git.example.com"
			}, manualStep},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := prRepo(t)
			c.setup(t, e)
			before := e.state(t, e.repo)
			code, out, errs := e.publish(e.repo, "main")
			commit := e.tip(t, e.repo)
			if code != ExitFailure || out != "" || commit == "" {
				t.Fatalf("code=%d out=%q err=%q commit=%q", code, out, errs, commit)
			}
			want := []string{"gh pr create", "--head " + e.branch, "--base main"}
			if c.step != nil {
				want = c.step(e)
			}
			wantAll(t, "stderr", errs, append(want, "git push origin "+e.branch,
				"agi run plan publish --plan "+e.id+" --pr --base main")...)
			if e.tip(t, e.remote) != "" || len(e.git.pushes) != 0 || e.gh.posts() != 0 {
				t.Errorf("remote %q, pushes %q, posts %d", e.tip(t, e.remote), e.git.pushes, e.gh.posts())
			}
			e.unchanged(t, e.repo, before)

			c.fix(t, e)
			before = e.state(t, e.repo)
			out = e.mustPublish(t)
			wantAll(t, "stdout", out, "pushed to origin", "opened pull request into main")
			if e.tip(t, e.repo) != commit || e.tip(t, e.remote) != commit {
				t.Errorf("local %s, remote %s, want %s", e.tip(t, e.repo), e.tip(t, e.remote), commit)
			}
			e.unchanged(t, e.repo, before)
		})
	}
}

// manualStep is the pull request step for a host without a command.
func manualStep(e *prEnv) []string {
	return []string{"from:  " + e.branch, "into:  main", "title: plan: publish " + e.id, "body:  "}
}

func TestPlanPublishPRPrePushHook(t *testing.T) {
	t.Run("fails then removed", func(t *testing.T) {
		e := prRepo(t)
		hook := prePushHook(t, e.repo, "echo hook-says-no >&2\nexit 1\n")
		before := e.state(t, e.repo)
		code, out, errs := e.publish(e.repo, "main")
		commit := e.tip(t, e.repo)
		if code != ExitFailure || out != "" || commit == "" {
			t.Fatalf("code=%d out=%q err=%q commit=%q", code, out, errs, commit)
		}
		wantAll(t, "stderr", errs, "hook-says-no", "git push origin "+e.branch, "gh pr create",
			"agi run plan publish --plan "+e.id+" --pr --base main")
		if e.tip(t, e.remote) != "" || e.gh.posts() != 0 {
			t.Errorf("remote %q, posts %d", e.tip(t, e.remote), e.gh.posts())
		}
		e.unchanged(t, e.repo, before)

		if err := os.Remove(hook); err != nil {
			t.Fatal(err)
		}
		wantAll(t, "stdout", e.mustPublish(t), "pushed to origin", "opened pull request into main")
		if e.tip(t, e.repo) != commit || e.tip(t, e.remote) != commit || e.gh.posts() != 1 {
			t.Errorf("local %s, remote %s, want %s; posts %d", e.tip(t, e.repo), e.tip(t, e.remote), commit, e.gh.posts())
		}
		e.unchanged(t, e.repo, before)
	})
	t.Run("sees the plan commit", func(t *testing.T) {
		e := prRepo(t)
		seen := filepath.Join(t.TempDir(), "seen")
		to := "'" + filepath.ToSlash(seen) + "'"
		prePushHook(t, e.repo, "git rev-parse --show-toplevel > "+to+"\ngit rev-parse HEAD >> "+to+"\n")
		before := e.state(t, e.repo)
		e.mustPublish(t)
		e.unchanged(t, e.repo, before)
		data, err := os.ReadFile(seen)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n")), "\n")
		if len(lines) != 2 || lines[1] != e.tip(t, e.repo) {
			t.Fatalf("hook saw %q, plan commit %s", lines, e.tip(t, e.repo))
		}
		if lines[0] == publishOut(t, e.repo, "rev-parse", "--show-toplevel") || !strings.Contains(lines[0], "agi-plan-") {
			t.Errorf("hook ran in %s", lines[0])
		}
	})
}

func TestPlanPublishPRWhenOpeningFails(t *testing.T) {
	e := prRepo(t)
	e.gh.postFails = true
	before := e.state(t, e.repo)
	code, out, errs := e.publish(e.repo, "main")
	commit := e.tip(t, e.repo)
	if code != ExitFailure || out != "" || commit == "" || e.tip(t, e.remote) != commit {
		t.Fatalf("code=%d out=%q err=%q commit=%q remote=%q", code, out, errs, commit, e.tip(t, e.remote))
	}
	wantAll(t, "stderr", errs, "pushed to origin", "gh pr create", "--head "+e.branch, "--base main")
	if strings.Contains(errs, "git push") {
		t.Errorf("stderr asks for a push: %s", errs)
	}
	e.unchanged(t, e.repo, before)

	e.gh.postFails = false
	out = e.mustPublish(t)
	wantAll(t, "stdout", out, "was on origin "+e.branch+" already", "opened pull request into main")
	if e.tip(t, e.repo) != commit || len(e.git.pushes) != 1 || len(e.gh.pulls) != 1 {
		t.Errorf("commit %s want %s, pushes %q, pulls %d", e.tip(t, e.repo), commit, e.git.pushes, len(e.gh.pulls))
	}
	e.unchanged(t, e.repo, before)
}

func TestPlanPublishPRRunAgain(t *testing.T) {
	e := prRepo(t)
	e.mustPublish(t)
	commit := e.tip(t, e.remote)
	dev := publishOut(t, e.repo, "commit-tree", "-p", "main", "-m", "dev", "main^{tree}")
	gitIn(t, e.repo, "push", "-q", "origin", dev+":refs/heads/dev")
	before := e.state(t, e.repo)
	again := func(t *testing.T, base string, local string, want ...string) {
		t.Helper()
		code, out, errs := e.publish(e.repo, base)
		if code != ExitOK || errs != "" {
			t.Fatalf("code=%d out=%q err=%q", code, out, errs)
		}
		wantAll(t, "stdout", out, append(want, "is published already", "https://github.com/o/r/pull/1")...)
		if len(e.git.pushes) != 1 || e.gh.posts() != 1 || e.tip(t, e.remote) != commit || e.tip(t, e.repo) != local {
			t.Errorf("pushes %q, posts %d, remote %s, local %q", e.git.pushes, e.gh.posts(), e.tip(t, e.remote), e.tip(t, e.repo))
		}
		e.unchanged(t, e.repo, before)
	}
	t.Run("same", func(t *testing.T) { again(t, "main", commit) })
	t.Run("other base", func(t *testing.T) { again(t, "dev", commit, "--base dev was not applied", "into main") })
	t.Run("local branch deleted", func(t *testing.T) {
		gitIn(t, e.repo, "branch", "-q", "-D", e.branch)
		again(t, "main", "")
	})
}

func TestPlanPublishPRRefusesAChangedPlan(t *testing.T) {
	e := prRepo(t)
	e.mustPublish(t)
	commit := e.tip(t, e.remote)
	e.query(t, "UPDATE plan SET request='other'")
	before := e.state(t, e.repo)
	refused := func(t *testing.T, local string) {
		t.Helper()
		code, out, errs := e.publish(e.repo, "main")
		if code != ExitFailure || out != "" {
			t.Errorf("code=%d out=%q err=%q", code, out, errs)
		}
		wantAll(t, "stderr", errs, "published before", "another version")
		if len(e.git.pushes) != 1 || e.gh.posts() != 1 || e.tip(t, e.remote) != commit || e.tip(t, e.repo) != local {
			t.Errorf("pushes %q, posts %d, remote %s, local %q", e.git.pushes, e.gh.posts(), e.tip(t, e.remote), e.tip(t, e.repo))
		}
		e.unchanged(t, e.repo, before)
	}
	t.Run("local branch", func(t *testing.T) { refused(t, commit) })
	t.Run("local branch deleted", func(t *testing.T) {
		gitIn(t, e.repo, "branch", "-q", "-D", e.branch)
		refused(t, "")
	})
}

func TestPlanPublishPRClosedOrMerged(t *testing.T) {
	e := prRepo(t)
	e.mustPublish(t)
	commit := e.tip(t, e.remote)
	p := e.gh.pulls[0]
	before := e.state(t, e.repo)
	nothingNew := func(t *testing.T) {
		t.Helper()
		if len(e.git.pushes) != 1 || e.gh.posts() != 1 || e.tip(t, e.repo) != commit {
			t.Errorf("pushes %q, posts %d, local %q", e.git.pushes, e.gh.posts(), e.tip(t, e.repo))
		}
		e.unchanged(t, e.repo, before)
	}
	refused := func(t *testing.T, want string) {
		t.Helper()
		code, out, errs := e.publish(e.repo, "main")
		if code != ExitFailure || out != "" {
			t.Errorf("code=%d out=%q err=%q", code, out, errs)
		}
		wantAll(t, "stderr", errs, p.url, want)
		nothingNew(t)
	}
	t.Run("closed", func(t *testing.T) {
		p.state = "closed"
		refused(t, "closed without a merge")
	})
	t.Run("merged into another base", func(t *testing.T) {
		// A merge commit that the plan commit does not hold: the merge came after it.
		merge := publishOut(t, e.repo, "commit-tree", "-p", commit, "-m", "merge", commit+"^{tree}")
		p.state, p.base, p.mergedAt, p.mergeCommit = "closed", "dev", "2026-12-18T00:00:00Z", merge
		refused(t, "merged into dev")
	})
	t.Run("merged into main", func(t *testing.T) {
		p.base = "main"
		gitIn(t, e.remote, "update-ref", "refs/heads/main", commit)
		code, out, errs := e.publish(e.repo, "main")
		if code != ExitOK || errs != "" {
			t.Fatalf("code=%d out=%q err=%q", code, out, errs)
		}
		wantAll(t, "stdout", out, "no changes to publish", "(merged): "+p.url)
		nothingNew(t)
	})
}

func TestPlanPublishPRFromALinkedWorktree(t *testing.T) {
	e := prRepo(t)
	wt := e.worktree(t)
	before, beforeWT := e.state(t, e.repo), e.state(t, wt)
	code, out, errs := e.publish(wt, "main")
	if code != ExitOK || errs != "" {
		t.Fatalf("code=%d out=%q err=%q", code, out, errs)
	}
	wantAll(t, "stdout", out, "opened pull request into main")
	if e.tip(t, e.remote) == "" || e.tip(t, e.remote) != e.tip(t, e.repo) {
		t.Errorf("remote %q, local %q", e.tip(t, e.remote), e.tip(t, e.repo))
	}
	e.unchanged(t, e.repo, before)
	e.unchanged(t, wt, beforeWT)
	list := publishOut(t, e.repo, "worktree", "list", "--porcelain")
	if n := strings.Count("\n"+list, "\nworktree "); n != 2 || strings.Contains(list, "agi-plan-") {
		t.Errorf("worktrees:\n%s", list)
	}
}

func TestPlanPublishPRRefusesAnUnwrittenPlan(t *testing.T) {
	e := prRepo(t)
	e.query(t, "UPDATE plan SET status='review'")
	// The JSON record decides: without the SQLite working copy too.
	dbs, err := filepath.Glob(filepath.Join(e.repo, ".plans", filepath.FromSlash(e.id), "*.sqlite*"))
	if err != nil {
		t.Fatal(err)
	}
	for _, db := range dbs {
		if err := os.Remove(db); err != nil {
			t.Fatal(err)
		}
	}
	before := e.state(t, e.repo)
	code, out, errs := e.publish(e.repo, "main")
	if code != ExitFailure || out != "" {
		t.Errorf("code=%d out=%q err=%q", code, out, errs)
	}
	wantAll(t, "stderr", errs, "status", `"written"`)
	e.unchanged(t, e.repo, before)
	if e.tip(t, e.repo) != "" || len(e.gh.calls) != 0 || len(e.git.pushes) != 0 {
		t.Errorf("plan branch %q, calls %v, pushes %q", e.tip(t, e.repo), e.gh.calls, e.git.pushes)
	}
}
