package planstore

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

// TicketRef is a ticket of a plan of the plan repo, as a person or an agent named it.
type TicketRef struct {
	Plan                       Plan
	ID, Tracker, Title, Status string
}

// Name is what people call the ticket: its number in the tracker, or its id. It is on one line.
func (t TicketRef) Name() string {
	if t.Tracker != "" {
		return PlainText(t.Tracker, 0)
	}
	return PlainText(t.ID, 0)
}

// LookupError means that a name leads to no plan or ticket of the plan repo, or to more than one. Nothing was written.
type LookupError struct{ Reason string }

func (e *LookupError) Error() string { return e.Reason }

// RepoPlans returns the plans of the plan repo, or the one with the name.
func (s Store) RepoPlans(ctx context.Context, name string) ([]Plan, error) {
	if s.Repo == nil {
		return nil, &planrepo.NotConnectedError{Root: s.Info.Root}
	}
	if name == "" {
		plans, _, err := s.Plans(ctx)
		return slices.DeleteFunc(plans, func(p Plan) bool { return p.Repo == nil }), err
	}
	p, _, err := s.Find(ctx, name)
	if err != nil {
		return nil, err
	}
	if p.Repo == nil {
		return nil, &LookupError{fmt.Sprintf("plan %s is in this repository, not in the plan repo; %v", PlainText(p.ID, 0), ErrClaimsNeedRepo)}
	}
	return []Plan{p}, nil
}

// TicketRefs returns the tickets of the plan in the order they were made.
func (p Plan) TicketRefs(ctx context.Context) ([]TicketRef, error) {
	res, err := Query(ctx, p, "SELECT id, coalesce(tracker_id, ''), title, status FROM tickets ORDER BY "+p.TicketOrder(ctx), Options{})
	if err != nil {
		return nil, fmt.Errorf("plan %s: %w", PlainText(p.ID, 0), err)
	}
	out := make([]TicketRef, len(res.Rows))
	for i, row := range res.Rows {
		out[i] = TicketRef{p, fmt.Sprint(row[0]), fmt.Sprint(row[1]), fmt.Sprint(row[2]), fmt.Sprint(row[3])}
	}
	return out, nil
}

// FindTicket finds the ticket with the id, or the number in the tracker, that somebody typed. A plan that agi cannot
// read does not hide the ticket of another one: broken says which plans those are.
func FindTicket(ctx context.Context, plans []Plan, typed string) (t TicketRef, broken []error, err error) {
	var found []TicketRef
	for _, p := range plans {
		tickets, err := p.TicketRefs(ctx)
		if err != nil {
			broken = append(broken, err)
		}
		for _, t := range tickets {
			if strings.EqualFold(t.ID, typed) || t.Tracker != "" && strings.EqualFold(t.Tracker, typed) {
				found = append(found, t)
			}
		}
	}
	shown := PlainText(typed, 100)
	switch len(found) {
	case 0:
		if len(broken) > 0 {
			return TicketRef{}, broken, errors.Join(append([]error{fmt.Errorf("no plan that agi can read has the ticket %s", shown)}, broken...)...)
		}
		return TicketRef{}, nil, &LookupError{"no plan of the plan repo has the ticket " + shown}
	case 1:
		return found[0], broken, nil
	}
	in := make([]string, len(found))
	for i, t := range found {
		in[i] = PlainText(t.Plan.ID+" "+t.ID, 0)
	}
	return TicketRef{}, broken, &LookupError{fmt.Sprintf("more than one ticket is %s: %s; name the plan too, and the id of the ticket", shown, strings.Join(in, ", "))}
}
