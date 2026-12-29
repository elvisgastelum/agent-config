package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
)

func init() {
	register("catalog", registration{
		build: newCatalogCommand,
		// The planning guard lets it pass as a read, so it may not write installed files on the way.
		skipReapply: true,
		usage: []usageLine{
			{form: "catalog", text: "list catalog items and where they are installed"},
		},
		flags: flagSection(flagJSON, flagsGlobal),
	})
}

func newCatalogCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:  "catalog",
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			asJSON, err := jsonFlag(cmd)
			if err != nil {
				return err
			}
			a := newApp(cmd)
			cfg, err := a.LoadConfig()
			if err != nil {
				return err
			}
			entries, err := a.Status()
			if err != nil {
				return err
			}
			files := func(key string) int {
				n := 0
				for _, e := range entries {
					if k, ok := app.RecordKey(e.Record); ok && k == key {
						n++
					}
				}
				return n
			}
			unknown, err := a.UnknownItems()
			if err != nil {
				return err
			}
			items := catalog.Items()
			width := 0
			for _, it := range items {
				width = max(width, len(it.ID))
			}
			indent := strings.Repeat(" ", width+1)
			blocks := make([]string, 0, len(items))
			for _, it := range items {
				where := "no"
				if installed := installedAt(cfg, it.ID); len(installed) > 0 {
					where = strings.Join(installed, "; ")
				}
				hint := " [--project <dir>]"
				if it.UserOnly {
					hint = ""
				}
				blocks = append(blocks, strings.Join([]string{
					fmt.Sprintf("%-*s %s", width, it.ID, it.Title),
					indent + it.Description,
					indent + "installed: " + where,
					indent + "install: agent-config install " + it.ID + hint,
				}, "\n"))
			}
			// The channel hides these, but they are installed.
			for _, it := range catalog.All() {
				installed := installedAt(cfg, it.ID)
				if len(installed) == 0 || catalog.Visible(it.EffectiveMaturity(), catalog.Channel()) {
					continue
				}
				lines := []string{
					fmt.Sprintf("%-*s %s (%s, hidden on the %s channel)", width, it.ID, it.Title, it.EffectiveMaturity(), catalog.Channel()),
					indent + it.Description,
					indent + "installed: " + strings.Join(installed, "; "),
				}
				for _, e := range cfg.Catalog {
					if e.Item == it.ID {
						lines = append(lines, indent+"uninstall: "+app.UninstallCommand(e.Item, e.Project))
					}
				}
				blocks = append(blocks, strings.Join(lines, "\n"))
			}
			for _, u := range unknown {
				runtimes := make([]string, len(u.Runtimes))
				for i, r := range u.Runtimes {
					runtimes[i] = string(r)
				}
				blocks = append(blocks, strings.Join([]string{
					app.EntryLabel(u.Key, a.Tildify),
					indent + "installed: " + catalog.ScopeLabel(u.Project) + " (" + strings.Join(runtimes, ", ") + ")",
					indent + "uninstall: " + app.UninstallCommand(u.Item, u.Project),
				}, "\n"))
			}
			return writeOut(cmd.OutOrStdout(), asJSON, withUnknownItems(catalog.JSON(cfg, files), unknown), strings.Join(blocks, "\n\n"))
		},
	}
	useGlobalFlags(cmd)
	return cmd
}

// installedAt is where the saved configuration has the item, as "user (claude, codex)".
func installedAt(cfg config.Config, item string) []string {
	var out []string
	for _, e := range cfg.Catalog {
		if e.Item != item {
			continue
		}
		runtimes := make([]string, len(e.Runtimes))
		for i, r := range e.Runtimes {
			runtimes[i] = string(r)
		}
		out = append(out, catalog.ScopeLabel(e.Project)+" ("+strings.Join(runtimes, ", ")+")")
	}
	return out
}
