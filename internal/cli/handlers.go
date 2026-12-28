package cli

import (
	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/commands"
)

// registration is what a command's file tells the CLI about it.
type registration struct {
	build func() *cobra.Command
	// oldName keeps an item command also at the top level, as `agi products`, until it moves under `agi run` only.
	oldName bool
	// fromSettings marks a command that a runtime's settings run, not a person: see requireInstalled.
	fromSettings bool
	// ownArgs marks a command that parses its own arguments: no global flag table and no
	// preflight, so it never prints notices, writes config or re-applies on the way.
	ownArgs bool
	// skipReapply marks a command that has the preflight without the start-up re-apply.
	skipReapply bool
	// refuseFlags refuses the global flags that do not apply to the command, instead of
	// refuseOthersFlags.
	refuseFlags func(v flagValues) error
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
		"install":     newInstallCommand,
		"status":      newStatusCommand,
		"doctor":      newDoctorCommand,
		"config":      newConfigCommand,
		"uninstall":   newUninstallCommand,
		"self-update": newSelfUpdateCommand,
		commands.Run:  newRunCommand,
	} {
		register(name, registration{build: build})
	}
	// The planning guard lets it pass as a read, so it may not write installed files on the way.
	register("catalog", registration{build: newCatalogCommand, skipReapply: true})
	// It does the take-over itself.
	register(finishUpgradeCommand, registration{build: newFinishUpgradeCommand, skipReapply: true})
}

// registrationOf returns the registration that cmd falls under, also when cmd is a subcommand,
// and the full path of the registered command after `agi`, such as "status" or "run plan". The
// path is empty for the root, and the registration is for what no file registers.
func registrationOf(cmd *cobra.Command) (path string, r registration) {
	root := cmd.Root()
	top := topCommand(root, cmd)
	if top == root {
		return "", registration{}
	}
	path = top.Name()
	if top.Parent() != root {
		path = commands.Run + " " + path
	}
	return path, registry[top.Name()]
}

// typedName is how a person types a registered command after `agi`: an item command without its
// old name goes under `agi run`.
func typedName(name string) string {
	if _, c, _, ok := commands.Find([]string{name}); ok && !c.Core() && !registry[name].oldName {
		return commands.Run + " " + name
	}
	return name
}
