package cli

import "github.com/spf13/cobra"

// newPlanCompactCommand is `agi run plan compact`.
func newPlanCompactCommand() *cobra.Command {
	return unavailableCommand("compact", "fold the old events of a plan into a snapshot", "run plan compact")
}
