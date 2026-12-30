package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/oldpages"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// moveFilesShown is how many files of one plan agi run plan move names; the rest are counted.
const moveFilesShown = 10

// newPlanMoveCommand is `agi run plan move`: copy the plans of this repository into its plan repo.
func newPlanMoveCommand() *cobra.Command {
	var plan, project string
	var only []string
	var dryRun, pages bool
	cmd := &cobra.Command{
		Use:   "move [--plan <name> | --pages [--product <id>]] [--dry-run]",
		Short: "copy the plans of this repository, or old PRDs and sprint pages, into the plan repo",
		Args:  noArgsUsage,
		RunE: func(cmd *cobra.Command, _ []string) error {
			switch {
			case pages && plan != "":
				return usageErrorf("--plan does not go with --pages: one command moves plans, or PRDs and sprint pages")
			case !pages && len(only) > 0:
				return usageErrorf("--product only applies to agi run plan move --pages")
			}
			store, err := openPlanStore(cmd, project)
			if err != nil {
				return err
			}
			if pages {
				return movePages(cmd, store, oldpages.Options{Products: only, DryRun: dryRun})
			}
			moved, err := store.Move(cmd.Context(), planstore.MoveOptions{Name: plan, DryRun: dryRun})
			var secret *planrepo.SecretError
			var none *planrepo.NotConnectedError
			switch {
			case errors.As(err, &none):
				return &ExitError{Code: ExitUsage, Err: err}
			case errors.As(err, &secret):
				err = fmt.Errorf("nothing was moved: %w. The files are in %s of this repository", err, content.PlansDir)
			case err != nil && moved == nil:
				return planUsageError(err)
			}
			return errors.Join(sayMoved(cmd, store, moved, dryRun), err)
		},
	}
	addPlanFlags(cmd, &plan, &project)
	cmd.Flags().BoolVar(&pages, "pages", false, "copy the products, PRDs and sprint pages of the old products.json, and no plans")
	cmd.Flags().StringArrayVar(&only, "product", nil, "with --pages: only the settings and PRDs of this product (repeatable)")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show what would be copied, and change nothing")
	return cmd
}

// sayMoved prints one line for each plan. It fails when the plan repo does not have all of a plan that was to be
// moved, so exit code 0 means that it has.
func sayMoved(cmd *cobra.Command, store planstore.Store, moved []planstore.MovedPlan, dryRun bool) error {
	out, errs := cmd.OutOrStdout(), cmd.ErrOrStderr()
	copied, missing := 0, 0
	for _, m := range moved {
		id := planstore.PlainText(planrepo.Redact(m.ID), 0) // the names of two folders
		warnSetAside(cmd, planstore.Plan{ID: m.ID}, m.SetAside)
		if len(m.Extra) > 0 && m.State != planstore.MoveFailed {
			_, _ = fmt.Fprintf(errs, "warning: plan %s: not part of the plan, so not copied: %s\n", id, someFiles(m.Extra))
		}
		later := ""
		if m.Later > 0 {
			later = fmt.Sprintf("; %d more are only in the plan repo", m.Later)
		}
		switch m.State {
		case planstore.MoveCopied:
			copied++
			verb := "copied"
			if dryRun {
				verb = "would copy"
			}
			_, _ = fmt.Fprintf(out, "%s %s: %d records and %d progress events\n", verb, id, m.Records, m.Events)
		case planstore.MoveThere:
			_, _ = fmt.Fprintf(out, "already there %s: the plan repo has every file of it%s\n", id, later)
		case planstore.MoveLeftOut:
			_, _ = fmt.Fprintf(out, "left out %s: %v\n", id, m.Why)
		case planstore.MoveDiffers:
			missing++
			_, _ = fmt.Fprintf(out, "not copied %s: the plan repo has a plan with this name, and agi does not write over it. These files are not the same there: %s%s\n", id, someFiles(m.Files), later)
		case planstore.MoveFailed:
			missing++
			_, _ = fmt.Fprintf(out, "not copied %s: %s\n", id, planrepo.Redact(m.Why.Error()))
		}
	}
	switch {
	case len(moved) == 0:
		_, _ = fmt.Fprintf(out, "no plans under %s\n", content.PlansDir)
	case dryRun:
		_, _ = fmt.Fprintln(out, "This was a dry run: nothing was changed. It looked at the plan repo as this machine fetched it last.")
	case copied > 0:
		_, _ = fmt.Fprintf(out, "%s of this repository was not changed. From now on agi uses the copies in the plan repo %s.\n", content.PlansDir, store.Repo.Key)
	}
	if oldpages.Any() {
		_, _ = fmt.Fprintln(out, "The PRDs and sprint pages of the old products.json are not part of this. To copy them too: agi run plan move --pages --dry-run")
	}
	if missing > 0 {
		noun := "plans are"
		if missing == 1 {
			noun = "plan is"
		}
		return fmt.Errorf("%d %s not in the plan repo as in %s", missing, noun, content.PlansDir)
	}
	return nil
}

func someFiles(names []string) string {
	shown := make([]string, 0, moveFilesShown)
	for i, name := range names {
		if i == moveFilesShown {
			shown = append(shown, fmt.Sprintf("and %d more", len(names)-i))
			break
		}
		shown = append(shown, planstore.PlainText(planrepo.Redact(name), 0))
	}
	return strings.Join(shown, ", ")
}
