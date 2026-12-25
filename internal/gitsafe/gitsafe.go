// Package gitsafe starts the git calls agi makes in a folder it was handed: the current folder, a
// hook payload, a plan. /planning may write any file under .plans/, so a repository there can be a
// planted one, and git runs the programs a repository's config names (core.fsmonitor,
// core.sshCommand, filters, ...) also for calls that only read.
package gitsafe

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/content"
)

// bareExplicit makes git ignore a bare repository it finds by itself, such as one committed as plain
// files. It is the second defense: git before 2.38 ignores the setting, and it does not cover a
// repository with a .git entry. Folder holds for both.
const bareExplicit = "safe.bareRepository=explicit"

// Folder is where git, or a program that runs git, may run for dir: dir without its symlinks or,
// when that is in a .plans folder, the folder that holds the outermost .plans. Seen from there the
// repository is the project the plans belong to. A dir that cannot be resolved is an error.
func Folder(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	return OutsidePlans(real), nil
}

// OutsidePlans is path, absolute and without symlinks, up to its first .plans component in any
// letter case; path itself when it has none.
func OutsidePlans(path string) string {
	out := path
	for p := path; ; {
		parent := filepath.Dir(p)
		if parent == p {
			return out
		}
		if strings.EqualFold(filepath.Base(p), content.PlansDir) {
			out = parent
		}
		p = parent
	}
}

// Command is git, the program to start, with args in the Folder of dir. The caller sets the rest,
// such as the environment.
func Command(ctx context.Context, git, dir string, args ...string) (*exec.Cmd, error) {
	folder, err := Folder(dir)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, git, append([]string{"-c", bareExplicit}, args...)...)
	cmd.Dir = folder
	return cmd, nil
}
