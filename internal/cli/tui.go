package cli

import (
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"

	// The flows the app opens register themselves in init.
	_ "github.com/elvisgastelum/agent-config/internal/tui/admin"
	_ "github.com/elvisgastelum/agent-config/internal/tui/catalog"
	_ "github.com/elvisgastelum/agent-config/internal/tui/configscreen"
	_ "github.com/elvisgastelum/agent-config/internal/tui/ladder"
	_ "github.com/elvisgastelum/agent-config/internal/tui/macfix"
)

// stdioIsTerminal reports whether stdin and stdout are both a terminal, as TS checks
// process.stdin.isTTY && process.stdout.isTTY before opening the TUI.
var stdioIsTerminal = func() bool {
	return term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd()))
}

// stdioIsMintty reports whether agi runs in mintty (Git Bash's own window), where the TUI
// cannot open; a seam for tests, like stdioIsTerminal.
var stdioIsMintty = func() bool {
	return tuiapp.NewTerminal().Mintty()
}

// runApp runs the full-screen app; a seam for tests, like stdioIsTerminal.
var runApp = tuiapp.Run

// tuiProject is the directory the app acts on: the --project value made absolute, else the
// current directory. A --project value that is not a directory is a usage error, worded as
// install --project words it.
func tuiProject(cmd *cobra.Command) (string, error) {
	v := newFlagValues(cmd)
	if p := projectFlag(v); p != nil && *p != "" {
		dir, err := filepath.Abs(*p)
		if err != nil {
			return "", err
		}
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			return "", usageErrorf("--project %s is not a directory", dir)
		}
		return dir, nil
	}
	return os.Getwd()
}

// runTUI opens the full-screen app on the terminal; results go to stdout after it quits.
var runTUI = func(cmd *cobra.Command) error {
	dir, err := tuiProject(cmd)
	if err != nil {
		return err
	}
	a := newApp(cmd)
	code, err := runApp(tuiapp.Options{
		App:     a,
		Project: dir,
		Getenv:  a.Paths().Var,
		In:      os.Stdin,
		Out:     os.Stdout,
		Stdout:  cmd.OutOrStdout(),
	})
	if err != nil {
		return err
	}
	if code == tuiapp.ExitCancelled {
		return exitPrinted(ExitCancelled)
	}
	return nil
}
