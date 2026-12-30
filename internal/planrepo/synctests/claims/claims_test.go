// Package claims_test has two machines that claim the same tickets through one plan repo.
package claims_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	. "github.com/elvisgastelum/agent-config/internal/planrepotest"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

const events = Plan + "progress/events/"

// as is the plan on the machine for the person who in a session.
func as(m *Machine, who, session string) planstore.Plan {
	return planstore.Plan{ID: "12-2026/shop", Format: planstore.FormatText, Dir: filepath.Join(m.C.Plans, "12-2026", "shop"),
		Repo: m.C, FieldEvents: true, Origin: planstore.Origin{Actor: who, Session: session}}
}

func claim(m *Machine, p planstore.Plan, takeOver bool) string {
	m.Helper()
	id, _, err := p.Claim(m.Context(), "T1", planstore.ClaimOptions{Name: "T1", TakeOver: takeOver})
	if err != nil {
		m.Fatal(err)
	}
	return id
}

func state(m *Machine, id string) planstore.ClaimInfo {
	m.Helper()
	m.M.Use()
	c, err := as(m, "x", "").ClaimByID(m.Context(), id)
	if err != nil {
		m.Fatal(err)
	}
	return c
}

// owner checks that both machines agree that only the claim id is open.
func owner(t *testing.T, a, b *Machine, id string) {
	t.Helper()
	for _, m := range []*Machine{a, b, a} { // a may bring in what b wrote
		m.Command(false, nil)
	}
	for _, m := range []*Machine{a, b} {
		open, err := as(m, "x", "").OpenClaims(t.Context())
		if err != nil || len(open) != 1 || open[0].ID != id || open[0].State != planstore.ClaimHeld {
			t.Fatalf("%s: %+v, %v; want only %s", m.M.Name, open, err, id)
		}
	}
	a.Clean()
	b.Clean()
}

// TestFirstPushWins: b claims and pushes while the command of a runs, so the push of a is rejected.
func TestFirstPushWins(t *testing.T) {
	_, a, b := Machines(t)
	var ofA, ofB string
	said := a.Command(false, func() {
		ofA = claim(a, as(a, "ana", "s1"), false) // the older id and the older time
		time.Sleep(3 * time.Millisecond)
		b.Quiet(func() { ofB = claim(b, as(b, "ben", "s2"), false) })
		a.M.Use()
	})
	Contains(t, said, "ticket T1 belongs to ben (session s2), whose claim was pushed first; your claim is released")
	if ofA >= ofB {
		t.Fatal("the id of the loser must be the smaller one")
	}
	if c := state(a, ofA); c.State != planstore.ClaimLost || c.LostTo != ofB || c.By == nil || c.By.Actor != "ben" || !c.Sent {
		t.Errorf("%+v", c)
	}
	owner(t, a, b, ofB)
	if c := state(b, ofA); c.State != planstore.ClaimLost {
		t.Errorf("on the other machine: %+v", c)
	}
}

// TestPendingClaim: a claim that waits does not count, whatever its age, and wins when nobody was faster.
func TestPendingClaim(t *testing.T) {
	_, a, b := Machines(t)
	var id string
	if said := a.Command(true, func() { id = claim(a, as(a, "ana", "s1"), false) }); said != "" {
		t.Error(said)
	}
	if c := state(a, id); c.State != planstore.ClaimPending {
		t.Errorf("%+v", c)
	}
	a.Quiet(nil)
	if c := state(a, id); c.State != planstore.ClaimHeld {
		t.Errorf("%+v", c)
	}
	owner(t, a, b, id)
	b.M.Use()
	_, _, err := as(b, "ben", "s2").Claim(t.Context(), "T1", planstore.ClaimOptions{Name: "T1"})
	if err == nil || !strings.Contains(err.Error(), "T1 belongs to ana (session s1), last seen") {
		t.Errorf("err = %v", err)
	}
	// The owner gives it up, and the ticket is free again.
	a.Quiet(func() {
		if _, err := as(a, "ana", "other").ReleaseClaim(t.Context(), "T1", "T1"); err != nil {
			t.Error(err)
		}
	})
	b.Quiet(func() { id = claim(b, as(b, "ben", "s2"), false) })
	owner(t, a, b, id)
}

