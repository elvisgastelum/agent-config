package cli

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/gitroot"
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
	var project string
	cmd := &cobra.Command{
		Use:   `new <kind> <name> "<request>"`,
		Short: "start a JSON plan",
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
			info, err := gitroot.Resolve(project)
			if err != nil {
				if errors.Is(err, gitroot.ErrNotInRepo) || errors.Is(err, gitroot.ErrNoWorkTree) {
					err = &planstore.NotInRepoError{Dir: project, Err: err}
				}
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
			rep, err := planstore.NewPlan(cmd.Context(), info, planstore.NewOptions{
				Kind: args[0], Name: args[1], Request: args[2], Tracker: tracker, Now: planNow(),
			})
			if err != nil {
				if errors.Is(err, planstore.ErrInvalidNew) {
					return &ExitError{Code: ExitUsage, Err: err}
				}
				return err
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "created %s in %s (tracker %s)\n", rep.Plan.ID, rep.Plan.Dir, tracker)
			return nil
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "project directory (default: the current directory)")
	return cmd
}
