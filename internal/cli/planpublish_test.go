package cli

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// usePublishTokens replaces the stored-token lookup; tests restore it when they end.
func usePublishTokens(t *testing.T, tokens func() ([]string, error)) {
	old := publishTokens
	publishTokens = func(paths.Paths) func() ([]string, error) { return tokens }
	t.Cleanup(func() { publishTokens = old })
}

// publishRepo is a new checkout on main with a bare origin, an initial commit of .plans/.gitignore
// and the plan "demo" left untracked, ready to publish. Git reads no global or system config.
func publishRepo(t *testing.T) (repo, remote string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@example.com")
	repo = newPlanEnv(t)
	t.Chdir(repo)
	remote = t.TempDir()
	gitIn(t, remote, "init", "-q", "--bare", "-b", "main")
	gitIn(t, repo, "symbolic-ref", "HEAD", "refs/heads/main")
	gitIn(t, repo, "remote", "add", "origin", remote)
	if code, _, errs := run("run", "plan", "new", "feat", "demo", "build it", "--project", repo); code != ExitOK {
		t.Fatalf("plan new: %d %q", code, errs)
	}
	gitIn(t, repo, "add", ".plans/.gitignore")
	gitIn(t, repo, "commit", "-q", "-m", "init")
	gitIn(t, repo, "push", "-q", "-u", "origin", "main")
	return repo, remote
}

// publishOut returns the output of git in dir; the test fails when git fails.
func publishOut(t *testing.T, dir string, a ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, a...)...).Output()
	if err != nil {
		t.Fatalf("git %v: %v", a, err)
	}
	return strings.TrimSpace(string(out))
}

func TestPlanPublishCommitsOnlyThePlan(t *testing.T) {
	repo, remote := publishRepo(t)
	usePublishTokens(t, func() ([]string, error) { return nil, nil })
	code, out, errs := run("run", "plan", "publish", "--project", repo)
	if code != ExitOK || errs != "" || !strings.Contains(out, "published plan") {
		t.Fatalf("code=%d out=%q err=%q", code, out, errs)
	}
	head := publishOut(t, repo, "rev-parse", "HEAD")
	if got := publishOut(t, remote, "rev-parse", "main"); got != head {
		t.Errorf("remote main %s, local HEAD %s", got, head)
	}
	if msg := publishOut(t, repo, "log", "-1", "--format=%B"); msg != "plan: publish 12-2026/demo" {
		t.Errorf("commit message %q", msg)
	}
	if st := publishOut(t, repo, "status", "--porcelain"); st != "" {
		t.Errorf("status not clean: %q", st)
	}
	code, out, errs = run("run", "plan", "publish", "--project", repo)
	if code != ExitOK || errs != "" || !strings.Contains(out, "no changes to publish") {
		t.Errorf("second run code=%d out=%q err=%q", code, out, errs)
	}
}

