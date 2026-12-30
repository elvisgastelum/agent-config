//go:build !windows

package planrepo

import (
	"os"
	"os/exec"
	"syscall"
)

// detach gives cmd a session of its own, without a terminal: ssh opens the terminal itself to ask for a
// passphrase or about an unknown host, whatever its input is. The programs that cmd starts stop with it.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error {
		if syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) != nil {
			return os.ErrProcessDone // all of them have ended
		}
		return nil
	}
}
