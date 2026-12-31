package planstore

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

// TeamPlan is what a plan of the plan repo says to the sessions of the team: its tickets and epics, their blocks and claims,
// and its decisions, with who wrote each text. Every text in it can come from anyone who can push.
//
// A File is the record or the event that brought a text, as a slash path in the plan repo: the author of its commit
// is in planrepo.Clone.Authors. It stays in the history when the file itself is gone.
type TeamPlan struct {
	ID string // <MM-yyyy>/<slug>
	// Source is a hash of everything that the plan was read from. Same is whether that is what the caller has seen
	// before; then nothing below is filled.
	Source string
	Same   bool
	Err    error // the plan cannot be read; then nothing below is filled, and Source may be ""

	State     string                // active, cancelled or archived
	Status    string                // one of PlanStatuses
	Tickets   map[string]TeamTicket // by id
	Epics     map[string]TeamEpic   // by id
	Decisions []TeamDecision        // by id
	Blocks    [][2]string           // blocker and blocked, in order
	Open      map[string]Claim      // the open claim of a ticket, by ticket
	Ended     []EndedClaim          // by claim id
	SetAside  int                   // how many records and fields were left out, see SetAside
	Held      map[string]HeldEvent  // the events that only a snapshot has now, by the File they had
}

// HeldEvent says where the text of an event is that has no file of its own any more (see Plan.Compact). Whoever can push
// can write anything into a snapshot, so the author of the commit of the event's file wrote the text only when that
// file had this content.
type HeldEvent = planrepo.SnapshotText

// TeamTicket is a ticket. By is who wrote its title; it is empty for the title that the ticket was made with, whose
// record does not say.
type TeamTicket struct {
	ID, Tracker, Title, Status, Repo, Assignee, Epic string
	Outcome, DoneWhen, Due, Sprint                   string
	Points                                           int       // its points, or the number in its size when it has none
	StatusAt                                         time.Time // when Status was set; zero when no event says so
	By                                               Origin
	File                                             string
	Made                                             string // when; "" in a plan with old ids, whose order says it
}

// Compare orders the tickets of a plan by when they were made.
func (t TeamTicket) Compare(u TeamTicket) int {
	return cmp.Or(strings.Compare(t.Made, u.Made), strings.Compare(t.ID, u.ID))
}

// TeamEpic is an epic.
type TeamEpic struct{ Title, Goal, DoneWhen string }

// TeamDecision is a decision.
type TeamDecision struct {
	ID                             string
	Topic, Question, Answer, Scope string
	Supersedes                     string // "" for none
	Made                           int64  // larger for a newer one, also of another plan
	By                             Origin
	File                           string
}

// ClaimEnd is how a claim ended.
type ClaimEnd string

const (
	EndLost     ClaimEnd = "lost"       // another claim was first
	EndTaken    ClaimEnd = "taken over" // another claim replaced it
	EndReleased ClaimEnd = "released"
)

// EndedClaim is a claim that is not open any more. By is who made the claim that ended it, or released it, and File is
// the event that says so. For a claim that lost, Judge is who wrote down that it did, and JudgeFile that event.
type EndedClaim struct {
	Claim
	How       ClaimEnd
	By        Origin
	File      string
	Judge     Origin
	JudgeFile string
}

// ClaimFile is the event that made a claim of the plan.
func (t TeamPlan) ClaimFile(c Claim) string { return claimFile(t.ID, c.event) }

// Me is who a change is from that this Store makes.
func (s Store) Me() Origin { return s.origin }

// WithFallbackSession is s for the agent session id when the environment names none. Unlike in InSession the environment wins, since the
// commands that the agent runs know only that.
func (s Store) WithFallbackSession(id string) Store {
	s.origin.Session = SessionOr(id)
	return s
}

// Team reads every plan of the plan repo, in the order of their ids, under one lock and without writing anything.
// seen has the Source of the plans that the caller knows already. Reading one does not take part in the sync, so it
// never waits for the network. It fails while a sync that was stopped left only some of the files new (Clone.Whole): a
// caller remembers what it saw, and would miss the rest.
func (s Store) Team(ctx context.Context, seen map[string]string) ([]TeamPlan, error) {
	if s.Repo == nil {
		return nil, nil
	}
	ctx, leave, err := s.Repo.Enter(ctx)
	if err != nil {
		return nil, err
	}
	defer leave()
	if err := s.Repo.Whole(ctx); err != nil {
		return nil, err
	}
	ids, err := scanDir(s.Repo.Plans, PlanJSON)
	if err != nil {
		return nil, err
	}
	out := make([]TeamPlan, 0, len(ids))
	for _, id := range ids {
		p := s.repoPlan(id[0], id[1])
		t := TeamPlan{ID: p.ID}
		if err := p.readTeam(ctx, &t, seen[p.ID]); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			t = TeamPlan{ID: p.ID, Source: t.Source, Err: err}
		}
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b TeamPlan) int { return cmp.Compare(a.ID, b.ID) })
	return out, nil
}

