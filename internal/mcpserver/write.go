package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// The parts of callLimit that a call that writes keeps back. The sync before the write leaves writeLimit, for the write
// and its push. The push waits for the remote until pushLimit is left, for the files that others changed, and it ends
// when only answerLimit is left: what was written has to reach the agent.
const (
	writeLimit  = 35 * time.Second
	pushLimit   = 10 * time.Second
	answerLimit = 5 * time.Second
)

// How long a text of an agent may be, in characters.
const (
	maxName  = 200
	maxTopic = 100
	maxText  = 4000
)

type claimInput struct {
	Ticket   string `json:"ticket" jsonschema:"the ticket, by its id or its number in the tracker"`
	Plan     string `json:"plan,omitempty" jsonschema:"the plan of the ticket, by its id such as 12-2026/shop or its name; needed only when more than one plan has the ticket"`
	TakeOver bool   `json:"take_over,omitempty" jsonschema:"take the ticket from a session that was not seen for a day, or from another session of the same person; only when the person you work for wants that"`
	Release  bool   `json:"release,omitempty" jsonschema:"give up the claim instead"`
}

type progressInput struct {
	Ticket string `json:"ticket" jsonschema:"the ticket, by its id or its number in the tracker"`
	Status string `json:"status" jsonschema:"todo, in_progress or done"`
	Plan   string `json:"plan,omitempty" jsonschema:"the plan of the ticket, by its id or name; needed only when more than one plan has the ticket"`
}

type decideInput struct {
	Plan       string `json:"plan" jsonschema:"the plan, by its id such as 12-2026/shop or its name"`
	Topic      string `json:"topic" jsonschema:"one or two words, such as payments; up to 100 characters"`
	Question   string `json:"question" jsonschema:"what was open; up to 4000 characters"`
	Answer     string `json:"answer" jsonschema:"what was decided; up to 4000 characters"`
	Why        string `json:"why,omitempty" jsonschema:"the reason; up to 4000 characters"`
	DecidedBy  string `json:"decided_by,omitempty" jsonschema:"user only when the person you work for decided it, else recommendation, which it is when left out"`
	Scope      string `json:"scope,omitempty" jsonschema:"whom it concerns: repo:<host/path>, epic:<id> or ticket:<id>; the whole plan when left out"`
	Supersedes string `json:"supersedes,omitempty" jsonschema:"the id of the decision that this one replaces"`
}

type blockInput struct {
	Blocker string `json:"blocker" jsonschema:"the ticket that has to be done first, by its id or its number in the tracker"`
	Blocked string `json:"blocked" jsonschema:"the ticket that has to wait for it, of the same plan"`
	Plan    string `json:"plan,omitempty" jsonschema:"the plan of both tickets, by its id or name; needed only when more than one plan has them"`
}

// addWriteTools adds the tools that change the plan for the team. A call that is repeated writes nothing twice, so each
// is idempotent. destroys is whether a call can end or replace what is there. They reach the remote of the team, so their world
// is open. Codex runs a tool that neither destroys nor has an open world without asking the person.
func (s *server) addWriteTools(srv *mcp.Server) {
	writes := func(title string, destroys bool) *mcp.ToolAnnotations {
		open := true
		return &mcp.ToolAnnotations{Title: title, DestructiveHint: &destroys, IdempotentHint: true, OpenWorldHint: &open}
	}
	const again = " It is shared with the whole team. Calling it again with the same input is safe."
	mcp.AddTool(srv, &mcp.Tool{
		Name: "claim",
		Description: "Claims a ticket for this session, before you start on it. The first claim that is pushed wins: the answer says claimed, pending or lost, and only claimed counts. " +
			"It can also give a claim up, or take over one that is stale." + again,
		Annotations: writes("Claim a ticket", true), // a takeover ends the claim of somebody else
	}, s.claim)
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "progress",
		Description: "Sets the status of a ticket to todo, in_progress or done. It refuses a ticket that another session has claimed." + again,
		Annotations: writes("Set the status of a ticket", true),
	}, s.progress)
	mcp.AddTool(srv, &mcp.Tool{
		Name: "decide",
		Description: "Records a decision in a plan, which the sessions that it concerns then see in their inbox. A decision never changes: a new one supersedes it. " +
			"Write no secrets into it." + again,
		Annotations: writes("Record a decision", false),
	}, s.decide)
	mcp.AddTool(srv, &mcp.Tool{
		Name:        "block",
		Description: "Records that the ticket `blocked` cannot start before the ticket `blocker` is done. They can be of different repositories, but of one plan." + again,
		Annotations: writes("Block a ticket", false),
	}, s.block)
}

