package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/commands"
	"github.com/elvisgastelum/agent-config/internal/gitroot"
	"github.com/elvisgastelum/agent-config/internal/hooks/planningguard"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

// Every command of a repository that is connected to a plan repo syncs agi's clone of it: a fetch before the
// command and a push after it. It is not part of the preflight, which plan and query do not have. A sync that
// fails only warns: the command then works on the plans of this machine, and neither its output nor its exit
// code changes. Only a claim is decided by the push, so agi run claim says how it ended after it (afterSync).

// syncSecondsSetting is the setting (AGENT_CONFIG_SYNC_SECONDS) with the time limit of each half of a sync.
const syncSecondsSetting = "SYNC_SECONDS"

const maxSyncSeconds = 600

type planSyncKey struct{}

// planSync is the sync of one run of agi. sync is nil until syncBefore finds a clone.
type planSync struct {
	stderr io.Writer
	sync   *planrepo.Sync
	said   map[string]bool
	then   func() error // see afterSync
}

// afterSync has then run once the second half of the sync has ended, for a command whose result only the push
// decides. The error of then becomes the one of a command that had none.
func afterSync(cmd *cobra.Command, then func() error) error {
	if p, ok := cmd.Context().Value(planSyncKey{}).(*planSync); ok {
		p.then = then
		return nil
	}
	return then()
}

// withPlanSync returns the context in which the command runs, and what to call when it has ended.
func withPlanSync(stderr io.Writer) (ctx context.Context, after func() error) {
	p := &planSync{stderr: stderr, said: map[string]bool{}}
	return context.WithValue(context.Background(), planSyncKey{}, p), func() error {
		if p.sync != nil {
			_ = p.run(p.sync.After) // the command has ended, so an interrupt ends agi anyway
		}
		if p.then == nil {
			return nil
		}
		return p.then()
	}
}

// syncBefore finds the clone of the plan repo of the command's folder and brings it up to date. It fails only
// when the person stops agi meanwhile.
func syncBefore(cmd *cobra.Command, args []string) error {
	p, ok := cmd.Context().Value(planSyncKey{}).(*planSync)
	if !ok || !syncs(cmd, args) {
		return nil
	}
	host := paths.FromOS()
	clone := connectedClone(host.DataDir(), projectOf(cmd))
	if clone == nil {
		return nil
	}
	limit, err := syncLimit(host.Setting(syncSecondsSetting))
	if err != nil {
		p.warn(err.Error())
	}
	planning, known := planningRun(host)
	if !known {
		p.warn("agi cannot find the transcript of this Claude Code session, so it cannot tell whether planning is on; it pushes nothing to the plan repo, and the next command outside the session does")
	}
	p.sync = clone.NewSync(planning || !known, limit)
	return p.run(p.sync.Before)
}

// syncs reports whether the command syncs: all do, except the ones that run by themselves (noSync), help, an
// unknown command, a dry run, which promises no writes, and the commands of plan repo: create and connect
// bring it up to date themselves, since they also run where no settings file names it yet.
func syncs(cmd *cobra.Command, args []string) bool {
	path, reg := registrationOf(cmd)
	switch path {
	case "":
		if len(args) > 0 || !stdioIsTerminal() {
			return false // an unknown command, or the help text
		}
	case helpStandIn, commands.Run: // agi run lists the commands or refuses an unknown one
		return false
	}
	if cmd.Name() == planRepoCommand || cmd.HasParent() && cmd.Parent().Name() == planRepoCommand {
		return false
	}
	dry := cmd.Flags().Lookup("dry-run")
	return !reg.noSync && (dry == nil || dry.Value.String() != "true")
}

// projectOf is the folder that the command works on.
func projectOf(cmd *cobra.Command) string {
	if f := cmd.Flags().Lookup("project"); f != nil && f.Value.String() != "" {
		return f.Value.String()
	}
	return "."
}

// connectedClone is the managed clone of the plan repo that the repository of dir names, nil without one. It
// starts git only when a settings file above dir names a plan repo and this machine has a clone, so other
// repositories pay nothing. What is wrong with the settings is for the command to say.
func connectedClone(dataDir, dir string) *planrepo.Clone {
	if _, err := os.Lstat(planrepo.ReposDir(dataDir)); err != nil {
		return nil
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return nil
	}
	for at := dir; ; at = filepath.Dir(at) {
		if c, err := planrepo.Find(dataDir, at); err != nil || c != nil {
			break
		}
		if at == filepath.Dir(at) {
			return nil
		}
	}
	info, err := gitroot.Resolve(dir)
	if err != nil {
		return nil
	}
	c, err := planrepo.Find(dataDir, info.Root)
	if err != nil || c == nil {
		return nil
	}
	var none *planrepo.NoCloneError
	if errors.As(c.Check(), &none) {
		return nil
	}
	return c
}

// run runs one half of the sync and prints what the user should know, each message once. It fails only when
// the person stops agi: git runs without the terminal, so an interrupt, or a closed window, reaches agi alone.
func (p *planSync) run(half func(context.Context) error) error {
	var stops []os.Signal
	for _, sig := range []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP} {
		if !signal.Ignored(sig) { // as under nohup
			stops = append(stops, sig)
		}
	}
	ctx, stop := context.WithCancel(context.Background())
	if len(stops) > 0 { // without any, NotifyContext would take all signals
		ctx, stop = signal.NotifyContext(ctx, stops...)
	}
	defer stop()
	err := half(ctx)
	if ctx.Err() != nil {
		p.sync = nil
		p.warn("the sync with the plan repo was stopped; the next command does the rest")
		return &ExitError{Code: ExitCancelled, Err: ErrCancelled}
	}
	for _, note := range p.sync.Notes() {
		p.warn(note)
	}
	if err != nil {
		p.warn(err.Error())
	}
	return nil
}

func (p *planSync) warn(text string) {
	text = strings.ReplaceAll(planrepo.Redact(text), "\n", " ") // it may name a file or repeat what git said
	if !p.said[text] {
		p.said[text] = true
		_, _ = fmt.Fprintf(p.stderr, "warning: %s\n", text)
	}
}

func syncLimit(setting string) (time.Duration, error) {
	if setting == "" {
		return planrepo.DefaultSyncLimit, nil
	}
	n, err := strconv.Atoi(setting)
	if err != nil || n < 1 || n > maxSyncSeconds {
		return planrepo.DefaultSyncLimit, fmt.Errorf("AGENT_CONFIG_%s must be a number of seconds from 1 to %d; agi uses %d",
			syncSecondsSetting, maxSyncSeconds, int(planrepo.DefaultSyncLimit.Seconds()))
	}
	return time.Duration(n) * time.Second, nil
}

// planningRun reports whether agi runs in a session of Claude Code in which planning is on, by the same
// transcript as the planning guard. No other runtime has that guard. When the transcript is not there, known
// is false and nobody can tell.
func planningRun(host paths.Paths) (active, known bool) {
	id := host.Var("CLAUDE_CODE_SESSION_ID")
	if id == "" {
		return false, host.Var("CLAUDECODE") == ""
	}
	projects := filepath.Join(host.ClaudeDir(), "projects")
	dirs, err := os.ReadDir(projects)
	if err != nil || id != filepath.Base(id) {
		return false, false
	}
	for _, dir := range dirs {
		f, err := os.Open(filepath.Join(projects, dir.Name(), id+".jsonl"))
		if err != nil {
			continue
		}
		known = true
		active = planningguard.PlanningActive(f) || active
		_ = f.Close()
	}
	return active, known
}
