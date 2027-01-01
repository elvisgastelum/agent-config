package inbox

import (
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// scope is what of a plan is for a session.
type scope struct {
	me   planstore.Origin
	plan planstore.TeamPlan

	open       map[[2]string]bool // the blocks whose two tickets are both not done
	superseded map[string][]planstore.TeamDecision
	ended      map[string]bool // the claims that ended
	covered    map[string]bool // the decisions that are for the session
}

// scopeOf returns nil for a plan that is not for the session: one that is archived or cancelled, or whose tickets are
// all of other repositories. A plan without tickets is for everybody. A plan that was for the session stays so, or it
// would not learn that what made it so is gone.
func scopeOf(me planstore.Origin, t planstore.TeamPlan, was planCursor) *scope {
	s := &scope{me: me, plan: t, open: map[[2]string]bool{}, superseded: map[string][]planstore.TeamDecision{}, ended: map[string]bool{}, covered: map[string]bool{}}
	if t.State != "active" {
		return nil
	}
	ours := was.Known || len(t.Tickets) == 0
	for _, ticket := range t.Tickets {
		ours = ours || s.ours(ticket) || s.held(ticket.ID)
	}
	for _, c := range t.Ended {
		s.ended[c.ID] = true
		ours = ours || c.SameSession(me)
	}
	for _, d := range t.Decisions {
		s.covered[d.ID] = s.covers(d)
		if d.Supersedes != "" {
			s.superseded[d.Supersedes] = append(s.superseded[d.Supersedes], d)
		}
		ours = ours || me.Repo != "" && d.Scope == "repo:"+me.Repo
	}
	if !ours {
		return nil
	}
	for _, b := range t.Blocks {
		blocker, ok := t.Tickets[b[0]]
		blocked, ok2 := t.Tickets[b[1]]
		if ok && ok2 && blocker.Status != "done" && blocked.Status != "done" {
			s.open[b] = true
		}
	}
	return s
}

// ours reports whether a ticket is of the repository of the session, as one without a repo is.
func (s *scope) ours(t planstore.TeamTicket) bool { return t.Repo == "" || t.Repo == s.me.Repo }

// held reports whether the session has the claim of a ticket.
func (s *scope) held(ticket string) bool {
	c, ok := s.plan.Open[ticket]
	return ok && c.SameSession(s.me)
}

// mine reports whether the person of the session has the ticket, by a claim or as its assignee.
func (s *scope) mine(t planstore.TeamTicket) bool {
	return s.me.Actor != "" && (s.plan.Open[t.ID].Actor == s.me.Actor || t.Assignee == s.me.Actor)
}

// still reports whether the plan still has what a key of planCursor names.
func (s *scope) still(key string) bool {
	what, id, _ := strings.Cut(key, ":")
	switch what {
	case "b", "B":
		return s.open[pairOf(id)]
	case "c":
		id, _, _ = strings.Cut(id, ":")
		return s.ended[id]
	case "d", "D":
		return s.covered[decisionOf(key)]
	case "p":
		return s.plan.SetAside > 0 && id == asideKey(s.plan)
	}
	return false
}

// pairKey is the key of a blocker. An id of a ticket may hold any character.
func pairKey(pair [2]string) string {
	text, _ := json.Marshal(pair)
	return "b:" + string(text)
}

func pairOf(text string) (pair [2]string) {
	_ = json.Unmarshal([]byte(text), &pair)
	return pair
}

// decisionKey starts the key of a decision. The id of one that somebody wrote by hand may hold any character.
func decisionKey(id string) string { return "d:" + url.QueryEscape(id) + ":" }

// decisionOf returns the id in a key that starts with decisionKey, or with "D:".
func decisionOf(key string) string {
	_, id, _ := strings.Cut(key, ":")
	id, _, _ = strings.Cut(id, ":")
	id, _ = url.QueryUnescape(id)
	return id
}

const unreadable = "p:unreadable"

func asideKey(t planstore.TeamPlan) string { return fmt.Sprintf("aside %d", t.SetAside) }

// planUpdates returns what the session does not know of a plan, in no order.
func planUpdates(me planstore.Origin, t planstore.TeamPlan, was planCursor) (out []update) {
	add := func(u update) {
		if was.knows(u.key) || !u.must && was.has(unshown(u.key)) {
			return
		}
		u.plan = t.ID
		out = append(out, u)
	}
	if t.Err != nil {
		add(update{kind: problems, key: unreadable, must: true, text: func(map[string]planrepo.Author) string {
			return fmt.Sprintf("- agi cannot read the plan %s, so its updates are missing here. `agi run query --plan <plan> \"SELECT 1\"` says why.\n", ident(t.ID))
		}})
		return out
	}
	s := scopeOf(me, t, was)
	if s == nil {
		return nil
	}
	if t.SetAside > 0 {
		add(update{kind: problems, key: "p:" + asideKey(t), must: true, text: func(map[string]planrepo.Author) string {
			return fmt.Sprintf("- agi reads the plan %s without %d of its records or fields, which name something that is missing or break a rule. `agi run query --plan <plan> \"SELECT 1\"` names them.\n", ident(t.ID), t.SetAside)
		}})
	}
	s.claims(add)
	s.blockers(was, add)
	s.decisions(was, add)
	return out
}

// claims adds the claims that ended without the session: its own ones, and one per ticket of other sessions of the
// same person that somebody ended who has the ticket now. A stale claim is taken over a day after its session ended, so the
// person can only read it in another one.
func (s *scope) claims(add func(update)) {
	others := map[string]planstore.EndedClaim{}
	for _, c := range s.plan.Ended {
		ticket, ok := s.plan.Tickets[c.Ticket]
		holder, isHeld := s.plan.Open[c.Ticket]
		if !ok || s.held(c.Ticket) {
			continue
		}
		if c.SameSession(s.me) {
			s.claim(add, c, ticket, 0)
			continue
		}
		if c.How != planstore.EndLost && s.me.Actor != "" && c.Actor == s.me.Actor && (c.By.Actor != s.me.Actor || c.How == planstore.EndReleased) && isHeld && holder.Actor != s.me.Actor && ticket.Status != "done" {
			others[c.Ticket] = c // the newest one
		}
	}
	for ticket, c := range others {
		s.claim(add, c, s.plan.Tickets[ticket], 1)
	}
}

func sameSession(a, b planstore.Origin) bool {
	return a.Actor != "" && a.Actor == b.Actor && a.Session == b.Session
}

func (s *scope) claim(add func(update), c planstore.EndedClaim, ticket planstore.TeamTicket, rank int) {
	add(update{kind: claims, rank: rank, key: "c:" + c.ID + ":" + string(c.How), must: true, files: []string{c.File, c.JudgeFile, s.openFile(c.Ticket), ticket.File}, text: func(by map[string]planrepo.Author) string {
		flags := mismatch("the record of that", c.By, c.File, by)
		if c.How == planstore.EndReleased && flags == "" && (sameSession(c.By, s.me) || rank > 0 && c.By.Actor == s.me.Actor) {
			return "" // their own work
		}
		whose := "the claim of this session"
		if rank > 0 {
			whose = "your claim from another session"
		}
		var how string
		switch c.How {
		case planstore.EndLost:
			how = fmt.Sprintf("lost: the claim of %s was first", whoFrom(c.By))
			if !sameSession(c.Judge, s.me) {
				how += ", as " + who(c.Judge) + " wrote down"
			}
			flags += mismatch("the record that it lost", c.Judge, c.JudgeFile, by)
		case planstore.EndTaken:
			how = "was taken over by " + whoFrom(c.By)
		default:
			how = "was released by " + whoFrom(c.By)
		}
		now := "Nobody has a claim on it now."
		if holder, ok := s.plan.Open[c.Ticket]; ok {
			now = fmt.Sprintf("%s has it now. Do not work on it without them.", whoFrom(holder.Origin))
		}
		return fmt.Sprintf("- ticket %s in plan %s: %s %s. %s\n", s.name(ticket), ident(s.plan.ID), whose, how, now) +
			flags + s.holder(c.Ticket, by) + s.title(ticket, by)
	}})
}

// openFile is the event of the open claim of a ticket, "" without one.
func (s *scope) openFile(ticket string) string {
	c, ok := s.plan.Open[ticket]
	if !ok {
		return ""
	}
	return s.plan.ClaimFile(c)
}

// holder is the mismatch of the open claim of a ticket.
func (s *scope) holder(ticket string, by map[string]planrepo.Author) string {
	c, ok := s.plan.Open[ticket]
	if !ok {
		return ""
	}
	return mismatch("the claim of "+ident(ticket), c.Origin, s.plan.ClaimFile(c), by)
}

// blockers adds the open blockers of tickets that are for the session: every one of a ticket that this session or its
// person has, and for the other tickets of the repository only those in another repository, which nobody here sees
// coming. It also adds the end of a blocker that the session was shown.
func (s *scope) blockers(was planCursor, add func(update)) {
	for _, pair := range sortedPairs(s.open) {
		blocker, blocked := s.plan.Tickets[pair[0]], s.plan.Tickets[pair[1]]
		u := update{kind: blockers, key: pairKey(pair), files: []string{blocker.File, blocked.File, s.openFile(blocker.ID)}}
		note := ""
		switch {
		case s.held(blocked.ID):
			u.must, note = true, " This session has the claim of "+s.name(blocked)+"."
		case !s.ours(blocked):
			continue
		case s.mine(blocked):
			u.rank, note = 1, " "+s.name(blocked)+" is yours."
		case blocker.Repo != "" && blocker.Repo != s.me.Repo:
			u.rank = 2
		default:
			continue
		}
		u.text = func(by map[string]planrepo.Author) string {
			in, state := "", "not started"
			if blocker.Repo != "" {
				in = " of " + ident(blocker.Repo)
			}
			if blocker.Status == "in_progress" {
				state = "in progress"
			}
			if c, ok := s.plan.Open[blocker.ID]; ok {
				state += ", claimed by " + who(c.Origin)
			}
			return fmt.Sprintf("- ticket %s in plan %s is blocked by ticket %s%s, which is %s.%s\n", s.name(blocked), ident(s.plan.ID), s.name(blocker), in, state, note) +
				s.holder(blocker.ID, by) + s.title(blocked, by) + s.title(blocker, by)
		}
		add(u)
	}
	for _, key := range was.Seen {
		id, ok := strings.CutPrefix(key, "b:")
		if !ok || s.still(key) {
			continue
		}
		from, to := pairOf(id)[0], pairOf(id)[1]
		blocked, ok := s.plan.Tickets[to]
		if !ok || blocked.Status == "done" {
			continue
		}
		add(update{kind: unblocked, key: goneKey(key), must: true, text: func(map[string]planrepo.Author) string {
			why := "the block was removed"
			name := "ticket " + ident(from)
			if blocker, ok := s.plan.Tickets[from]; ok {
				name = "ticket " + s.name(blocker)
				if blocker.Status == "done" {
					why = "it is done"
				}
			}
			left := 0
			for pair := range s.open {
				if pair[1] == to {
					left++
				}
			}
			rest := "Nothing else blocks it."
			if left > 0 {
				rest = fmt.Sprintf("Still blocked by %d more.", left)
			}
			return fmt.Sprintf("- ticket %s in plan %s is not blocked by %s any more: %s. %s\n", s.name(blocked), ident(s.plan.ID), name, why, rest)
		}})
	}
}

func sortedPairs(m map[[2]string]bool) [][2]string {
	out := make([][2]string, 0, len(m))
	for p := range m {
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b [2]string) int { return cmp.Or(cmp.Compare(a[0], b[0]), cmp.Compare(a[1], b[1])) })
	return out
}

