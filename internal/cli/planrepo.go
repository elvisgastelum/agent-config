package cli

import "github.com/spf13/cobra"

// newPlanRepoCommand is `agi run plan repo`, the parent of create and connect.
func newPlanRepoCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:    "repo",
		Hidden: true,
		Args:   cobra.ArbitraryArgs,
		RunE: func(*cobra.Command, []string) error {
			return usageErrorf("agi run plan repo needs create or connect")
		},
	}
	cmd.AddCommand(newPlanRepoCreateCommand(), newPlanRepoConnectCommand())
	return cmd
}

// newPlanRepoCreateCommand is `agi run plan repo create`.
func newPlanRepoCreateCommand() *cobra.Command {
	return unavailableCommand("create", "run plan repo create")
}

// newPlanRepoConnectCommand is `agi run plan repo connect`.
func newPlanRepoConnectCommand() *cobra.Command {
	return unavailableCommand("connect", "run plan repo connect")
}
