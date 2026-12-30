package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// newPlanCompactCommand is `agi run plan compact [--plan <name>] [--project <dir>] [--dry-run]`: it folds the events
// of a plan of the plan repo into a snapshot. Only a person starts it; no other command does.
func newPlanCompactCommand() *cobra.Command {
	var plan, project string
	var dry bool
	cmd := &cobra.Command{
		Use:   "compact",
		Short: "fold the events of a plan of the plan repo into a snapshot",
		Args:  noArgsUsage,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, p, err := resolvePlan(cmd, project, plan)
			if err != nil {
				return err
			}
			rep, err := p.Compact(cmd.Context(), dry)
			if errors.Is(err, planstore.ErrCompactNeedsRepo) {
				return usageErrorf("plan %s: %w", planstore.PlainText(p.ID, 0), err)
			}
			if err != nil {
				return err
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), compactText(planstore.PlainText(p.ID, 0), rep, dry))
			return err
		},
	}
	addPlanFlags(cmd, &plan, &project)
	cmd.Flags().BoolVar(&dry, "dry-run", false, "say what would be folded and deleted, by what this machine fetched last, and change nothing")
	return cmd
}

func compactText(plan string, rep planstore.CompactReport, dry bool) string {
	count := func(n int, noun string) string {
		if n != 1 {
			noun += "s"
		}
		return fmt.Sprintf("%d %s", n, noun)
	}
	did, fold, remove := "compacted", "folded", "deleted"
	if dry {
		did, fold, remove = "dry run of", "would fold", "would delete"
	}
	var b strings.Builder
	line := func(format string, args ...any) { _, _ = fmt.Fprintf(&b, format+"\n", args...) }
	if rep.Folded+rep.Deleted == 0 {
		line("%s: nothing to compact", plan)
	} else {
		line("%s %s", did, plan)
	}
	if rep.Folded > 0 {
		line("  %s %s into %s; %d still count", fold, count(rep.Folded, "event"), count(rep.Snapshots, "snapshot"), rep.Counting)
	}
	if rep.Deleted > 0 {
		line("  %s the files of %s, folded more than %s ago", remove, count(rep.Deleted, "event"), count(rep.Retention, "day"))
	}
	if n := rep.Waiting + rep.Folded; n > 0 {
		line("  the files of %s stay; a compaction deletes each once it was folded %s ago", count(n, "folded event"), count(rep.Retention, "day"))
	}
	if rep.Unpushed > 0 {
		line("  left out %s that this machine has not pushed", count(rep.Unpushed, "event"))
	}
	if rep.Left > 0 {
		line("  left out %s: too large, with a time in the future, or with what looks like a secret", count(rep.Left, "event"))
	}
	return b.String()
}
