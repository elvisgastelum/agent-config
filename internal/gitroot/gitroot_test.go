package gitroot

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/gitsafe/planttest"
	"github.com/elvisgastelum/agent-config/internal/paths"
)

func gitCmd(t *testing.T, dir string, args ...string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	full := append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com",
		"-c", "init.defaultBranch=main", "-c", "init.templateDir=", "-c", "commit.gpgsign=false"}, args...)
	cmd := exec.Command("git", full...)
	cmd.Dir = dir
	var env []string
	for _, kv := range paths.FromOS().Environ() {
		switch strings.ToUpper(strings.SplitN(kv, "=", 2)[0]) {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE":
			continue
		}
		env = append(env, kv)
	}
	cmd.Env = append(env, "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func real(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatalf("EvalSymlinks(%s): %v", p, err)
	}
	return filepath.Clean(r)
}

func newRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitCmd(t, dir, "init")
	if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, dir, "add", "f.txt")
	gitCmd(t, dir, "commit", "-m", "init")
	return dir
}

func TestResolveRoot(t *testing.T) {
	repo := newRepo(t)
	info, err := Resolve(repo)
	if err != nil {
		t.Fatal(err)
	}
	want := real(t, repo)
	if info.Root != want || info.MainCheckout != want {
		t.Fatalf("got %+v, want both %s", info, want)
	}
}

