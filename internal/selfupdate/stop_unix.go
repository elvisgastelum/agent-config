//go:build !windows

package selfupdate

import (
	"os/exec"
	"syscall"
)

// stop ends the started cmd. git then removes its lock files, which would stop the next command in
// the same repository.
func stop(cmd *exec.Cmd) error { return cmd.Process.Signal(syscall.SIGTERM) }
