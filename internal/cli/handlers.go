package cli

import (
	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/commands"
)

// registration is what a command's file tells the CLI about it.
type registration struct {
	build func() *cobra.Command
	// oldName keeps an item command also at the top level, as `agi plan`, until it moves under `agi run` only.
	oldName bool
	// fromSettings marks a command that a runtime's settings run, not a person: see requireInstalled.
	fromSettings bool
	// usage is its lines in the help text; none for a command people do not type.
	usage []usageLine
	// flags is its section of the help text, "" for none. Commands may share one; it is printed once.
	flags string
}

// registry binds each top-level command of the command table (internal/commands) to what its
// file says about it.
var registry = map[string]registration{}

// register adds a command to the registry.
func register(name string, r registration) {
	if _, ok := registry[name]; ok {
		panic("cli: the command " + name + " is registered twice")
	}
	registry[name] = r
}

// The core commands register here; each item command does in its own file.
func init() {
	for name, build := range map[string]func() *cobra.Command{
		"install":            newInstallCommand,
		"catalog":            newCatalogCommand,
		"status":             newStatusCommand,
		"doctor":             newDoctorCommand,
		"config":             newConfigCommand,
		"uninstall":          newUninstallCommand,
		finishUpgradeCommand: newFinishUpgradeCommand,
		"self-update":        newSelfUpdateCommand,
		commands.Run:         newRunCommand,
	} {
		register(name, registration{build: build})
	}
}
