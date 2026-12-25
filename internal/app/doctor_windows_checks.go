package app

import (
	"os"
	"path/filepath"
	"strings"
)

// windowsChecks run only when the App's GOOS is windows; they are not in the global list.
var windowsChecks []registeredCheck

const gitBashMissing = "not found (looked for bash.exe in Git for Windows' usual locations and on PATH); planning-guard denies .plans store commands sent through PowerShell or cmd, so install Git for Windows: `winget install --id Git.Git -e` or https://git-scm.com/download/win"

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// findGitBash returns the first Git Bash path found, or "".
func (a *App) findGitBash() string {
	if p := a.getenv("CLAUDE_CODE_GIT_BASH_PATH"); p != "" && isFile(p) {
		return p
	}
	var roots []string
	for _, k := range []string{"ProgramFiles", "ProgramW6432", "ProgramFiles(x86)"} {
		if v := a.getenv(k); v != "" {
			roots = append(roots, v)
		}
	}
	if v := a.getenv("LocalAppData"); v != "" {
		roots = append(roots, filepath.Join(v, "Programs"))
	}
	for _, root := range roots {
		for _, rel := range [][]string{{"Git", "bin", "bash.exe"}, {"Git", "usr", "bin", "bash.exe"}} {
			if p := filepath.Join(append([]string{root}, rel...)...); isFile(p) {
				return p
			}
		}
	}
	if p, err := a.lookPath("bash"); err == nil && p != "" {
		low := strings.ToLower(strings.ReplaceAll(p, "/", `\`))
		if !strings.Contains(low, `\windows\system32\`) && !strings.Contains(low, `\windowsapps\`) {
			return p
		}
	}
	return ""
}

func init() {
	windowsChecks = []registeredCheck{
		{name: "git bash", order: OrderGitBash, fn: func(env DoctorEnv) ([]Check, error) {
			if p := env.App.findGitBash(); p != "" {
				return []Check{{Name: "git bash", OK: true, Detail: "found, " + p}}, nil
			}
			return []Check{{Name: "git bash", OK: false, Detail: gitBashMissing}}, nil
		}},
	}
}
