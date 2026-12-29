package cli

import "github.com/spf13/cobra"

// newPlanCompactCommand is `agi run plan compact`.
func newPlanCompactCommand() *cobra.Command {
	return unavailableCommand("compact", "run plan compact")
}
