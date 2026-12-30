package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"time"

	"github.com/elvisgastelum/agent-config/internal/startup"
)

const (
	// reapplyTimeout bounds one re-apply run of a new binary.
	reapplyTimeout = 10 * time.Minute
	// maxReapplyDetail bounds how much of a failed run's output is quoted.
	maxReapplyDetail = 400
	// nothingToInstall is how `install` refuses a configuration without items the running version
	// knows. Published releases print it, so it is matched as text.
	nothingToInstall = "nothing to install yet"
)

// errNothingToReapply is a new binary that knows none of the saved items.
var errNothingToReapply = errors.New("nothing to re-apply")

// reapplyWith has exe, the binary that res installed over version from, re-apply the saved items and
// waits for it, whether it is newer or older than the running one. The binary stays when that fails:
// res.Warning then names the command to run, and the start-up marker makes the next start of the new
// binary retry. With nothing to re-apply it warns about nothing and returns false, unless force is
// set. The run cannot start another one: install never updates agi, and only Run and Restore call
// this.
func (o Options) reapplyWith(ctx context.Context, res *Result, exe, from string, force bool) (needed bool) {
	const retry = "run `agent-config install` to re-apply them"
	env := o.env()
	needed, err := startup.ForceReapply(env)
	if err != nil {
		res.Warning = fmt.Sprintf("could not record the re-apply of the installed items: %v; %s", err, retry)
		return true
	}
	if !needed && !force {
		return false
	}
	o.progress(StepReapply, "re-applying the installed items with v"+res.Version)
	run := o.reapply
	if run == nil {
		run = o.runReapply
	}
	res.Notes, err = run(ctx, exe)
	if err != nil && !errors.Is(err, errNothingToReapply) {
		res.Warning = fmt.Sprintf("v%s is installed, but it could not re-apply the installed items, which may still match v%s: %v; %s",
			res.Version, from, err, retry)
		return true
	}
	res.Reapplied = err == nil
	if err := startup.FinishReapply(env, res.Version); err != nil {
		res.Warning = fmt.Sprintf("could not record the finished re-apply: %v; the next start repeats it", err)
	}
	return true
}

// ReapplyCommand is the `install --yes` of exe that re-applies after a replaced binary: in the
// environment environ (nil: this process's) plus startup.EnvRefresh, so that it never counts as
// typed. It is killed when ctx ends.
func ReapplyCommand(ctx context.Context, exe string, environ []string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, exe, "install", "--yes")
	cmd.Env = environ
	cmd.Env = append(cmd.Environ(), startup.EnvRefresh+"=1")
	return cmd
}

// runReapply runs ReapplyCommand of exe, with no terminal and in o's environment. It returns the notes of the run, also when that failed.
func (o Options) runReapply(ctx context.Context, exe string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, reapplyTimeout)
	defer cancel()
	var environ []string
	if o.Env != nil {
		environ = o.Env.Environ()
	}
	cmd := ReapplyCommand(ctx, exe, environ)
	// A grandchild that keeps the output open does not hold up the update.
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	notes := reapplyNotes(string(out))
	if err == nil {
		return notes, nil
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 2 && strings.Contains(string(out), nothingToInstall) {
		return notes, errNothingToReapply
	}
	if ctx.Err() != nil {
		err = errors.Join(ctx.Err(), err)
	}
	return notes, fmt.Errorf("`install --yes` failed (%w)%s", err, lastLine(out))
}

// reapplyNotes picks the notes and warnings out of the output of install --yes. The start-up
// re-apply prints them as "agent-config: <note>" and install itself as "note <note>". Its own
// failure is left out: install repeats the work, and its result is what counts.
func reapplyNotes(out string) []string {
	var notes []string
	for line := range strings.Lines(out) {
		line = strings.TrimRight(line, "\r\n")
		note, ok := strings.CutPrefix(line, "agent-config: ")
		if !ok {
			note, ok = strings.CutPrefix(line, "note ")
		}
		// The start-up re-apply and install can say the same note.
		if ok && !strings.HasPrefix(note, "warning: start-up re-apply failed") && !slices.Contains(notes, note) {
			notes = append(notes, note)
		}
	}
	return notes
}

// lastLine is ": " and the last non-empty line of out, or "" when it has none.
func lastLine(out []byte) string {
	text := strings.TrimSpace(string(out))
	if i := strings.LastIndexByte(text, '\n'); i >= 0 {
		text = strings.TrimSpace(text[i+1:])
	}
	if text == "" {
		return ""
	}
	if r := []rune(text); len(r) > maxReapplyDetail {
		text = string(r[:maxReapplyDetail]) + "..."
	}
	return ": " + text
}
