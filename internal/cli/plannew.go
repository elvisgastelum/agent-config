package cli

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/plansettings"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// planNow is the clock `agi run plan new` reads; tests replace it.
var planNow = time.Now

// newPlanNewCommand is `agi run plan new <kind> <name> "<request>"`: it starts a JSON plan in the
// current checkout (or --project). Plans are JSON-only (decision 2026-12-17, RIG-124): it writes
// .plans/<MM-yyyy>/<name>/plan.json and nothing else, and the SQLite engine is built by the first
// agi run query. The tracker is "kaneo" when the plan settings track in Kaneo, else "store". It never
// opens the TUI.
func newPlanNewCommand() *cobra.Command {
	var project, prefix string
	cmd := &cobra.Command{
		Use: `new <kind> <name> "<request>"`,
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 3 {
				return usageErrorf("agi run plan new needs <kind> <name> \"<request>\"")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			if project == "" {
				wd, err := os.Getwd()
				if err != nil {
					return err
				}
				project = wd
			}
			store, err := openPlanStore(cmd, project)
			if err != nil {
				return err
			}
			s, err := plansettings.Load(newApp(cmd).Paths().ConfigPath(), project)
			if err != nil {
				return err
			}
			tracker := "store"
			if s.Tracking == plansettings.TrackingKaneo {
				tracker = "kaneo"
			}
			rep, err := store.New(cmd.Context(), planstore.NewOptions{
				Kind: args[0], Name: args[1], Request: args[2], Tracker: tracker, Prefix: prefix, Now: planNow(),
			})
			if err != nil {
				var taken *planstore.PrefixTakenError
				if errors.Is(err, planstore.ErrInvalidNew) || errors.As(err, &taken) {
					return &ExitError{Code: ExitUsage, Err: err}
				}
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "created %s in %s (tracker %s, ids %s-...)\n", rep.Plan.ID, rep.Plan.Dir, tracker, rep.Prefix)
			if rep.Hint != "" {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "hint: %s\n", rep.Hint)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&prefix, "prefix", "", "three letters that start the ids of the plan, such as RAG (default: made from the name)")
	cmd.Flags().StringVar(&project, "project", "", "project directory (default: the current directory)")
	return cmd
}
