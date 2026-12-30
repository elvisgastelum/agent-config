// Package gitroot gives one helper for the repo root, the main checkout, and a clear
// not-in-a-repo error.
package gitroot

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/gitsafe"
	"github.com/elvisgastelum/agent-config/internal/paths"
)

// ErrNotInRepo means the directory is not inside a git repository.
var ErrNotInRepo = errors.New("not inside a git repository")

// ErrNoWorkTree means the repository has no working tree (a bare repo, or a directory inside
// the .git directory).
var ErrNoWorkTree = errors.New("git repository has no working tree")

// Info describes where a directory sits in its repository.
type Info struct {
	// Root is the working tree root containing the directory. In a linked worktree it is the
	// worktree root.
	Root string
	// MainCheckout is the main working tree. It equals Root in a normal checkout, and in a
	// linked worktree of a bare repository, which has no main working tree.
	MainCheckout string
}

// Runner runs git in dir and returns its trimmed stdout. Nil means the real git.
type Runner func(dir string, args ...string) (string, error)

// Resolve resolves dir with the real git.
func Resolve(dir string) (Info, error) { return ResolveWith(nil, dir) }

// ResolveWith resolves dir with run; a nil run means the real git. A dir inside .plans/ resolves to
// the repository that holds the .plans folder, never to one inside it (gitsafe.Folder).
func ResolveWith(run Runner, dir string) (Info, error) {
	if run == nil {
		run = gitRun
	}
	// git gives relative paths, which count from the folder it runs in.
	abs, err := gitsafe.Folder(dir)
	if err != nil {
		return Info{}, err
	}
	out, err := run(abs, "rev-parse", "--git-dir", "--git-common-dir")
	if err != nil {
		return Info{}, err
	}
	lines := strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n")
	if len(lines) != 2 {
		return Info{}, fmt.Errorf("git rev-parse --git-dir --git-common-dir: unexpected output %q", out)
	}
	top, topErr := run(abs, "rev-parse", "--show-toplevel")
	if topErr != nil || top == "" {
		bare, _ := run(abs, "rev-parse", "--is-bare-repository")
		inside, _ := run(abs, "rev-parse", "--is-inside-git-dir")
		if bare == "true" || inside == "true" {
			return Info{}, fmt.Errorf("%w: %s", ErrNoWorkTree, dir)
		}
		if topErr != nil {
			return Info{}, topErr
		}
		return Info{}, fmt.Errorf("%w: %s", ErrNoWorkTree, dir)
	}
	root := norm(abs, top)
	gitDir, commonDir := norm(abs, lines[0]), norm(abs, lines[1])
	if gitDir == commonDir {
		return Info{Root: root, MainCheckout: root}, nil
	}
	// A linked worktree: the first `worktree list` entry is the main working tree, or the
	// bare repository itself (even one stored as proj/.git), which has none.
	list, err := run(abs, "worktree", "list", "--porcelain")
	if err != nil {
		return Info{}, err
	}
	entries := strings.Split(strings.ReplaceAll(list, "\r\n", "\n"), "\n")
	for i, line := range entries {
		p, ok := strings.CutPrefix(line, "worktree ")
		if !ok {
			continue
		}
		for _, attr := range entries[i+1:] {
			if attr == "" {
				break
			}
			if attr == "bare" {
				return Info{Root: root, MainCheckout: root}, nil
			}
		}
		return Info{Root: root, MainCheckout: norm(abs, p)}, nil
	}
	return Info{}, fmt.Errorf("git worktree list: no main worktree found for %s", dir)
}

// IsTop reports whether a folder is the top one of a git checkout: it holds a .git entry.
func IsTop(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, ".git"))
	return err == nil
}

// Enclosing is the root of the checkout that holds folder, found by its .git entry without starting
// git; "" when there is none. linked is whether .git is a file, as in a linked worktree and in a
// submodule: only Resolve tells them apart and finds the main checkout. folder is what
// gitsafe.Folder returned. It is for callers that a git process would slow down and that give the
// folder no trust: it does not check that git accepts the repository.
func Enclosing(folder string) (root string, linked bool) {
	for dir := folder; ; {
		entry := filepath.Join(dir, ".git")
		if info, err := os.Stat(entry); err == nil {
			if info.Mode().IsRegular() {
				return dir, true
			}
			// Git passes over a .git folder that is no repository, such as an empty one.
			if _, err := os.Lstat(filepath.Join(entry, "HEAD")); err == nil {
				return dir, false
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

// norm turns a path from git into a clean absolute path with symlinks resolved.
func norm(base, p string) string {
	p = filepath.FromSlash(p)
	if !filepath.IsAbs(p) {
		p = filepath.Join(base, p)
	}
	p = filepath.Clean(p)
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	return p
}

// gitEnv drops every GIT_* variable (any case) from environ, so no git setting (GIT_DIR,
// GIT_WORK_TREE, GIT_CONFIG_*, GIT_CEILING_DIRECTORIES, ...) can move the root git reports.
func gitEnv(environ []string) []string {
	var env []string
	for _, kv := range environ {
		if strings.HasPrefix(strings.ToUpper(strings.SplitN(kv, "=", 2)[0]), "GIT_") {
			continue
		}
		env = append(env, kv)
	}
	return env
}

// gitRun runs the real git with an environment that cannot redirect it and English messages.
func gitRun(dir string, args ...string) (string, error) {
	cmd, err := gitsafe.Command(context.Background(), "git", dir, args...)
	if err != nil {
		return "", err
	}
	cmd.Env = append(gitEnv(paths.FromOS().Environ()), "LC_ALL=C", "LANGUAGE=")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && strings.Contains(msg, "not a git repository") {
			return "", fmt.Errorf("%w: %s", ErrNotInRepo, dir)
		}
		// git names the setting when it refuses the bare repository dir is in.
		if errors.As(err, &exitErr) && strings.Contains(msg, "safe.bareRepository") {
			return "", fmt.Errorf("%w: %s", ErrNoWorkTree, dir)
		}
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, msg)
	}
	return strings.TrimRight(stdout.String(), "\r\n"), nil
}
