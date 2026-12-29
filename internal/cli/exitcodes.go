package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/commands"
)

// Exit codes mirror the TypeScript CLI.
const (
	// ExitOK means success.
	ExitOK = 0
	// ExitFailure means a step failed or a generic error occurred.
	ExitFailure = 1
	// ExitUsage means a usage error, a bad flag or argument, or a refusal without --yes.
	ExitUsage = 2
	// ExitPartial means uninstall kept files the user edited, or delegate ended partial or escalate.
	ExitPartial = 3
	// ExitNested means delegate refused because it is already running inside an agent it started.
	ExitNested = 4
	// ExitCancelled means the user cancelled at a prompt.
	ExitCancelled = 130
)

// ErrCancelled reports that the user cancelled at a prompt.
var ErrCancelled = errors.New("cancelled")

// ExitError carries a process exit code with its underlying error.
type ExitError struct {
	Code int
	Err  error
}

// Error returns the underlying error message.
func (e *ExitError) Error() string {
	if e.Err == nil {
		return fmt.Sprintf("exit status %d", e.Code)
	}
	return e.Err.Error()
}

// Unwrap returns the underlying error.
func (e *ExitError) Unwrap() error { return e.Err }

// usageErrorf builds an ExitUsage error from a format string.
func usageErrorf(format string, args ...any) error {
	return &ExitError{Code: ExitUsage, Err: fmt.Errorf(format, args...)}
}

// notImplemented builds the error returned by commands not ported yet.
func notImplemented(name string) error {
	return &ExitError{Code: ExitFailure, Err: fmt.Errorf("%s: not implemented yet", name)}
}

// unavailableCommand is a command that the command table already has and no code fills yet: it
// takes any words, says so, changes nothing and exits 1. It is hidden, so `agi run` does not
// list it. path is the command after `agi`. register adds its Short, with unavailableSuffix.
func unavailableCommand(use, path string) *cobra.Command {
	return &cobra.Command{
		Use:    use,
		Hidden: true,
		Args:   cobra.ArbitraryArgs,
		RunE: func(*cobra.Command, []string) error {
			return &ExitError{Code: ExitFailure, Err: fmt.Errorf("`agi %s` is not available yet; it changed nothing", path)}
		},
	}
}

// ExitCode maps an error to a process exit code.
func ExitCode(err error) int {
	if err == nil {
		return ExitOK
	}
	if errors.Is(err, ErrCancelled) || errors.Is(err, context.Canceled) {
		return ExitCancelled
	}
	var ee *ExitError
	if errors.As(err, &ee) {
		return ee.Code
	}
	var ue *app.UsageError
	if errors.As(err, &ue) {
		return ExitUsage
	}
	return ExitFailure
}

// guideLine is the line after the help line of a usage error: the guide page of the command args
// name, or the list when they name none. It is empty for guide itself and for a command only a
// runtime runs, since no agent or person reads their errors for a way on.
func guideLine(args []string) string {
	words := commandWords(args)
	if len(words) > 0 && strings.HasPrefix(words[0], "-") {
		words = nil // after "--" it is a word, not an option that Find may skip
	}
	// Cobra resolves aliases and flags between words. A refused old name is not in its tree, so
	// the words stay for the command table.
	if c, _, err := NewRootCommand().Find(words); err == nil {
		path, _ := registrationOf(c)
		if _, _, _, ok := commands.Find(strings.Fields(path)); ok {
			words = strings.Fields(path)
		}
	}
	page := guideList
	if path, _, _, ok := commands.Find(words); ok {
		page = topName(path)
		_, c, _, _ := commands.Find([]string{page})
		if c.RuntimeRun || page == commands.Guide {
			return ""
		}
	}
	return "Read the guide: agi guide " + page + "\n"
}
