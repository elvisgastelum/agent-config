package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestInbox: the command shows what another machine pushed, once, and remembers it only when it could print it.
func TestInbox(t *testing.T) {
	r, a, b, on := syncMachines(t)
	claimFixture(t)
	on(r.B, b)
	t.Setenv("T3CODE_THREAD_ID", "s2")
	mustRun(t, "run", "query", "INSERT INTO decisions (id, topic, question, answer, decided_by) VALUES (5, 'pay', 'Which one?', 'The first', 'user')")
	if out, _ := mustRun(t, "run", "inbox"); out != "no updates for this session\n" {
		t.Errorf("its own decision: %q", out)
	}
	on(r.A, a)
	t.Setenv("T3CODE_THREAD_ID", "s1")
	var errs strings.Builder
	if code := executeWith([]string{"run", "inbox"}, unread{t}, closedPipe{}, &errs); code != ExitFailure {
		t.Errorf("a closed output: code %d, %q", code, errs.String())
	}
	if out, errs := mustRun(t, "run", "inbox"); !strings.HasPrefix(out, "Team inbox: 1 decision\n") || !strings.Contains(out, "- decision 5 by ben ") || errs != "" {
		t.Errorf("out = %q, err = %q", out, errs)
	}
	if out, _ := mustRun(t, "run", "inbox"); out != "no updates for this session\n" {
		t.Errorf("out = %q", out)
	}
	if code, out, errs := run("run", "inbox", "x"); code != ExitUsage || out != "" || errs == "" {
		t.Errorf("a word: code=%d out=%q err=%q", code, out, errs)
	}

	// The text does not depend on the cursor being saved.
	folder := filepath.Join(a.DataDir, "inbox")
	if err := os.RemoveAll(folder); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(folder, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, errs := mustRun(t, "run", "inbox"); !strings.Contains(out, "- decision 5 ") || !strings.Contains(errs, "warning: agi could not save what this session has seen") {
		t.Errorf("out = %q, err = %q", out, errs)
	}
}

type closedPipe struct{}

func (closedPipe) Write([]byte) (int, error) { return 0, os.ErrClosed }

func TestInboxNeedsAPlanRepo(t *testing.T) {
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q")
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	contentEnv(t) // hides git
	t.Setenv("PATH", filepath.Dir(git))
	saveInstalls(t, "", "planning")
	t.Chdir(repo)
	if code, out, errs := run("run", "inbox"); code != ExitUsage || out != "" || !strings.Contains(errs, "is not connected to a plan repo") {
		t.Errorf("code=%d out=%q err=%q", code, out, errs)
	}
}
