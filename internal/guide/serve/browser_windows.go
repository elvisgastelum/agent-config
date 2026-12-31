package serve

import (
	"os/exec"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// browserCommand opens url with the program of the system, taken from the system folder and not from PATH.
func browserCommand(url string) (*exec.Cmd, error) {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	return exec.Command(filepath.Join(dir, "rundll32.exe"), "url.dll,FileProtocolHandler", url), nil
}