// writeClaim writes the events of a claim, with an id and a time that the test chooses.
func writeClaim(m *Machine, event, who, at, value string) {
	m.Helper()
	m.Write(events+event+".json", fmt.Sprintf(`{"table": "claims", "key": {"claim_id": %q, "ticket_id": "T1"}, "field": "*", "value": %s, "time": %q, "actor": %q}`+"\n",
		event, value, at, who))
}

// ids that sort in this order.
const id1, id2, id3 = "01kcn40wg00001", "01kcn40wg00002", "01kcn40wg00003"

// TestHistoryDecidesNotClocks: two claims that both got into the pushed history, by hand. The later commit has the
// smaller id and the earlier time.
func TestHistoryDecidesNotClocks(t *testing.T) {
	r, a, b := Machines(t)
	push := func(event, who, at string) {
		Upstream(r, func(git func(args ...string)) {
			r.A.Write(events+event+".json", fmt.Sprintf(`{"table": "claims", "key": {"claim_id": %q, "ticket_id": "T1"}, "field": "*", "value": {}, "time": %q, "actor": %q}`+"\n", event, at, who))
			git("add", "-A")
			git("commit", "-q", "-m", who)
		})
	}
	now := time.Now().UTC()
	push(id2, "ben", now.Format(time.RFC3339))
	push(id1, "ana", now.Add(-time.Hour).Format(time.RFC3339))
	push(id3, "cleo", now.Add(-2*time.Hour).Format(time.RFC3339))
	owner(t, a, b, id2)
	for _, id := range []string{id1, id3} {
		if c := state(b, id); c.LostTo != id2 {
			t.Errorf("%s: %+v", id, c)
		}
	}
}

// TestOneCommitHasAFixedWinner: claims that arrive in one commit have one winner on every machine.
func TestOneCommitHasAFixedWinner(t *testing.T) {
	r, a, b := Machines(t)
	now := time.Now().UTC().Format(time.RFC3339)
	Upstream(r, func(git func(args ...string)) {
		for _, id := range []string{id1, id2, id3} {
			r.A.Write(events+id+".json", fmt.Sprintf(`{"table": "claims", "key": {"claim_id": %q, "ticket_id": "T1"}, "field": "*", "value": {}, "time": %q, "actor": "ana"}`+"\n", id, now))
		}
		git("add", "-A")
		git("commit", "-q", "-m", "three")
	})
	// Both settle it before one sees what the other wrote.
	a.Command(true, nil)
	b.Command(true, nil)
	var won []string
	for _, m := range []*Machine{a, b} {
		m.M.Use()
		open, err := as(m, "x", "").OpenClaims(t.Context())
		if err != nil || len(open) != 1 {
			t.Fatalf("%+v, %v", open, err)
		}
		won = append(won, open[0].ID)
	}
	if won[0] != won[1] {
		t.Fatalf("two winners: %v", won)
	}
	owner(t, a, b, won[0])
}

func old() string { return time.Now().UTC().Add(-30 * time.Hour).Format("2006-01-02T15:04:05.000Z") }

