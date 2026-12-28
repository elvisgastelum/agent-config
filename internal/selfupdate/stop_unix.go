//go:build !windows

package selfupdate

import (
	"os/exec"
	"syscall"
)

// runTree runs cmd. When its context ends, cmd gets a signal instead of a kill: git then removes its
// lock files, which would stop the next command in the same repository.
func runTree(cmd *exec.Cmd) error {
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	return cmd.Run()
}
