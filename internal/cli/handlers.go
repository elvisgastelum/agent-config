package cli

import "github.com/spf13/cobra"

// handlers binds each top-level command of the command table (internal/commands) to the function
// that builds its cobra command.
func handlers() map[string]func() *cobra.Command {
	return map[string]func() *cobra.Command{
		"install":            newInstallCommand,
		"catalog":            newCatalogCommand,
		"status":             newStatusCommand,
		"doctor":             newDoctorCommand,
		"config":             newConfigCommand,
		"products":           newProductsCommand,
		"company":            newCompanyCommand,
		"prd":                newPrdCommand,
		"sprint":             newSprintCommand,
		"uninstall":          newUninstallCommand,
		finishUpgradeCommand: newFinishUpgradeCommand,
		"self-update":        newSelfUpdateCommand,
		"fix-claude-code":    newFixClaudeCodeCommand,
		"delegate":           newDelegateCommand,
		"hook":               newHookCommand,
		"statusline":         newStatuslineCommand,
		"plan":               newPlanCommand,
		"query":              newQueryCommand,
	}
}
