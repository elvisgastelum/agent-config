package planstore

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

// A claim says that one session works on a ticket of a plan repo. It is made of events of claimsTable, whose key is
// the ticket and the id of the claim:
//
//	field "*"         makes the claim. Its actor, session and time are those of the event. The value is an object,
//	                  empty or with the claim that it takes over: {"takes": <claim id>, "seen": <time>}, where seen
//	                  is when that claim was last seen by the one who took it.
//	field "released"  ends it. The value is null when its owner gave it up, or the id of the claim that it lost to.
//	field "seen"      says that its owner still works on it; the value is null.
//
// A claim is open until it is released or another one takes it over; a claim that lost takes nothing over. The rules
// for one ticket with more than one open claim are in settleTicket. None of this depends on the ids or the times of
// the events, which come from the clocks of many machines.

// claimsTable is the table of the events about claims. The store has no such table.
const claimsTable = "claims"

const (
	releasedField = "released"
	seenField     = "seen"
)

var claimKey = []string{"claim_id", "ticket_id"}

// StaleAfter is how long the session of a claim may do nothing in the plan until others may take the ticket over.
const StaleAfter = 24 * time.Hour

// renewAfter is how old the last sign of a session must be for a second claim of its ticket to write a new one.
const renewAfter = time.Hour

func init() {
	planrepo.AfterFetch(planrepo.OrderClaims, "ticket claims", settleClaims)
}

// claimValue checks the value of an event of claimsTable.
func claimValue(key map[string]any, field string, value any) (any, error) {
	for _, c := range claimKey {
		if s, ok := key[c].(string); !ok || s == "" {
			return nil, fmt.Errorf("key %s must be a text", c)
		}
	}
	if !validEventID(key["claim_id"].(string)) {
		return nil, errors.New("key claim_id must be an id agi makes")
	}
	switch field {
	case rowField:
		obj, ok := value.(map[string]any)
		if !ok {
			return nil, errors.New("the value of a claim must be an object")
		}
		row := map[string]any{}
		for _, c := range []string{"takes", "seen"} { // others are of a newer agi
			if v, there := obj[c]; there {
				if row[c], ok = v.(string); !ok {
					return nil, fmt.Errorf("value %s must be a text", c)
				}
			}
		}
		return row, nil
	case releasedField:
		if id, ok := value.(string); value != nil && (!ok || !validEventID(id)) {
			return nil, errors.New("the value of released must be null or the id of a claim")
		}
		return value, nil
	case seenField:
		if value != nil {
			return nil, errors.New("the value of seen must be null")
		}
		return nil, nil
	}
	return nil, fmt.Errorf("%q is not a field of a claim", field)
}

// Claim is a claim of a ticket.
type Claim struct {
	ID       string
	Ticket   string // tickets.id
	Origin          // who made it. Anyone who can push can write any name here
	Made     time.Time
	Seen     time.Time // the last sign of its session in the plan; only where a function says so
	Released bool
	LostTo   string // the claim that was first, "" when it did not lose

	takes, takesSeen string // the claim that it takes over, and when that one was last seen then
	event            string // the id of the event that made it
}

// SameSession reports whether o is the session that made the claim.
func (c Claim) SameSession(o Origin) bool {
	return c.Actor != "" && c.Actor == o.Actor && c.Session == o.Session
}

// Stale reports whether the session of a claim was not seen for StaleAfter. A time that far in the future comes from
// a wrong clock and says nothing, so it counts as stale too.
func (c Claim) Stale(now time.Time) bool { return now.Sub(c.Seen).Abs() > StaleAfter }

// foldClaims returns the claims of a plan by id.
func foldClaims(events []Event) map[string]*Claim {
	all := map[string]*Claim{}
	for _, e := range events {
		if e.Table != claimsTable || e.Field != rowField {
			continue
		}
		id := e.Key["claim_id"].(string)
		if all[id] != nil {
			continue
		}
		row := e.Value.(map[string]any)
		c := &Claim{ID: id, Ticket: e.Key["ticket_id"].(string), Origin: e.Origin, Made: eventTime(e), event: e.ID}
		c.takes, _ = row["takes"].(string)
		c.takesSeen, _ = row["seen"].(string)
		all[id] = c
	}
	for _, e := range events {
		if e.Table != claimsTable || e.Field != releasedField {
			continue
		}
		if c := all[e.Key["claim_id"].(string)]; c != nil {
			c.Released = true
			if to, _ := e.Value.(string); to != "" && c.LostTo == "" {
				c.LostTo = to
			}
		}
	}
	return all
}

