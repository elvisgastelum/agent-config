package cli

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestInstallTrack: --tracking belongs to the track item, takes the modes only, and an install names what is left to do.
func TestInstallTrack(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not installed")
	}
	home := sandbox(t)
	t.Setenv("PATH", filepath.Dir(git)) // agi asks git which repository it is in
	repo := t.TempDir()
	if out, err := exec.Command(git, "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	t.Chdir(repo)
	config := filepath.Join(home, ".config", "agent-config", "config.json")

	for _, c := range []struct{ args, want string }{
		{"install track --tracking hub --runtime claude --yes", "solo, shared, plan-repo, kaneo"},
		{"install commit --tracking solo --runtime claude --yes", "tracking"},
		{"install --tracking solo --yes", "tracking"},
	} {
		if _, errs := runWant(t, ExitUsage, strings.Fields(c.args)...); !strings.Contains(errs, c.want) {
			t.Errorf("%s: %q does not say %q", c.args, errs, c.want)
		}
		if exists(config) {
			t.Fatalf("%s saved a config", c.args)
		}
	}

	const connect, create = "next: ", "agi run plan repo create <remote>"
	install := []string{"install", "track", "--tracking", "plan-repo", "--runtime", "claude", "--yes"}
	if out, errs := runWant(t, ExitOK, append(install, "--dry-run")...); strings.Contains(errs, connect) || exists(config) {
		t.Errorf("a dry run named next steps or saved: %q %q", out, errs)
	}
	out, errs := runWant(t, ExitOK, install...)
	if !strings.Contains(errs, connect) || !strings.Contains(errs, create) || strings.Contains(out, create) {
		t.Errorf("the next steps belong on stderr: %q %q", out, errs)
	}
	if text := readFile(t, config); !strings.Contains(text, `"tracking": "plan-repo"`) {
		t.Errorf("config %s", text)
	}
	// Without the flag the saved mode stays.
	runWant(t, ExitOK, "install", "track", "--runtime", "claude", "--yes")
	if text := readFile(t, config); strings.Count(text, `"tracking"`) != 1 || !strings.Contains(text, `"tracking": "plan-repo"`) {
		t.Errorf("config after a second install %s", text)
	}
}