// TestTakeOver: only a stale claim, only by the explicit command, and the first pushed takeover wins.
func TestTakeOver(t *testing.T) {
	_, a, b := Machines(t)
	a.Quiet(func() { writeClaim(a, id1, "ana", old(), "{}") })
	var first, second string
	said := b.Command(false, func() {
		p := as(b, "ben", "s2")
		_, _, err := p.Claim(t.Context(), "T1", planstore.ClaimOptions{Name: "T1"})
		if err == nil || !strings.Contains(err.Error(), "The claim is stale: --take-over") {
			t.Errorf("err = %v", err)
		}
		if c := state(b, id1); c.State != planstore.ClaimStale {
			t.Errorf("%+v", c)
		}
		second = claim(b, p, true)
		a.Quiet(func() { first = claim(a, as(a, "cleo", "s3"), true) })
		b.M.Use()
	})
	Contains(t, said, "belongs to cleo (session s3)")
	owner(t, a, b, first)
	if c := state(b, second); c.LostTo != first {
		t.Errorf("%+v", c)
	}
	if c := state(b, id1); c.State != planstore.ClaimReleased || c.By == nil || c.By.ID != first {
		t.Errorf("the old claim: %+v", c)
	}
	b.M.Use()
	_, _, err := as(b, "ben", "s2").Claim(t.Context(), "T1", planstore.ClaimOptions{Name: "T1", TakeOver: true})
	if err == nil || !strings.Contains(err.Error(), "not stale") {
		t.Errorf("err = %v", err)
	}
	// The same person may move the claim to another session at once.
	var moved string
	b.Quiet(func() { moved = claim(b, as(b, "cleo", "s4"), true) })
	owner(t, a, b, moved)
	// What the takeover ended does not come back when the new owner gives up.
	b.Quiet(func() {
		if _, err := as(b, "cleo", "s4").ReleaseClaim(t.Context(), "T1", "T1"); err != nil {
			t.Error(err)
		}
	})
	a.Quiet(nil)
	if open, err := as(a, "x", "").OpenClaims(t.Context()); err != nil || len(open) != 0 {
		t.Errorf("%+v, %v", open, err)
	}
}

// TestOwnerCameBack: a takeover that waits for its push ends when the owner was seen again before it.
func TestOwnerCameBack(t *testing.T) {
	_, a, b := Machines(t)
	a.Quiet(func() { writeClaim(a, id1, "ana", old(), "{}") })
	b.Quiet(nil)
	var taken string
	b.Command(true, func() { taken = claim(b, as(b, "ben", "s2"), true) })
	a.Quiet(func() { claim(a, as(a, "ana", ""), false) }) // says that ana still works on it
	if c := state(a, id1); c.State != planstore.ClaimHeld || c.Renewal {
		t.Errorf("a renewal that was pushed: %+v", c)
	}
	Contains(t, b.Command(false, nil), "ticket T1 stays with ana, who came back before your claim was pushed")
	owner(t, a, b, id1)
	if c := state(a, taken); c.LostTo != id1 {
		t.Errorf("%+v", c)
	}
	// Once a takeover is pushed it stands, also when the old session writes again.
	a.Quiet(func() { claim(a, as(a, "ana", "s9"), true) })
	b.Quiet(func() {
		b.Write(events+id3+".json", fmt.Sprintf(`{"table": "tickets", "key": {"id": "T1"}, "field": "status", "value": "todo", "time": %q, "actor": "ana"}`+"\n", time.Now().UTC().Format(time.RFC3339)))
	})
	a.Command(true, func() { a.Write(Body, Lines+"x\n") })
	if c := state(a, id1); c.State != planstore.ClaimReleased {
		t.Errorf("%+v", c)
	}
}

// TestTakeOverGivenUp: a takeover that was given up before its push does not end the claim of an owner who came back.
func TestTakeOverGivenUp(t *testing.T) {
	_, a, b := Machines(t)
	a.Quiet(func() { writeClaim(a, id1, "ana", old(), "{}") })
	b.Quiet(nil)
	b.Command(true, func() { claim(b, as(b, "ben", "s2"), true) })
	b.Command(true, func() {
		if _, err := as(b, "ben", "s2").ReleaseClaim(t.Context(), "T1", "T1"); err != nil {
			t.Error(err)
		}
	})
	a.Quiet(func() { claim(a, as(a, "ana", ""), false) })
	b.Command(false, nil)
	owner(t, a, b, id1)
}

// TestTakeOverNamesTheRealOwner: the old owner wrote something, but another takeover was pushed first.
func TestTakeOverNamesTheRealOwner(t *testing.T) {
	_, a, b := Machines(t)
	a.Quiet(func() { writeClaim(a, id1, "ana", old(), "{}") })
	b.Quiet(nil)
	b.Command(true, func() { claim(b, as(b, "ben", "s2"), true) })
	var first string
	a.Quiet(func() { first = claim(a, as(a, "cleo", "s3"), true) })
	a.Quiet(func() {
		a.Write(events+id3+".json", fmt.Sprintf(`{"table": "tickets", "key": {"id": "T1"}, "field": "status", "value": "todo", "time": %q, "actor": "ana"}`+"\n", time.Now().UTC().Format(time.RFC3339)))
	})
	Contains(t, b.Command(false, nil), "belongs to cleo (session s3)")
	owner(t, a, b, first)
}

