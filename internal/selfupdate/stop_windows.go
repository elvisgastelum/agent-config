package selfupdate

import (
	"context"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"golang.org/x/sys/windows"
)

// stop ends the started cmd and everything it started: Windows cannot delete a folder that a
// compiler left behind by go still works in.
func stop(cmd *exec.Cmd) error {
	if dir, err := windows.GetSystemDirectory(); err == nil {
		// Kill below has to follow when taskkill hangs.
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if exec.CommandContext(ctx, filepath.Join(dir, "taskkill.exe"), "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run() == nil {
			return nil
		}
	}
	return cmd.Process.Kill()
}
