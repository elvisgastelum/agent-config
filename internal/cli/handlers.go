package cli

import (
	"slices"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/commands"
)

// registration is what a command's file tells the CLI about it.
type registration struct {
	build func() *cobra.Command
	// fromSettings marks a command that a runtime's settings run, not a person: see requireInstalled.
	fromSettings bool
	// ownArgs marks a command that parses its own arguments: no global flag table and no
	// preflight, so it never prints notices, writes config or re-applies on the way.
	ownArgs bool
	// noSync marks a command that never syncs the plan repo, not even to commit there: one that runs all the
	// time by itself, and guide, which needs no plan and which every guard lets pass.
	noSync bool
	// skipReapply marks a command that has the preflight without the start-up re-apply.
	skipReapply bool
	// refuseFlags refuses the global flags that do not apply to the command, instead of
	// refuseOthersFlags.
	refuseFlags func(v flagValues) error
	// usage is its lines in the help text; none for a command people do not type.
	usage []usageLine
	// flags is its flag section, "" for none; the help of `agi run <command>` shows that of an item
	// command. Commands may share one.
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
	if _, c, _, ok := commands.Find([]string{name}); ok && r.build != nil {
		build := r.build
		r.build = func() *cobra.Command {
			cmd := build()
			setShorts(cmd, c)
			return cmd
		}
	}
	registry[name] = r
}

// unavailableSuffix ends the Short of a command that is not available yet.
const unavailableSuffix = " (not available yet)"

// setShorts gives cmd and its subcommands their Short from the command table.
func setShorts(cmd *cobra.Command, c commands.Command) {
	cmd.Short = c.Summary
	if c.Unavailable {
		cmd.Short += unavailableSuffix
	}
	for _, sub := range cmd.Commands() {
		if i := slices.IndexFunc(c.Subs, func(s commands.Command) bool { return s.Name == sub.Name() }); i >= 0 {
			setShorts(sub, c.Subs[i])
		}
	}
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

// typedName is how a person types a registered command after `agi`: an item command goes under
// `agi run`.
func typedName(name string) string {
	if _, c, _, ok := commands.Find([]string{name}); ok && !c.Core() {
		return commands.Run + " " + name
	}
	return name
}