// TestOwnerMovedMeanwhile: the owner moved the claim to a new session before the takeover of somebody else was pushed.
func TestOwnerMovedMeanwhile(t *testing.T) {
	for _, released := range []bool{false, true} {
		_, a, b := Machines(t)
		a.Quiet(func() { writeClaim(a, id1, "ana", old(), "{}") })
		b.Quiet(nil)
		var taken, moved string
		b.Command(true, func() { taken = claim(b, as(b, "ben", "s2"), true) })
		a.Quiet(func() { claim(a, as(a, "ana", ""), false) })
		a.Quiet(func() { moved = claim(a, as(a, "ana", "s9"), true) })
		if released {
			a.Quiet(func() {
				if _, err := as(a, "ana", "s9").ReleaseClaim(t.Context(), "T1", "T1"); err != nil {
					t.Error(err)
				}
			})
			b.Quiet(nil) // nobody has it, so ben gets it
			owner(t, a, b, taken)
			continue
		}
		Contains(t, b.Command(false, nil), "belongs to ana (session s9)")
		owner(t, a, b, moved)
	}
}

// TestRenewalIsPending: an owner who comes back offline is not told that the ticket is theirs.
func TestRenewalIsPending(t *testing.T) {
	_, a, b := Machines(t)
	a.Quiet(func() { writeClaim(a, id1, "ana", old(), "{}") })
	b.Quiet(nil)
	var taken string
	b.Quiet(func() { taken = claim(b, as(b, "ben", "s2"), true) })
	a.M.Use()
	if id := claim(a, as(a, "ana", ""), false); id != id1 { // no sync, as when the remote is away
		t.Fatalf("claimed %s", id)
	}
	if c := state(a, id1); c.State != planstore.ClaimPending || !c.Renewal {
		t.Errorf("%+v", c)
	}
	// The same when another change of the session, which waits too, is the sign of life.
	if err := os.RemoveAll(a.Path(events)); err != nil {
		t.Fatal(err)
	}
	a.Git("checkout", "--", events)
	a.Write(events+id3+".json", fmt.Sprintf(`{"table": "tickets", "key": {"id": "T1"}, "field": "status", "value": "todo", "time": %q, "actor": "ana"}`+"\n", time.Now().UTC().Format(time.RFC3339)))
	claim(a, as(a, "ana", ""), false)
	if c := state(a, id1); c.State != planstore.ClaimPending || !c.Renewal {
		t.Errorf("after another change: %+v", c)
	}
	a.Quiet(nil)
	if c := state(a, id1); c.State != planstore.ClaimReleased || c.By == nil || c.By.ID != taken {
		t.Errorf("%+v", c)
	}
	owner(t, a, b, taken)
}

// TestActiveOwnerOffline: unpushed changes do not make a claim pending while the others still see its session.
func TestActiveOwnerOffline(t *testing.T) {
	_, a, b := Machines(t)
	var id string
	a.Quiet(func() { id = claim(a, as(a, "ana", "s1"), false) })
	a.Command(true, func() {
		a.Write(events+id3+".json", fmt.Sprintf(`{"table": "tickets", "key": {"id": "T1"}, "field": "status", "value": "todo", "time": %q, "actor": "ana", "session": "s1"}`+"\n", time.Now().UTC().Format(time.RFC3339)))
	})
	if c := state(a, id); c.State != planstore.ClaimHeld || c.Renewal {
		t.Errorf("%+v", c)
	}
	owner(t, a, b, id)
}