// wrote is a write that is on this machine. answer says how it ended once the push was tried; saved is the answer when
// that cannot be found out.
type wrote struct {
	saved  string
	answer func(ctx context.Context) (string, error)
}

// lostError is a claim that lost.
type lostError struct{ text string }

func (e *lostError) Error() string { return e.text }

// write is what every tool that writes does: the first half of the sync, the write, the second half and the answer. do
// has the lock of the clone, so nothing changes between what it looks at and what it writes; the lock is free again while
// agi waits for the remote. What do has written stays, whatever happens after it.
func (s *server) write(ctx context.Context, req *mcp.CallToolRequest, do func(ctx context.Context, store planstore.Store) (wrote, error)) (*mcp.CallToolResult, any, error) {
	ctx, leave, err := s.turn(ctx)
	if err != nil {
		return nil, nil, refused(err, true)
	}
	defer leave()
	end, _ := ctx.Deadline()
	fresh, push := s.FetchToWrite(ctx, max(0, time.Until(end)-writeLimit))
	if ctx.Err() != nil {
		return nil, nil, refused(ctx.Err(), true)
	}
	w, err := s.locked(ctx, req, do)
	if err != nil {
		return nil, nil, refused(err, fresh)
	}
	done := s.finish(ctx, w, push)
	if done.err != nil {
		return nil, nil, done.err
	}
	return textResult(done.text, true), nil, nil
}

// ending is what the agent reads about a write that is on this machine.
type ending struct {
	text string
	err  error // the claim lost
}

// finish pushes and finds out how the write ended.
func (s *server) finish(ctx context.Context, w wrote, push func(context.Context, time.Duration)) ending {
	end, _ := ctx.Deadline()
	sending, cancel := context.WithDeadline(ctx, end.Add(-answerLimit))
	push(sending, max(0, time.Until(end)-pushLimit))
	cancel()
	text, err := w.answer(ctx)
	var lost *lostError
	switch {
	case errors.As(err, &lost):
		return ending{err: lost}
	case err != nil: // no error for the agent, which would take it for no write
		s.Warn(err.Error())
		text = w.saved + " It is saved on this machine, but agi could not find out whether the team has it: " +
			planstore.PlainText(planrepo.Redact(err.Error()), maxError) + "\nCall the tool again to see how it ended."
	}
	return ending{text: text + "\n"}
}

// locked runs do with the lock of the clone, for the session of the call.
func (s *server) locked(ctx context.Context, req *mcp.CallToolRequest, do func(ctx context.Context, store planstore.Store) (wrote, error)) (wrote, error) {
	store, err := s.Open(ctx)
	if err != nil {
		return wrote{}, err
	}
	if store.Repo == nil {
		return wrote{}, &planrepo.NotConnectedError{Root: store.Info.Root}
	}
	ctx, leave, err := store.Repo.Enter(ctx)
	if err != nil {
		return wrote{}, err
	}
	defer leave()
	if err := store.Repo.Whole(ctx); err != nil {
		return wrote{}, err
	}
	return do(ctx, store.InSession(sessionOf(req.Params.Meta)))
}

// refused is the error of a tool that wrote nothing.
func refused(err error, fresh bool) error {
	var alone *planrepo.NotConnectedError
	var claim *planstore.ClaimRefusedError
	var lookup *planstore.LookupError
	switch {
	case errors.As(err, &alone):
		return errors.New(notConnected)
	case errors.As(err, &claim), errors.As(err, &lookup):
		text := "nothing was written: " + planstore.PlainText(strings.ReplaceAll(err.Error(), "--take-over", "take_over"), maxError)
		if !fresh {
			text += " (agi could not bring the plans up to date just now, so this may have changed)"
		}
		return errors.New(text)
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return errors.New("agi did not finish in time; call the tool again, which writes nothing twice")
	}
	return failed(err)
}

// ticketIn finds a ticket among the plans.
func (s *server) ticketIn(ctx context.Context, plans []planstore.Plan, name string) (planstore.TicketRef, error) {
	t, broken, err := planstore.FindTicket(ctx, plans, name)
	if err == nil {
		for _, b := range broken {
			s.Warn(b.Error())
		}
	}
	return t, err
}

func ident(t planstore.TicketRef) string {
	return planstore.PlainText(t.Name(), maxName) + " in plan " + planstore.PlainText(t.Plan.ID, maxName)
}