// decisions adds the decisions whose scope covers the session. One that a newer decision for the session replaces is
// left out, and one that a decision for others replaces says so. It also adds the end of one that was shown.
func (s *scope) decisions(was planCursor, add func(update)) {
	told := map[string]bool{}
	for _, key := range was.Seen {
		if !strings.HasPrefix(key, "d:") || s.still(key) || told[goneKey(key)] {
			continue
		}
		told[goneKey(key)] = true
		id := decisionOf(key)
		made, _ := strconv.ParseInt(id, 10, 64) // only the id of an old plan tells it
		add(update{kind: decisions, newer: made, key: goneKey(key), must: true, text: func(map[string]planrepo.Author) string {
			if slices.ContainsFunc(s.plan.Decisions, func(d planstore.TeamDecision) bool { return d.ID == id }) {
				return fmt.Sprintf("- decision %s in plan %s is not for this session any more: its scope or a ticket changed.\n", ident(id), ident(s.plan.ID))
			}
			return fmt.Sprintf("- decision %s in plan %s was deleted and does not count any more; one that it replaced counts again.\n", ident(id), ident(s.plan.ID))
		}})
	}
	for _, d := range s.plan.Decisions {
		if !s.covers(d) {
			continue
		}
		replaced := false
		sum := sha256.Sum256(fmt.Appendf(nil, "%q", []string{d.Topic, d.Question, d.Answer, d.Scope, d.By.Actor}))
		key := decisionKey(d.ID) + fmt.Sprintf("%x", sum[:6])
		// Only a person who edits the file by hand changes a decision.
		changed := !was.has(key) && slices.ContainsFunc(was.Seen, func(k string) bool {
			return strings.HasPrefix(k, decisionKey(d.ID)) && !strings.HasPrefix(k, key)
		})
		var by []planstore.TeamDecision
		for _, n := range s.superseded[d.ID] {
			if s.covers(n) {
				replaced = true
			}
			by = append(by, n)
			key += ":" + url.QueryEscape(n.ID)
		}
		if replaced {
			continue
		}
		add(update{kind: decisions, newer: d.Made, key: key, files: []string{d.File}, text: func(authors map[string]planrepo.Author) string {
			flag := mismatch("the decision", d.By, d.File, authors)
			if s.me.Session != "" && sameSession(d.By, s.me) && flag == "" {
				return "" // the session made it itself
			}
			line := fmt.Sprintf("- decision %s by %s in plan %s, for %s", ident(d.ID), who(d.By), ident(s.plan.ID), s.about(d.Scope))
			if d.Supersedes != "" {
				line += ", replaces decision " + ident(d.Supersedes)
				if old := s.lastSeen(was, d.Supersedes); old != "" && old != d.Supersedes {
					line += " and with it decision " + ident(old)
				}
			}
			if changed {
				line += ", changed since this session saw it"
			}
			for i, n := range by {
				if i == maxReplacing {
					line += fmt.Sprintf(" and for others by %d more", len(by)-i)
					break
				}
				line += fmt.Sprintf(", replaced for %s by decision %s", s.about(n.Scope), ident(n.ID))
			}
			return fmt.Sprintf("%s\n%s  topic: %s\n  question: %s\n  answer: %s\n", line, flag,
				quoted(d.Topic, maxTopic), quoted(d.Question, maxQuestion), quoted(d.Answer, maxAnswer))
		}})
	}
}

