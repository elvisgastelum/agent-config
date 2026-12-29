package planrepo

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// detach keeps cmd and what it starts off the console of agi: ssh opens the console itself to ask for a
// passphrase or about an unknown host, whatever its input is.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
}