func eventTime(e Event) time.Time {
	at, _ := time.Parse(time.RFC3339, e.Time) // a time that nobody can read is long ago
	return at
}

// setSeen fills Claim.Seen from every event of the plan: an event of the same person in the same session is a sign
// of life, whatever it changed. A time far in the future is of a wrong clock, and would hide every later sign.
func setSeen(claims map[string]*Claim, events []Event) {
	last := map[[2]string]time.Time{}
	limit := eventClock().Add(StaleAfter)
	for _, e := range events {
		who := [2]string{e.Actor, e.Session}
		if at := eventTime(e); at.After(last[who]) && !at.After(limit) {
			last[who] = at
		}
	}
	for _, c := range claims {
		c.Seen = c.Made
		if at := last[[2]string{c.Actor, c.Session}]; c.Actor != "" && !at.IsZero() && (at.After(c.Seen) || c.Seen.After(limit)) {
			c.Seen = at
		}
	}
}

// openClaims returns the open claims by ticket, those of one ticket by id.
func openClaims(claims map[string]*Claim) map[string][]*Claim {
	taken := map[string]bool{}
	for _, c := range claims {
		if c.takes != "" && c.LostTo == "" && c.takes != c.ID {
			taken[c.takes] = true
		}
	}
	open := map[string][]*Claim{}
	for _, c := range claims {
		if !c.Released && !taken[c.ID] {
			open[c.Ticket] = append(open[c.Ticket], c)
		}
	}
	for _, list := range open {
		slices.SortFunc(list, func(a, b *Claim) int { return cmp.Compare(a.ID, b.ID) })
	}
	return open
}

// settleTicket returns which of the open claims of one ticket wins: the one that the pushed history added first.
// place is that order, by event (see planrepo.Clone.PushedOrder). A claim without a place was not pushed yet and
// comes after all others. Claims with one place came in one commit, or wait in what will be one: then the claim
// with the smallest SHA-256 of its id wins, which is the same everywhere, prefers nobody and is not the order of
// their ids, which is one of clocks.
func settleTicket(open []*Claim, place map[string]int) *Claim {
	return slices.MinFunc(open, func(a, b *Claim) int {
		pa, pushedA := place[a.event]
		pb, pushedB := place[b.event]
		switch {
		case pushedA && !pushedB:
			return -1
		case pushedB && !pushedA:
			return 1
		case pa != pb:
			return cmp.Compare(pa, pb)
		}
		ha, hb := sha256.Sum256([]byte(a.ID)), sha256.Sum256([]byte(b.ID))
		return bytes.Compare(ha[:], hb[:])
	})
}

// claimFile is the event of a plan as a slash path in the plan repo.
//
// The place of an event in the pushed history stays the one of this file when only a snapshot has it any more.
func claimFile(plan, event string) string {
	return planrepo.PlansDir + "/" + plan + "/" + eventRel(event)
}

// settleClaims is the after-fetch step: it releases every claim that lost, by an event that names the winner. It
// reads the history only for a ticket with more than one open claim, and that ends with the release.
func settleClaims(ctx context.Context, c *planrepo.Clone, commit string) error {
	found, err := c.ClaimEvents()
	if err != nil {
		return err
	}
	wrote := false
	for _, plan := range sortedPlans(found) {
		w, err := settlePlan(ctx, c, commit, plan, found[plan])
		if err != nil {
			return fmt.Errorf("plan %s: %w", plan, err)
		}
		wrote = wrote || w
	}
	if !wrote {
		c.Unchanged()
	}
	return nil
}

func sortedPlans(found map[string]map[string][]byte) []string {
	out := make([]string, 0, len(found))
	for plan := range found {
		out = append(out, plan)
	}
	slices.Sort(out)
	return out
}

