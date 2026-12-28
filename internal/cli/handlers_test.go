package cli

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/commands"
)

// TestCommandTableMatchesHandlers: every bound command has an entry in the command table, and the
// subcommands and read-only options of the table are those the handlers take.
func TestCommandTableMatchesHandlers(t *testing.T) {
	names := func(list []commands.Command) []string {
		var out []string
		for _, c := range list {
			out = append(out, c.Name)
		}
		slices.Sort(out)
		return out
	}
	if got, want := names(commands.All()), slices.Sorted(maps.Keys(handlers())); !slices.Equal(got, want) {
		t.Errorf("table lists %q, handlers are %q", got, want)
	}

	subs := map[string][]string{
		"products": slices.Sorted(maps.Keys(productsFlagsFor)),
		"company":  slices.Sorted(maps.Keys(companyFlagsFor)),
		"prd":      slices.Sorted(maps.Keys(prdSubcommands)),
		"sprint":   slices.Sorted(maps.Keys(sprintSubcommands)),
		// Its handler switches on these words.
		"fix-claude-code": {"diagnose", "fix", "remote"},
	}
	for name, build := range handlers() {
		cmd := build()
		if cmd.Name() != name {
			t.Errorf("%s is bound to the command %s", name, cmd.Name())
		}
		for _, sub := range cmd.Commands() {
			subs[name] = append(subs[name], sub.Name())
		}
	}
	for _, c := range commands.All() {
		want := subs[c.Name]
		slices.Sort(want)
		if got := names(c.Subs); !slices.Equal(got, want) {
			t.Errorf("%s: table lists subcommands %q, the handler has %q", c.Name, got, want)
		}
	}

	for path, want := range map[string][]string{
		"products list": productsFlagsFor["list"],
		"company show":  companyFlagsFor["show"],
	} {
		_, c, _, _ := commands.Find(strings.Fields(path))
		if !slices.Equal(c.ReadFlags, want) {
			t.Errorf("%s: ReadFlags %q, the handler takes %q", path, c.ReadFlags, want)
		}
	}
	_, progress, _, _ := commands.Find([]string{"plan", "progress"})
	for _, flag := range progress.ReadFlags {
		if newPlanProgressCommand().Flags().Lookup(flag) == nil {
			t.Errorf("plan progress has no --%s", flag)
		}
	}
}

// TestCommandOwnersAreCatalogItems checks the item ids the command table writes out.
func TestCommandOwnersAreCatalogItems(t *testing.T) {
	commands.Walk(func(path string, c commands.Command) {
		for _, id := range c.Owners {
			if _, ok := catalog.Lookup(id); !ok {
				t.Errorf("%s: owner %q is not a catalog item", path, id)
			}
		}
	})
}
