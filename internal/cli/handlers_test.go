package cli

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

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
	if got, want := names(commands.All()), slices.Sorted(maps.Keys(registry)); !slices.Equal(got, want) {
		t.Errorf("table lists %q, registered are %q", got, want)
	}

	subs := map[string][]string{
		"products": slices.Sorted(maps.Keys(productsFlagsFor)),
		"company":  slices.Sorted(maps.Keys(companyFlagsFor)),
		"prd":      slices.Sorted(maps.Keys(prdSubcommands)),
		"sprint":   slices.Sorted(slices.Values(sprintSubNames())),
		// Its handler switches on these words.
		"fix-claude-code": {"diagnose", "fix", "remote"},
	}
	for name, r := range registry {
		cmd := r.build()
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

	var compare func(path string, list []commands.Command, handlers []*cobra.Command)
	compare = func(path string, list []commands.Command, handlers []*cobra.Command) {
		var have []string
		for _, h := range handlers {
			have = append(have, h.Name())
		}
		slices.Sort(have)
		if got := names(list); !slices.Equal(got, have) {
			t.Errorf("%s: table lists subcommands %q, the handler has %q", path, got, have)
			return
		}
		for _, h := range handlers {
			i := slices.IndexFunc(list, func(c commands.Command) bool { return c.Name == h.Name() })
			compare(path+" "+h.Name(), list[i].Subs, h.Commands())
		}
	}
	_, plan, _, _ := commands.Find([]string{"plan"})
	compare("plan", plan.Subs, newPlanCommand().Commands())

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

// TestShortsComeFromTheTable: every cobra command takes its Short from the command table.
func TestShortsComeFromTheTable(t *testing.T) {
	seen := map[string]bool{}
	// The paths with cobra subcommands, the root's being "": prd and the like parse their own.
	parents := map[string]bool{"": true}
	var walk func(cmd *cobra.Command)
	walk = func(cmd *cobra.Command) {
		for _, sub := range cmd.Commands() {
			if sub.Name() == helpStandIn {
				continue
			}
			words := strings.Fields(sub.CommandPath())[1:]
			want := strings.Join(words, " ")
			path, c, _, ok := commands.Find(words)
			if !ok || path != want {
				t.Errorf("%s: the table finds %q", want, path)
				continue
			}
			seen[path] = true
			parents[strings.Join(words[:len(words)-1], " ")] = true
			summary, unavailable := strings.CutSuffix(sub.Short, " (not available yet)")
			if summary != c.Summary || unavailable != c.Unavailable {
				t.Errorf("%s: Short %q, the table has %q, unavailable %v", path, sub.Short, c.Summary, c.Unavailable)
			}
			walk(sub)
		}
	}
	walk(NewRootCommand())
	commands.Walk(func(path string, _ commands.Command) {
		parent := path[:max(strings.LastIndex(path, " "), 0)]
		if parents[parent] && !seen[path] {
			t.Errorf("%s: no cobra command was checked", path)
		}
	})
}
