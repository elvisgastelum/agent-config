package cli

import "github.com/spf13/cobra"

func init() {
	register("mcp", registration{build: newMCPCommand, ownArgs: true})
}

// newMCPCommand is `agi run mcp`.
func newMCPCommand() *cobra.Command {
	return unavailableCommand("mcp", "serve the tracking tools over stdio", "run mcp")
}
