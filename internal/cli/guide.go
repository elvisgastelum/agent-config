package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/commands"
	"github.com/elvisgastelum/agent-config/internal/guide"
	"github.com/elvisgastelum/agent-config/internal/guide/card"
	"github.com/elvisgastelum/agent-config/internal/guide/cards"
	"github.com/elvisgastelum/agent-config/internal/guide/workflows"
)

// guideList is the word that lists the pages instead of naming one.
const guideList = "list"

func init() {
	register(commands.Guide, registration{
		build:       newGuideCommand,
		ownArgs:     true,
		noSync:      true,
		skipReapply: true,
		usage: []usageLine{
			{form: "guide", text: "print the overview"},
			{form: "guide list", text: "list every page"},
			{form: "guide <name>", text: "print one page: a command, an item, a workflow or a concept"},
		},
		flags: flagSection(flagsHelp),
	})
}

// newGuideCommand is `agi guide`.
func newGuideCommand() *cobra.Command {
	return &cobra.Command{
		Use:  "guide [list | <name>]",
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			text, ok, err := resolveGuide(args)
			if err != nil {
				return err
			}
			if !ok {
				names, err := guidePageNames()
				if err != nil {
					return err
				}
				return usageErrorf("no guide page %q; `agi guide list` describes the pages: %s",
					strings.Join(args, " "), strings.Join(names, ", "))
			}
			_, _ = fmt.Fprint(cmd.OutOrStdout(), text)
			return nil
		},
	}
}

// resolveGuide is what `agi guide <words>` prints; false when the words name no page.
func resolveGuide(words []string) (string, bool, error) {
	if len(words) == 0 {
		return guide.Text(), true, nil
	}
	if len(words) == 1 {
		if words[0] == guideList {
			text, err := guideIndex()
			return text, err == nil, err
		}
		flows, concepts, err := guideCards()
		if err != nil {
			return "", false, err
		}
		for _, c := range slices.Concat(flows, concepts) {
			if c.Name == words[0] {
				return c.Text, true, nil
			}
		}
		if p, ok := guidePage(words[0]); ok {
			return p, true, nil
		}
	}
	// A command path, such as `run plan new`, is on the page of its top command.
	path, _, rest, ok := commands.Find(words)
	if !ok || len(rest) > 0 {
		return "", false, nil
	}
	p, ok := guidePage(topName(path))
	return p, ok, nil
}

// topName is the name of the top command of a command path: `run plan new` is plan.
func topName(path string) string {
	fields := strings.Fields(path)
	if len(fields) > 1 && fields[0] == commands.Run {
		fields = fields[1:]
	}
	return fields[0]
}

func guideCards() (flows, concepts []card.Card, err error) {
	if flows, err = workflows.Cards(); err != nil {
		return nil, nil, err
	}
	if concepts, err = cards.Load(); err != nil {
		return nil, nil, err
	}
	return flows, concepts, nil
}

// guidePageNames is every name that has a page, each once.
func guidePageNames() ([]string, error) {
	flows, concepts, err := guideCards()
	if err != nil {
		return nil, err
	}
	var names []string
	for _, c := range slices.Concat(flows, concepts) {
		names = append(names, c.Name)
	}
	for _, c := range commands.All() {
		names = append(names, c.Name)
	}
	for _, it := range catalog.All() {
		if !slices.Contains(names, it.ID) {
			names = append(names, it.ID)
		}
	}
	return names, nil
}

// guideIndex is the page of `agi guide list`. It has items of every maturity, so the list is the
// same on every machine.
func guideIndex() (string, error) {
	concepts, err := cards.Load()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("Read a page with `agi guide <name>`; `agi guide` alone prints the overview.\n")
	line := func(name, summary string) { fmt.Fprintf(&b, "- `%s`: %s\n", name, summary) }

	b.WriteString("\n## Workflows\n\n")
	for _, e := range workflows.Index() {
		line(e.Page, e.Summary)
	}
	b.WriteString("\n## Concepts\n\n")
	for _, c := range concepts {
		line(c.Name, c.Summary)
	}

	b.WriteString("\n## Commands\n\n")
	var named []string
	for _, c := range commands.All() {
		s := c.Summary
		if c.Unavailable {
			s += unavailableSuffix
		}
		if c.RuntimeRun {
			s += " (a runtime runs it, an agent does not)"
		}
		if _, ok := catalog.Lookup(c.Name); ok {
			s += " (also an item)"
		}
		named = append(named, c.Name)
		line(c.Name, s)
	}

	b.WriteString("\n## Items\n\n")
	for _, it := range catalog.All() {
		if slices.Contains(named, it.ID) {
			continue
		}
		s := it.Title
		if m := it.EffectiveMaturity(); m != catalog.MaturityStable {
			s += fmt.Sprintf(" (needs the %s channel)", m)
		}
		line(it.ID, s)
	}
	return b.String(), nil
}
