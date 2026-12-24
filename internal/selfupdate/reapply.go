package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/elvisgastelum/agent-config/internal/startup"
)

const (
	// reapplyTimeout bounds one re-apply run of a new binary.
	reapplyTimeout = 10 * time.Minute
	// maxReapplyDetail bounds how much of a failed run's output is quoted.
	maxReapplyDetail = 400
)

// reapplyWith has the binary that res installed re-apply the saved items and
// waits for it, whether it is newer or older than the running one. The binary
// stays when that fails: res.Warning then names the command to run, and the
// start-up marker makes the next start of the new binary retry.
func (o Options) reapplyWith(ctx context.Context, res *Result, c Check) {
	const retry = "run `agent-config install` to re-apply them"
	env := o.env()
	needed, err := startup.ForceReapply(env)
	if err != nil {
		res.Warning = fmt.Sprintf("could not record the re-apply of the installed items: %v; %s", err, retry)
		return
	}
	if !needed {
		return
	}
	// The marker is written now, so a failure to write it before this does not matter.
	res.Warning = ""
	o.progress(StepReapply, "re-applying the installed items with v"+res.Version)
	run := o.reapply
	if run == nil {
		run = o.runReapply
	}
	if err := run(ctx, c.Install.Executable); err != nil {
		res.Warning = fmt.Sprintf("v%s is installed, but it could not re-apply the installed items, which may still match v%s: %v; %s",
			res.Version, c.Current, err, retry)
		return
	}
	res.Reapplied = true
	if err := startup.FinishReapply(env, res.Version); err != nil {
		res.Warning = fmt.Sprintf("could not record the finished re-apply: %v; the next start repeats it", err)
	}
}

// runReapply runs exe install --yes, with no terminal and in o's environment.
func (o Options) runReapply(ctx context.Context, exe string) error {
	ctx, cancel := context.WithTimeout(ctx, reapplyTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "install", "--yes")
	if o.Env != nil {
		cmd.Env = o.Env.Environ()
	}
	// A grandchild that keeps the output open does not hold up the update.
	cmd.WaitDelay = 5 * time.Second
	out, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		err = errors.Join(ctx.Err(), err)
	}
	return fmt.Errorf("`install --yes` failed (%w)%s", err, lastLine(out))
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