func TestPlanPublishRefusesAnUntrackedFileOutsidePlans(t *testing.T) {
	repo, _ := publishRepo(t)
	usePublishTokens(t, func() ([]string, error) { return nil, nil })
	if err := os.WriteFile(filepath.Join(repo, "scratch.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := publishOut(t, repo, "rev-parse", "HEAD")
	code, out, errs := run("run", "plan", "publish", "--project", repo)
	if code != ExitFailure || out != "" || !strings.Contains(errs, "clean tree") || !strings.Contains(errs, "scratch.txt") {
		t.Errorf("code=%d out=%q err=%q", code, out, errs)
	}
	if after := publishOut(t, repo, "rev-parse", "HEAD"); after != before {
		t.Errorf("HEAD moved from %s to %s", before, after)
	}
}

func TestPlanPublishRefusesAStoredTokenAndNeverPrintsIt(t *testing.T) {
	repo, _ := publishRepo(t)
	// Built at runtime so no literal token-shaped string sits in the source.
	tok := "tok" + "_" + "fixture" + "-" + "value" + "-" + "9731"
	usePublishTokens(t, func() ([]string, error) { return []string{tok}, nil })
	for _, q := range []string{
		"INSERT INTO epics (id, title, goal, done_when, position) VALUES ('E1', 't', 'g', 'd', 1)",
		"INSERT INTO tickets (id, epic_id, title, outcome, done_when, size, touches, status) VALUES ('T1', 'E1', 'First', 'leaks " + tok + "', 'd', 'P2', 'x', 'todo')",
	} {
		if code, _, errs := run("run", "query", "--project", repo, q); code != ExitOK {
			t.Fatalf("%s: %d %q", q, code, errs)
		}
	}
	record := filepath.Join(repo, ".plans", "12-2026", "demo", "tickets", "T1.json")
	if _, err := os.Stat(record); err != nil {
		t.Fatalf("ticket record: %v", err)
	}
	code, out, errs := run("run", "plan", "publish", "--project", repo)
	if code != ExitFailure || !strings.Contains(errs, "secrets") || !strings.Contains(errs, ".plans/12-2026/demo/tickets/T1.json") {
		t.Errorf("code=%d err=%q", code, errs)
	}
	if strings.Contains(errs, tok) || strings.Contains(out, tok) {
		t.Errorf("token printed: out=%q err=%q", out, errs)
	}
}

// publishFirstRun is publishRepo without committing .plans/.gitignore: the initial commit holds
// another file, so main exists to push -u, and the plans directory's .gitignore is untracked.
func publishFirstRun(t *testing.T) (repo, remote string) {
	t.Helper()
	repo, remote = publishRepo(t)
	// Rewind the initial commit and redo it without .plans/.gitignore.
	gitIn(t, repo, "branch", "--unset-upstream")
	gitIn(t, repo, "update-ref", "-d", "refs/heads/main")
	gitIn(t, remote, "update-ref", "-d", "refs/heads/main")
	gitIn(t, repo, "rm", "-q", "--cached", ".plans/.gitignore")
	if err := os.WriteFile(filepath.Join(repo, "README.md"), []byte("hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", "README.md")
	gitIn(t, repo, "commit", "-q", "-m", "init")
	gitIn(t, repo, "push", "-q", "-u", "origin", "main")
	return repo, remote
}

// publishFork is publishRepo with a second bare remote "fork" that main tracks.
func publishFork(t *testing.T) (repo, origin, fork string) {
	t.Helper()
	repo, origin = publishRepo(t)
	fork = t.TempDir()
	gitIn(t, fork, "init", "-q", "--bare", "-b", "main")
	gitIn(t, repo, "remote", "add", "fork", fork)
	gitIn(t, repo, "push", "-q", "fork", "main")
	gitIn(t, repo, "branch", "-q", "-u", "fork/main")
	usePublishTokens(t, func() ([]string, error) { return nil, nil })
	return repo, origin, fork
}

// runIn is run with stdin.
func runIn(stdin string, args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := executeWith(args, strings.NewReader(stdin), &out, &errb)
	return code, out.String(), errb.String()
}

func TestPlanPublishFirstRunCommitsTheGitignore(t *testing.T) {
	repo, remote := publishFirstRun(t)
	usePublishTokens(t, func() ([]string, error) { return nil, nil })
	before := publishOut(t, repo, "rev-parse", "HEAD")
	code, out, errs := run("run", "plan", "publish", "--project", repo)
	if code != ExitOK || errs != "" || !strings.Contains(out, "published plan") {
		t.Fatalf("code=%d out=%q err=%q", code, out, errs)
	}
	if got := publishOut(t, repo, "rev-parse", "HEAD~1"); got != before {
		t.Errorf("HEAD~1 = %s, want %s", got, before)
	}
	files := strings.Fields(publishOut(t, repo, "show", "--name-only", "--format=", "HEAD"))
	hasGitignore, hasPlan := false, false
	for _, f := range files {
		hasGitignore = hasGitignore || f == ".plans/.gitignore"
		hasPlan = hasPlan || strings.HasPrefix(f, ".plans/12-2026/demo/")
	}
	if !hasGitignore || !hasPlan {
		t.Errorf("commit files = %v", files)
	}
	if st := publishOut(t, repo, "status", "--porcelain"); st != "" {
		t.Errorf("status not clean: %q", st)
	}
	if got := publishOut(t, remote, "rev-parse", "main"); got != publishOut(t, repo, "rev-parse", "HEAD") {
		t.Errorf("remote main %s is not HEAD", got)
	}
}

func TestPlanPublishRejectsAnUnknownTarget(t *testing.T) {
	repo, _ := publishRepo(t)
	usePublishTokens(t, func() ([]string, error) { return nil, nil })
	if code, _, _ := run("run", "plan", "publish", "--project", repo, "--to", "bogus"); code != ExitUsage {
		t.Errorf("code = %d, want %d", code, ExitUsage)
	}
}

func TestPlanPublishForkWithoutATerminalOrFlagFails(t *testing.T) {
	repo, _, _ := publishFork(t)
	planSeams(t, false)
	before := publishOut(t, repo, "rev-parse", "HEAD")
	code, out, errs := run("run", "plan", "publish", "--project", repo)
	if code != ExitFailure || out != "" || !strings.Contains(errs, "push target") || !strings.Contains(errs, "--to") {
		t.Errorf("code=%d out=%q err=%q", code, out, errs)
	}
	if after := publishOut(t, repo, "rev-parse", "HEAD"); after != before {
		t.Errorf("HEAD moved from %s to %s", before, after)
	}
}

func TestPlanPublishForkWithNothingToPublishSucceedsWithoutATerminal(t *testing.T) {
	repo, _, _ := publishFork(t)
	planSeams(t, false)
	if code, _, errs := run("run", "plan", "publish", "--project", repo, "--to", "upstream"); code != ExitOK {
		t.Fatalf("first publish: code=%d err=%q", code, errs)
	}
	before := publishOut(t, repo, "rev-parse", "HEAD")
	code, out, errs := run("run", "plan", "publish", "--project", repo)
	if code != ExitOK || errs != "" || !strings.Contains(out, "no changes to publish") {
		t.Errorf("code=%d out=%q err=%q", code, out, errs)
	}
	if after := publishOut(t, repo, "rev-parse", "HEAD"); after != before {
		t.Errorf("HEAD moved from %s to %s", before, after)
	}
}

func TestPlanPublishToPicksTheRemote(t *testing.T) {
	t.Run("origin", func(t *testing.T) {
		repo, origin, fork := publishFork(t)
		planSeams(t, false)
		forkBefore := publishOut(t, fork, "rev-parse", "main")
		code, _, errs := run("run", "plan", "publish", "--project", repo, "--to", "origin")
		if code != ExitOK {
			t.Fatalf("code=%d err=%q", code, errs)
		}
		head := publishOut(t, repo, "rev-parse", "HEAD")
		if got := publishOut(t, origin, "rev-parse", "main"); got != head {
			t.Errorf("origin main %s, HEAD %s", got, head)
		}
		if got := publishOut(t, fork, "rev-parse", "main"); got != forkBefore {
			t.Error("fork main moved")
		}
	})
	t.Run("upstream", func(t *testing.T) {
		repo, _, fork := publishFork(t)
		planSeams(t, false)
		code, _, errs := run("run", "plan", "publish", "--project", repo, "--to", "upstream")
		if code != ExitOK {
			t.Fatalf("code=%d err=%q", code, errs)
		}
		if got, head := publishOut(t, fork, "rev-parse", "main"), publishOut(t, repo, "rev-parse", "HEAD"); got != head {
			t.Errorf("fork main %s, HEAD %s", got, head)
		}
	})
}

func TestPlanPublishToUpstreamWithoutOneFails(t *testing.T) {
	repo, _ := publishRepo(t)
	usePublishTokens(t, func() ([]string, error) { return nil, nil })
	planSeams(t, false)
	gitIn(t, repo, "branch", "--unset-upstream")
	before := publishOut(t, repo, "rev-parse", "HEAD")
	code, _, errs := run("run", "plan", "publish", "--project", repo, "--to", "upstream")
	if code != ExitFailure || !strings.Contains(errs, "push target") {
		t.Errorf("code=%d err=%q", code, errs)
	}
	if after := publishOut(t, repo, "rev-parse", "HEAD"); after != before {
		t.Errorf("HEAD moved from %s to %s", before, after)
	}
}

func TestPlanPublishAsksInATerminal(t *testing.T) {
	t.Run("origin", func(t *testing.T) {
		repo, origin, fork := publishFork(t)
		planSeams(t, true)
		forkBefore := publishOut(t, fork, "rev-parse", "main")
		code, out, errs := runIn("2\n", "run", "plan", "publish", "--project", repo)
		if code != ExitOK {
			t.Fatalf("code=%d out=%q err=%q", code, out, errs)
		}
		if !strings.Contains(out, "origin is the default remote") || !strings.Contains(out, "fork/main") {
			t.Errorf("out = %q", out)
		}
		if got, head := publishOut(t, origin, "rev-parse", "main"), publishOut(t, repo, "rev-parse", "HEAD"); got != head {
			t.Errorf("origin main %s, HEAD %s", got, head)
		}
		if publishOut(t, fork, "rev-parse", "main") != forkBefore {
			t.Error("fork main moved")
		}
	})
	t.Run("cancel", func(t *testing.T) {
		repo, _, _ := publishFork(t)
		planSeams(t, true)
		before := publishOut(t, repo, "rev-parse", "HEAD")
		code, out, errs := runIn("3\n", "run", "plan", "publish", "--project", repo)
		if code != ExitOK || !strings.Contains(out, "cancelled") {
			t.Errorf("code=%d out=%q err=%q", code, out, errs)
		}
		if after := publishOut(t, repo, "rev-parse", "HEAD"); after != before {
			t.Errorf("HEAD moved from %s to %s", before, after)
		}
	})
	t.Run("asks again then upstream", func(t *testing.T) {
		repo, _, fork := publishFork(t)
		planSeams(t, true)
		code, out, errs := runIn("x\n1\n", "run", "plan", "publish", "--project", repo)
		if code != ExitOK || !strings.Contains(out, "Enter 1, 2 or 3") {
			t.Fatalf("code=%d out=%q err=%q", code, out, errs)
		}
		if got, head := publishOut(t, fork, "rev-parse", "main"), publishOut(t, repo, "rev-parse", "HEAD"); got != head {
			t.Errorf("fork main %s, HEAD %s", got, head)
		}
	})
}

func TestAskPushTarget(t *testing.T) {
	q := planstore.PushQuestion{Branch: "main", OriginURL: "/o", Upstream: "fork/main"}
	for _, c := range []struct {
		in   string
		want planstore.PushTarget
	}{
		{"", planstore.PushCancel},
		{"upstream\n", planstore.PushUpstream},
		{"ORIGIN\n", planstore.PushOrigin},
		{"cancel", planstore.PushCancel},
	} {
		var out bytes.Buffer
		got, err := askPushTarget(bufio.NewReader(strings.NewReader(c.in)), &out, q)
		if err != nil || got != c.want {
			t.Errorf("input %q: got %q, %v, want %q", c.in, got, err, c.want)
		}
	}
}