func settlePlan(ctx context.Context, c *planrepo.Clone, commit, plan string, bodies map[string][]byte) (wrote bool, err error) {
	dir := filepath.Join(c.Plans, filepath.FromSlash(plan))
	claims := foldClaims(readableEvents(bodies))
	if err := returnedOwners(ctx, c, commit, plan, claims, func(loser, winner *Claim) error {
		wrote = true
		if err := c.Say(fmt.Sprintf("%s stays with %s, who came back before your claim was pushed; your claim is released", ticketName(dir, loser.Ticket), Who(winner.Origin))); err != nil {
			return err
		}
		return releaseClaim(dir, loser, winner.ID, loser.Origin)
	}); err != nil {
		return wrote, err
	}
	for { // the end of a claim can open the one that it took over
		again := false
		open := openClaims(claims)
		for _, ticket := range sortedKeys(open) {
			rivals := open[ticket]
			if len(rivals) < 2 {
				continue
			}
			files := make([]string, len(rivals))
			for i, r := range rivals {
				files[i] = claimFile(plan, r.event)
			}
			byFile, err := c.PushedOrder(ctx, commit, files)
			if err != nil {
				return wrote, err
			}
			place := map[string]int{}
			for i, r := range rivals {
				if at, ok := byFile[files[i]]; ok {
					place[r.event] = at
				}
			}
			winner := settleTicket(rivals, place)
			for _, loser := range rivals {
				if loser == winner {
					continue
				}
				by := loser.Origin // it was made on this machine, as it is not pushed
				if _, pushed := place[loser.event]; pushed {
					// Both were pushed by hand. Whoever sees it first writes it down.
					if by, err = OriginOf(ctx, c.Root); err != nil {
						return wrote, err
					}
				}
				if by, err = by.clean(); err != nil {
					continue // this machine cannot sign it; another one will
				}
				if _, pushed := place[loser.event]; !pushed {
					if err := c.Say(fmt.Sprintf("%s belongs to %s, whose claim was pushed first; your claim is released", ticketName(dir, ticket), Who(winner.Origin))); err != nil {
						return wrote, err
					}
				}
				if err := releaseClaim(dir, loser, winner.ID, by); err != nil {
					return wrote, err
				}
				wrote, again = true, true
			}
		}
		if !again {
			return wrote, nil
		}
	}
}

