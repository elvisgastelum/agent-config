package cli

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

func init() {
	register("find", registration{
		build:   newFindCommand,
		ownArgs: true,
		usage: []usageLine{
			{form: "find <id> [--json]", text: "find a ticket, an epic, a decision, a fact or a finding by\n" +
				"its id, or by its number in the tracker, in every plan of\n" +
				".plans and of the plan repo (exit 1 when none has it)"},
		},
	})
}

// newFindCommand is `agi run find`: say what an id is and which plan has it.
func newFindCommand() *cobra.Command {
	var project string
	var asJSON bool
	cmd := &cobra.Command{
		Use: "find <id> [--json]",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 1 || strings.TrimSpace(args[0]) == "" {
				return usageErrorf("run find takes one id, such as RAG-7K2MX")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			store, err := openPlanStore(cmd, project)
			if err != nil {
				return err
			}
			found, broken, err := store.FindRecord(cmd.Context(), strings.TrimSpace(args[0]))
			for _, b := range broken {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", b)
			}
			var none *planstore.LookupError
			if err != nil && !errors.As(err, &none) {
				return err
			}
			show := func() error { _, err := io.WriteString(cmd.OutOrStdout(), foundText(found)); return err }
			if asJSON {
				show = func() error { return writeJSON(cmd.OutOrStdout(), found) }
			}
			return cmp.Or(show(), err)
		},
	}
	cmd.Flags().StringVar(&project, "project", "", "project directory (default: the current directory)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print the records as an array of objects")
	return cmd
}

func foundText(found []planstore.Found) string {
	plain := func(s string) string { return planstore.PlainText(s, 0) }
	var b strings.Builder
	for _, f := range found {
		status, where := "", content.PlansDir
		if f.Status != "" {
			status = f.Status + "  "
		}
		if f.Repo != "" {
			where = "plan repo " + f.Repo
		}
		fmt.Fprintf(&b, "%s  %s  %s%s\n", plain(f.ID), f.Kind, status, plain(f.Title))
		fmt.Fprintf(&b, "  plan   %s (%s), %s\n", plain(f.Plan), f.State, where)
		if f.Epic != "" {
			fmt.Fprintf(&b, "  epic   %s  %s\n", plain(f.Epic), plain(f.EpicTitle))
		}
		fmt.Fprintf(&b, "  file   %s\n", plain(f.File))
	}
	return b.String()
}
