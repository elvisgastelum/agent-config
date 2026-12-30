package inbox

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// How many tickets one text of Next has.
const (
	DefaultNext = 5
	MaxNext     = 10
)

// NextOptions says which tickets Next offers.
type NextOptions struct {
	Plan string // the id of a plan, or its name without the month; "" for all plans
	Max  int    // 1 to MaxNext; 0 for DefaultNext
}

// offer is a ticket that somebody can start.
type offer struct {
	*scope
	ticket planstore.TeamTicket
	rank   int
}

// Next returns the tickets that a session in the repository of store can start: not started, with no open blocker and
// no open claim, of this repository or of none, in an active plan. Those assigned to the person of the session come
// first, then those of nobody, then those of others; within that by plan and id. Like Read it uses the plans as they are
// on this machine, never waits for the network, and fails with a planrepo.NotConnectedError without a plan repo.
func Next(ctx context.Context, store planstore.Store, opt NextOptions) (string, error) {
	if store.Repo == nil {
		return "", &planrepo.NotConnectedError{Root: store.Info.Root}
	}
	plans, err := store.Team(ctx, nil)
	if err != nil {
		return "", err
	}
	return nextText(ctx, store.Me(), store.Repo.Key, plans, authorsOf(store.Repo, plans), opt)
}

func nextText(ctx context.Context, me planstore.Origin, planRepo string, plans []planstore.TeamPlan, authorsOf func(context.Context, []string) (map[string]planrepo.Author, error), opt NextOptions) (string, error) {
	if opt.Plan != "" {
		plans = slices.DeleteFunc(slices.Clone(plans), func(t planstore.TeamPlan) bool {
			_, name, _ := strings.Cut(t.ID, "/")
			return opt.Plan != t.ID && opt.Plan != name
		})
		if len(plans) == 0 {
			return "", fmt.Errorf("the plan repo has no plan %s", quoted(opt.Plan, maxName))
		}
	}
	if opt.Max == 0 {
		opt.Max = DefaultNext
	}
	var offers []offer
	var broken, partly, drafts []string
	claimed, blocked := 0, 0
	for _, t := range plans {
		if t.Err != nil {
			broken = append(broken, ident(t.ID))
			continue
		}
		s := scopeOf(me, t, planCursor{})
		if s == nil {
			continue
		}
		if t.Status != planstore.PlanWritten {
			drafts = append(drafts, ident(t.ID))
			continue
		}
		if t.SetAside > 0 {
			partly = append(partly, ident(t.ID))
		}
		waits := map[string]bool{}
		for pair := range s.open {
			waits[pair[1]] = true
		}
		for id, ticket := range t.Tickets {
			if ticket.Status != "todo" || !s.ours(ticket) {
				continue
			}
			if _, taken := t.Open[id]; taken {
				claimed++
				continue
			}
			if waits[id] {
				blocked++
				continue
			}
			o := offer{scope: s, ticket: ticket, rank: 1}
			switch {
			case ticket.Assignee != "" && ticket.Assignee == me.Actor:
				o.rank = 0
			case ticket.Assignee != "":
				o.rank = 2
			}
			offers = append(offers, o)
		}
	}
	slices.SortFunc(offers, func(a, b offer) int {
		return cmp.Or(cmp.Compare(a.rank, b.rank), cmp.Compare(a.plan.ID, b.plan.ID), cmp.Compare(a.ticket.ID, b.ticket.ID))
	})
	shown := offers[:min(len(offers), opt.Max)]
	var files []string
	for _, o := range shown {
		files = append(files, o.ticket.File)
	}
	by, err := authorsOf(ctx, distinct(files))
	if err != nil {
		return "", err
	}

	var b strings.Builder
	_, _ = fmt.Fprintf(&b, "Tickets to start next: %d of %d\n%s", len(shown), len(offers), about(me, planRepo))
	if len(shown) > 0 {
		b.WriteString("\n")
	}
	for _, o := range shown {
		whose := "assigned to nobody"
		switch o.rank {
		case 0:
			whose = "assigned to you"
		case 2:
			whose = "assigned to " + ident(o.ticket.Assignee) + ", so ask them first"
		}
		repo := "of no repository in particular"
		if o.ticket.Repo != "" {
			repo = "of this repository"
		}
		_, _ = fmt.Fprintf(&b, "- ticket %s in plan %s, %s, %s\n%s", o.name(o.ticket), ident(o.plan.ID), repo, whose, o.title(o.ticket, by))
	}
	b.WriteString("\n")
	if claimed+blocked > 0 {
		_, _ = fmt.Fprintf(&b, "Not offered here: %d not started that somebody has claimed, %d that wait for a blocker.\n", claimed, blocked)
	}
	for _, p := range []struct {
		plans []string
		what  string
	}{{broken, "agi cannot read %s, so their tickets are missing here."}, {partly, "agi reads %s only in part, so a blocker can be missing here."}, {drafts, "Nothing is offered of %s: they are drafts, whose status is not yet written."}} {
		if len(p.plans) > 0 {
			names := strings.Join(p.plans[:min(len(p.plans), limits[problems])], ", ")
			if more := len(p.plans) - limits[problems]; more > 0 {
				names += fmt.Sprintf(" and %d more", more)
			}
			_, _ = fmt.Fprintf(&b, p.what+"\n", "the plans "+names)
		}
	}
	if len(shown) > 0 {
		b.WriteString("Claim a ticket before you start it: agi run claim <ticket>\n")
	}
	return b.String(), nil
}