func (s *server) claim(ctx context.Context, req *mcp.CallToolRequest, in claimInput) (*mcp.CallToolResult, any, error) {
	if err := names(&in.Ticket, &in.Plan); err != nil {
		return nil, nil, err
	}
	if in.TakeOver && in.Release {
		return nil, nil, errors.New("take_over and release do not go together")
	}
	return s.write(ctx, req, func(ctx context.Context, store planstore.Store) (wrote, error) {
		plans, err := store.RepoPlans(ctx, in.Plan)
		if err != nil {
			return wrote{}, err
		}
		t, err := s.ticketIn(ctx, plans, in.Ticket)
		if err != nil {
			return wrote{}, err
		}
		if in.Release {
			id, err := t.Plan.ReleaseClaim(ctx, t.ID, planstore.PlainText(t.Name(), maxName))
			if err != nil {
				return wrote{}, err
			}
			done := "released " + ident(t) + "."
			return wrote{done, func(ctx context.Context) (string, error) {
				c, err := t.Plan.ClaimByID(ctx, id)
				return done + unsent(c.Sent), err
			}}, nil
		}
		id, old, err := t.Plan.Claim(ctx, t.ID, planstore.ClaimOptions{Name: planstore.PlainText(t.Name(), maxName), TakeOver: in.TakeOver})
		if err != nil {
			return wrote{}, err
		}
		from := ""
		if old != nil {
			from = ", taken over from " + planstore.Who(old.Origin)
		}
		return wrote{"A claim of " + ident(t) + from + " was made, which may not count yet.", func(ctx context.Context) (string, error) {
			c, err := t.Plan.ClaimByID(ctx, id)
			if err != nil {
				return "", err
			}
			switch {
			case c.State == planstore.ClaimHeld, c.State == planstore.ClaimStale:
				return "claimed " + ident(t) + from + ". It is yours now.", nil
			case c.State == planstore.ClaimPending && c.Renewal:
				return "pending " + ident(t) + ": the ticket was yours when this machine last synced, but agi could not push that you still work on it. " +
					"Somebody may have taken it over since. Call claim again later to see.", nil
			case c.State == planstore.ClaimPending:
				return "pending " + ident(t) + from + ": the claim is only on this machine, because agi could not push it, and does not count yet. " +
					"Whoever pushes a claim first gets the ticket. The next agi command or call that can push sends it; call claim again to see whether it counts.", nil
			}
			who := "somebody else"
			if c.By != nil {
				who = planstore.Who(c.By.Origin)
			}
			return "", &lostError{"lost " + ident(t) + ": it belongs to " + who + ", whose claim counts. Do not work on it."}
		}}, nil
	})
}

func (s *server) progress(ctx context.Context, req *mcp.CallToolRequest, in progressInput) (*mcp.CallToolResult, any, error) {
	if err := names(&in.Ticket, &in.Plan, &in.Status); err != nil {
		return nil, nil, err
	}
	return s.write(ctx, req, func(ctx context.Context, store planstore.Store) (wrote, error) {
		plans, err := store.RepoPlans(ctx, in.Plan)
		if err != nil {
			return wrote{}, err
		}
		t, err := s.ticketIn(ctx, plans, in.Ticket)
		if err != nil {
			return wrote{}, err
		}
		was, w, err := t.Plan.SetProgress(ctx, t.ID, planstore.PlainText(t.Name(), maxName), in.Status)
		if err != nil {
			return wrote{}, err
		}
		done := fmt.Sprintf("%s is %s now; it was %s.", ident(t), in.Status, was)
		if w.Already {
			done = fmt.Sprintf("%s is %s already, so nothing was written.", ident(t), in.Status)
		}
		return s.shared(t.Plan, w, done, func(ctx context.Context) (string, error) {
			// Somebody may have been first with a claim, which the push brought in.
			claims, err := t.Plan.OpenClaims(ctx)
			if err != nil {
				return "", err
			}
			for _, c := range claims {
				if c.Ticket == t.ID {
					if !c.SameSession(t.Plan.Origin) {
						return " It belongs to " + planstore.Who(c.Origin) + " by now. Do not work on it without them.", nil
					}
					return "", nil
				}
			}
			if in.Status == "in_progress" {
				return " Nobody has claimed it: call claim, so that nobody else starts on it.", nil
			}
			return "", nil
		}), nil
	})
}

