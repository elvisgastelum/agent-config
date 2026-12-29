package planstore

import (
	"context"
	"errors"
	"os"
	osexec "os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/gitroot"
)

// pubEnv gives the test a temporary HOME and a git that reads no user or system config.
func pubEnv(t *testing.T) {
	t.Helper()
	if _, err := osexec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@example.com")
}

// pgit runs git in dir and returns its trimmed stdout.
func pgit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := osexec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

// pubRepo makes a repository on main with a committed .plans/.gitignore, pushed to a bare origin
// when withRemote is set. It returns the repository and the bare remote ("" without one).
func pubRepo(t *testing.T, withRemote bool) (root, remote string) {
	t.Helper()
	pubEnv(t)
	root = t.TempDir()
	pgit(t, root, "init", "-q", "-b", "main")
	if err := os.MkdirAll(filepath.Join(root, ".plans"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureGitignore(filepath.Join(root, ".plans")); err != nil {
		t.Fatal(err)
	}
	pgit(t, root, "add", "-A")
	pgit(t, root, "commit", "-q", "-m", "init")
	if withRemote {
		remote = t.TempDir()
		pgit(t, remote, "init", "-q", "--bare", "-b", "main")
		pgit(t, root, "remote", "add", "origin", remote)
		pgit(t, root, "push", "-q", "-u", "origin", "main")
	}
	return root, remote
}

// pubPlan starts a JSON plan in root.
func pubPlan(t *testing.T, root string) Plan {
	t.Helper()
	rep, err := NewPlan(context.Background(), gitroot.Info{Root: root, MainCheckout: root}, newOpts())
	if err != nil {
		t.Fatal(err)
	}
	return rep.Plan
}

func pubWrite(t *testing.T, p Plan, rel, body string) {
	t.Helper()
	path := filepath.Join(p.Dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

const pubTicket = "{\n  \"id\": \"T1\",\n  \"title\": \"TITLE\",\n  \"outcome\": \"o\",\n  \"done_when\": \"d\",\n  \"size\": \"P2\",\n  \"touches\": \"x\"\n}\n"

// pubSnap is the state Publish must leave alone when it refuses.
func pubSnap(t *testing.T, root string) string {
	t.Helper()
	var parts []string
	for _, args := range [][]string{
		{"rev-parse", "HEAD"}, {"ls-files", "-s"}, {"diff", "--cached"}, {"status", "--porcelain"},
	} {
		parts = append(parts, pgit(t, root, args...))
	}
	return strings.Join(parts, "\n--\n")
}

// pubRefused publishes and expects a refusal on check, with the repository unchanged.
func pubRefused(t *testing.T, root string, p Plan, opt PublishOptions, check string) *PublishRefusedError {
	t.Helper()
	before := pubSnap(t, root)
	_, err := Publish(context.Background(), root, p, opt)
	var ref *PublishRefusedError
	if !errors.As(err, &ref) {
		t.Fatalf("Publish error = %v, want a refusal on %s", err, check)
	}
	if ref.Check != check {
		t.Fatalf("check = %q, want %q: %v", ref.Check, check, err)
	}
	if after := pubSnap(t, root); after != before {
		t.Fatalf("a refusal changed the repository:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	return ref
}

func TestPublishSuccess(t *testing.T) {
	ctx := context.Background()
	root, remote := pubRepo(t, true)
	p := pubPlan(t, root)
	pubWrite(t, p, "tickets/T1.json", strings.Replace(pubTicket, "TITLE", "first", 1))
	// Working copies that must never be published.
	if _, err := ExportPlan(ctx, p, ""); err != nil {
		t.Fatal(err)
	}
	db, err := Open(p.DB)
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	db.Close()
	pubWrite(t, p, "settings.local.json", "{}\n")
	before := pgit(t, root, "rev-parse", "HEAD")

	rep, err := Publish(ctx, root, p, PublishOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if rep.NothingToPublish || rep.Remote != "origin" || rep.Ref != "refs/heads/main" || rep.SetUpstream || rep.Files != 2 {
		t.Fatalf("report = %+v", rep)
	}
	if got := pgit(t, root, "rev-list", "--count", before+"..HEAD"); got != "1" {
		t.Errorf("commits made = %s, want 1", got)
	}
	if msg := pgit(t, root, "log", "-1", "--format=%B"); msg != "plan: publish 12-2026/demo" {
		t.Errorf("message = %q", msg)
	}
	if rep.Commit != pgit(t, root, "rev-parse", "HEAD") {
		t.Errorf("report commit %s is not HEAD", rep.Commit)
	}
	for _, path := range strings.Fields(pgit(t, root, "show", "--name-only", "--format=", "HEAD")) {
		if !strings.HasPrefix(path, ".plans/12-2026/demo/") {
			t.Errorf("commit holds %s outside the plan directory", path)
		}
	}
	if tracked := pgit(t, root, "ls-files"); strings.Contains(tracked, ".sqlite") || strings.Contains(tracked, "settings.local.json") {
		t.Errorf("tracked files hold a working copy:\n%s", tracked)
	}
	if got, want := pgit(t, remote, "rev-parse", "refs/heads/main"), pgit(t, root, "rev-parse", "HEAD"); got != want {
		t.Errorf("remote main = %s, want %s", got, want)
	}
	if st := pgit(t, root, "status", "--porcelain"); st != "" {
		t.Errorf("status after publish:\n%s", st)
	}

	again, err := Publish(ctx, root, p, PublishOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !again.NothingToPublish || again.Commit != "" {
		t.Errorf("second report = %+v, want nothing to publish", again)
	}
	if pgit(t, root, "rev-parse", "HEAD") != rep.Commit {
		t.Error("the second run made a commit")
	}
}

func TestPublishCustomMessage(t *testing.T) {
	root, _ := pubRepo(t, true)
	p := pubPlan(t, root)
	if _, err := Publish(context.Background(), root, p, PublishOptions{Message: "plan: demo"}); err != nil {
		t.Fatal(err)
	}
	if msg := pgit(t, root, "log", "-1", "--format=%B"); msg != "plan: demo" {
		t.Errorf("message = %q", msg)
	}
}

func TestPublishNoUpstreamPushesToOrigin(t *testing.T) {
	root, remote := pubRepo(t, true)
	pgit(t, root, "branch", "--unset-upstream")
	p := pubPlan(t, root)
	rep, err := Publish(context.Background(), root, p, PublishOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !rep.SetUpstream || rep.Remote != "origin" || rep.Ref != "refs/heads/main" {
		t.Fatalf("report = %+v", rep)
	}
	if got := pgit(t, root, "config", "--get", "branch.main.remote"); got != "origin" {
		t.Errorf("branch.main.remote = %q", got)
	}
	if got, want := pgit(t, remote, "rev-parse", "refs/heads/main"), pgit(t, root, "rev-parse", "HEAD"); got != want {
		t.Errorf("remote main = %s, want %s", got, want)
	}
}

func TestPublishNoRemoteRefused(t *testing.T) {
	root, _ := pubRepo(t, false)
	p := pubPlan(t, root)
	ref := pubRefused(t, root, p, PublishOptions{}, "branch")
	if !strings.Contains(ref.Fix, "git remote add origin") {
		t.Errorf("fix = %q", ref.Fix)
	}
}

func TestPublishDetachedHeadRefused(t *testing.T) {
	root, _ := pubRepo(t, true)
	p := pubPlan(t, root)
	pgit(t, root, "checkout", "-q", "--detach")
	pubRefused(t, root, p, PublishOptions{}, "branch")
}

func TestPublishMergeInProgressRefused(t *testing.T) {
	root, _ := pubRepo(t, true)
	p := pubPlan(t, root)
	head := pgit(t, root, "rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(root, ".git", "MERGE_HEAD"), []byte(head+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pubRefused(t, root, p, PublishOptions{}, "branch")
}

func TestPublishSQLitePlanRefused(t *testing.T) {
	root, _ := pubRepo(t, true)
	p := pubPlan(t, root)
	p.Format = FormatSQLite
	pubRefused(t, root, p, PublishOptions{}, "plan")
}

func TestPublishDirtyOutsideRefused(t *testing.T) {
	root, _ := pubRepo(t, true)
	p := pubPlan(t, root)
	if err := os.WriteFile(filepath.Join(root, "stray.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ref := pubRefused(t, root, p, PublishOptions{}, "clean tree")
	if len(ref.Problems) != 1 || ref.Problems[0] != "stray.txt" {
		t.Errorf("problems = %v", ref.Problems)
	}
}

func TestPublishSchemaRefused(t *testing.T) {
	t.Run("broken JSON", func(t *testing.T) {
		root, _ := pubRepo(t, true)
		p := pubPlan(t, root)
		pubWrite(t, p, "tickets/T1.json", "{not json")
		ref := pubRefused(t, root, p, PublishOptions{}, "schema")
		if !strings.Contains(strings.Join(ref.Problems, "\n"), "T1.json") {
			t.Errorf("problems = %v", ref.Problems)
		}
	})
	t.Run("dangling reference", func(t *testing.T) {
		root, _ := pubRepo(t, true)
		p := pubPlan(t, root)
		pubWrite(t, p, "blocks/T1--T2.json", "{\"blocker\": \"T1\", \"blocked\": \"T2\"}\n")
		pubRefused(t, root, p, PublishOptions{}, "schema")
	})
}

func TestPublishForeignKeysRefused(t *testing.T) {
	ctx := context.Background()
	root, _ := pubRepo(t, true)
	p := pubPlan(t, root)
	db, err := Open(p.DB)
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(ctx, "INSERT INTO blocks (blocker, blocked) VALUES ('X1', 'X2')"); err != nil {
		t.Fatal(err)
	}
	conn.Close()
	db.Close()
	ref := pubRefused(t, root, p, PublishOptions{}, "foreign keys")
	if !strings.Contains(ref.Fix, p.DB) {
		t.Errorf("fix = %q", ref.Fix)
	}
}

func TestPublishTrackedSQLiteRefused(t *testing.T) {
	ctx := context.Background()
	root, _ := pubRepo(t, true)
	p := pubPlan(t, root)
	db, err := Open(p.DB)
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	db.Close()
	pgit(t, root, "add", "-f", "--", p.DB)
	pgit(t, root, "commit", "-q", "-m", "oops")
	ref := pubRefused(t, root, p, PublishOptions{}, "files")
	if !strings.Contains(strings.Join(ref.Problems, "\n"), "plan.sqlite") {
		t.Errorf("problems = %v", ref.Problems)
	}
}

func TestPublishSecretsRefused(t *testing.T) {
	root, _ := pubRepo(t, true)
	p := pubPlan(t, root)
	token := "agi_" + "Zq9x" + strings.Repeat("k7", 8)
	opt := PublishOptions{Tokens: func() ([]string, error) { return []string{token}, nil }}
	body := strings.Replace(pubTicket, "TITLE", token, 1)
	pubWrite(t, p, "tickets/T1.json", strings.Replace(pubTicket, "TITLE", "clean", 1))
	// A clean version is staged; the working tree then differs from it.
	pgit(t, root, "add", "--", p.Dir)
	pubWrite(t, p, "tickets/T1.json", body)
	ref := pubRefused(t, root, p, opt, "secrets")
	msg := ref.Error()
	if !strings.Contains(msg, ".plans/12-2026/demo/tickets/T1.json:3: a stored agi credential") {
		t.Errorf("message = %q", msg)
	}
	if strings.Contains(msg, token) {
		t.Error("the refusal holds the token")
	}
}

func TestPublishTokensError(t *testing.T) {
	root, _ := pubRepo(t, true)
	p := pubPlan(t, root)
	before := pubSnap(t, root)
	_, err := Publish(context.Background(), root, p, PublishOptions{Tokens: func() ([]string, error) { return nil, errors.New("locked") }})
	if err == nil || !strings.Contains(err.Error(), "cannot read the stored agi credentials") {
		t.Fatalf("error = %v", err)
	}
	if pubSnap(t, root) != before {
		t.Error("the repository changed")
	}
}

// failPush is ExecGit with a push that fails and echoes a token and URL userinfo.
type failPush struct{ leak string }

func (f failPush) Git(ctx context.Context, dir string, env []string, stdin []byte, args ...string) ([]byte, error) {
	if len(args) > 0 && args[0] == "push" {
		return nil, errors.New("git push: remote said no for https://user:pw@example.com/x with " + f.leak)
	}
	return ExecGit{}.Git(ctx, dir, env, stdin, args...)
}

func TestPublishPushFailureKeepsCommit(t *testing.T) {
	token := "agi_" + "Zq9x" + strings.Repeat("k7", 8)
	opt := PublishOptions{
		Git:    failPush{leak: token},
		Tokens: func() ([]string, error) { return []string{token}, nil },
	}
	root, _ := pubRepo(t, true)
	p := pubPlan(t, root)
	before := pgit(t, root, "rev-parse", "HEAD")
	_, err := Publish(context.Background(), root, p, opt)
	var pe *PushError
	if !errors.As(err, &pe) {
		t.Fatalf("error = %v, want a PushError", err)
	}
	head := pgit(t, root, "rev-parse", "HEAD")
	if head == before || pe.Commit != head {
		t.Errorf("commit = %s, HEAD = %s, before = %s", pe.Commit, head, before)
	}
	msg := err.Error()
	if !strings.Contains(msg, "retry with plain git: git push origin HEAD:refs/heads/main") {
		t.Errorf("message = %q", msg)
	}
	if strings.Contains(msg, token) || strings.Contains(msg, "user:pw") {
		t.Errorf("message leaks a secret: %q", msg)
	}
	if st := pgit(t, root, "status", "--porcelain"); st != "" {
		t.Errorf("status:\n%s", st)
	}
}

func TestPublishRejectedByRemote(t *testing.T) {
	root, remote := pubRepo(t, true)
	hook := filepath.Join(remote, "hooks", "pre-receive")
	if err := os.MkdirAll(filepath.Dir(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	p := pubPlan(t, root)
	before := pgit(t, root, "rev-parse", "HEAD")
	_, err := Publish(context.Background(), root, p, PublishOptions{})
	var pe *PushError
	if !errors.As(err, &pe) {
		t.Fatalf("error = %v, want a PushError", err)
	}
	if pgit(t, root, "rev-parse", "HEAD") == before {
		t.Error("the commit was lost")
	}
	if !strings.Contains(err.Error(), "retry with plain git") {
		t.Errorf("message = %q", err)
	}
}

// pubSecrets builds one secret per pattern kind from fragments, so no token-shaped text is in the source.
func pubSecrets() map[string]string {
	return map[string]string{
		"GitHub token":                    "gh" + "p_" + strings.Repeat("a1", 18),
		"AWS access key id":               "AK" + "IA" + "ABCDEFGH12345678",
		"Slack token":                     "xo" + "xb-" + "1234567890-abcdef",
		"sk- API key (OpenAI, Anthropic)": "sk" + "-" + "proj1" + strings.Repeat("ab", 10),
		"private key block":               "-----BEGIN " + "RSA PRIVATE" + " KEY-----",
		"Bearer token":                    "Bearer " + "abcd1234" + strings.Repeat("ef", 8),
		"Authorization header value":      "\"Authorization\": \"Basic " + "dXNlcjpwYXNzd29yZDEyMw" + "\"",
	}
}

func TestScanSecretsKinds(t *testing.T) {
	t.Parallel()
	for kind, secret := range pubSecrets() {
		got := ScanSecrets("f.json", []byte("{\n  \"a\": \"x "+secret+"\"\n}\n"), nil)
		found := false
		for _, m := range got {
			if m.Kind == kind && m.Line == 2 && m.File == "f.json" {
				found = true
			}
		}
		if !found {
			t.Errorf("%s not found: %+v", kind, got)
		}
	}
}

func TestScanSecretsNegatives(t *testing.T) {
	t.Parallel()
	for _, s := range []string{
		"Bearer tokens are sent",
		"risk-assessment-for-the-whole-plan",
		"sk-learn-pipeline-refactor-for-models",
		"authorization: none of the above applies here",
	} {
		if got := ScanSecrets("f", []byte(s), nil); len(got) != 0 {
			t.Errorf("%q matched: %+v", s, got)
		}
	}
}

func TestScanSecretsJSONEscape(t *testing.T) {
	t.Parallel()
	gh := pubSecrets()["GitHub token"]
	data := []byte("{\n\"note\": \"ok\\n" + gh + "\\t" + gh + "\"\n}\n")
	got := ScanSecrets("f", data, nil)
	if len(got) != 1 || got[0].Line != 2 || got[0].Kind != "GitHub token" {
		t.Errorf("matches = %+v, want one on line 2", got)
	}
	slash := []byte("\"a\\/" + pubSecrets()["sk- API key (OpenAI, Anthropic)"] + "\"")
	if got := ScanSecrets("f", slash, nil); len(got) != 1 {
		t.Errorf("after \\/: %+v", got)
	}
}

func TestScanSecretsTokens(t *testing.T) {
	t.Parallel()
	token := "tok\"en" + strings.Repeat("q", 12)
	data := []byte("a\nb\n{\"x\": \"tok\\\"en" + strings.Repeat("q", 12) + "\", \"y\": \"" + token + "\"}\n")
	got := ScanSecrets("f", data, []string{"", token})
	if len(got) != 1 || got[0].Line != 3 || got[0].Kind != "a stored agi credential" {
		t.Errorf("matches = %+v", got)
	}
}

func TestRedact(t *testing.T) {
	t.Parallel()
	token := "agi_" + "Zq9x" + strings.Repeat("k7", 8)
	gh := pubSecrets()["GitHub token"]
	in := "fatal: unable to access 'https://user:pw@example.com/x': " + token + " " + gh + " ok"
	got := redact(in, []string{"", token})
	for _, bad := range []string{token, gh, "user:pw"} {
		if strings.Contains(got, bad) {
			t.Errorf("redact left %q in %q", bad, got)
		}
	}
	if !strings.Contains(got, "://[redacted]@example.com/x") || !strings.HasSuffix(got, " ok") {
		t.Errorf("redact = %q", got)
	}
}

func TestPublishRefusedErrorLimit(t *testing.T) {
	t.Parallel()
	var problems []string
	for i := 0; i < 23; i++ {
		problems = append(problems, "p")
	}
	msg := (&PublishRefusedError{Plan: "a/b", Check: "secrets", Problems: problems, Fix: "fix it"}).Error()
	if !strings.Contains(msg, "  - and 3 more") || strings.Count(msg, "\n  - p") != 20 || !strings.HasSuffix(msg, "\nfix it") {
		t.Errorf("message = %q", msg)
	}
}

// failGit is ExecGit with the listed git subcommands failing.
type failGit struct{ fail map[string]bool }

func (f failGit) Git(ctx context.Context, dir string, env []string, stdin []byte, args ...string) ([]byte, error) {
	if len(args) > 0 && f.fail[args[0]] {
		return nil, errors.New("git " + args[0] + ": injected failure")
	}
	return ExecGit{}.Git(ctx, dir, env, stdin, args...)
}

func TestPublishIndexSyncFailure(t *testing.T) {
	t.Run("pushed", func(t *testing.T) {
		root, remote := pubRepo(t, true)
		p := pubPlan(t, root)
		_, err := Publish(context.Background(), root, p, PublishOptions{Git: failGit{fail: map[string]bool{"reset": true}}})
		var se *IndexSyncError
		if !errors.As(err, &se) {
			t.Fatalf("error = %v, want an IndexSyncError", err)
		}
		head := pgit(t, root, "rev-parse", "HEAD")
		if !se.Pushed || se.Commit != head {
			t.Errorf("error = %+v, HEAD = %s", se, head)
		}
		if got := pgit(t, remote, "rev-parse", "refs/heads/main"); got != head {
			t.Errorf("remote main = %s, want %s", got, head)
		}
		msg := err.Error()
		for _, want := range []string{shortSHA(head), "pushed", "git reset -q -- .plans/12-2026/demo", "next git commit would undo the publish"} {
			if !strings.Contains(msg, want) {
				t.Errorf("message lacks %q: %q", want, msg)
			}
		}
		if strings.Contains(msg, "git push origin") {
			t.Errorf("message has a push retry after a push: %q", msg)
		}
	})
	t.Run("push failed too", func(t *testing.T) {
		root, _ := pubRepo(t, true)
		p := pubPlan(t, root)
		_, err := Publish(context.Background(), root, p, PublishOptions{Git: failGit{fail: map[string]bool{"reset": true, "push": true}}})
		var se *IndexSyncError
		if !errors.As(err, &se) || se.Pushed {
			t.Fatalf("error = %v, want an unpushed IndexSyncError", err)
		}
		msg := err.Error()
		for _, want := range []string{"not pushed", "git reset -q -- .plans/12-2026/demo", "git push origin HEAD:refs/heads/main"} {
			if !strings.Contains(msg, want) {
				t.Errorf("message lacks %q: %q", want, msg)
			}
		}
	})
}

func TestPublishRemoteIsAPath(t *testing.T) {
	root, remote := pubRepo(t, true)
	pgit(t, root, "config", "branch.main.remote", remote)
	pgit(t, root, "config", "branch.main.merge", "refs/heads/main")
	p := pubPlan(t, root)
	rep, err := Publish(context.Background(), root, p, PublishOptions{Target: PushUpstream})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Remote != remote || rep.SetUpstream {
		t.Fatalf("report = %+v", rep)
	}
	if got, want := pgit(t, remote, "rev-parse", "refs/heads/main"), pgit(t, root, "rev-parse", "HEAD"); got != want {
		t.Errorf("remote main = %s, want %s", got, want)
	}
}

func TestPublishRemoteURLNeverPrinted(t *testing.T) {
	// Built at runtime so no credential-bearing URL sits in the source.
	url := "https://" + "us" + "er:p" + "w@example.invalid/x.git"
	leak := "us" + "er:p" + "w"
	setRemote := func(t *testing.T, root, remote string) {
		pgit(t, root, "config", "branch.main.remote", remote)
		pgit(t, root, "config", "branch.main.merge", "refs/heads/main")
	}
	t.Run("push error", func(t *testing.T) {
		root, _ := pubRepo(t, true)
		setRemote(t, root, url)
		p := pubPlan(t, root)
		rep, err := Publish(context.Background(), root, p, PublishOptions{Target: PushUpstream, Git: failGit{fail: map[string]bool{"push": true}}})
		var pe *PushError
		if !errors.As(err, &pe) {
			t.Fatalf("error = %v, want a PushError", err)
		}
		if strings.Contains(err.Error(), leak) || !strings.Contains(err.Error(), "://[redacted]@example.invalid/x.git") {
			t.Errorf("message = %q", err)
		}
		if strings.Contains(rep.RemoteDisplay, leak) || rep.Remote != url {
			t.Errorf("report = %+v", rep)
		}
	})
	t.Run("index sync", func(t *testing.T) {
		root, _ := pubRepo(t, true)
		setRemote(t, root, url)
		p := pubPlan(t, root)
		_, err := Publish(context.Background(), root, p, PublishOptions{Target: PushUpstream, Git: failGit{fail: map[string]bool{"reset": true, "push": true}}})
		if err == nil || strings.Contains(err.Error(), leak) || !strings.Contains(err.Error(), "://[redacted]@example.invalid/x.git") {
			t.Errorf("error = %v", err)
		}
	})
	t.Run("missing remote name", func(t *testing.T) {
		root, _ := pubRepo(t, true)
		setRemote(t, root, "gone")
		p := pubPlan(t, root)
		ref := pubRefused(t, root, p, PublishOptions{}, "branch")
		if !strings.Contains(strings.Join(ref.Problems, "\n"), "gone") {
			t.Errorf("problems = %v", ref.Problems)
		}
	})
}

func TestRemoteIsURLOrPath(t *testing.T) {
	t.Parallel()
	cases := []struct {
		remote string
		want   bool
	}{
		{".", true},
		{"origin", false},
		{"team/origin", false},
		{"", false},
		{"https://example.com/org/repo.git", true},
		{"ssh://git@example.com/repo", true},
		{"/srv/git/repo.git", true},
		{"./repo.git", true},
		{"../repo.git", true},
		{"~/repo.git", true},
		{"host:path", true},
		{"git@host:org/repo", true},
		{"team/origin:x", false},
		{"C:/repo.git", true},
	}
	for _, tc := range cases {
		if got := remoteIsURLOrPath(tc.remote); got != tc.want {
			t.Errorf("remoteIsURLOrPath(%q) = %v, want %v", tc.remote, got, tc.want)
		}
	}
}

func TestPublishSlashedRemoteNameRefused(t *testing.T) {
	root, _ := pubRepo(t, true)
	pgit(t, root, "config", "branch.main.remote", "team/origin")
	pgit(t, root, "config", "branch.main.merge", "refs/heads/main")
	p := pubPlan(t, root)
	ref := pubRefused(t, root, p, PublishOptions{}, "branch")
	if !strings.Contains(strings.Join(ref.Problems, "\n"), "team/origin") {
		t.Errorf("problems = %v", ref.Problems)
	}
}

func TestPublishSetUpstreamRetryHint(t *testing.T) {
	const hint = "git push --set-upstream origin HEAD:refs/heads/main"
	t.Run("push failed", func(t *testing.T) {
		root, _ := pubRepo(t, true)
		pgit(t, root, "branch", "--unset-upstream")
		p := pubPlan(t, root)
		_, err := Publish(context.Background(), root, p, PublishOptions{Git: failGit{fail: map[string]bool{"push": true}}})
		var pe *PushError
		if !errors.As(err, &pe) || !pe.SetUpstream {
			t.Fatalf("error = %v, want a PushError with SetUpstream", err)
		}
		if !strings.Contains(err.Error(), "retry with plain git: "+hint) {
			t.Errorf("message = %q", err)
		}
	})
	t.Run("index sync and push failed", func(t *testing.T) {
		root, _ := pubRepo(t, true)
		pgit(t, root, "branch", "--unset-upstream")
		p := pubPlan(t, root)
		_, err := Publish(context.Background(), root, p, PublishOptions{Git: failGit{fail: map[string]bool{"reset": true, "push": true}}})
		var se *IndexSyncError
		if !errors.As(err, &se) || se.Pushed || !se.SetUpstream {
			t.Fatalf("error = %v, want an unpushed IndexSyncError with SetUpstream", err)
		}
		if !strings.Contains(err.Error(), "then retry the push with plain git: "+hint) {
			t.Errorf("message = %q", err)
		}
	})
}

func TestPublishUnbornHookRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell hook")
	}
	root, remote := pubUnborn(t)
	p := pubPlan(t, root)
	pubWrite(t, p, "tickets/T1.json", strings.Replace(pubTicket, "TITLE", "first", 1))
	hook := "#!/bin/sh\nprintf ' ' >> .plans/12-2026/demo/tickets/T1.json\ngit add .plans/12-2026/demo/tickets/T1.json\n"
	if err := os.WriteFile(filepath.Join(root, ".git", "hooks", "pre-commit"), []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	indexBefore := pgit(t, root, "ls-files", "-s")
	statusBefore := pgit(t, root, "status", "--porcelain", "--untracked-files=all")
	_, err := Publish(context.Background(), root, p, PublishOptions{})
	var ref *PublishRefusedError
	if !errors.As(err, &ref) || ref.Check != "hooks" {
		t.Fatalf("Publish error = %v, want a refusal on hooks", err)
	}
	if got := pgit(t, root, "ls-files", "-s"); got != indexBefore {
		t.Errorf("index changed: %q, want %q", got, indexBefore)
	}
	if got := pgit(t, root, "status", "--porcelain", "--untracked-files=all"); got != statusBefore {
		t.Errorf("status changed: %q, want %q", got, statusBefore)
	}
	if osexec.Command("git", "-C", root, "rev-parse", "-q", "--verify", "HEAD").Run() == nil {
		t.Error("HEAD exists after the refusal, want the branch unborn again")
	}
	if osexec.Command("git", "-C", remote, "rev-parse", "-q", "--verify", "refs/heads/main").Run() == nil {
		t.Error("the remote has a main ref, want none")
	}
}

func TestPublishHookChangingFilesRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell hook")
	}
	root, remote := pubRepo(t, true)
	p := pubPlan(t, root)
	pubWrite(t, p, "tickets/T1.json", strings.Replace(pubTicket, "TITLE", "first", 1))
	hook := "#!/bin/sh\nprintf ' ' >> .plans/12-2026/demo/tickets/T1.json\ngit add .plans/12-2026/demo/tickets/T1.json\n"
	if err := os.WriteFile(filepath.Join(root, ".git", "hooks", "pre-commit"), []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}
	remoteBefore := pgit(t, remote, "rev-parse", "refs/heads/main")
	ref := pubRefused(t, root, p, PublishOptions{}, "hooks")
	if !strings.Contains(strings.Join(ref.Problems, "\n"), "a git hook changed the files after the checks ran") ||
		!strings.Contains(ref.Fix, "commit the plan with plain git") {
		t.Errorf("refusal = %+v", ref)
	}
	if got := pgit(t, remote, "rev-parse", "refs/heads/main"); got != remoteBefore {
		t.Errorf("remote main moved to %s", got)
	}
}

// pubFirstRun is a repository on main whose only commit holds another file, with a bare origin
// pushed with -u. The plans directory does not exist yet, so a new plan leaves .plans/.gitignore untracked.
func pubFirstRun(t *testing.T) (root, remote string) {
	t.Helper()
	pubEnv(t)
	root = t.TempDir()
	pgit(t, root, "init", "-q", "-b", "main")
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pgit(t, root, "add", "-A")
	pgit(t, root, "commit", "-q", "-m", "init")
	remote = t.TempDir()
	pgit(t, remote, "init", "-q", "--bare", "-b", "main")
	pgit(t, root, "remote", "add", "origin", remote)
	pgit(t, root, "push", "-q", "-u", "origin", "main")
	return root, remote
}

func TestPublishFirstRunCommitsGitignore(t *testing.T) {
	root, remote := pubFirstRun(t)
	p := pubPlan(t, root)
	pubWrite(t, p, "tickets/T1.json", strings.Replace(pubTicket, "TITLE", "first", 1))
	if st := pgit(t, root, "status", "--porcelain", "--untracked-files=all"); !strings.Contains(st, ".plans/.gitignore") {
		t.Fatalf("setup: .plans/.gitignore is not untracked:\n%s", st)
	}
	before := pgit(t, root, "rev-parse", "HEAD")
	if _, err := Publish(context.Background(), root, p, PublishOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := pgit(t, root, "rev-parse", "HEAD~1"); got != before {
		t.Errorf("HEAD~1 = %s, want the previous head %s", got, before)
	}
	files := strings.Fields(pgit(t, root, "show", "--name-only", "--format=", "HEAD"))
	hasGitignore, hasPlan := false, false
	for _, f := range files {
		switch {
		case f == ".plans/.gitignore":
			hasGitignore = true
		case strings.HasPrefix(f, ".plans/12-2026/demo/"):
			hasPlan = true
		default:
			t.Errorf("commit holds %s", f)
		}
		if strings.Contains(f, ".sqlite") {
			t.Errorf("commit holds %s", f)
		}
	}
	if !hasGitignore || !hasPlan {
		t.Errorf("commit files = %v, want the plan files and .plans/.gitignore", files)
	}
	if st := pgit(t, root, "status", "--porcelain"); st != "" {
		t.Errorf("status after publish:\n%s", st)
	}
	if got, want := pgit(t, remote, "rev-parse", "refs/heads/main"), pgit(t, root, "rev-parse", "HEAD"); got != want {
		t.Errorf("remote main = %s, want %s", got, want)
	}
}

func pubHeadFiles(t *testing.T, root string) []string {
	t.Helper()
	return strings.Fields(pgit(t, root, "show", "--name-only", "--format=", "HEAD"))
}

func pubHas(list []string, want string) bool {
	for _, f := range list {
		if f == want {
			return true
		}
	}
	return false
}

func TestPublishTrackedGitignoreNotReadded(t *testing.T) {
	root, _ := pubRepo(t, true)
	p := pubPlan(t, root)
	if _, err := Publish(context.Background(), root, p, PublishOptions{}); err != nil {
		t.Fatal(err)
	}
	if files := pubHeadFiles(t, root); pubHas(files, ".plans/.gitignore") || len(files) == 0 {
		t.Errorf("commit files = %v", files)
	}
}

func TestPublishModifiedGitignoreIncluded(t *testing.T) {
	root, _ := pubRepo(t, true)
	p := pubPlan(t, root)
	gi := filepath.Join(root, ".plans", ".gitignore")
	f, err := os.OpenFile(gi, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("extra-entry\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if _, err := Publish(context.Background(), root, p, PublishOptions{}); err != nil {
		t.Fatal(err)
	}
	if !pubHas(pubHeadFiles(t, root), ".plans/.gitignore") {
		t.Errorf("commit files = %v", pubHeadFiles(t, root))
	}
	want, err := os.ReadFile(gi)
	if err != nil {
		t.Fatal(err)
	}
	if got := pgit(t, root, "show", "HEAD:.plans/.gitignore"); got != strings.TrimSpace(string(want)) {
		t.Error("the committed .plans/.gitignore differs from the working file")
	}
	if st := pgit(t, root, "status", "--porcelain"); st != "" {
		t.Errorf("status after publish:\n%s", st)
	}
}

func TestPublishSymlinkGitignoreRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on windows")
	}
	root, _ := pubRepo(t, true)
	p := pubPlan(t, root)
	gi := filepath.Join(root, ".plans", ".gitignore")
	if err := os.Remove(gi); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "README-target"), gi); err != nil {
		t.Skip("cannot create a symlink")
	}
	ref := pubRefused(t, root, p, PublishOptions{}, "clean tree")
	if !strings.Contains(ref.Error(), "not a regular file") {
		t.Errorf("message = %q", ref.Error())
	}
}

func TestPublishOtherUntrackedStillRefusedWithGitignore(t *testing.T) {
	root, _ := pubRepo(t, true)
	p := pubPlan(t, root)
	gi := filepath.Join(root, ".plans", ".gitignore")
	f, err := os.OpenFile(gi, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("extra-entry\n")
	f.Close()
	if err := os.WriteFile(filepath.Join(root, "scratch.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ref := pubRefused(t, root, p, PublishOptions{}, "clean tree")
	if len(ref.Problems) != 1 || ref.Problems[0] != "scratch.txt" {
		t.Errorf("problems = %v", ref.Problems)
	}
}

func TestPublishSecretInGitignoreRefused(t *testing.T) {
	root, _ := pubRepo(t, true)
	p := pubPlan(t, root)
	secret := pubSecrets()["GitHub token"]
	gi := filepath.Join(root, ".plans", ".gitignore")
	f, err := os.OpenFile(gi, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("# " + secret + "\n")
	f.Close()
	ref := pubRefused(t, root, p, PublishOptions{}, "secrets")
	if !strings.Contains(ref.Error(), ".plans/.gitignore") {
		t.Errorf("message does not name .plans/.gitignore: %q", ref.Error())
	}
	if strings.Contains(ref.Error(), secret) {
		t.Error("the refusal holds the secret")
	}
}

// pubFork is pubRepo with a second bare remote "fork" that main was pushed to and now tracks.
func pubFork(t *testing.T) (root, origin, fork string) {
	t.Helper()
	root, origin = pubRepo(t, true)
	fork = t.TempDir()
	pgit(t, fork, "init", "-q", "--bare", "-b", "main")
	pgit(t, root, "remote", "add", "fork", fork)
	pgit(t, root, "push", "-q", "fork", "main")
	pgit(t, root, "branch", "-q", "-u", "fork/main")
	return root, origin, fork
}

func pubRev(t *testing.T, dir string) string {
	t.Helper()
	return pgit(t, dir, "rev-parse", "refs/heads/main")
}

func pubNoAsk(t *testing.T) func(PushQuestion) (PushTarget, error) {
	return func(PushQuestion) (PushTarget, error) {
		t.Fatal("Ask was called")
		return PushCancel, nil
	}
}

func TestPublishNoUpstreamTargetEmptyNeverAsks(t *testing.T) {
	root, origin := pubRepo(t, true)
	pgit(t, root, "branch", "--unset-upstream")
	p := pubPlan(t, root)
	rep, err := Publish(context.Background(), root, p, PublishOptions{Target: PushAsk, Ask: pubNoAsk(t)})
	if err != nil {
		t.Fatal(err)
	}
	if !rep.SetUpstream || rep.Asked || rep.Remote != "origin" {
		t.Fatalf("report = %+v", rep)
	}
	if got := pgit(t, root, "config", "--get", "branch.main.remote"); got != "origin" {
		t.Errorf("branch.main.remote = %q", got)
	}
	if got, want := pubRev(t, origin), pgit(t, root, "rev-parse", "HEAD"); got != want {
		t.Errorf("origin main = %s, want %s", got, want)
	}
}

func TestPublishForkUpstreamAsk(t *testing.T) {
	ask := func(answer PushTarget, got *PushQuestion) func(PushQuestion) (PushTarget, error) {
		return func(q PushQuestion) (PushTarget, error) {
			*got = q
			return answer, nil
		}
	}
	check := func(t *testing.T, q PushQuestion, origin string) {
		t.Helper()
		if q.Upstream != "fork/main" || q.Branch != "main" || q.OriginURL != origin {
			t.Errorf("question = %+v", q)
		}
	}
	t.Run("upstream", func(t *testing.T) {
		root, origin, fork := pubFork(t)
		originBefore := pubRev(t, origin)
		p := pubPlan(t, root)
		var q PushQuestion
		rep, err := Publish(context.Background(), root, p, PublishOptions{Ask: ask(PushUpstream, &q)})
		if err != nil {
			t.Fatal(err)
		}
		check(t, q, origin)
		if !rep.Asked || rep.Cancelled || rep.Remote != "fork" {
			t.Errorf("report = %+v", rep)
		}
		if got, want := pubRev(t, fork), pgit(t, root, "rev-parse", "HEAD"); got != want {
			t.Errorf("fork main = %s, want %s", got, want)
		}
		if pubRev(t, origin) != originBefore {
			t.Error("origin main moved")
		}
	})
	t.Run("origin", func(t *testing.T) {
		root, origin, fork := pubFork(t)
		forkBefore := pubRev(t, fork)
		p := pubPlan(t, root)
		var q PushQuestion
		rep, err := Publish(context.Background(), root, p, PublishOptions{Ask: ask(PushOrigin, &q)})
		if err != nil {
			t.Fatal(err)
		}
		check(t, q, origin)
		if !rep.Asked || rep.SetUpstream || rep.Remote != "origin" {
			t.Errorf("report = %+v", rep)
		}
		if got, want := pubRev(t, origin), pgit(t, root, "rev-parse", "HEAD"); got != want {
			t.Errorf("origin main = %s, want %s", got, want)
		}
		if pubRev(t, fork) != forkBefore {
			t.Error("fork main moved")
		}
		if got := pgit(t, root, "config", "--get", "branch.main.remote"); got != "fork" {
			t.Errorf("branch.main.remote = %q, want fork", got)
		}
	})
	t.Run("cancel", func(t *testing.T) {
		root, origin, fork := pubFork(t)
		originBefore, forkBefore := pubRev(t, origin), pubRev(t, fork)
		p := pubPlan(t, root)
		snap := pubSnap(t, root)
		var q PushQuestion
		rep, err := Publish(context.Background(), root, p, PublishOptions{Ask: ask(PushCancel, &q)})
		if err != nil {
			t.Fatal(err)
		}
		check(t, q, origin)
		if !rep.Asked || !rep.Cancelled || rep.Commit != "" {
			t.Errorf("report = %+v", rep)
		}
		if pubSnap(t, root) != snap {
			t.Error("a cancel changed the repository")
		}
		if pubRev(t, origin) != originBefore || pubRev(t, fork) != forkBefore {
			t.Error("a remote moved")
		}
	})
}

func TestPublishUpstreamEqualToOriginNeverAsks(t *testing.T) {
	root, origin := pubRepo(t, true)
	p := pubPlan(t, root)
	rep, err := Publish(context.Background(), root, p, PublishOptions{Ask: pubNoAsk(t)})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Asked || rep.Remote != "origin" {
		t.Errorf("report = %+v", rep)
	}
	if got, want := pubRev(t, origin), pgit(t, root, "rev-parse", "HEAD"); got != want {
		t.Errorf("origin main = %s, want %s", got, want)
	}
}

func TestPublishDifferingUpstreamWithoutAskRefused(t *testing.T) {
	root, _, _ := pubFork(t)
	p := pubPlan(t, root)
	ref := pubRefused(t, root, p, PublishOptions{}, "push target")
	if msg := ref.Error(); !strings.Contains(msg, "--to upstream") || !strings.Contains(msg, "--to origin") {
		t.Errorf("message = %q", msg)
	}
}

func TestPublishTargetSkipsTheQuestion(t *testing.T) {
	root, origin, fork := pubFork(t)
	forkBefore := pubRev(t, fork)
	p := pubPlan(t, root)
	rep, err := Publish(context.Background(), root, p, PublishOptions{Target: PushOrigin, Ask: pubNoAsk(t)})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Asked || rep.Remote != "origin" {
		t.Errorf("report = %+v", rep)
	}
	if got, want := pubRev(t, origin), pgit(t, root, "rev-parse", "HEAD"); got != want {
		t.Errorf("origin main = %s, want %s", got, want)
	}
	if pubRev(t, fork) != forkBefore {
		t.Error("fork main moved")
	}
}

func TestPublishTargetUpstreamWithoutUpstreamRefused(t *testing.T) {
	root, _ := pubRepo(t, true)
	pgit(t, root, "branch", "--unset-upstream")
	p := pubPlan(t, root)
	pubRefused(t, root, p, PublishOptions{Target: PushUpstream}, "push target")
}

func TestPublishQuestionRedactsOriginURL(t *testing.T) {
	root, _, _ := pubFork(t)
	// Built at runtime so no credential-bearing URL sits in the source.
	secret := "pw" + "-" + "fixture" + strings.Repeat("7", 6)
	pgit(t, root, "remote", "set-url", "origin", "https://user:"+secret+"@example.invalid/x.git")
	p := pubPlan(t, root)
	var q PushQuestion
	rep, err := Publish(context.Background(), root, p, PublishOptions{
		Ask: func(got PushQuestion) (PushTarget, error) { q = got; return PushCancel, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Cancelled {
		t.Fatalf("report = %+v", rep)
	}
	if !strings.Contains(q.OriginURL, "[redacted]") || strings.Contains(q.OriginURL, secret) {
		t.Errorf("origin url redacted = %v, holds secret = %v", strings.Contains(q.OriginURL, "[redacted]"), strings.Contains(q.OriginURL, secret))
	}
}

// pubUnborn makes a repository with no commit on main and a bare origin, and returns both.
func pubUnborn(t *testing.T) (root, remote string) {
	t.Helper()
	pubEnv(t)
	root = t.TempDir()
	pgit(t, root, "init", "-q", "-b", "main")
	remote = t.TempDir()
	pgit(t, remote, "init", "-q", "--bare", "-b", "main")
	pgit(t, root, "remote", "add", "origin", remote)
	// The plans directory's .gitignore stays out of the way of the clean tree check.
	if err := os.WriteFile(filepath.Join(root, ".git", "info", "exclude"), []byte(".plans/.gitignore\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, remote
}

func TestPublishUnbornBranch(t *testing.T) {
	root, remote := pubUnborn(t)
	p := pubPlan(t, root)
	rep, err := Publish(context.Background(), root, p, PublishOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if rep.NothingToPublish || !rep.SetUpstream || rep.Remote != "origin" || rep.Ref != "refs/heads/main" {
		t.Fatalf("report = %+v", rep)
	}
	if n := pgit(t, root, "rev-list", "--count", "HEAD"); n != "1" {
		t.Errorf("commits = %s, want the root commit only", n)
	}
	for _, path := range strings.Fields(pgit(t, root, "show", "--name-only", "--format=", "HEAD")) {
		if !strings.HasPrefix(path, ".plans/12-2026/demo/") {
			t.Errorf("root commit holds %s outside the plan directory", path)
		}
	}
	if got := pgit(t, remote, "rev-parse", "refs/heads/main"); got != rep.Commit {
		t.Errorf("remote main = %s, want %s", got, rep.Commit)
	}
	if got := pgit(t, root, "config", "--get", "branch.main.remote"); got != "origin" {
		t.Errorf("branch.main.remote = %q", got)
	}
}

func TestPublishLinkedWorktree(t *testing.T) {
	root, remote := pubRepo(t, true)
	wt := filepath.Join(t.TempDir(), "wt")
	pgit(t, root, "worktree", "add", "-q", "-b", "feat", wt)
	mainPlan := pubPlan(t, root)
	pubWrite(t, mainPlan, "notes/main.txt", "main only\n")
	p := pubPlan(t, wt)
	pubWrite(t, p, "notes/wt.txt", "worktree only\n")
	rep, err := Publish(context.Background(), wt, p, PublishOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if rep.NothingToPublish || !rep.SetUpstream || rep.Ref != "refs/heads/feat" {
		t.Fatalf("report = %+v", rep)
	}
	files := strings.Fields(pgit(t, wt, "show", "--name-only", "--format=", "HEAD"))
	if len(files) == 0 {
		t.Fatal("empty commit")
	}
	for _, path := range files {
		if !strings.HasPrefix(path, ".plans/12-2026/demo/") || strings.Contains(path, "main.txt") {
			t.Errorf("commit holds %s", path)
		}
	}
	if got := pgit(t, remote, "rev-parse", "refs/heads/feat"); got != rep.Commit {
		t.Errorf("remote feat = %s, want %s", got, rep.Commit)
	}
}

func TestPublishRenames(t *testing.T) {
	t.Run("inside the plan directory", func(t *testing.T) {
		root, _ := pubRepo(t, true)
		p := pubPlan(t, root)
		pubWrite(t, p, "notes/a.txt", "a\n")
		pgit(t, root, "add", "--", p.Dir)
		pgit(t, root, "commit", "-q", "-m", "plan")
		pgit(t, root, "mv", ".plans/12-2026/demo/notes/a.txt", ".plans/12-2026/demo/notes/b.txt")
		rep, err := Publish(context.Background(), root, p, PublishOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if rep.NothingToPublish || rep.Files != 2 {
			t.Errorf("report = %+v", rep)
		}
	})
	t.Run("from outside into the plan directory", func(t *testing.T) {
		root, _ := pubRepo(t, true)
		p := pubPlan(t, root)
		if err := os.WriteFile(filepath.Join(root, "stray.txt"), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		pgit(t, root, "add", "stray.txt")
		pgit(t, root, "commit", "-q", "-m", "stray")
		if err := os.MkdirAll(filepath.Join(p.Dir, "notes"), 0o755); err != nil {
			t.Fatal(err)
		}
		pgit(t, root, "mv", "stray.txt", ".plans/12-2026/demo/notes/stray.txt")
		ref := pubRefused(t, root, p, PublishOptions{}, "clean tree")
		if len(ref.Problems) != 1 || ref.Problems[0] != "stray.txt" {
			t.Errorf("problems = %v", ref.Problems)
		}
	})
}

func TestPublishDeletedGitignoreRefused(t *testing.T) {
	check := func(t *testing.T, root string, p Plan) {
		t.Helper()
		ref := pubRefused(t, root, p, PublishOptions{}, "clean tree")
		for _, want := range []string{"is deleted", "git checkout HEAD --"} {
			if !strings.Contains(ref.Error(), want) {
				t.Errorf("message lacks %q: %q", want, ref.Error())
			}
		}
	}
	t.Run("unstaged", func(t *testing.T) {
		root, _ := pubRepo(t, true)
		p := pubPlan(t, root)
		if err := os.Remove(filepath.Join(root, ".plans", ".gitignore")); err != nil {
			t.Fatal(err)
		}
		check(t, root, p)
	})
	t.Run("staged", func(t *testing.T) {
		root, _ := pubRepo(t, true)
		p := pubPlan(t, root)
		pgit(t, root, "rm", "-q", ".plans/.gitignore")
		check(t, root, p)
	})
}

func TestPublishGitignoreRenames(t *testing.T) {
	t.Run("to a stray file", func(t *testing.T) {
		root, _ := pubRepo(t, true)
		p := pubPlan(t, root)
		pgit(t, root, "mv", ".plans/.gitignore", "stray")
		ref := pubRefused(t, root, p, PublishOptions{}, "clean tree")
		if !pubHas(ref.Problems, "stray") {
			t.Errorf("problems = %v, want stray", ref.Problems)
		}
	})
	t.Run("into the plan directory", func(t *testing.T) {
		root, _ := pubRepo(t, true)
		p := pubPlan(t, root)
		pgit(t, root, "mv", ".plans/.gitignore", ".plans/12-2026/demo/x.gitignore")
		// The rename lists .plans/.gitignore as changed, but the file is gone from the working
		// tree, so the "clean tree" check refuses it as deleted.
		ref := pubRefused(t, root, p, PublishOptions{}, "clean tree")
		if !strings.Contains(ref.Error(), "is deleted") {
			t.Errorf("message = %q", ref.Error())
		}
	})
}

func TestPublishForkNothingToPublish(t *testing.T) {
	setup := func(t *testing.T) (string, Plan) {
		root, _, _ := pubFork(t)
		p := pubPlan(t, root)
		if _, err := Publish(context.Background(), root, p, PublishOptions{Target: PushUpstream}); err != nil {
			t.Fatal(err)
		}
		return root, p
	}
	t.Run("no Ask", func(t *testing.T) {
		root, p := setup(t)
		rep, err := Publish(context.Background(), root, p, PublishOptions{})
		if err != nil || !rep.NothingToPublish {
			t.Fatalf("report = %+v, error = %v", rep, err)
		}
	})
	t.Run("Ask never called", func(t *testing.T) {
		root, p := setup(t)
		rep, err := Publish(context.Background(), root, p, PublishOptions{Ask: pubNoAsk(t)})
		if err != nil || !rep.NothingToPublish || rep.Asked {
			t.Fatalf("report = %+v, error = %v", rep, err)
		}
	})
}

func TestPublishUpstreamWithoutOrigin(t *testing.T) {
	t.Run("pushes to the upstream", func(t *testing.T) {
		root, _, fork := pubFork(t)
		pgit(t, root, "remote", "remove", "origin")
		pgit(t, root, "branch", "-q", "-u", "fork/main")
		p := pubPlan(t, root)
		rep, err := Publish(context.Background(), root, p, PublishOptions{Ask: pubNoAsk(t)})
		if err != nil {
			t.Fatal(err)
		}
		if rep.Remote != "fork" || rep.Asked {
			t.Errorf("report = %+v", rep)
		}
		if got, want := pubRev(t, fork), pgit(t, root, "rev-parse", "HEAD"); got != want {
			t.Errorf("fork main = %s, want %s", got, want)
		}
	})
	t.Run("origin target refused", func(t *testing.T) {
		root, _, _ := pubFork(t)
		pgit(t, root, "remote", "remove", "origin")
		pgit(t, root, "branch", "-q", "-u", "fork/main")
		p := pubPlan(t, root)
		pubRefused(t, root, p, PublishOptions{Target: PushOrigin}, "push target")
	})
}

func TestPublishOriginPushFailureRetryHint(t *testing.T) {
	root, _, _ := pubFork(t)
	pgit(t, root, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "missing.git"))
	p := pubPlan(t, root)
	before := pgit(t, root, "rev-parse", "HEAD")
	_, err := Publish(context.Background(), root, p, PublishOptions{Target: PushOrigin})
	var pe *PushError
	if !errors.As(err, &pe) {
		t.Fatalf("error = %v, want a PushError", err)
	}
	msg := err.Error()
	if !strings.Contains(msg, "git push origin HEAD:refs/heads/main") || strings.Contains(msg, "--set-upstream") {
		t.Errorf("message = %q", msg)
	}
	if got := pgit(t, root, "rev-parse", "HEAD~1"); got != before {
		t.Errorf("HEAD~1 = %s, want the previous head %s", got, before)
	}
}

func TestPublishIndexSyncFirstRunNamesGitignore(t *testing.T) {
	root, _ := pubFirstRun(t)
	p := pubPlan(t, root)
	pubWrite(t, p, "tickets/T1.json", strings.Replace(pubTicket, "TITLE", "first", 1))
	_, err := Publish(context.Background(), root, p, PublishOptions{Git: failGit{fail: map[string]bool{"reset": true}}})
	var se *IndexSyncError
	if !errors.As(err, &se) {
		t.Fatalf("error = %v, want an IndexSyncError", err)
	}
	if want := "git reset -q -- .plans/12-2026/demo .plans/.gitignore"; !strings.Contains(err.Error(), want) {
		t.Errorf("message lacks %q: %q", want, err.Error())
	}
}
