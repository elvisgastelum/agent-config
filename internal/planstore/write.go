package planstore

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// The writes of an agent through the MCP server, each with typed values in place of a statement. All of them write
// through Query or a claim, so a plan has one set of rules whoever writes. They are for a plan of a plan repo.
//
// Each one looks and writes under one hold of the lock of the clone, and says when there was nothing to write: an agent
// that got no answer calls again.

// Written is what a write did.
type Written struct {
	Already bool     // the plan said so before, and nothing was written
	files   []string // what says it, relative to the plan
}

// Sent reports whether the remote has what was written.
func (p Plan) Sent(ctx context.Context, w Written) (bool, error) {
	if p.Repo == nil {
		return false, ErrClaimsNeedRepo
	}
	ctx, leave, err := p.enter(ctx)
	if err != nil {
		return false, err
	}
	defer leave()
	files := make([]string, len(w.files))
	for i, rel := range w.files {
		files[i] = teamFile(p.ID, rel)
	}
	sent, err := p.Repo.Pushed(ctx, files)
	if err != nil {
		return false, err
	}
	snaps, err := readSnapshots(p.Dir)
	if err != nil {
		return false, err
	}
	for id := range heldEvents(snaps) { // only what was pushed gets into a snapshot
		sent[claimFile(p.ID, id)] = true
	}
	return !slices.ContainsFunc(files, func(f string) bool { return !sent[f] }), nil
}

// filesOf returns the record file of a row and the newest event of one of its fields, when there is one.
func (p Plan) filesOf(table, field string, key ...any) ([]string, error) {
	kind, _ := kindOf(table)
	rel, err := FileName(kind, key)
	if err != nil {
		return nil, err
	}
	files := []string{rel}
	bodies, err := eventFiles(p.Dir)
	if err != nil {
		return nil, err
	}
	events, err := decodeEvents(bodies, fileWhere)
	if err != nil {
		return nil, err
	}
	want := keyText(kind.Key, rowKey(kind.Key, key))
	for _, e := range slices.Backward(events) { // sorted by id
		if e.Table == table && e.Field == field && keyText(kind.Key, e.Key) == want {
			return append(files, eventRel(e.ID)), nil
		}
	}
	return files, nil
}

// SetProgress sets the status of a ticket for p.Origin, and returns the one it had. It refuses a ticket that somebody
// else has claimed, or the same person in another session, with a *ClaimRefusedError.
func (p Plan) SetProgress(ctx context.Context, ticket, name, status string) (was string, w Written, err error) {
	if !slices.Contains(TicketStatuses, status) {
		return "", w, &LookupError{fmt.Sprintf("unknown status %q; use one of %s", PlainText(status, 100), strings.Join(TicketStatuses, ", "))}
	}
	ctx, leave, err := p.enter(ctx)
	if err != nil {
		return "", w, err
	}
	defer leave()
	err = p.withClaims(ctx, ticket, func(me Origin, open *Claim) error {
		if open != nil && !open.SameSession(me) {
			return &ClaimRefusedError{fmt.Sprintf("%s belongs to %s, last seen %s. %s", name, Who(open.Origin), seenText(open.Seen), takeOverHint(open, me, eventClock()))}
		}
		return nil
	})
	if err != nil {
		return "", w, err
	}
	res, err := Query(ctx, p, "SELECT status FROM tickets WHERE id = "+sqlText(ticket), Options{})
	if err != nil {
		return "", w, err
	}
	if len(res.Rows) == 0 {
		return "", w, &LookupError{fmt.Sprintf("plan %s has no ticket %s", p.ID, name)}
	}
	was = fmt.Sprint(res.Rows[0][0])
	if w.Already = was == status; !w.Already {
		if err := SetTicketStatus(ctx, p, ticket, status); err != nil {
			return was, w, err
		}
	}
	w.files, err = p.filesOf("tickets", "status", ticket)
	return was, w, err
}

// NewDecision is a decision to record. Scope is as in the column, and Supersedes 0 for none.
type NewDecision struct {
	Topic, Question, Answer, Why, DecidedBy, Scope string
	Supersedes                                     int64
}

