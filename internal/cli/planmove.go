package cli

import "github.com/spf13/cobra"

// newPlanMoveCommand is `agi run plan move`.
func newPlanMoveCommand() *cobra.Command {
	return unavailableCommand("move", "copy the plans of this repository into the plan repo", "run plan move")
}