// readTeam fills t. The caller holds the lock. Every file is read for the hash, which takes a small part of the time
// that the store of the plan needs.
func (p Plan) readTeam(ctx context.Context, t *TeamPlan, seen string) error {
	files, err := recordFiles(p.Dir)
	if err != nil {
		return err
	}
	fileEvents, err := looseEvents(p.Dir)
	if err != nil {
		return err
	}
	snaps, err := readSnapshots(p.Dir)
	if err != nil {
		return err
	}
	held := map[string]HeldEvent{}
	for id, text := range heldEvents(snaps) {
		if _, ok := fileEvents[id]; ok {
			continue
		}
		fileEvents[id] = text
		for _, s := range snaps {
			if own, ok := s.Events[id]; ok && bytes.Equal(own, text) {
				held[claimFile(t.ID, id)] = HeldEvent{Snapshot: teamFile(t.ID, snapshotRel(s.id)), Event: id, Content: planrepo.BlobID(text)}
			}
		}
	}
	engine, err := readEngineEvents(ctx, p.DB)
	if err != nil {
		return err
	}
	bodies := unionBodies(engine, fileEvents)
	t.Source = teamSource(files, bodies)
	if t.Source == seen {
		t.Same = true
		return nil
	}
	mem, err := openMemory()
	if err != nil {
		return err
	}
	defer func() { _ = mem.Close() }()
	aside, err := loadJSON(ctx, mem, files, engine, fileEvents)
	if err != nil {
		return err
	}
	t.SetAside, t.Held = len(aside), held
	events, err := decodeEvents(bodies, fileWhere)
	if err != nil {
		return err
	}
	if err := t.readRows(ctx, mem); err != nil {
		return err
	}
	t.setFiles(files, events)
	t.setClaims(events)
	return nil
}

