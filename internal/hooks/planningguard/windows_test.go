package planningguard

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// setGOOS makes the command and tool rules read as the given OS until the test ends.
func setGOOS(t *testing.T, name string) {
	t.Helper()
	old := goos
	goos = name
	t.Cleanup(func() { goos = old })
}

func bashInput(cwd, command string) map[string]any {
	return map[string]any{"tool_name": "Bash", "cwd": cwd, "tool_input": map[string]any{"command": command}}
}

func TestPowerShellToolDenied(t *testing.T) {
	root := gitRepo(t)
	input := map[string]any{"tool_name": "PowerShell", "cwd": root, "tool_input": map[string]any{"command": "Get-Date"}}
	g := New(testHost(root, nil))
	setGOOS(t, "windows")
	if got := ShellWriteRule(g, input); got != PowerShellToolDetail {
		t.Errorf("windows: got %q", got)
	}
	setGOOS(t, "linux")
	if got := ShellWriteRule(g, input); got != "" {
		t.Errorf("linux: got %q", got)
	}
}

func TestOpaqueShellsDenied(t *testing.T) {
	root := gitRepo(t)
	g := New(testHost(root, nil))
	commands := []string{
		`pwsh -Command "Get-Date"`, `powershell.exe -NoProfile -Command x`, `cmd /c dir`, `CMD.EXE /C echo`,
		`wsl ls`, `echo x | pwsh`,
	}
	setGOOS(t, "windows")
	for _, c := range commands {
		if got := ShellWriteRule(g, bashInput(root, c)); got != OpaqueShellDetail {
			t.Errorf("windows %q: got %q", c, got)
		}
	}
	setGOOS(t, "linux")
	g = New(testHost(root, nil))
	if got := ShellWriteRule(g, bashInput(root, `pwsh -Command "Get-Date"`)); got == OpaqueShellDetail {
		t.Errorf("linux: denied as opaque")
	}
}

func TestWindowsStoreCommands(t *testing.T) {
	root := gitRepo(t)
	g := New(testHost(root, nil))
	setGOOS(t, "windows")
	inside := filepath.Join(root, ".plans", "12-2026", "plan.sqlite")
	outside := filepath.Join(t.TempDir(), "outside.sqlite")
	for _, form := range []string{
		`sqlite3.exe '%s' "SELECT 1"`, `SQLITE3 '%s' "SELECT 1"`, `python3.EXE -m sqlite3 '%s'`,
		`py -3 -m sqlite3 '%s'`, `py -3.12 -m sqlite3 '%s'`,
	} {
		if got := ShellWriteRule(g, bashInput(root, strings.Replace(form, "%s", inside, 1))); got != "" {
			t.Errorf("%q inside: got %q", form, got)
		}
		if got := ShellWriteRule(g, bashInput(root, strings.Replace(form, "%s", outside, 1))); got != ShellWriteDetail {
			t.Errorf("%q outside: got %q", form, got)
		}
	}
}

const windowsOnly = "Windows paths; runs on windows-latest (RIG-63)"

func TestWindowsPathsAllowed(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip(windowsOnly)
	}
	root := gitRepo(t)
	g := New(testHost(root, nil))
	setGOOS(t, "windows")
	db := root + `\.plans\12-2026\plan.sqlite`
	msys := "/" + strings.ToLower(root[:1]) + filepath.ToSlash(root[2:]) + "/.plans/12-2026/plan.sqlite"
	for _, path := range []string{db, `.plans\12-2026\plan.sqlite`, filepath.ToSlash(db), msys} {
		if got := ShellWriteRule(g, bashInput(root, `sqlite3 '`+path+`' "SELECT 1"`)); got != "" {
			t.Errorf("%q: got %q", path, got)
		}
	}
	write := map[string]any{"tool_name": "Write", "cwd": root, "tool_input": map[string]any{"file_path": root + `\.plans\x.md`}}
	if got := FileWriteRule(g, write); got != "" {
		t.Errorf("Write: got %q", got)
	}
}

