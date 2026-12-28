package cli

import "github.com/spf13/cobra"

// newPlanRepoCommand is `agi run plan repo`, the parent of create and connect.
func newPlanRepoCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:    "repo",
		Short:  "create the plan repo of a team, or connect this repository to it",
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
	return unavailableCommand("create", "turn an empty git remote into a plan repo", "run plan repo create")
}

// newPlanRepoConnectCommand is `agi run plan repo connect`.
func newPlanRepoConnectCommand() *cobra.Command {
	return unavailableCommand("connect", "connect this repository to a plan repo", "run plan repo connect")
}
