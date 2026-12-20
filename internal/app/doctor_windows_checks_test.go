package app_test

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/paths"
)

func winEnv(t *testing.T, vars map[string]string) *env {
	t.Helper()
	e := newEnv(t)
	e.a.GOOS = "windows"
	e.a.Getenv = func(k string) string { return vars[k] }
	return e
}

var baselineNames = []string{"claude", "opencode", "codex", "pi", "fake-before-gentle", "gentle-ai", "managed files", "installed version"}

func TestDoctorWindowsOtherOSUnchanged(t *testing.T) {
	for _, goos := range []string{"linux", "darwin"} {
		e := winEnv(t, nil)
		e.a.GOOS = goos
		e.found["claude"] = true
		if got := names(doctor(t, e)); !slices.Equal(got, baselineNames) {
			t.Errorf("%s names = %v", goos, got)
		}
	}
}

func TestDoctorWindowsNames(t *testing.T) {
	e := winEnv(t, nil)
	e.found["claude"] = true
	want := []string{"claude", "opencode", "codex", "pi", "fake-before-gentle", "gentle-ai", "git bash", "managed files", "installed version"}
	if got := names(doctor(t, e)); !slices.Equal(got, want) {
		t.Fatalf("names = %v, want %v", got, want)
	}
}

func touch(t *testing.T, path string) {
	t.Helper()
	put(t, path, "x")
}

func gitBash(t *testing.T, e *env) app.Check {
	t.Helper()
	got := find(doctor(t, e), "git bash")
	if len(got) != 1 {
		t.Fatalf("git bash lines = %v", got)
	}
	return got[0]
}

const wantGitBashMissing = "not found (looked for bash.exe in Git for Windows' usual locations and on PATH); planning-guard denies .plans store commands sent through PowerShell or cmd, so install Git for Windows: `winget install --id Git.Git -e` or https://git-scm.com/download/win"

func TestDoctorWindowsGitBashEnvPath(t *testing.T) {
	p := filepath.Join(t.TempDir(), "bash.exe")
	touch(t, p)
	e := winEnv(t, map[string]string{"CLAUDE_CODE_GIT_BASH_PATH": p})
	if c := gitBash(t, e); !c.OK || c.Detail != "found, "+p {
		t.Fatalf("got %+v", c)
	}
}

func TestDoctorWindowsGitBashProgramFiles(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "Git", "bin", "bash.exe")
	touch(t, p)
	e := winEnv(t, map[string]string{"ProgramFiles": root})
	if c := gitBash(t, e); !c.OK || c.Detail != "found, "+p {
		t.Fatalf("got %+v", c)
	}
}

func TestDoctorWindowsGitBashUsrBinLocalAppData(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "Programs", "Git", "usr", "bin", "bash.exe")
	touch(t, p)
	e := winEnv(t, map[string]string{"LocalAppData": root})
	if c := gitBash(t, e); !c.OK || c.Detail != "found, "+p {
		t.Fatalf("got %+v", c)
	}
}

func TestDoctorWindowsGitBashCapturedEnvAnyCase(t *testing.T) {
	root := t.TempDir()
	p := filepath.Join(root, "Programs", "Git", "bin", "bash.exe")
	touch(t, p)
	e := winEnv(t, nil)
	e.a.Getenv = nil
	e.a.Engine.Paths = paths.New(map[string]string{"HOME": e.home, "LOCALAPPDATA": root, "ProgramFiles": ""}, paths.Posix(), func() string { return e.home })
	if c := gitBash(t, e); !c.OK || c.Detail != "found, "+p {
		t.Fatalf("got %+v", c)
	}
}

func TestDoctorWindowsGitBashLookPath(t *testing.T) {
	e := winEnv(t, nil)
	e.found["bash"] = true
	if c := gitBash(t, e); !c.OK || c.Detail != "found, /bin/bash" {
		t.Fatalf("got %+v", c)
	}
}

func TestDoctorWindowsGitBashIgnoresWSLLauncher(t *testing.T) {
	for _, p := range []string{`C:\Windows\System32\bash.exe`, `C:/Windows/System32/bash.exe`, `C:\Users\u\AppData\Local\Microsoft\WindowsApps\bash.exe`} {
		e := winEnv(t, nil)
		e.a.LookPath = func(string) (string, error) { return p, nil }
		if c := gitBash(t, e); c.OK || c.Detail != wantGitBashMissing {
			t.Fatalf("%s: got %+v", p, c)
		}
	}
}