func TestWindowsPathsDenied(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip(windowsOnly)
	}
	root := gitRepo(t)
	g := New(testHost(root, nil))
	setGOOS(t, "windows")
	for _, path := range []string{
		`/tmp/plan.sqlite`, `C:plan.sqlite`, `\\?\` + root + `\.plans\x.sqlite`,
		root + `\.plans\.. \x.sqlite`, root + `\.plans\x.sqlite.`, root + `\src\x.sqlite`,
	} {
		if got := ShellWriteRule(g, bashInput(root, `sqlite3 '`+path+`' "SELECT 1"`)); got != ShellWriteDetail {
			t.Errorf("%q: got %q", path, got)
		}
	}
	if got := ShellWriteRule(g, bashInput(root, `cd / && sqlite3 .plans/x.sqlite "SELECT 1"`)); got != ShellWriteDetail {
		t.Errorf("cd /: got %q", got)
	}
}

func TestWindowsFoldedCd(t *testing.T) {
	root := gitRepo(t)
	if err := os.MkdirAll(filepath.Join(root, ".plans"), 0o755); err != nil {
		t.Fatal(err)
	}
	setGOOS(t, "windows")
	g := New(testHost(root, nil))
	for c, want := range map[string]string{
		`CD .plans && rm x`: CdDetail, `cd.exe .plans && rm x`: CdDetail, `/usr/bin/cd .plans && rm x`: PathCommandDetail,
	} {
		if got := ShellWriteRule(g, bashInput(root, c)); got != want {
			t.Errorf("%q: got %q", c, got)
		}
	}
	if got := ShellWriteRule(g, bashInput(root, `cd .plans && rm x`)); got != "" {
		t.Errorf("cd .plans: got %q", got)
	}
}

func TestWindowsOpaqueLaunchers(t *testing.T) {
	root := gitRepo(t)
	setGOOS(t, "windows")
	g := New(testHost(root, nil))
	commands := []string{
		`winpty powershell -c "Remove-Item src -r"`, `start pwsh -c x`,
		`/c/Windows/System32/WindowsPowerShell/v1.0/POWERS~1.EXE "Remove-Item x"`,
		`ubuntu.exe run "rm -rf x"`, `ubuntu2204 run x`, `wslg -- rm x`, `pengwin run x`, `OracleLinux_8_7 run x`, `foo //c dir`, `foo /k x`,
		`foo -EncodedCommand abc`, `ls && start pwsh`,
	}
	for _, c := range commands {
		if got := ShellWriteRule(g, bashInput(root, c)); got != OpaqueShellDetail {
			t.Errorf("windows %q: got %q", c, got)
		}
	}
	setGOOS(t, "linux")
	g = New(testHost(root, nil))
	if got := ShellWriteRule(g, bashInput(root, `winpty ls`)); got == OpaqueShellDetail {
		t.Errorf("linux: winpty ls denied as opaque")
	}
}

func TestWindowsDevicesAndJunctions(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip(windowsOnly)
	}
	root := gitRepo(t)
	setGOOS(t, "windows")
	g := New(testHost(root, nil))
	for _, path := range []string{root + `\.plans\COM1`, root + `\.plans\nul.sqlite`, root + `\.plans\CON`} {
		if got := ShellWriteRule(g, bashInput(root, `sqlite3 '`+path+`' "SELECT 1"`)); got != ShellWriteDetail {
			t.Errorf("%q: got %q", path, got)
		}
	}
	target := filepath.Join(root, "src")
	junction := filepath.Join(root, ".plans", "j")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", junction, target).CombinedOutput(); err != nil {
		t.Skipf("mklink /J failed: %v %s", err, out)
	}
	if got := ShellWriteRule(g, bashInput(root, `sqlite3 '`+root+`\.plans\j\x.sqlite' "SELECT 1"`)); got != ShellWriteDetail {
		t.Errorf("junction: got %q", got)
	}
}

// TestAgiBelowJunction: agi run query runs in a project below a junction, and not where a junction leads
// into .plans.
func TestAgiBelowJunction(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip(windowsOnly)
	}
	root, links := gitRepo(t), t.TempDir()
	setGOOS(t, "windows")
	for name, target := range map[string]string{"up": filepath.Dir(root), "planted": filepath.Join(root, ".plans", "x"),
		"gone": filepath.Join(root, ".plans", "gone")} {
		if err := os.MkdirAll(target, 0o755); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(links, name), target).CombinedOutput(); err != nil {
			t.Skipf("mklink /J failed: %v %s", err, out)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, ".plans", "x", "y"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, ".plans", "gone")); err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(links, "up", filepath.Base(root))
	for dir, want := range map[string]string{
		project: "", filepath.Join(project, ".plans", "x"): AgiPlansDetail, filepath.Join(links, "planted", "y"): AgiPlansDetail,
		filepath.Join(links, "gone"): AgiPlansDetail, filepath.Join(links, "gone", "new"): AgiPlansDetail,
		filepath.Join(links, "planted"): AgiPlansDetail, filepath.Join(links, "planted", "new"): AgiPlansDetail,
		filepath.Join(project, ".plans", "new"): AgiPlansDetail, filepath.Join(project, "new"): "",
	} {
		if got := ShellWriteRule(New(testHost(dir, nil)), bashInput(dir, `agi run query "SELECT 1"`)); got != want {
			t.Errorf("%s: %q, want %q", dir, got, want)
		}
		wantGit := ""
		if want != "" {
			wantGit = GitPlansDetail
		}
		if got := ShellWriteRule(New(testHost(dir, nil)), bashInput(dir, `git status`)); got != wantGit {
			t.Errorf("git status in %s: %q, want %q", dir, got, wantGit)
		}
	}
	for _, name := range []string{"planted", "gone", `gone\new`} {
		command := `git -C '` + filepath.Join(links, name) + `' status`
		if got := ShellWriteRule(New(testHost(root, nil)), bashInput(root, command)); got != GitPlansDetail {
			t.Errorf("%s: %q", command, got)
		}
	}
}
