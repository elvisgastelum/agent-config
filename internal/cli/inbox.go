package cli

import "github.com/spf13/cobra"

func init() {
	register("inbox", registration{build: newInboxCommand, ownArgs: true})
}

// newInboxCommand is `agi run inbox`.
func newInboxCommand() *cobra.Command {
	return unavailableCommand("inbox", "show what changed for this session", "run inbox")
}
