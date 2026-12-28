package cli

import "github.com/spf13/cobra"

func init() {
	register("claim", registration{build: newClaimCommand, ownArgs: true})
}

// newClaimCommand is `agi run claim`.
func newClaimCommand() *cobra.Command {
	return unavailableCommand("claim", "claim a ticket for this session", "run claim")
}
