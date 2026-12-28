package gitsafe

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/gitsafe/planttest"
)

// project is a real folder with .plans/x and src in it.
func project(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{".plans/x/.plans/y", "src/.plansx"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestFolder(t *testing.T) {
	root := project(t)
	want := map[string]string{
		".": root, "src": filepath.Join(root, "src"), "src/.plansx": filepath.Join(root, "src", ".plansx"),
		".plans": root, ".plans/x": root, ".plans/x/.plans/y": root, "src/../.plans/x": root,
	}
	if err := os.Symlink(filepath.Join(root, ".plans", "x"), filepath.Join(root, "link")); err == nil {
		want["link"] = root
	}
	for dir, folder := range want {
		if got, err := Folder(filepath.Join(root, dir)); err != nil || got != folder {
			t.Errorf("Folder(%s) = %q, %v, want %q", dir, got, err, folder)
		}
	}
	t.Chdir(filepath.Join(root, ".plans", "x"))
	if got, err := Folder("."); err != nil || got != root {
		t.Errorf("Folder(.) in .plans/x = %q, %v, want %q", got, err, root)
	}
	if got, err := Folder(filepath.Join(root, "none")); err == nil {
		t.Errorf("Folder of a missing folder = %q, want an error", got)
	}
}

func TestOutsidePlans(t *testing.T) {
	root := filepath.Join(t.TempDir(), "p")
	for path, want := range map[string]string{
		"a/.Plans/x": "a", "a/.PLANS": "a", "a/.plans.d/x": "a/.plans.d/x", "a/plans/x": "a/plans/x", ".plans/a/.plans/b": "",
	} {
		if got := OutsidePlans(filepath.Join(root, path)); got != filepath.Join(root, want) {
			t.Errorf("OutsidePlans(%s) = %q, want %q", path, got, want)
		}
	}
}

// run runs git through Command; whether git succeeds does not matter here.
func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd, err := Command(context.Background(), "git", dir, args...)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := cmd.CombinedOutput()
	return string(out)
}

// TestPlantedUnderPlans: no program of a repository under .plans/ runs, whatever its shape and
// whether or not the project is a repository itself.
func TestPlantedUnderPlans(t *testing.T) {
	for _, kind := range planttest.Kinds {
		for _, repo := range []bool{true, false} {
			root := project(t)
			if repo {
				planttest.Git(t, root, "init", "-q")
			}
			planted := filepath.Join(root, ".plans", "x")
			marker := planttest.Plant(t, planted, kind)
			for _, dir := range []string{planted, filepath.Join(planted, ".plans", "y")} {
				run(t, dir, "status", "--porcelain")
				run(t, dir, "ls-remote", "origin")
			}
			if planttest.Ran(marker) {
				t.Errorf("%s, project is a repository %v: the planted program ran", kind, repo)
			}
		}
	}
}

// TestBareOutsidePlans: a bare repository among the files of a project is not used either, from git
// 2.38 on.
func TestBareOutsidePlans(t *testing.T) {
	root := project(t)
	planttest.Git(t, root, "init", "-q")
	planted := filepath.Join(root, "docs", "x")
	marker := planttest.Plant(t, planted, "bare")
	out := run(t, planted, "status", "--porcelain")
	if !strings.Contains(out, "safe.bareRepository") {
		v, _ := exec.Command("git", "version").Output()
		if regexp.MustCompile(`version (1\.|2\.([0-9]|[12][0-9]|3[0-7])\.)`).Match(v) {
			t.Skipf("this git does not know the setting: %s", v)
		}
		t.Errorf("git status in a bare repository: %q", out)
	}
	if planttest.Ran(marker) {
		t.Error("the planted program ran")
	}
}

// ownGit are the files that start git without Command, and why no planted repository reaches them.
var ownGit = map[string]string{
	"internal/gitsafe/planttest/planttest.go":      "test helper",
	"internal/hookfixtures/hookfixtures.go":        "test helper",
	"internal/planrepotest/planrepotest.go":        "test helper",
	"internal/selfupdate/sourcetest/sourcetest.go": "test helper",
	"internal/publiccheck/publiccheck.go":          "only a test of this repository calls it",
	"internal/handoff/upgrade/upgrade.go":          "runs in the TypeScript checkout that a wrapper on PATH names",
	"internal/selfupdate/branch.go":                "runs in agi's own clone or the --checkout the user builds, and installs, programs from",
}

// TestEveryGitCall: a new git call goes through Command or is listed in ownGit with its reason.
func TestEveryGitCall(t *testing.T) {
	starts := regexp.MustCompile(`(Command|CommandContext|[lL]ook|[lL]ookPath)\(([^()]*(\(\))?, *)?"git"`)
	root := filepath.Join("..", "..")
	seen := map[string]bool{}
	for _, top := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			text, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			for _, line := range strings.Split(string(text), "\n") {
				if !starts.MatchString(line) || strings.Contains(line, "gitsafe.Command(") {
					continue
				}
				seen[rel] = true
				// delegate looks the program up and starts it with Command.
				if ownGit[rel] == "" && !strings.Contains(string(text), "gitsafe.Command(ctx, git, ") {
					t.Errorf("%s starts git without gitsafe.Command: %s", rel, strings.TrimSpace(line))
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for file := range ownGit {
		if !seen[file] {
			t.Errorf("%s is in ownGit but starts no git", file)
		}
	}
}
