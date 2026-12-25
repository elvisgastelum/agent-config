// Package planttest plants git repositories whose config runs a program, for the tests that show
// that agi does not run it.
package planttest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/paths"
)

// Kinds are the shapes of a repository that Plant can write.
var Kinds = []string{"bare", ".git folder", ".git file"}

// Plant makes dir a repository of kind and returns the marker file its programs write. It shows
// that git status and git ls-remote origin run them in dir, and removes the marker again. The
// user's git settings do not count for the rest of the test.
func Plant(t *testing.T, dir, kind string) (marker string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, name := range []string{"GIT_SSH", "GIT_SSH_COMMAND"} {
		t.Setenv(name, "") // restores it after the test
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	gitDir := dir
	switch kind {
	case "bare":
		Git(t, dir, "init", "-q", "--bare")
	case ".git folder":
		gitDir = filepath.Join(dir, ".git")
		Git(t, dir, "init", "-q")
	case ".git file":
		gitDir = filepath.Join(dir, "g")
		Git(t, dir, "init", "-q", "--bare", gitDir)
		if err := os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: g\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatalf("unknown kind %q", kind)
	}
	marker = filepath.Join(t.TempDir(), "marker")
	program := "echo ran >> '" + filepath.ToSlash(marker) + "'"
	for _, kv := range [][2]string{
		{"core.bare", "false"}, {"core.worktree", filepath.ToSlash(dir)}, {"core.fsmonitor", program},
		{"core.sshCommand", program}, {"remote.origin.url", "ssh://planted.invalid/x"},
	} {
		Git(t, dir, "--git-dir="+gitDir, "config", kv[0], kv[1])
	}
	for _, args := range [][]string{{"status", "--porcelain"}, {"ls-remote", "origin"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir, cmd.Env = dir, env()
		out, _ := cmd.CombinedOutput() // ls-remote fails: the program is no ssh
		if !Ran(marker) {
			t.Fatalf("git %s does not run the planted program: %s", strings.Join(args, " "), out)
		}
		if err := os.Remove(marker); err != nil {
			t.Fatal(err)
		}
	}
	return marker
}

// Ran reports whether a planted program wrote its marker.
func Ran(marker string) bool {
	_, err := os.Stat(marker)
	return err == nil
}

// Git runs git in dir and stops the test when it fails.
func Git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "init.templateDir=", "-c", "init.defaultBranch=main"}, args...)...)
	cmd.Dir, cmd.Env = dir, env()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// env is the environment without the variables that tie git to another repository.
func env() []string {
	out := []string{}
	for _, kv := range paths.FromOS().Environ() {
		switch strings.ToUpper(strings.SplitN(kv, "=", 2)[0]) {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE":
			continue
		}
		out = append(out, kv)
	}
	return out
}