// AddDecision records a decision by p.Origin and returns its id. The same decision again is not recorded twice, unless
// another one has superseded it in between.
func (p Plan) AddDecision(ctx context.Context, d NewDecision) (id int64, w Written, err error) {
	if d.Topic == "" || d.Question == "" || d.Answer == "" {
		return 0, w, &LookupError{"a decision needs a topic, a question and an answer"}
	}
	if d.DecidedBy != "user" && d.DecidedBy != "recommendation" {
		return 0, w, &LookupError{"decided_by must be user or recommendation"}
	}
	ctx, leave, err := p.enter(ctx)
	if err != nil {
		return 0, w, err
	}
	defer leave()
	if _, err := p.Origin.clean(); err != nil {
		return 0, w, err
	}
	if d.Scope, err = p.scope(ctx, d.Scope); err != nil {
		return 0, w, err
	}
	if d.Supersedes != 0 {
		if there, err := p.has(ctx, "decisions", strconv.FormatInt(d.Supersedes, 10)); err != nil || !there {
			return 0, w, cmpErr(err, &LookupError{fmt.Sprintf("plan %s has no decision %d to supersede", p.ID, d.Supersedes)})
		}
	}
	orNull := func(s string) string {
		if s == "" {
			return "NULL"
		}
		return sqlText(s)
	}
	supersedes := "NULL"
	if d.Supersedes != 0 {
		supersedes = strconv.FormatInt(d.Supersedes, 10)
	}
	columns := []string{"topic", "question", "answer", "why", "decided_by", "scope", "supersedes"}
	values := []string{sqlText(d.Topic), sqlText(d.Question), sqlText(d.Answer), orNull(d.Why), sqlText(d.DecidedBy), orNull(d.Scope), supersedes}
	same := make([]string, len(columns))
	for i, c := range columns {
		same[i] = c + " IS " + values[i]
	}
	res, err := Query(ctx, p, "SELECT id FROM decisions WHERE "+strings.Join(same, " AND ")+
		" AND id NOT IN (SELECT supersedes FROM decisions WHERE supersedes IS NOT NULL) ORDER BY id DESC LIMIT 1", Options{})
	if err != nil {
		return 0, w, err
	}
	if w.Already = len(res.Rows) > 0; !w.Already {
		res, err = Query(ctx, p, "INSERT INTO decisions ("+strings.Join(columns, ", ")+") VALUES ("+strings.Join(values, ", ")+") RETURNING id", Options{})
		if err != nil {
			return 0, w, err
		}
	}
	id, ok := res.Rows[0][0].(int64)
	if !ok {
		return 0, w, fmt.Errorf("planstore: a decision has the id %v", res.Rows[0][0])
	}
	w.files, err = p.filesOf("decisions", rowField, id)
	return id, w, err
}

func cmpErr(err, or error) error {
	if err != nil {
		return err
	}
	return or
}

// has reports whether the table has a row with the id, a literal of SQL.
func (p Plan) has(ctx context.Context, table, id string) (bool, error) {
	res, err := Query(ctx, p, "SELECT 1 FROM "+table+" WHERE id = "+id, Options{})
	return len(res.Rows) > 0, err
}

// scope checks the scope of a decision, whose rule in the engine does not look for the epic or the ticket. A ticket may
// be named by its number in the tracker, and the id takes its place.
func (p Plan) scope(ctx context.Context, scope string) (string, error) {
	kind, id, _ := strings.Cut(scope, ":")
	switch {
	case scope == "":
		return "", nil
	case kind == "repo" && validRepo(id):
		return scope, nil
	case kind == "epic" && id != "":
		if there, err := p.has(ctx, "epics", sqlText(id)); err != nil || !there {
			return "", cmpErr(err, &LookupError{fmt.Sprintf("plan %s has no epic %s", p.ID, PlainText(id, 100))})
		}
		return scope, nil
	case kind == "ticket" && id != "":
		t, _, err := FindTicket(ctx, []Plan{p}, id)
		return "ticket:" + t.ID, err
	}
	return "", &LookupError{"scope must be repo:<host/path>, epic:<id> or ticket:<id>, or empty for the whole plan"}
}

// AddBlock records that the ticket blocked waits for the ticket blocker, both by id. It refuses a loop, in which no
// ticket could ever start. Two machines can still make one together, and agi run plan show names it.
func (p Plan) AddBlock(ctx context.Context, blocker, blocked string) (w Written, err error) {
	if blocker == blocked {
		return w, &LookupError{"a ticket cannot block itself"}
	}
	ctx, leave, err := p.enter(ctx)
	if err != nil {
		return w, err
	}
	defer leave()
	if _, err := p.Origin.clean(); err != nil {
		return w, err
	}
	res, err := Query(ctx, p, "SELECT blocker, blocked FROM blocks", Options{})
	if err != nil {
		return w, err
	}
	waits := map[string][]string{} // by ticket, those that wait for it
	for _, row := range res.Rows {
		from, to := fmt.Sprint(row[0]), fmt.Sprint(row[1])
		w.Already = w.Already || from == blocker && to == blocked
		waits[from] = append(waits[from], to)
	}
	if !w.Already {
		seen, next := map[string]bool{}, []string{blocked}
		for len(next) > 0 {
			at := next[0]
			next = next[1:]
			if at == blocker {
				return w, &LookupError{"that would be a loop: the blocker already waits for the ticket that it should block"}
			}
			if !seen[at] {
				seen[at] = true
				next = append(next, waits[at]...)
			}
		}
		if _, err := Query(ctx, p, "INSERT INTO blocks (blocker, blocked) VALUES ("+sqlText(blocker)+", "+sqlText(blocked)+")", Options{}); err != nil {
			return w, err
		}
	}
	w.files, err = p.filesOf("blocks", rowField, blocker, blocked)
	return w, err
}
