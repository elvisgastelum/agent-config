package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/mcpserver"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planstore"
	"github.com/elvisgastelum/agent-config/internal/version"
)

func init() {
	// noSync: the sync around a command would run once, before the server answers, and Codex gives a server 10
	// seconds to start. Each call of a tool syncs instead.
	register("mcp", registration{build: newMCPCommand, ownArgs: true, noSync: true, fromSettings: true})
}

// maxServerSync is the longest that a call of a tool waits for the sync, whatever AGENT_CONFIG_SYNC_SECONDS says: the
// runtime gives the call up after a time of its own.
const maxServerSync = 30 * time.Second

// newMCPCommand is `agi run mcp`, which the runtime of an agent starts in the folder of its session.
func newMCPCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "mcp",
		Short: "serve the team's plans to an agent over stdio (MCP)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			host := paths.FromOS()
			warn := func(text string) {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", strings.ReplaceAll(planrepo.Redact(text), "\n", " "))
			}
			return mcpserver.Serve(ctx, io.NopCloser(cmd.InOrStdin()), writeOnly{cmd.OutOrStdout()}, mcpserver.Options{
				Version: version.Version,
				DataDir: host.DataDir(),
				Warn:    warn,
				Open: func(ctx context.Context) (planstore.Store, error) {
					wd, err := os.Getwd()
					if err != nil {
						return planstore.Store{}, err
					}
					store, err := planstore.OpenStore(ctx, host.DataDir(), wd)
					if err == nil && store.Notice != "" {
						warn(store.Notice)
					}
					return store, err
				},
				Fetch: func(ctx context.Context, limit time.Duration) bool {
					fresh, _ := fetchForServer(ctx, host, limit, warn)
					return fresh
				},
				FetchToWrite: func(ctx context.Context, limit time.Duration) (bool, func(context.Context, time.Duration)) {
					return fetchForServer(ctx, host, limit, warn)
				},
			})
		},
	}
}

// fetchForServer is the first half of the sync of a command: it commits what is left and brings in what others pushed.
// push is the second half, for a tool that wrote; without it nothing is pushed, and the next command does that. What a
// person should know stays for that command too, because few runtimes show what a server writes to stderr.
//
// push does not ask whether the session is planning, as a command does (planningRun). The guards deny the tools that write
// before a call gets here, and the server cannot tell by itself: Claude Code keeps it running after /clear with the id of
// the session before, which is the way out of planning.
func fetchForServer(ctx context.Context, host paths.Paths, most time.Duration, warn func(string)) (fresh bool, push func(context.Context, time.Duration)) {
	clone := planrepo.Connected(host.DataDir(), ".")
	if clone == nil {
		return true, func(context.Context, time.Duration) {}
	}
	limit, err := syncLimit(host.Setting(syncSecondsSetting))
	if err != nil {
		warn(err.Error())
	}
	limit = min(limit, maxServerSync)
	sync := clone.NewSync(false, min(limit, most))
	half := func(ctx context.Context, work func(context.Context) error) bool {
		failed := work(ctx)
		if failed != nil {
			warn(failed.Error())
		}
		if err := sync.KeepNotes(); err != nil {
			warn(err.Error())
		}
		return failed == nil
	}
	return half(ctx, sync.Before), func(ctx context.Context, most time.Duration) {
		sync.Limit(min(limit, most))
		half(ctx, sync.After)
	}
}

// writeOnly is an output that the server does not close: it belongs to the process.
type writeOnly struct{ io.Writer }

func (writeOnly) Close() error { return nil }
