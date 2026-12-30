package cli

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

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
				id, err := t.plan.ReleaseClaim(cmd.Context(), t.id, t.name())
				if err != nil {
					return err
				}
				return afterSync(cmd, func() error { return sayReleased(cmd, t, id) })
			}
			id, old, err := t.plan.Claim(cmd.Context(), t.id, planstore.ClaimOptions{Name: t.name(), TakeOver: takeOver})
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
	if name != "" {
		p, _, err := store.Find(cmd.Context(), name)
		if err != nil {
			return nil, planUsageError(err)
		}
		if p.Repo == nil {
			return nil, usageErrorf("plan %s is in this repository, not in the plan repo; %w", planstore.PlainText(p.ID, 0), planstore.ErrClaimsNeedRepo)
		}
		return []planstore.Plan{p}, nil
	}
	plans, _, err := store.Plans(cmd.Context())
	return slices.DeleteFunc(plans, func(p planstore.Plan) bool { return p.Repo == nil }), err
}

// claimTicket is a ticket of a plan.
type claimTicket struct {
	plan                       planstore.Plan
	id, tracker, title, status string
}

// name is what the user calls the ticket: its number in the tracker, or its id.
func (t claimTicket) name() string {
	if t.tracker != "" {
		return planstore.PlainText(t.tracker, 0)
	}
	return planstore.PlainText(t.id, 0)
}

func planTickets(cmd *cobra.Command, p planstore.Plan) ([]claimTicket, error) {
	res, err := planstore.Query(cmd.Context(), p, "SELECT id, coalesce(tracker_id, ''), title, status FROM tickets ORDER BY id", planstore.Options{})
	if err != nil {
		return nil, fmt.Errorf("plan %s: %w", planstore.PlainText(p.ID, 0), err)
	}
	out := make([]claimTicket, len(res.Rows))
	for i, row := range res.Rows {
		out[i] = claimTicket{p, fmt.Sprint(row[0]), fmt.Sprint(row[1]), fmt.Sprint(row[2]), fmt.Sprint(row[3])}
	}
	return out, nil
}

// findTicket finds the ticket with the id, or the number in the tracker, that the user typed. A plan that agi
// cannot read does not hide the ticket of another one.
func findTicket(cmd *cobra.Command, plans []planstore.Plan, typed string) (claimTicket, error) {
	var found []claimTicket
	var broken []error
	for _, p := range plans {
		tickets, err := planTickets(cmd, p)
		if err != nil {
			broken = append(broken, err)
		}
		for _, t := range tickets {
			if t.id == typed || t.tracker != "" && strings.EqualFold(t.tracker, typed) {
				found = append(found, t)
			}
		}
	}
	shown := planstore.PlainText(typed, 100)
	switch len(found) {
	case 0:
		if len(broken) > 0 {
			return claimTicket{}, errors.Join(append([]error{fmt.Errorf("no plan that agi can read has the ticket %s", shown)}, broken...)...)
		}
		return claimTicket{}, usageErrorf("no plan of the plan repo has the ticket %s", shown)
	case 1:
		for _, err := range broken {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: %s\n", err)
		}
		return found[0], nil
	}
	in := make([]string, len(found))
	for i, t := range found {
		in[i] = planstore.PlainText(t.plan.ID+" "+t.id, 0)
	}
	return claimTicket{}, usageErrorf("more than one ticket is %s: %s; pass --plan <name>, and the id of the ticket", shown, strings.Join(in, ", "))
}

// sayClaimed prints how the claim ended, after the push. It fails when another claim was first.
func sayClaimed(cmd *cobra.Command, t claimTicket, id string, old *planstore.Claim) error {
	c, err := t.plan.ClaimByID(cmd.Context(), id)
	if err != nil {
		return err
	}
	from := ""
	if old != nil {
		from = ", taken over from " + planstore.Who(old.Origin)
	}
	out := cmd.OutOrStdout()
	switch c.State {
	case planstore.ClaimHeld, planstore.ClaimStale:
		_, err = fmt.Fprintf(out, "claimed %s: %s%s\n", t.name(), planstore.PlainText(t.title, 0), from)
	case planstore.ClaimPending:
		if c.Renewal {
			_, err = fmt.Fprintf(out, "pending %s: %s\nThe ticket was yours when this machine last synced, but agi could not push that you still work on it. Somebody may have taken it over since. `agi run claim` shows it after the next sync.\n",
				t.name(), planstore.PlainText(t.title, 0))
			break
		}
		_, err = fmt.Fprintf(out, "pending %s: %s%s\nThe claim is only on this machine and does not count yet: whoever pushes a claim first gets the ticket. The next agi command that can push sends it; `agi run claim` shows whether it counts.\n",
			t.name(), planstore.PlainText(t.title, 0), from)
	default:
		who := "somebody else"
		if c.By != nil {
			who = planstore.Who(c.By.Origin)
		}
		err = &ExitError{Code: ExitFailure, Err: fmt.Errorf("lost %s: it belongs to %s, whose claim counts. Do not work on it", t.name(), who)}
	}
	return err
}

func sayReleased(cmd *cobra.Command, t claimTicket, id string) error {
	c, err := t.plan.ClaimByID(cmd.Context(), id)
	if err != nil {
		return err
	}
	later := ""
	if !c.Sent {
		later = " (on this machine; the others see it once it is pushed)"
	}
	_, err = fmt.Fprintf(cmd.OutOrStdout(), "released %s%s\n", t.name(), later)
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
		tickets, err := planTickets(cmd, p)
		if err != nil {
			broken = append(broken, err)
			continue
		}
		for _, c := range claims {
			at := slices.IndexFunc(tickets, func(t claimTicket) bool { return t.id == c.Ticket })
			if at < 0 || tickets[at].status == "done" {
				continue
			}
			seen := "unknown"
			if !c.Seen.IsZero() {
				seen = c.Seen.UTC().Format(time.RFC3339)
			}
			rows = append(rows, []any{tickets[at].name(), string(c.State), planstore.Who(c.Origin), seen, planstore.PlainText(p.ID, 0), planstore.PlainText(tickets[at].title, 60)})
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
