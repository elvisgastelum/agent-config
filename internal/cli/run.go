package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/commands"
	"github.com/elvisgastelum/agent-config/internal/paths"
)

func init() {
	register(commands.Run, registration{
		build: newRunCommand,
		usage: []usageLine{
			{form: "run", text: "list the commands of your installed items"},
			{form: "run <command>", text: "run one of them, e.g. `agi run plan`; `agi run <command> --help`\n" +
				"shows its options"},
		},
		flags: flagSection(flagsGlobal),
	})
}

// newRunCommand is `agi run`, which lists the commands of the installed items. NewRootCommand
// adds one child for every item command, so this only runs for what names none of them.
func newRunCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:  "run [command]",
		Args: cobra.ArbitraryArgs,
		RunE: runRun,
	}
	useGlobalFlags(cmd)
	return cmd
}

func runRun(cmd *cobra.Command, args []string) error {
	if len(args) > 0 {
		_, c, _, ok := commands.Find(args[:1])
		switch {
		case ok && c.Name != commands.Run && c.Core():
			return usageErrorf("`agi run` runs the commands of installed items; use `agi %s`", c.Name)
		case ok && !c.Core():
			return usageErrorf("write the command before --: `agi run %s`", c.Name)
		}
		return usageErrorf("unknown command %q", commands.Run+" "+args[0])
	}
	for _, g := range newFlagValues(cmd).given {
		if g != "help" && g != "version" {
			return usageErrorf("--%s does not apply to run", g)
		}
	}
	return listItemCommands(cmd)
}

// listItemCommands prints the item commands whose items are installed, without the hidden ones.
func listItemCommands(cmd *cobra.Command) error {
	installs := newApp(cmd).Installs("", nil)
	var installed []string
	var firstErr error
	// The names are padded to the longest one, and to no less than this.
	width := 8
	for _, c := range commands.All() {
		if c.Core() {
			continue
		}
		in, err := installs.Find(c.Owners)
		if err != nil && firstErr == nil {
			firstErr = err
		}
		if in.Scope != "" && !registry[c.Name].build().Hidden {
			installed = append(installed, c.Name)
			width = max(width, len(c.Name))
		}
	}
	w := cmd.OutOrStdout()
	if len(installed) == 0 {
		_, _ = fmt.Fprintln(w, "No installed item has commands. `agi catalog` lists the items; add one with `agi install <item>`.")
	} else {
		_, _ = fmt.Fprintln(w, "Commands of your installed items (`agi run <command> --help` shows the options of one):")
		for _, name := range installed {
			_, _ = fmt.Fprintf(w, "  %-*s  %s\n", width, name, registry[name].build().Short)
		}
	}
	if firstErr != nil {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "agent-config: warning: this list may be incomplete: %v\n", firstErr)
	}
	return nil
}

// requireInstalled refuses an item command under `agi run` when none of its items is installed
// for the working folder or for --project. A command that a runtime's settings run is never
// refused: the runtime runs it from an entry that an installed item wrote, in whatever folder the
// session is in, also outside the project of the install, and exit 2 from a hook blocks the
// user's tool calls. The check is help for the user, not protection, so when it cannot tell it
// warns and lets the command run, which reports what it cannot read.
func requireInstalled(cmd *cobra.Command, args []string) error {
	if registry[topCommand(cmd.Root(), cmd).Name()].fromSettings {
		return nil
	}
	words := append(strings.Fields(cmd.CommandPath())[1:], args...)
	path, c, _, ok := commands.Find(words)
	if !ok {
		return nil
	}
	// Not newApp: it may move a legacy layout.
	a := app.New(paths.FromOS())
	dirs := []string{""}
	if cmd.Flags().Changed("project") {
		project, err := cmd.Flags().GetString("project")
		if err != nil {
			return err
		}
		dirs = append(dirs, project)
	}
	var firstErr error
	for _, dir := range slices.Compact(dirs) {
		in, err := a.Installs(dir, nil).Find(c.Owners)
		if in.Scope != "" {
			return nil
		}
		if firstErr == nil {
			firstErr = err
		}
	}
	if firstErr != nil {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "agent-config: warning: %v; running the command anyway\n", firstErr)
		return nil
	}
	if len(c.Owners) == 1 {
		return usageErrorf("`agi %s` needs the item %s, which is not installed: run `agi install %s`", path, c.Owners[0], c.Owners[0])
	}
	return usageErrorf("`agi %s` needs the item %s, and none is installed: run for example `agi install %s`", path, orList(c.Owners), c.Owners[0])
}

// orList is the words as "a, b or c".
func orList(words []string) string {
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " or " + words[len(words)-1]
}