// covers reports whether a decision is for the session. An epic or ticket that the plan does not have, which agi does
// not check when the decision is made, hides nothing.
func (s *scope) covers(d planstore.TeamDecision) bool {
	what, id, _ := strings.Cut(d.Scope, ":")
	switch what {
	case "repo":
		return id == s.me.Repo
	case "ticket":
		t, ok := s.plan.Tickets[id]
		return !ok || s.ours(t) || s.held(id)
	case "epic":
		there := false
		for _, t := range s.plan.Tickets {
			if t.Epic == id {
				there = true
				if s.ours(t) || s.held(t.ID) {
					return true
				}
			}
		}
		return !there
	}
	return true
}

// lastSeen follows what a decision replaces, from id on, to the first one that the session was shown, "" without one.
// Those before it had been replaced themselves when the session looked.
func (s *scope) lastSeen(was planCursor, id string) string {
	for range s.plan.Decisions { // files that somebody edits by hand can name each other in a circle
		if slices.ContainsFunc(was.Seen, func(k string) bool { return strings.HasPrefix(k, decisionKey(id)) }) {
			return id
		}
		at := slices.IndexFunc(s.plan.Decisions, func(d planstore.TeamDecision) bool { return d.ID == id })
		if at < 0 || !s.covered[id] || s.plan.Decisions[at].Supersedes == "" { // one for others replaces nothing here
			return ""
		}
		id = s.plan.Decisions[at].Supersedes
	}
	return ""
}