func teamSource(sets ...map[string][]byte) string {
	h := sha256.New()
	for _, files := range sets {
		_, _ = fmt.Fprintf(h, "%d\n", len(files))
		for _, name := range sortedKeys(files) {
			_, _ = fmt.Fprintf(h, "%d %d\n", len(name), len(files[name]))
			_, _ = io.WriteString(h, name)
			_, _ = h.Write(files[name])
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// readRows reads the folded rows. A column of Kind.Extra that the plan does not use reads as "".
func (t *TeamPlan) readRows(ctx context.Context, mem *sql.DB) error {
	if err := mem.QueryRowContext(ctx, "SELECT state, status FROM plan").Scan(&t.State, &t.Status); err != nil {
		return fmt.Errorf("planstore: plan %s: %w", t.ID, err)
	}
	t.Tickets = map[string]TeamTicket{}
	err := readTexts(ctx, mem, "tickets", []string{"id", "tracker_id", "title", "status", "repo", "assignee", "epic_id",
		"outcome", "done_when", "due_date", "sprint", "points", "size", createdColumn}, func(v []sql.NullString) {
		points := v[11].String
		if !v[11].Valid {
			points = strings.TrimPrefix(v[12].String, "P")
		}
		ticket := TeamTicket{ID: v[0].String, Tracker: v[1].String, Title: v[2].String, Status: v[3].String, Repo: v[4].String, Assignee: v[5].String, Epic: v[6].String,
			Outcome: v[7].String, DoneWhen: v[8].String, Due: v[9].String, Sprint: v[10].String, Made: v[13].String}
		ticket.Points, _ = strconv.Atoi(points) // the schema allows only whole numbers
		t.Tickets[ticket.ID] = ticket
	})
	if err != nil {
		return err
	}
	t.Epics = map[string]TeamEpic{}
	if err := readTexts(ctx, mem, "epics", []string{"id", "title", "goal", "done_when"}, func(v []sql.NullString) {
		t.Epics[v[0].String] = TeamEpic{Title: v[1].String, Goal: v[2].String, DoneWhen: v[3].String}
	}); err != nil {
		return err
	}
	if err := readTexts(ctx, mem, "blocks", []string{"blocker", "blocked"}, func(v []sql.NullString) {
		t.Blocks = append(t.Blocks, [2]string{v[0].String, v[1].String})
	}); err != nil {
		return err
	}
	err = readTexts(ctx, mem, "decisions", []string{"id", "topic", "question", "answer", "scope", "supersedes", "actor", "repo", "session", createdColumn}, func(v []sql.NullString) {
		d := TeamDecision{ID: v[0].String, Topic: v[1].String, Question: v[2].String, Answer: v[3].String, Scope: v[4].String, Supersedes: v[5].String}
		if at, err := time.Parse(createdLayout, v[9].String); err == nil {
			d.Made = at.UnixMilli() << intRandBits
		} else {
			d.Made, _ = strconv.ParseInt(d.ID, 10, 64) // it starts with the time, see ids.go
		}
		d.By = decodeOrigin(map[string]any{"actor": v[6].String, "repo": v[7].String, "session": v[8].String})
		t.Decisions = append(t.Decisions, d)
	})
	slices.SortStableFunc(t.Decisions, func(a, b TeamDecision) int { return cmp.Compare(a.Made, b.Made) })
	return err
}

// readTexts calls row with the columns of each row of a table, in the order of the first two.
func readTexts(ctx context.Context, q querier, table string, columns []string, row func(v []sql.NullString)) error {
	there, err := tableColumns(ctx, q, table)
	if err != nil {
		return err
	}
	exprs := make([]string, len(columns))
	for i, c := range columns {
		if exprs[i] = "NULL"; slices.Contains(there, c) {
			exprs[i] = quote(c)
		}
	}
	rows, err := q.QueryContext(ctx, "SELECT "+strings.Join(exprs, ", ")+" FROM "+quote(table)+" ORDER BY 1, 2")
	if err != nil {
		return fmt.Errorf("planstore: read %s: %w", table, err)
	}
	defer rows.Close()
	for rows.Next() {
		vals := make([]sql.NullString, len(columns))
		into := make([]any, len(columns))
		for i := range vals {
			into[i] = &vals[i]
		}
		if err := rows.Scan(into...); err != nil {
			return fmt.Errorf("planstore: read %s: %w", table, err)
		}
		row(vals)
	}
	return rows.Err()
}

// setFiles finds the files that brought the texts: the record, or the newest event that set the title of a ticket.
func (t *TeamPlan) setFiles(files map[string][]byte, events []Event) {
	recs, err := parseRecords(files)
	if err != nil {
		return // loadJSON read them already
	}
	byKey := map[string]string{}
	for _, r := range recs {
		byKey[r.kind.Table+" "+keyText(r.kind.Key, r.key())] = teamFile(t.ID, r.path)
	}
	id := []string{"id"}
	for i, d := range t.Decisions {
		t.Decisions[i].File = byKey["decisions "+keyText(id, map[string]any{"id": d.ID})]
	}
	for key, ticket := range t.Tickets {
		ticket.File = byKey["tickets "+keyText(id, map[string]any{"id": key})]
		t.Tickets[key] = ticket
	}
	for _, e := range events { // by id, so the newest one stays
		if e.Table != "tickets" {
			continue
		}
		key, _ := e.Key["id"].(string)
		ticket, ok := t.Tickets[key]
		switch {
		case !ok:
			continue
		case e.Field == "title" && e.Value == any(ticket.Title):
			ticket.By, ticket.File = e.Origin, teamFile(t.ID, eventRel(e.ID))
		case e.Field == "status" && e.Value == any(ticket.Status):
			ticket.StatusAt, _ = time.Parse(time.RFC3339, e.Time)
		}
		t.Tickets[key] = ticket
	}
}

func teamFile(plan, rel string) string { return planrepo.PlansDir + "/" + plan + "/" + rel }

// setClaims says for each claim whether it is open, or how it ended.
func (t *TeamPlan) setClaims(events []Event) {
	claims := foldClaims(events)
	t.Open = map[string]Claim{}
	for ticket, open := range openClaims(claims) {
		t.Open[ticket] = *open[0]
	}
	releases := map[string]Event{} // by claim, the first one that names a winner, else the first one
	for _, e := range events {
		if e.Table != claimsTable || e.Field != releasedField {
			continue
		}
		id := e.Key["claim_id"].(string)
		if had, ok := releases[id]; !ok || had.Value == nil && e.Value != nil {
			releases[id] = e
		}
	}
	takers := map[string]*Claim{}
	for _, id := range sortedKeys(claims) {
		c := claims[id]
		if c.takes == "" || c.takes == c.ID || c.LostTo != "" {
			continue
		}
		if had := takers[c.takes]; had == nil || had.Released && !c.Released {
			takers[c.takes] = c
		}
	}
	for _, id := range sortedKeys(claims) {
		c := claims[id]
		end := EndedClaim{Claim: *c}
		release, taker := releases[id], takers[id]
		switch {
		case c.LostTo != "":
			end.How, end.Judge, end.JudgeFile = EndLost, release.Origin, claimFile(t.ID, release.ID)
			if winner := claims[c.LostTo]; winner != nil {
				end.By, end.File = winner.Origin, claimFile(t.ID, winner.event)
			}
		case taker != nil:
			end.How, end.By, end.File = EndTaken, taker.Origin, claimFile(t.ID, taker.event)
		case c.Released:
			end.How, end.By, end.File = EndReleased, release.Origin, claimFile(t.ID, release.ID)
		default:
			continue
		}
		t.Ended = append(t.Ended, end)
	}
}
