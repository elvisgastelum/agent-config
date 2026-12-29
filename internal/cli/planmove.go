package cli

import "github.com/spf13/cobra"

// newPlanMoveCommand is `agi run plan move`.
func newPlanMoveCommand() *cobra.Command {
	return unavailableCommand("move", "run plan move")
}