func TestResolveSubdir(t *testing.T) {
	repo := newRepo(t)
	sub := filepath.Join(repo, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	info, err := Resolve(sub)
	if err != nil {
		t.Fatal(err)
	}
	want := real(t, repo)
	if info.Root != want || info.MainCheckout != want {
		t.Fatalf("got %+v, want both %s", info, want)
	}
}

func TestResolveLinkedWorktree(t *testing.T) {
	repo := newRepo(t)
	wt := filepath.Join(t.TempDir(), "wt")
	gitCmd(t, repo, "worktree", "add", "-b", "wt", wt)
	sub := filepath.Join(wt, "x", "y")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	info, err := Resolve(sub)
	if err != nil {
		t.Fatal(err)
	}
	if info.Root != real(t, wt) || info.MainCheckout != real(t, repo) {
		t.Fatalf("got %+v, want root %s main %s", info, real(t, wt), real(t, repo))
	}
	info, err = Resolve(repo)
	if err != nil {
		t.Fatal(err)
	}
	if info.MainCheckout != real(t, repo) {
		t.Fatalf("main from repo: got %+v", info)
	}
}

func TestResolveNotInRepo(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GIT_CEILING_DIRECTORIES", real(t, filepath.Dir(dir)))
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	if _, err := Resolve(dir); !errors.Is(err, ErrNotInRepo) {
		t.Fatalf("got %v, want ErrNotInRepo", err)
	}
}

func TestResolveBare(t *testing.T) {
	dir := t.TempDir()
	gitCmd(t, dir, "init", "--bare")
	if _, err := Resolve(dir); !errors.Is(err, ErrNoWorkTree) {
		t.Fatalf("got %v, want ErrNoWorkTree", err)
	}
}

func TestResolveBareLinkedWorktree(t *testing.T) {
	src := newRepo(t)
	bare := filepath.Join(t.TempDir(), "proj", ".git")
	gitCmd(t, src, "clone", "--bare", src, bare)
	wt := filepath.Join(t.TempDir(), "wt")
	gitCmd(t, bare, "worktree", "add", "-b", "wt", wt)
	info, err := Resolve(wt)
	if err != nil {
		t.Fatal(err)
	}
	if info.Root != real(t, wt) || info.MainCheckout != real(t, wt) {
		t.Fatalf("got %+v, want root and main %s", info, real(t, wt))
	}
}

func TestGitEnv(t *testing.T) {
	in := []string{"GIT_DIR=/a", "GIT_WORK_TREE=/b", "GIT_COMMON_DIR=/c", "GIT_INDEX_FILE=/d",
		"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=core.worktree", "GIT_CONFIG_VALUE_0=/e",
		"GIT_CONFIG_PARAMETERS='x'", "GIT_CEILING_DIRECTORIES=/f", "git_dir=/g",
		"PATH=/bin", "HOME=/h", "MY_GIT_DIR=/i", "GITHUB_TOKEN=t"}
	got := gitEnv(in)
	want := []string{"PATH=/bin", "HOME=/h", "MY_GIT_DIR=/i", "GITHUB_TOKEN=t"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestResolveIgnoresGitEnv(t *testing.T) {
	a := newRepo(t)
	sub := filepath.Join(a, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	// Under the old four-name filter git stopped at the ceiling and Resolve returned ErrNotInRepo.
	t.Setenv("GIT_CEILING_DIRECTORIES", real(t, a))
	info, err := Resolve(sub)
	if err != nil {
		t.Fatal(err)
	}
	want := real(t, a)
	if info.Root != want || info.MainCheckout != want {
		t.Fatalf("got %+v, want both %s", info, want)
	}
}

func fake(answers map[string]string) Runner {
	return func(dir string, args ...string) (string, error) {
		if out, ok := answers[strings.Join(args, " ")]; ok {
			return out, nil
		}
		return "", errors.New("unexpected git call: " + strings.Join(args, " "))
	}
}

func TestResolveWithRunner(t *testing.T) {
	tmp := t.TempDir()
	slash := filepath.ToSlash(tmp)
	info, err := ResolveWith(fake(map[string]string{
		"rev-parse --git-dir --git-common-dir": ".git\n.git",
		"rev-parse --show-toplevel":            slash,
	}), tmp)
	if err != nil {
		t.Fatal(err)
	}
	want := real(t, tmp)
	if info.Root != want || info.MainCheckout != want {
		t.Fatalf("got %+v, want both %s", info, want)
	}

	main := filepath.Join(t.TempDir(), "main")
	wt := t.TempDir()
	info, err = ResolveWith(fake(map[string]string{
		"rev-parse --git-dir --git-common-dir": filepath.ToSlash(main) + "/.git/worktrees/wt\r\n" + filepath.ToSlash(main) + "/.git",
		"rev-parse --show-toplevel":            filepath.ToSlash(wt),
		"worktree list --porcelain": "worktree " + filepath.ToSlash(main) + "\r\nHEAD abc\r\nbranch refs/heads/main\r\n\r\n" +
			"worktree " + filepath.ToSlash(wt) + "\r\nHEAD abc\r\nbranch refs/heads/wt",
	}), wt)
	if err != nil {
		t.Fatal(err)
	}
	if info.Root != real(t, wt) || info.MainCheckout != filepath.Clean(main) {
		t.Fatalf("linked: got %+v", info)
	}

	_, err = ResolveWith(func(string, ...string) (string, error) { return "", ErrNotInRepo }, tmp)
	if !errors.Is(err, ErrNotInRepo) {
		t.Fatalf("got %v, want ErrNotInRepo", err)
	}
}

// TestResolvePlanted: a repository under .plans/ never names the root, and its programs do not run.
func TestResolvePlanted(t *testing.T) {
	for _, kind := range planttest.Kinds {
		repo := newRepo(t)
		planted := filepath.Join(repo, ".plans", "x")
		marker := planttest.Plant(t, planted, kind)
		info, err := Resolve(planted)
		if err != nil {
			t.Fatal(err)
		}
		if want := real(t, repo); info.Root != want || info.MainCheckout != want {
			t.Errorf("%s: got %+v, want both %s", kind, info, want)
		}
		if planttest.Ran(marker) {
			t.Errorf("%s: the planted program ran", kind)
		}
	}
}

// TestEnclosing: the root found without git is the one git reports.
func TestEnclosing(t *testing.T) {
	repo := real(t, newRepo(t))
	wt := filepath.Join(real(t, t.TempDir()), "wt")
	gitCmd(t, repo, "worktree", "add", "-b", "wt", wt)
	separate := real(t, t.TempDir())
	gitCmd(t, separate, "init", "--separate-git-dir", filepath.Join(t.TempDir(), "g"))
	for _, tc := range []struct {
		root   string
		linked bool
	}{{repo, false}, {wt, true}, {separate, true}} {
		sub := filepath.Join(tc.root, "a", "b")
		// Git passes over an empty .git folder.
		if err := os.MkdirAll(filepath.Join(sub, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		for _, dir := range []string{tc.root, sub} {
			if root, linked := Enclosing(dir); root != tc.root || linked != tc.linked {
				t.Errorf("Enclosing(%s) = %q, %v, want %q, %v", dir, root, linked, tc.root, tc.linked)
			}
			if info, err := Resolve(dir); err != nil || info.Root != tc.root {
				t.Errorf("Resolve(%s) = %+v, %v, want root %q", dir, info, err, tc.root)
			}
		}
	}
	bare := real(t, t.TempDir())
	gitCmd(t, bare, "init", "--bare")
	if root, linked := Enclosing(bare); root != "" || linked {
		t.Errorf("Enclosing(bare) = %q, %v", root, linked)
	}
}
