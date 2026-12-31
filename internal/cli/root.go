// Package cli implements the agi command line.
package cli

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/commands"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// NewRootCommand builds the agi root command with all subcommands.
func NewRootCommand() *cobra.Command {
	root := &cobra.Command{
		Use:   "agi",
		Short: "Install and manage agent configuration for Claude Code, Codex and other runtimes",
		Args:  cobra.ArbitraryArgs,
		// The version answer, migration and flag refusals come before the command switch.
		PersistentPreRunE: preflight,
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return usageErrorf("unknown command %q", args[0])
			}
			if stdioIsTerminal() {
				return runTUI(cmd)
			}
			// Mintty has no Windows console, so say what to run instead of printing help.
			if stdioIsMintty() {
				_, _ = fmt.Fprint(cmd.ErrOrStderr(), tuiapp.MinttyMessage)
				return exitPrinted(ExitUsage)
			}
			// Without a TTY the TS CLI prints help to stderr and exits 2.
			// The TS CLI prints this after the help, without the "Run agent-config --help" line.
			_, _ = fmt.Fprint(cmd.ErrOrStderr(), helpText()+"\n\nerror: no terminal for the TUI; pass a command.\n")
			return exitPrinted(ExitUsage)
		},
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	root.CompletionOptions.DisableDefaultCmd = true
	// Drop cobra's auto "help" command; "help" falls through to the unknown-command usage error.
	// The stand-in is itself an unknown command, after the preflight like any other.
	noHelp := &cobra.Command{
		Use:    "no-help",
		Hidden: true,
		Args:   cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return usageErrorf("unknown command %q", cmd.Name())
		},
	}
	useGlobalFlags(noHelp)
	root.SetHelpCommand(noHelp)
	// Every --help prints the same root usage text, as in the TS CLI, except under `agi run`.
	var run *cobra.Command
	root.SetHelpFunc(func(cmd *cobra.Command, _ []string) {
		// TS answers --version before --help.
		if on, _ := cmd.Flags().GetBool("version"); on {
			asJSON, _ := cmd.Flags().GetBool("json")
			printVersion(cmd.OutOrStdout(), asJSON)
			return
		}
		text := helpText()
		if top := topCommand(root, cmd); top == run {
			text = runHelpText("")
		} else if top.Parent() == run {
			text = runHelpText(top.Name())
		}
		_, _ = fmt.Fprintln(cmd.OutOrStdout(), text)
	})
	useGlobalFlags(root)
	// List each command's aliases on its line in the help output.
	cobra.AddTemplateFunc("aliasSuffix", func(c *cobra.Command) string {
		if len(c.Aliases) == 0 {
			return ""
		}
		return " (aliases: " + strings.Join(c.Aliases, ", ") + ")"
	})
	root.SetUsageTemplate(strings.ReplaceAll(root.UsageTemplate(),
		"{{rpad .Name .NamePadding }} {{.Short}}",
		"{{rpad .Name .NamePadding }} {{.Short}}{{aliasSuffix .}}"))

	var items []*cobra.Command
	for _, c := range commands.All() {
		reg, ok := registry[c.Name]
		if !ok {
			panic("cli: no handler for the command " + c.Name)
		}
		if c.Core() {
			cmd := reg.build()
			root.AddCommand(cmd)
			if c.Name == commands.Run {
				run = cmd
			}
		}
		if !c.Core() {
			items = append(items, reg.build())
		}
	}
	run.AddCommand(items...)
	all := append(slices.Clone(root.Commands()), run.Commands()...)

	// These commands parse their own arguments: no preflight, no global flags.
	for _, sub := range all {
		if _, reg := registrationOf(sub); !reg.ownArgs {
			continue
		}
		sub.PersistentPreRunE = noPreflight
		sub.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
			return &ExitError{Code: ExitUsage, Err: err}
		})
	}

	// Under `agi run` an item command also needs its item installed.
	for _, sub := range run.Commands() {
		before := sub.PersistentPreRunE
		if before == nil {
			before = preflight
		}
		sub.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
			if err := before(cmd, args); err != nil {
				return err
			}
			return requireInstalled(cmd, args)
		}
	}

	// Last before the command itself: what others pushed to the plan repo comes in.
	for _, sub := range append(slices.Clone(all), root) {
		before := sub.PersistentPreRunE
		if before == nil {
			before = preflight
		}
		sub.PersistentPreRunE = func(cmd *cobra.Command, args []string) error {
			if err := before(cmd, args); err != nil {
				return err
			}
			return syncBefore(cmd, args)
		}
	}

	// Positional-argument validation failures are usage errors.
	for _, sub := range all {
		if validate := sub.Args; validate != nil {
			sub.Args = func(cmd *cobra.Command, args []string) error {
				if err := validate(cmd, args); err != nil {
					return &ExitError{Code: ExitUsage, Err: err}
				}
				return nil
			}
		}
	}
	return root
}

