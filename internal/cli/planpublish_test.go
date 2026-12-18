package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/paths"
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
	if code, _, errs := run("plan", "new", "feat", "demo", "build it", "--project", repo); code != ExitOK {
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
	code, out, errs := run("plan", "publish", "--project", repo)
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
	code, out, errs = run("plan", "publish", "--project", repo)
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
	code, out, errs := run("plan", "publish", "--project", repo)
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
		if code, _, errs := run("query", "--project", repo, q); code != ExitOK {
			t.Fatalf("%s: %d %q", q, code, errs)
		}
	}
	record := filepath.Join(repo, ".plans", "12-2026", "demo", "tickets", "T1.json")
	if _, err := os.Stat(record); err != nil {
		t.Fatalf("ticket record: %v", err)
	}
	code, out, errs := run("plan", "publish", "--project", repo)
	if code != ExitFailure || !strings.Contains(errs, "secrets") || !strings.Contains(errs, ".plans/12-2026/demo/tickets/T1.json") {
		t.Errorf("code=%d err=%q", code, errs)
	}
	if strings.Contains(errs, tok) || strings.Contains(out, tok) {
		t.Errorf("token printed: out=%q err=%q", out, errs)
	}
}
