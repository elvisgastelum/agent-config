//go:build !windows

package serve

import (
	"os/exec"
	"runtime"
	"syscall"
)

// browserCommand opens url with the program of the system. It gets a session of its own, so that Ctrl+C in
// the terminal does not reach a browser started here.
func browserCommand(url string) (*exec.Cmd, error) {
	program := "xdg-open"
	if runtime.GOOS == "darwin" {
		program = "/usr/bin/open"
	}
	cmd := exec.Command(program, url)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd, nil
}