// TestLoserIsToldAfterACrash: agi is killed after it released the claim and before it said so.
func TestLoserIsToldAfterACrash(t *testing.T) {
	_, a, b := Machines(t)
	a.Command(true, func() { claim(a, as(a, "ana", "s1"), false) })
	var first string
	b.Quiet(func() { first = claim(b, as(b, "ben", "s2"), false) })
	a.Killed("committed")
	Contains(t, a.Command(false, nil), "belongs to ben (session s2), whose claim was pushed first")
	owner(t, a, b, first)
}

// TestPushedOrderOfAnyName: git quotes other letters than ASCII unless it is told not to.
func TestPushedOrderOfAnyName(t *testing.T) {
	r, a, _ := Machines(t)
	names := []string{"plans/12-2026/caf\u00e9/progress/events/" + id2 + ".json", "plans/12-2026/caf\u00e9/progress/events/" + id1 + ".json"}
	for _, name := range names {
		Upstream(r, func(git func(args ...string)) {
			r.A.Write(name, "{}\n")
			git("add", "-A")
			git("commit", "-q", "-m", "one")
		})
	}
	a.Quiet(nil)
	place, err := a.C.PushedOrder(t.Context(), a.Git("rev-parse", "HEAD"), names)
	if err != nil || len(place) != 2 || place[names[0]] >= place[names[1]] {
		t.Errorf("%v, %v", place, err)
	}
}

// TestDamagedClaim: an event that agi cannot read stops nothing here; reading the plan names it.
func TestDamagedClaim(t *testing.T) {
	_, a, b := Machines(t)
	a.Quiet(func() {
		a.Write(events+id2+".json", `{"table": "claims", "key": {"claim_id": 7}, "field": "*"}`+"\n")
		writeClaim(a, id1, "ana", old(), "{}")
	})
	b.Quiet(nil)
}

// TestClaimCost: the step starts no git process on a command that has nothing to settle, and reads an event that is
// no claim once.
func TestClaimCost(t *testing.T) {
	_, a, b := Machines(t)
	a.Quiet(func() {
		writeClaim(a, id1, "ana", old(), "{}")
		claim(a, as(a, "cleo", "s3"), true) // an open takeover
		for i := range 5 {
			a.Write(fmt.Sprintf("%s01kcn40wg0001%d.json", events, i), `{"table": "tickets", "key": {"id": "T1"}, "field": "status", "value": "todo", "time": "2026-12-01T00:00:00Z"}`+"\n")
		}
	})
	a.Quiet(nil)
	a.Quiet(func() { // the old owner writes again, which starts one git process once
		a.Write(events+id3+".json", fmt.Sprintf(`{"table": "tickets", "key": {"id": "T1"}, "field": "status", "value": "todo", "time": %q, "actor": "ana"}`+"\n", time.Now().UTC().Format(time.RFC3339)))
	})
	cost := func(work func()) int {
		t.Helper()
		file := filepath.Join(t.TempDir(), "trace")
		t.Setenv("GIT_TRACE2_EVENT", file)
		work()
		if err := os.Unsetenv("GIT_TRACE2_EVENT"); err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, line := range strings.Split(ReadText(t, file), "\n") {
			if strings.Contains(line, `"event":"cmd_name"`) && !strings.Contains(strings.SplitN(line, `"thread"`, 2)[0], "/") {
				n++
			}
		}
		return n
	}
	edit := func(text string) func() { return func() { a.Quiet(func() { a.Write(Body, Lines+text) }) } }
	quiet, push := cost(func() { a.Quiet(nil) }), cost(edit("a\n"))
	func() {
		t.Run("without the step", func(t *testing.T) {
			planrepo.OnlySteps(t)
			if q, p := cost(func() { a.Quiet(nil) }), cost(edit("b\n")); quiet != q || push != p {
				t.Errorf("with the step %d and %d processes, without it %d and %d", quiet, push, q, p)
			}
		})
	}()
	kept := ReadText(t, filepath.Join(a.C.Home, "claims-read"))
	if n := strings.Count(kept, "01kcn40wg0001"); n != 5 || strings.Contains(kept, id1) {
		t.Errorf("remembered:\n%s", kept)
	}
	b.Quiet(nil)
}
