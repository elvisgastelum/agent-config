package prd

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// section7 returns the rendered "## 7." section up to the next level-2 heading.
func section7(t *testing.T, text string) string {
	t.Helper()
	i := strings.Index(text, "## 7. Scan, commit and push")
	if i < 0 {
		t.Fatal("text has no section 7 (Scan, commit and push)")
	}
	rest := text[i+len("## 7."):]
	if j := strings.Index(rest, "\n## "); j >= 0 {
		rest = rest[:j]
	}
	return rest
}

func TestCommitOrder(t *testing.T) {
	for rt := range goldenFiles {
		sec := section7(t, PRDMarkdown(rt))
		scan := strings.Index(sec, "agent-config prd scan")
		commit := strings.Index(sec, "Commit only the PRD file")
		push := strings.Index(sec, "git push")
		if scan < 0 || commit < 0 || push < 0 || scan >= commit || commit >= push {
			t.Errorf("%s: scan (%d), commit (%d), push (%d) must appear in that order", rt, scan, commit, push)
		}
		if !strings.Contains(sec, "Do not retry, pull, rebase, or force the push") {
			t.Errorf("%s: section 7 lacks the stop-on-rejection sentence", rt)
		}
	}
}

func TestNoForce(t *testing.T) {
	for rt := range goldenFiles {
		if strings.Contains(PRDMarkdown(rt), "--force") {
			t.Errorf("%s: rendered text contains --force", rt)
		}
	}
	err := filepath.WalkDir("testdata", func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(b), "--force") {
			t.Errorf("%s contains --force", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRejectedPush(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	cfg := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(cfg, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	git := func(dir string, args ...string) (string, error) {
		args = append([]string{"-c", "init.defaultBranch=main", "-c", "user.name=T", "-c", "user.email=t@example.com"}, args...)
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	must := func(dir string, args ...string) string {
		t.Helper()
		out, err := git(dir, args...)
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(out)
	}

	root := t.TempDir()
	remote, clone := filepath.Join(root, "remote"), filepath.Join(root, "clone")
	must(root, "init", remote)
	if err := os.WriteFile(filepath.Join(remote, "README"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	must(remote, "add", "README")
	must(remote, "commit", "-m", "init")
	before := must(remote, "rev-parse", "HEAD")

	must(root, "clone", remote, clone)
	if err := os.WriteFile(filepath.Join(clone, "prd.md"), []byte("# prd\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	must(clone, "add", "prd.md")
	must(clone, "commit", "-m", "add prd")
	local := must(clone, "rev-parse", "HEAD")

	text := PRDMarkdown(tiers.Claude)
	sec := section7(t, text)
	m := regexp.MustCompile("`(git push[^`]*)`").FindStringSubmatch(sec)
	if m == nil {
		t.Fatal("section 7 names no backticked git push command")
	}
	args := strings.Split(strings.ReplaceAll(m[1], "<branch>", "main"), " ")[1:] // drops "git"
	out, err := git(clone, args...)
	if err == nil {
		t.Fatalf("push succeeded, want rejection:\n%s", out)
	}
	if !strings.Contains(out, "refusing") && !strings.Contains(out, "rejected") {
		t.Errorf("push output lacks rejection marker:\n%s", out)
	}
	if got := must(remote, "rev-parse", "HEAD"); got != before {
		t.Errorf("remote HEAD = %s, want unchanged %s", got, before)
	}
	if got := must(clone, "rev-parse", "HEAD"); got != local {
		t.Errorf("local HEAD = %s, want commit kept %s", got, local)
	}

	if !strings.Contains(sec, "stop: report the rejection") {
		t.Error("section 7 does not tell the agent to stop and report")
	}
	if strings.Contains(sec, "--force") {
		t.Error("section 7 mentions --force")
	}
}
