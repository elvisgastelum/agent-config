package planrepo

import (
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"

	"golang.org/x/sys/windows"
)

// detach keeps cmd and what it starts off the console of agi: ssh opens the console itself to ask for a
// passphrase or about an unknown host, whatever its input is. The programs that cmd starts stop with it.
func detach(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	cmd.Cancel = func() error {
		if dir, err := windows.GetSystemDirectory(); err == nil {
			tree := exec.Command(filepath.Join(dir, "taskkill.exe"), "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
			tree.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
			if tree.Run() == nil {
				return nil
			}
		}
		return cmd.Process.Kill()
	}
}
