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
				Fetch: func(ctx context.Context, limit time.Duration) bool { return fetchForServer(ctx, host, limit, warn) },
			})
		},
	}
}

// fetchForServer is the first half of the sync of a command: it commits what is left and brings in what others pushed.
// It never pushes: the next command does. What a person should know stays for that command too, because few runtimes
// show what a server writes to stderr.
func fetchForServer(ctx context.Context, host paths.Paths, most time.Duration, warn func(string)) bool {
	clone := planrepo.Connected(host.DataDir(), ".")
	if clone == nil {
		return true
	}
	limit, err := syncLimit(host.Setting(syncSecondsSetting))
	if err != nil {
		warn(err.Error())
	}
	sync := clone.NewSync(true, min(limit, maxServerSync, most))
	failed := sync.Before(ctx)
	if failed != nil {
		warn(failed.Error())
	}
	if err := sync.KeepNotes(); err != nil {
		warn(err.Error())
	}
	return failed == nil
}

// writeOnly is an output that the server does not close: it belongs to the process.
type writeOnly struct{ io.Writer }

func (writeOnly) Close() error { return nil }