// returnedOwners calls release for each claim that waits for its push and takes over the claim of another person who
// was seen again since: that claim is not stale any more. This goes also for a takeover that was given up before its
// push, which would end the claim of the owner all the same. Once a takeover is pushed it stands.
func returnedOwners(ctx context.Context, c *planrepo.Clone, commit, plan string, claims map[string]*Claim, release func(loser, winner *Claim) error) error {
	takers := map[string][]*Claim{} // by the claim that they take over
	for _, id := range sortedKeys(claims) {
		t := claims[id]
		if old := claims[t.takes]; old != nil && t.LostTo == "" && !old.Released {
			takers[old.ID] = append(takers[old.ID], t)
		}
	}
	if len(takers) == 0 {
		return nil
	}
	if all, err := c.AllPushed(ctx, commit); err != nil || all {
		return err
	}
	dir := filepath.Join(c.Plans, filepath.FromSlash(plan))
	bodies, err := eventFiles(dir)
	if err != nil {
		return err
	}
	snaps, err := readSnapshots(dir)
	if err != nil {
		return err
	}
	held := heldEvents(snaps)
	setSeen(claims, readableEvents(bodies))
	for _, id := range sortedKeys(takers) {
		old := claims[id]
		back := func(t *Claim) bool {
			then, err := time.Parse(time.RFC3339, t.takesSeen)
			return err == nil && old.Seen.After(then) && old.Actor != t.Actor
		}
		if !slices.ContainsFunc(takers[id], back) {
			continue // which starts no git
		}
		files := make([]string, len(takers[id]))
		for i, t := range takers[id] {
			files[i] = claimFile(plan, t.event)
		}
		pushed, err := c.EverPushed(ctx, files)
		if err != nil {
			return err
		}
		for i, t := range takers[id] {
			pushed[files[i]] = pushed[files[i]] || held[t.event] != nil // the file may be gone
		}
		if slices.ContainsFunc(files, func(f string) bool { return pushed[f] }) {
			continue // somebody took it over for good, maybe its owner in a new session; settlePlan finds who was first
		}
		for _, t := range takers[id] {
			if back(t) {
				if err := release(t, old); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// readableEvents decodes events, sorted by id, without the ones that are damaged: reading the plan names those.
func readableEvents(bodies map[string][]byte) []Event {
	var out []Event
	for _, id := range sortedKeys(bodies) {
		if e, err := decodeEvent(id, id, bodies[id]); err == nil {
			out = append(out, e)
		}
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func releaseClaim(dir string, c *Claim, winner string, by Origin) error {
	var to any
	if winner != "" {
		to = winner
	}
	if err := writeClaimEvent(dir, c, releasedField, to, by); err != nil {
		return err
	}
	c.Released, c.LostTo = true, winner
	return nil
}

// writeClaimEvent writes one event about c into the plan at dir. The engine of the plan takes it from the file, as it
// does with an event of another machine.
func writeClaimEvent(dir string, c *Claim, field string, value any, by Origin) error {
	by, err := by.clean()
	if err != nil {
		return err
	}
	events := []Event{{Table: claimsTable, Key: map[string]any{"claim_id": c.ID, "ticket_id": c.Ticket}, Field: field, Value: value, Origin: by}}
	if err := stampEvents(events, eventClock(), ""); err != nil {
		return err
	}
	data, err := encodeEvent(events[0])
	if err != nil {
		return err
	}
	if field == rowField {
		c.event, c.Made, c.Seen = events[0].ID, eventTime(events[0]), eventTime(events[0])
	}
	return writeNew(filepath.Join(dir, filepath.FromSlash(eventRel(events[0].ID))), data)
}

// writeNew writes a file that is not there yet in one step.
func writeNew(target string, data []byte) error {
	if _, err := os.Lstat(target); !errors.Is(err, fs.ErrNotExist) {
		return errors.Join(fmt.Errorf("planstore: %s already exists", target), err)
	}
	tmp, err := stage(target, data)
	if err != nil {
		return err
	}
	if err := recordFS.rename(tmp, target); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("planstore: write %s: %w", target, err)
	}
	return nil
}

// ticketName names a ticket for a message, with the title that its record file has.
func ticketName(dir, id string) string {
	name := "ticket " + PlainText(id, plainTextMax)
	if rel, err := FileName(Kind{Table: "tickets", Key: []string{"id"}}, []any{id}); err == nil {
		var rec struct{ Title string }
		if data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel))); err == nil && json.Unmarshal(data, &rec) == nil && rec.Title != "" {
			name += " (" + PlainText(rec.Title, plainTextMax) + ")"
		}
	}
	return name
}

// Who describes the maker of a claim for a message.
func Who(o Origin) string {
	var in []string
	if o.Session != "" {
		in = append(in, "session "+o.Session)
	}
	if o.Repo != "" {
		in = append(in, o.Repo)
	}
	name := cmp.Or(o.Actor, "somebody without a name")
	if len(in) > 0 {
		name += " (" + strings.Join(in, ", ") + ")"
	}
	return name
}

// ClaimState is what a claim is worth now.
type ClaimState string

const (
	ClaimHeld     ClaimState = "claimed"  // it is pushed, and it was first
	ClaimPending  ClaimState = "pending"  // it, or its renewal, is only on this machine and does not count yet
	ClaimStale    ClaimState = "stale"    // like claimed, but its session was not seen for StaleAfter
	ClaimLost     ClaimState = "lost"     // another claim was first
	ClaimReleased ClaimState = "released" // its owner gave it up, or somebody took it over
)

// ClaimInfo is a claim with its state. By is the claim that it lost to or that took it over, nil without one.
type ClaimInfo struct {
	Claim
	State ClaimState
	// Renewal is whether the claim was pushed, but no sign of its session in the last StaleAfter was. For everybody
	// else it is stale, so somebody may have taken it over in the meantime, and the state is pending.
	Renewal bool
	// Sent is whether the remote has the last change of the claim: its release when it has one.
	Sent bool
	By   *Claim
}

// ClaimRefusedError means that the ticket cannot be claimed, taken over or released as asked. Nothing was written.
type ClaimRefusedError struct{ Reason string }

func (e *ClaimRefusedError) Error() string { return e.Reason }

// ErrClaimsNeedRepo means that a plan is not in a plan repo.
var ErrClaimsNeedRepo = errors.New("a ticket can be claimed only in a plan repo, where the first pushed claim counts")

// ClaimOptions say how to claim a ticket. Name is what the user calls it, for messages.
type ClaimOptions struct {
	Name     string
	TakeOver bool
}

// Claim claims a ticket of p for p.Origin and returns the id of the claim. The claim counts once it is pushed and
// was first, which ClaimByID tells after the sync. A session that has the ticket keeps its claim. With TakeOver it
// replaces the stale claim of somebody else, returned as old, or one of the same person in another session.
func (p Plan) Claim(ctx context.Context, ticket string, o ClaimOptions) (id string, old *Claim, err error) {
	err = p.withClaims(ctx, ticket, func(me Origin, open *Claim) error {
		now := eventClock()
		mine := &Claim{Ticket: ticket, Origin: me}
		value := map[string]any{}
		switch {
		case open == nil && o.TakeOver:
			return &ClaimRefusedError{fmt.Sprintf("nobody has %s, so there is nothing to take over; claim it without --take-over", o.Name)}
		case open == nil:
		case open.SameSession(me):
			id = open.ID
			if now.Sub(open.Seen).Abs() < renewAfter {
				return nil
			}
			return writeClaimEvent(p.Dir, open, seenField, nil, me)
		case !o.TakeOver:
			return &ClaimRefusedError{fmt.Sprintf("%s belongs to %s, last seen %s. %s", o.Name, Who(open.Origin), seenText(open.Seen), takeOverHint(open, me, now))}
		case open.Actor != me.Actor && !open.Stale(now):
			return &ClaimRefusedError{fmt.Sprintf("%s belongs to %s, last seen %s, so the claim is not stale. %s", o.Name, Who(open.Origin), seenText(open.Seen), takeOverHint(open, me, now))}
		default:
			old = open
			value = map[string]any{"takes": open.ID, "seen": open.Seen.UTC().Format("2006-01-02T15:04:05.000Z")}
		}
		if mine.ID, err = ids.textAfter(""); err != nil {
			return err
		}
		id = mine.ID
		return writeClaimEvent(p.Dir, mine, rowField, value, me)
	})
	return id, old, err
}

func seenText(at time.Time) string {
	if at.IsZero() {
		return "at an unknown time"
	}
	return at.UTC().Format("2006-01-02 15:04 UTC")
}

func takeOverHint(open *Claim, me Origin, now time.Time) string {
	switch {
	case open.Actor == me.Actor:
		return "That is you in another session: --take-over moves the claim to this one"
	case open.Stale(now):
		return "The claim is stale: --take-over takes the ticket from them"
	}
	return "It can be taken over once its session was not seen for " + fmt.Sprintf("%d hours", int(StaleAfter.Hours()))
}

// ReleaseClaim gives up the claim that p.Origin has on a ticket, in any session, and returns its id.
func (p Plan) ReleaseClaim(ctx context.Context, ticket, name string) (id string, err error) {
	err = p.withClaims(ctx, ticket, func(me Origin, open *Claim) error {
		if open == nil {
			return &ClaimRefusedError{fmt.Sprintf("nobody has %s, so there is nothing to release", name)}
		}
		if open.Actor != me.Actor {
			return &ClaimRefusedError{fmt.Sprintf("%s belongs to %s; only they can release it", name, Who(open.Origin))}
		}
		id = open.ID
		return releaseClaim(p.Dir, open, "", me)
	})
	return id, err
}

// withClaims runs work under the lock with the open claim of the ticket, nil without one, whose Seen is set. Of more
// than one, which only a commit by hand leaves until the next sync, it is the caller's when they have one.
func (p Plan) withClaims(ctx context.Context, ticket string, work func(me Origin, open *Claim) error) error {
	if p.Repo == nil {
		return ErrClaimsNeedRepo
	}
	me, err := p.Origin.clean()
	if err != nil {
		return err
	}
	_, leave, err := p.enter(ctx)
	if err != nil {
		return err
	}
	defer leave()
	claims, _, err := p.readClaims()
	if err != nil {
		return err
	}
	var open *Claim
	for _, c := range openClaims(claims)[ticket] {
		if open == nil || open.SameSession(me) {
			open = c
		}
	}
	return work(me, open)
}

// readClaims returns every claim of the plan with its Seen, and the events. The caller holds the lock.
func (p Plan) readClaims() (map[string]*Claim, []Event, error) {
	bodies, err := eventFiles(p.Dir)
	if err != nil {
		return nil, nil, err
	}
	events, err := decodeEvents(bodies, fileWhere)
	if err != nil {
		return nil, nil, err
	}
	claims := foldClaims(events)
	setSeen(claims, events)
	return claims, events, nil
}

// OpenClaims returns the open claims of the plan by ticket. It is empty for a plan outside of a plan repo.
func (p Plan) OpenClaims(ctx context.Context) ([]ClaimInfo, error) {
	return p.claimInfos(ctx, func(claims map[string]*Claim) (out []*Claim) {
		open := openClaims(claims)
		for _, ticket := range sortedKeys(open) {
			out = append(out, open[ticket]...)
		}
		return out
	})
}

// ClaimByID returns a claim as it is now.
func (p Plan) ClaimByID(ctx context.Context, id string) (ClaimInfo, error) {
	infos, err := p.claimInfos(ctx, func(claims map[string]*Claim) []*Claim {
		if c := claims[id]; c != nil {
			return []*Claim{c}
		}
		return nil
	})
	if err == nil && len(infos) == 0 {
		err = fmt.Errorf("planstore: plan %s has no claim %s", p.ID, id)
	}
	if err != nil {
		return ClaimInfo{}, err
	}
	return infos[0], nil
}

func (p Plan) claimInfos(ctx context.Context, pick func(claims map[string]*Claim) []*Claim) ([]ClaimInfo, error) {
	if p.Repo == nil {
		return nil, nil
	}
	ctx, leave, err := p.enter(ctx)
	if err != nil {
		return nil, err
	}
	defer leave()
	claims, events, err := p.readClaims()
	if err != nil {
		return nil, err
	}
	picked := pick(claims)
	if len(picked) == 0 {
		return nil, nil
	}
	snaps, err := readSnapshots(p.Dir)
	if err != nil {
		return nil, err
	}
	release := map[string]string{} // by claim, the event of its owner that ended it
	for _, e := range events {
		if e.Table == claimsTable && e.Field == releasedField {
			release[e.Key["claim_id"].(string)] = e.ID
		}
	}
	now := eventClock()
	files := make([]string, len(picked))
	signs := map[string][]string{} // by claim, the files of the signs of life that keep it from being stale
	for i, c := range picked {
		files[i] = claimFile(p.ID, cmp.Or(release[c.ID], c.event))
		for _, e := range events {
			if c.SameSession(e.Origin) && now.Sub(eventTime(e)).Abs() <= StaleAfter {
				signs[c.ID] = append(signs[c.ID], claimFile(p.ID, e.ID))
			}
		}
	}
	for _, c := range picked {
		files = append(files, signs[c.ID]...)
	}
	sent, err := p.Repo.Pushed(ctx, files)
	if err != nil {
		return nil, err
	}
	for id := range heldEvents(snaps) { // only what was pushed gets into a snapshot, and its file may be gone
		sent[claimFile(p.ID, id)] = true
	}
	out := make([]ClaimInfo, len(picked))
	for i, c := range picked {
		info := ClaimInfo{Claim: *c, Sent: sent[files[i]], By: claims[c.LostTo]}
		if info.By == nil {
			for _, id := range sortedKeys(claims) {
				if t := claims[id]; t.takes == c.ID && t.LostTo == "" {
					info.By = t
				}
			}
		}
		switch {
		case c.LostTo != "":
			info.State = ClaimLost
		case c.Released || info.By != nil:
			info.State = ClaimReleased
		case !info.Sent:
			info.State = ClaimPending
		case len(signs[c.ID]) > 0 && !slices.ContainsFunc(signs[c.ID], func(f string) bool { return sent[f] }):
			info.State, info.Renewal = ClaimPending, true
		case c.Stale(now):
			info.State = ClaimStale
		default:
			info.State = ClaimHeld
		}
		out[i] = info
	}
	return out, nil
}
