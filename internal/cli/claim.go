package cli

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/spf13/cobra"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

func init() {
	register("claim", registration{
		build:   newClaimCommand,
		ownArgs: true,
		usage: []usageLine{
			{form: "claim [<ticket>] [--take-over] [--release]", text: "claim a ticket of the plan repo for this session: the first\n" +
				"claim that is pushed wins (exit 1 when another was first);\n" +
				"--take-over takes a stale one, --release gives yours up, and\n" +
				"without a ticket it lists the claims (--plan <name>)"},
		},
	})
}

// newClaimCommand is `agi run claim`: claim a ticket for this session. The claim counts only once the sync after
// the command pushed it, so the command says how it ended after that, see afterSync.
func newClaimCommand() *cobra.Command {
	var plan, project string
	var takeOver, release bool
	cmd := &cobra.Command{
		Use:   "claim [<ticket>] [--take-over] [--release]",
		Short: "claim a ticket for this session",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if takeOver && release {
				return usageErrorf("--take-over and --release do not go together")
			}
			if len(args) == 0 && (takeOver || release) {
				return usageErrorf("name the ticket: agi run claim <ticket>")
			}
			store, err := openPlanStore(cmd, project)
			if err != nil {
				return err
			}
			if store.Repo == nil {
				return usageErrorf("this repository is not connected to a plan repo; %w", planstore.ErrClaimsNeedRepo)
			}
			plans, err := claimPlans(cmd, store, plan)
			if err != nil {
				return err
			}
			if len(args) == 0 {
				return listClaims(cmd, plans)
			}
			t, err := findTicket(cmd, plans, args[0])
			if err != nil {
				return err
			}
			if release {
				id, err := t.Plan.ReleaseClaim(cmd.Context(), t.ID, t.Name())
				if err != nil {
					return err
				}
				return afterSync(cmd, func() error { return sayReleased(cmd, t, id) })
			}
			id, old, err := t.Plan.Claim(cmd.Context(), t.ID, planstore.ClaimOptions{Name: t.Name(), TakeOver: takeOver})
			if err != nil {
				return err
			}
			return afterSync(cmd, func() error { return sayClaimed(cmd, t, id, old) })
		},
	}
	addPlanFlags(cmd, &plan, &project)
	cmd.Flags().BoolVar(&takeOver, "take-over", false, "take the ticket from a session that was not seen for a day, or from another session of yours")
	cmd.Flags().BoolVar(&release, "release", false, "give up your claim")
	return cmd
}

// claimPlans returns the plans of the plan repo, or the one that is named.
func claimPlans(cmd *cobra.Command, store planstore.Store, name string) ([]planstore.Plan, error) {
	plans, err := store.RepoPlans(cmd.Context(), name)
	return plans, planUsageError(err)
}

// findTicket finds the ticket that the user typed.
func findTicket(cmd *cobra.Command, plans []planstore.Plan, typed string) (planstore.TicketRef, error) {
	t, broken, err := planstore.FindTicket(cmd.Context(), plans, typed)
	if err != nil {
		return t, planUsageError(err)
	}
	for _, err := range broken {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", err)
	}
	return t, nil
}

// sayClaimed prints how the claim ended, after the push. It fails when another claim was first.
func sayClaimed(cmd *cobra.Command, t planstore.TicketRef, id string, old *planstore.Claim) error {
	from := ""
	if old != nil {
		from = ", taken over from " + planstore.Who(old.Origin)
	}
	c, err := t.Plan.ClaimByID(cmd.Context(), id)
	if errors.Is(err, planrepo.ErrTooOld) { // the push found that out, after the claim or its renewal was written
		_, err = fmt.Fprintf(cmd.OutOrStdout(), "pending %s: %s%s\nThis agi is too old to push the claim or to check it, so do not count on it yet. The first agi command after the update of agi sends it; `agi run claim` then shows whether it counts.\n",
			t.Name(), planstore.PlainText(t.Title, 0), from)
		return err
	}
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	switch c.State {
	case planstore.ClaimHeld, planstore.ClaimStale:
		_, err = fmt.Fprintf(out, "claimed %s: %s%s\n", t.Name(), planstore.PlainText(t.Title, 0), from)
	case planstore.ClaimPending:
		if c.Renewal {
			_, err = fmt.Fprintf(out, "pending %s: %s\nThe ticket was yours when this machine last synced, but agi could not push that you still work on it. Somebody may have taken it over since. `agi run claim` shows it after the next sync.\n",
				t.Name(), planstore.PlainText(t.Title, 0))
			break
		}
		_, err = fmt.Fprintf(out, "pending %s: %s%s\nThe claim is only on this machine and does not count yet: whoever pushes a claim first gets the ticket. The next agi command that can push sends it; `agi run claim` shows whether it counts.\n",
			t.Name(), planstore.PlainText(t.Title, 0), from)
	default:
		who := "somebody else"
		if c.By != nil {
			who = planstore.Who(c.By.Origin)
		}
		err = &ExitError{Code: ExitFailure, Err: fmt.Errorf("lost %s: it belongs to %s, whose claim counts. Do not work on it", t.Name(), who)}
	}
	return err
}

func sayReleased(cmd *cobra.Command, t planstore.TicketRef, id string) error {
	c, err := t.Plan.ClaimByID(cmd.Context(), id)
	if err != nil && !errors.Is(err, planrepo.ErrTooOld) { // that one the push found out, after the release was written
		return err
	}
	later := ""
	if !c.Sent {
		later = " (on this machine; the others see it once it is pushed)"
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "released %s%s\n", t.Name(), later)
	return err
}

// listClaims prints the open claims of tickets that are not done. The sync before the command brought in those of
// the others.
func listClaims(cmd *cobra.Command, plans []planstore.Plan) error {
	rows := [][]any{}
	var broken []error
	for _, p := range plans {
		claims, err := p.OpenClaims(cmd.Context())
		if err != nil {
			broken = append(broken, fmt.Errorf("plan %s: %w", planstore.PlainText(p.ID, 0), err))
			continue
		}
		if len(claims) == 0 {
			continue
		}
		tickets, err := p.TicketRefs(cmd.Context())
		if err != nil {
			broken = append(broken, err)
			continue
		}
		for _, c := range claims {
			at := slices.IndexFunc(tickets, func(t planstore.TicketRef) bool { return t.ID == c.Ticket })
			if at < 0 || tickets[at].Status == "done" {
				continue
			}
			seen := "unknown"
			if !c.Seen.IsZero() {
				seen = c.Seen.UTC().Format(time.RFC3339)
			}
			rows = append(rows, []any{tickets[at].Name(), string(c.State), planstore.Who(c.Origin), seen, planstore.PlainText(p.ID, 0), planstore.PlainText(tickets[at].Title, 60)})
		}
	}
	if len(rows) == 0 {
		if _, err := io.WriteString(cmd.OutOrStdout(), "no open claims\n"); err != nil {
			return err
		}
	} else if err := renderTable(cmd.OutOrStdout(), planstore.Result{Columns: []string{"ticket", "state", "who", "last seen", "plan", "title"}, Rows: rows}); err != nil {
		return err
	}
	return errors.Join(broken...)
}