// maxReplacing is how many of the decisions for others that supersede one the inbox names.
const maxReplacing = 3

func (s *scope) about(scope string) string {
	what, id, _ := strings.Cut(scope, ":")
	switch what {
	case "repo":
		return ident(id)
	case "ticket":
		if t, ok := s.plan.Tickets[id]; ok {
			return "ticket " + s.name(t)
		}
		return "ticket " + ident(id)
	case "epic":
		return "epic " + ident(id)
	}
	return "the whole plan"
}

// name is how the plan and its tracker call a ticket.
func (s *scope) name(t planstore.TeamTicket) string {
	if t.Tracker != "" && t.Tracker != t.ID {
		return ident(t.Tracker) + " [" + ident(t.ID) + "]"
	}
	return ident(t.ID)
}

// title is a line with the title of a ticket and who wrote it. The record of a ticket does not name its author, so
// for the title that it was made with that is the author of its commit.
func (s *scope) title(t planstore.TeamTicket, by map[string]planrepo.Author) string {
	from, flag := who(t.By), ""
	if t.By.Actor == "" {
		from = "somebody on this machine"
		if a, ok := by[t.File]; ok {
			from = "the author of its commit, " + quoted(a.Name, maxName)
		}
	} else {
		flag = mismatch("the title of "+ident(cmp.Or(t.Tracker, t.ID)), t.By, t.File, by)
	}
	return fmt.Sprintf("  title of %s, by %s: %s\n", ident(cmp.Or(t.Tracker, t.ID)), from, quoted(t.Title, maxTitle)) + flag
}
