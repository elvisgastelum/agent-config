package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/kaneo"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/plansettings"
	"github.com/elvisgastelum/agent-config/internal/planstore"
	"github.com/elvisgastelum/agent-config/internal/progress"
	"github.com/elvisgastelum/agent-config/internal/provider"
)

// progressRunner runs git and the provider's tool for `agi run plan progress`; tests replace it.
var progressRunner progress.Runner = provider.ExecRunner{}

// newProgressKaneo opens the Kaneo client for a URL; tests replace it.
var newProgressKaneo = func(p paths.Paths, url string) (progress.TaskLister, error) {
	return kaneo.New(p, kaneo.Instance{URL: url}, kaneo.Options{})
}

// newPlanProgressCommand is `agi run plan progress [--plan <name>] [--project <dir>]`: it shows each
// ticket's status and owner from Kaneo, git or the plan store. It is display-only: one snapshot
// per call, no polling, no background process, and it never writes plan records or progress
// events; like `agi run query` it may refresh the plan's local, gitignored cache.
func newPlanProgressCommand() *cobra.Command {
	var plan, project string
	cmd := &cobra.Command{
		Use:   "progress",
		Short: "show each ticket's status and owner from Kaneo, git or the plan",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 0 {
				return usageErrorf("agi run plan progress takes no arguments")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			info, p, err := resolvePlan(project, plan)
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			res, err := planstore.Query(ctx, p, "SELECT tracker FROM plan", planstore.Options{})
			if err != nil {
				return err
			}
			tracker := ""
			if len(res.Rows) > 0 && len(res.Rows[0]) > 0 {
				tracker = progressText(res.Rows[0][0])
			}
			res, err = planstore.Query(ctx, p, "SELECT id, title, status, tracker_id FROM tickets ORDER BY id", planstore.Options{})
			if err != nil {
				return err
			}
			warnSetAside(cmd, p, res.SetAside)
			tickets := make([]progress.StoreTicket, 0, len(res.Rows))
			for _, r := range res.Rows {
				var c [4]string
				for i := range c {
					if i < len(r) {
						c[i] = progressText(r[i])
					}
				}
				tickets = append(tickets, progress.StoreTicket{ID: c[0], Title: c[1], Status: c[2], TrackerID: c[3]})
			}
			dir := project
			if dir == "" {
				dir = info.Root
			}
			app := newApp(cmd)
			s, err := plansettings.Load(app.Paths().ConfigPath(), dir)
			if err != nil {
				return err
			}
			mode := progress.PickMode(tracker, string(s.Tracking))
			var rows []progress.Row
			switch mode {
			case progress.ModeGit:
				// The host map is in the plan repo, which no command finds yet (IPT-58).
				var missing string
				rows, missing, err = progress.ReadGit(ctx, progressRunner, info.Root, nil, p.ID, tickets)
				if missing != "" {
					_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: pull request state is missing: %s. "+
						"The status comes from the branches alone, so a merged ticket does not show as done\n", missing)
				}
			case progress.ModeKaneo:
				if s.KaneoURL == "" {
					return fmt.Errorf("%w: kaneo mode needs the Kaneo server; set kaneo.url or kaneo.instance in .plans/settings.json", progress.ErrSourceUnreachable)
				}
				var lister progress.TaskLister
				lister, err = newProgressKaneo(app.Paths(), s.KaneoURL)
				if err != nil {
					err = fmt.Errorf("%w: kaneo mode cannot use kaneo.url %q: %v; fix kaneo.url or kaneo.instance in .plans/settings.json", progress.ErrSourceUnreachable, s.KaneoURL, err)
				} else {
					rows, err = progress.ReadKaneo(ctx, lister, s.KaneoProject, tickets)
				}
			default:
				rows = progress.FromLocal(tickets)
			}
			if err != nil {
				return err
			}
			w := cmd.OutOrStdout()
			_, _ = fmt.Fprintf(w, "plan %s: progress from %s\n", p.ID, mode)
			if len(rows) == 0 {
				_, _ = fmt.Fprintln(w, "no tickets yet")
				return nil
			}
			out := planstore.Result{Columns: []string{"ticket", "tracker", "title", "status", "owner", "source"}}
			for _, r := range rows {
				tr := r.TrackerID
				if tr == "" {
					tr = "-"
				}
				out.Rows = append(out.Rows, []any{r.ID, tr, r.Title, r.Status, r.Owner.Display(), string(r.Owner.Source)})
			}
			return renderTable(w, out)
		},
	}
	addPlanFlags(cmd, &plan, &project)
	return cmd
}

// progressText turns a query cell into a string; NULL is empty.
func progressText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	}
	return fmt.Sprint(v)
}
