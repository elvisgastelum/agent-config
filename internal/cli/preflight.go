package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/commands"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/startup"
	"github.com/spf13/cobra"
)

// refuseOthersFlags refuses the flags that belong to another command, as main() of cli.ts does.
// path is the full path of the command, empty for the root. A command with a rule of its own
// registers it as refuseFlags.
func refuseOthersFlags(v flagValues, path string) error {
	if path != "self-update" {
		if g, ok := v.firstGiven(updateOnlyFlags...); ok {
			return onlyAppliesTo(g, "self-update")
		}
	}
	if g, ok := v.firstGiven(slices.Concat(delegateOnlyFlags, fixOnlyFlags)...); ok {
		if slices.Contains(fixOnlyFlags, g) {
			return onlyAppliesTo(g, "fix-claude-code")
		}
		return onlyAppliesTo(g, "delegate")
	}
	return refuseProductsFlags(v)
}

// onlyAppliesTo refuses a flag that belongs to the named commands.
func onlyAppliesTo(flag string, names ...string) error {
	typed := make([]string, len(names))
	for i, name := range names {
		typed[i] = typedName(name)
	}
	return usageErrorf("--%s only applies to %s", flag, strings.Join(typed, " and "))
}

// refuseProductsFlags refuses the flags of products and company on every other command.
func refuseProductsFlags(v flagValues) error {
	g, ok := v.firstGiven(slices.Concat(productsFlags, companyFlags)...)
	if !ok {
		return nil
	}
	switch g {
	case "path", "remote":
		return onlyAppliesTo(g, "company")
	case "url-template":
		return onlyAppliesTo(g, "products", "company")
	}
	return onlyAppliesTo(g, "products")
}

// preflight runs before every command that uses the global flags: the version answer, the
// start-up check (refuse a layout older than 0.26, notice a TypeScript install not taken over),
// the legacy layout migration and the flag refusals, in the order of main() in cli.ts. The
// start-up check runs before newApp so a refused layout is left untouched. Last, after the
// flag refusals, it re-applies the saved configuration once after a package-manager upgrade
// (startup.Reapply) unless skipsReapply says otherwise. A failed re-apply only warns on stderr; the command still runs.
// Before it, `install --yes` notes whether self-update is the caller (startup.EnvRefresh, or
// startup.TakeRefresh for an older parent), which the re-apply's marker write would hide. The
// variable is removed first, so that no process this one starts inherits it.
func preflight(cmd *cobra.Command, args []string) error {
	v := newFlagValues(cmd)
	if v.flag("version") {
		printVersion(cmd.OutOrStdout(), v.flag("json"))
		return exitPrinted(ExitOK)
	}
	spawned := paths.FromOS().Var(startup.EnvRefresh) != ""
	if spawned {
		if err := os.Unsetenv(startup.EnvRefresh); err != nil {
			return err
		}
	}
	command, reg := registrationOf(cmd)
	// TypeScript dropped every item after the first without a word. This comes before anything that writes.
	if (command == "install" || command == "uninstall") && len(args) > 1 {
		return usageErrorf("%s takes one item at a time, not %d: %s", command, len(args), strings.Join(args, ", "))
	}
	// finish-upgrade is what the notice asks for, so it does not repeat it.
	notice := cmd.ErrOrStderr()
	if command == finishUpgradeCommand {
		notice = io.Discard
	}
	if err := startup.Check(paths.FromOS(), notice); err != nil {
		var refused *startup.RefusedError
		if errors.As(err, &refused) {
			_, _ = io.WriteString(cmd.ErrOrStderr(), refused.Message)
			return exitPrinted(ExitFailure)
		}
		return err
	}
	withApp(cmd, newApp(cmd))
	if reg.refuseFlags == nil {
		reg.refuseFlags = func(v flagValues) error { return refuseOthersFlags(v, command) }
	}
	if err := reg.refuseFlags(v); err != nil {
		return err
	}
	itemID := ""
	if (command == "install" || command == "uninstall") && len(args) > 0 {
		itemID = args[0]
	}
	checked := v
	if command == "" && len(args) == 0 {
		// The bare command opens the TUI, which acts on the --project directory like install does.
		checked.given = slices.DeleteFunc(slices.Clone(v.given), func(g string) bool { return g == "project" })
	}
	if err := refuseCatalogFlags(checked, itemID, command == "uninstall"); err != nil {
		return err
	}
	if reg.skipReapply || skipsReapply(v, command, args) {
		return nil
	}
	if command == "install" && len(args) == 0 && slices.Equal(v.given, []string{"yes"}) {
		// TakeRefresh runs also for a spawned child, so that its marker counts as tried.
		if pinned := startup.TakeRefresh(newApp(cmd).Paths()); pinned || spawned {
			withRefresh(cmd)
		}
	}
	if err := startup.Reapply(newApp(cmd), cmd.ErrOrStderr()); err != nil {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "agent-config: warning: start-up re-apply failed: %v; it runs again on the next start\n", err)
	}
	return nil
}

// helpStandIn is the name of the hidden command that stands in for cobra's help command.
const helpStandIn = "no-help"

// skipsReapply reports whether this call runs without the start-up re-apply, besides the commands
// that register skipReapply: a dry run (which promises no writes) and an unknown command. path is
// the full path of the command, empty for the root. `agi help` reaches the preflight as the root command (path "") with args ["help"], and the root answers any argument as an unknown command,
// so a root with arguments is skipped, and so is `agi run` with arguments, which is an unknown
// command too; the help stand-in is skipped too.
func skipsReapply(v flagValues, path string, args []string) bool {
	switch path {
	case helpStandIn:
		return true
	case "", commands.Run:
		if len(args) > 0 {
			return true
		}
	}
	return v.flag("dry-run")
}

// noPreflight keeps the preflight off the commands that parse their own arguments.
func noPreflight(*cobra.Command, []string) error { return nil }
