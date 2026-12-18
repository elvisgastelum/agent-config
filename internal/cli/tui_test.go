package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
)

// withTerminal makes the no-argument branch see a terminal and records runTUI calls.
func withTerminal(t *testing.T, isTTY bool, code error) *int {
	t.Helper()
	oldTTY, oldMintty, oldRun := stdioIsTerminal, stdioIsMintty, runTUI
	t.Cleanup(func() { stdioIsTerminal, stdioIsMintty, runTUI = oldTTY, oldMintty, oldRun })
	calls := 0
	stdioIsTerminal = func() bool { return isTTY }
	stdioIsMintty = func() bool { return false }
	runTUI = func(*cobra.Command) error { calls++; return code }
	return &calls
}

func TestNoArgsInATerminalOpensTheTUI(t *testing.T) {
	contentEnv(t)
	calls := withTerminal(t, true, nil)
	code, out, errs := run()
	if code != ExitOK || out != "" || errs != "" || *calls != 1 {
		t.Errorf("code=%d stdout=%q stderr=%q calls=%d", code, out, errs, *calls)
	}
}

func TestTUICtrlCExitsCancelled(t *testing.T) {
	contentEnv(t)
	withTerminal(t, true, exitPrinted(ExitCancelled))
	if code, _, errs := run(); code != ExitCancelled || errs != "" {
		t.Errorf("code=%d stderr=%q", code, errs)
	}
}

func TestNoArgsWithoutATerminalKeepsHelp(t *testing.T) {
	contentEnv(t)
	calls := withTerminal(t, false, nil)
	if code, _, _ := run(); code != ExitUsage || *calls != 0 {
		t.Errorf("code=%d calls=%d", code, *calls)
	}
}

func TestNoArgsInMinttyPrintsWhatToRunInstead(t *testing.T) {
	contentEnv(t)
	calls := withTerminal(t, false, nil)
	stdioIsMintty = func() bool { return true }
	code, out, errs := run()
	if code != ExitUsage || out != "" || errs != tuiapp.MinttyMessage || *calls != 0 {
		t.Errorf("code=%d stdout=%q stderr=%q calls=%d", code, out, errs, *calls)
	}
}

func TestUnknownCommandInATerminalIsStillAUsageError(t *testing.T) {
	contentEnv(t)
	calls := withTerminal(t, true, nil)
	if code, _, _ := run("nope"); code != ExitUsage || *calls != 0 {
		t.Errorf("code=%d calls=%d", code, *calls)
	}
}

// withRunApp stubs runApp and returns the options of the last call.
func withRunApp(t *testing.T) *tuiapp.Options {
	t.Helper()
	oldTTY, oldMintty, oldApp := stdioIsTerminal, stdioIsMintty, runApp
	t.Cleanup(func() { stdioIsTerminal, stdioIsMintty, runApp = oldTTY, oldMintty, oldApp })
	stdioIsTerminal = func() bool { return true }
	stdioIsMintty = func() bool { return false }
	var got tuiapp.Options
	runApp = func(opts tuiapp.Options) (int, error) { got = opts; return 0, nil }
	return &got
}

// sameDir fails unless both paths are the same directory, symlinks resolved.
func sameDir(t *testing.T, got, want string) {
	t.Helper()
	g, _ := filepath.EvalSymlinks(got)
	w, _ := filepath.EvalSymlinks(want)
	if g != w {
		t.Errorf("project = %q, want %q", got, want)
	}
}

func TestTUIProjectIsTheProjectFlag(t *testing.T) {
	dir := t.TempDir()
	contentEnv(t)
	got := withRunApp(t)
	if code, _, errs := run("--project", dir); code != ExitOK || errs != "" {
		t.Fatalf("code=%d stderr=%q", code, errs)
	}
	sameDir(t, got.Project, dir)
}

func TestTUIProjectDefaultsToTheCurrentDirectory(t *testing.T) {
	inEmptyRepo(t) // before contentEnv, which empties PATH and so hides git
	contentEnv(t)
	got := withRunApp(t)
	if code, _, errs := run(); code != ExitOK || errs != "" {
		t.Fatalf("code=%d stderr=%q", code, errs)
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	sameDir(t, got.Project, wd)
}

func TestTUIProjectFlagIsMadeAbsolute(t *testing.T) {
	inEmptyRepo(t)
	contentEnv(t)
	got := withRunApp(t)
	if code, _, errs := run("--project", "."); code != ExitOK || errs != "" {
		t.Fatalf("code=%d stderr=%q", code, errs)
	}
	if !filepath.IsAbs(got.Project) {
		t.Fatalf("project = %q, want an absolute path", got.Project)
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	sameDir(t, got.Project, wd)
}

// --project that is not a directory is refused before the app opens.
func TestTUIProjectMustBeADirectory(t *testing.T) {
	contentEnv(t)
	root := t.TempDir()
	file := filepath.Join(root, "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{"a file": file, "a missing path": filepath.Join(root, "missing")} {
		t.Run(name, func(t *testing.T) {
			calledApp := false
			withRunApp(t)
			runApp = func(tuiapp.Options) (int, error) { calledApp = true; return 0, nil }
			code, _, errs := run("--project", path)
			want := "--project " + path + " is not a directory"
			if code != ExitUsage || !strings.Contains(errs, want) || calledApp {
				t.Errorf("code=%d stderr=%q calledApp=%v, want %q", code, errs, calledApp, want)
			}
		})
	}
}

// --project still needs an item on every command but the bare one.
func TestProjectStillNeedsAnItemOnOtherCommands(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"apply", []string{"apply", "--project", dir}, "--project only applies to install or uninstall <item>"},
		{"unknown command", []string{"--project", dir, "foo"}, "--project only applies to install or uninstall <item>"},
		{"help", []string{"help", "--project", dir}, "--project only applies to install or uninstall <item>"},
		{"bare with --url", []string{"--project", dir, "--url", "https://k.example.com"}, "--url only applies to install (or apply) <item>"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			contentEnv(t)
			calledApp := false
			withRunApp(t)
			runApp = func(tuiapp.Options) (int, error) { calledApp = true; return 0, nil }
			code, out, errs := run(c.args...)
			if code != ExitUsage || !strings.Contains(errs, c.want) || calledApp {
				t.Errorf("code=%d stdout=%q stderr=%q calledApp=%v, want %q", code, out, errs, calledApp, c.want)
			}
		})
	}
}

// Bare --project without a terminal keeps the no-TTY refusal and never opens the app.
func TestProjectWithoutATerminalIsRefused(t *testing.T) {
	contentEnv(t)
	calledApp := false
	withRunApp(t)
	stdioIsTerminal = func() bool { return false }
	stdioIsMintty = func() bool { return false }
	runApp = func(tuiapp.Options) (int, error) { calledApp = true; return 0, nil }
	code, _, errs := run("--project", t.TempDir())
	if code != ExitUsage || !strings.Contains(errs, "no terminal for the TUI") || calledApp {
		t.Errorf("code=%d stderr=%q calledApp=%v", code, errs, calledApp)
	}
}