// printVersion writes the version like out() of cli.ts: the bare version, or one JSON document.
func printVersion(w io.Writer, asJSON bool) {
	if asJSON {
		_, _ = fmt.Fprintf(w, "{\n  \"version\": %q\n}\n", version.Version)
		return
	}
	_, _ = fmt.Fprintf(w, "%s\n", version.Version)
}

// Execute runs the CLI with args and returns the process exit code.
func Execute(args []string, stdout, stderr io.Writer) int {
	return executeWith(args, nil, stdout, stderr)
}

// executeWith is Execute reading stdin from stdin, or os.Stdin when it is nil.
func executeWith(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	// An old name is refused before anything else, so it beats every flag error, --help and
	// --version, prints no notice, writes nothing and leaves stdin unread.
	if err := refuseOldName(args); err != nil {
		report(stderr, err, args)
		return ExitCode(err)
	}
	root := NewRootCommand()
	// One parseArgs call covers every command in TS; a command with ownArgs parses its own.
	positionals, err := checkParseArgs(args)
	if err != nil {
		if !parsesOwnArgs(root, args) {
			report(stderr, err, args)
			return ExitCode(err)
		}
	}
	args = hoistCommand(root, args, positionals)
	root.SetArgs(args)
	if stdin != nil {
		root.SetIn(stdin)
	}
	root.SetOut(stdout)
	root.SetErr(stderr)
	ctx, syncAfter := withPlanSync(stderr)
	err = root.ExecuteContext(ctx)
	if err != nil {
		report(stderr, err, args)
	}
	// Also when the command failed: it may have written before that.
	if then := syncAfter(); err == nil && then != nil {
		err = then
		report(stderr, err, args)
	}
	if err != nil {
		return ExitCode(err)
	}
	return ExitOK
}

// parsesOwnArgs reports whether args name a command that registers ownArgs, also below `agi run`.
func parsesOwnArgs(root *cobra.Command, args []string) bool {
	c, _, err := root.Find(args)
	if err != nil {
		return false
	}
	_, reg := registrationOf(c)
	return reg.ownArgs
}

// topCommand walks c up to the root's direct child, or to run's direct child below `agi run`, so
// a subcommand maps to its command.
func topCommand(root, c *cobra.Command) *cobra.Command {
	underRun := func(c *cobra.Command) bool {
		p := c.Parent()
		return p.Name() == commands.Run && p.Parent() == root
	}
	for c.HasParent() && c.Parent() != root && !underRun(c) {
		c = c.Parent()
	}
	return c
}

// hoistCommand moves a command that only appears after "--" to just before it: TS takes the
// command from positionals[0] wherever it came from.
func hoistCommand(root *cobra.Command, args, positionals []string) []string {
	dash := slices.Index(args, "--")
	if dash < 0 || len(positionals) == 0 || len(positionals) != len(args)-dash-1 {
		return args
	}
	name := positionals[0]
	if !slices.ContainsFunc(root.Commands(), func(c *cobra.Command) bool { return c.Name() == name || c.HasAlias(name) }) {
		return args
	}
	out := slices.Clone(args[:dash])
	out = append(out, name, "--")
	return append(out, args[dash+2:]...)
}

// report prints err the usual way unless the command already printed it.
func report(stderr io.Writer, err error, args []string) {
	if errors.Is(err, errPrinted) {
		return
	}
	_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
	if ExitCode(err) == ExitUsage {
		_, _ = fmt.Fprint(stderr, "Run agent-config --help for usage.\n")
		_, _ = fmt.Fprint(stderr, guideLine(args))
	}
}
