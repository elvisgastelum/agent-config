package cli

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

// newPlanRepoCommand is `agi run plan repo`, the parent of create, connect and allow-secret.
func newPlanRepoCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:    "repo",
		Short:  "create the plan repo of a team, or connect this repository to it",
		Hidden: true,
		Args:   cobra.ArbitraryArgs,
		RunE: func(*cobra.Command, []string) error {
			return usageErrorf("agi run plan repo needs create, connect or allow-secret")
		},
	}
	cmd.AddCommand(newPlanRepoCreateCommand(), newPlanRepoConnectCommand(), newPlanRepoAllowSecretCommand())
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

// askPerson returns the question to a person at the terminal, nil without one; tests replace it.
var askPerson = func() planrepo.Ask {
	return planrepo.AskInTerminal(os.Stdin, os.Stderr, paths.FromOS().Environ())
}

// newPlanRepoAllowSecretCommand is `agi run plan repo allow-secret <file>`: a person says that what the secret
// scan found in a file is no secret.
func newPlanRepoAllowSecretCommand() *cobra.Command {
	var project string
	cmd := &cobra.Command{
		Use:   "allow-secret <file>",
		Short: "allow what the secret scan of the plan repo wrongly takes for a secret in a file",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 1 {
				return usageErrorf("agi run plan repo allow-secret needs one file")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := openPlanStore(cmd, project)
			if err != nil {
				return err
			}
			if store.Repo == nil {
				return usageErrorf("this repository is not connected to a plan repo; the secret scan runs only there")
			}
			n, err := store.Repo.AllowSecrets(cmd.Context(), args[0], askPerson())
			if err != nil {
				return err
			}
			if n == 0 {
				_, _ = fmt.Fprintln(cmd.OutOrStdout(), "nothing to allow: the secret scan does not stop this file")
				return nil
			}
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "allowed on this machine: %d\n", n)
			return nil
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "project directory (default: the current directory)")
	return cmd
}