func (s *server) decide(ctx context.Context, req *mcp.CallToolRequest, in decideInput) (*mcp.CallToolResult, any, error) {
	if in.Plan == "" {
		return nil, nil, errors.New("plan must not be empty")
	}
	if err := names(&in.Plan, &in.Scope, &in.Supersedes, &in.DecidedBy); err != nil {
		return nil, nil, err
	}
	for _, t := range []struct {
		name string
		text *string
		max  int
	}{{"topic", &in.Topic, maxTopic}, {"question", &in.Question, maxText}, {"answer", &in.Answer, maxText}, {"why", &in.Why, maxText}} {
		if err := text(t.name, t.text, t.max); err != nil {
			return nil, nil, err
		}
	}
	d := planstore.NewDecision{Topic: in.Topic, Question: in.Question, Answer: in.Answer, Why: in.Why, DecidedBy: in.DecidedBy, Scope: in.Scope}
	if d.DecidedBy == "" {
		d.DecidedBy = "recommendation"
	}
	if in.Supersedes != "" {
		var err error
		if d.Supersedes, err = strconv.ParseInt(in.Supersedes, 10, 64); err != nil || d.Supersedes <= 0 {
			return nil, nil, errors.New("supersedes must be the id of a decision, which is a number")
		}
	}
	return s.write(ctx, req, func(ctx context.Context, store planstore.Store) (wrote, error) {
		plans, err := store.RepoPlans(ctx, in.Plan)
		if err != nil {
			return wrote{}, err
		}
		id, w, err := plans[0].AddDecision(ctx, d)
		if err != nil {
			return wrote{}, err
		}
		in := planstore.PlainText(plans[0].ID, maxName)
		done := fmt.Sprintf("recorded decision %d in plan %s.", id, in)
		if w.Already {
			done = fmt.Sprintf("plan %s has this decision already, as %d, so nothing was written.", in, id)
		}
		return s.shared(plans[0], w, done, nil), nil
	})
}

func (s *server) block(ctx context.Context, req *mcp.CallToolRequest, in blockInput) (*mcp.CallToolResult, any, error) {
	if err := names(&in.Blocker, &in.Blocked, &in.Plan); err != nil {
		return nil, nil, err
	}
	return s.write(ctx, req, func(ctx context.Context, store planstore.Store) (wrote, error) {
		plans, err := store.RepoPlans(ctx, in.Plan)
		if err != nil {
			return wrote{}, err
		}
		blocked, err := s.ticketIn(ctx, plans, in.Blocked)
		if err != nil {
			return wrote{}, fmt.Errorf("blocked: %w", err)
		}
		blocker, err := s.ticketIn(ctx, []planstore.Plan{blocked.Plan}, in.Blocker)
		if err != nil {
			return wrote{}, fmt.Errorf("blocker, in plan %s of the blocked ticket: %w", blocked.Plan.ID, err)
		}
		w, err := blocked.Plan.AddBlock(ctx, blocker.ID, blocked.ID)
		if err != nil {
			return wrote{}, err
		}
		done := fmt.Sprintf("%s now waits until %s is done.", ident(blocked), planstore.PlainText(blocker.Name(), maxName))
		if w.Already {
			done = fmt.Sprintf("%s waits for %s already, so nothing was written.", ident(blocked), planstore.PlainText(blocker.Name(), maxName))
		}
		return s.shared(blocked.Plan, w, done, nil), nil
	})
}

// shared is the answer of a write that the push does not decide: done, whether the team has it, and what more says.
func (s *server) shared(p planstore.Plan, w planstore.Written, done string, more func(ctx context.Context) (string, error)) wrote {
	return wrote{done, func(ctx context.Context) (string, error) {
		has, err := p.Sent(ctx, w)
		if err != nil {
			return "", err
		}
		add := ""
		if more != nil {
			if add, err = more(ctx); err != nil {
				return "", err
			}
		}
		return done + unsent(has) + add, nil
	}}
}

func unsent(sent bool) string {
	if sent {
		return ""
	}
	return " It is only on this machine, because agi could not push it: the next agi command or call that can push sends it to the team."
}

// names checks the short inputs, which name something.
func names(all ...*string) error {
	for _, name := range all {
		if utf8.RuneCountInString(*name) > maxName || strings.ContainsFunc(*name, unicode.IsControl) {
			return fmt.Errorf("a name has more than %d characters or a control character", maxName)
		}
		*name = strings.TrimSpace(*name)
	}
	return nil
}

// text checks an input that goes into a record. It is data for whoever reads it.
func text(name string, t *string, limit int) error {
	*t = strings.TrimSpace(strings.ReplaceAll(*t, "\r\n", "\n"))
	if n := utf8.RuneCountInString(*t); n > limit {
		return fmt.Errorf("%s has %d characters, and at most %d are allowed", name, n, limit)
	}
	if strings.ContainsFunc(*t, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) {
		return fmt.Errorf("%s has a control character", name)
	}
	return nil
}
