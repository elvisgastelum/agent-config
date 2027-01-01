// Package compact_test has two machines that compact the plans of one plan repo.
package compact_test

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	. "github.com/elvisgastelum/agent-config/internal/planrepotest"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

func claim(m *Machine, who, session string, takeOver bool) string {
	m.Helper()
	id, _, err := As(m, who, session).Claim(m.Context(), "T1", planstore.ClaimOptions{Name: "T1", TakeOver: takeOver})
	if err != nil {
		m.Fatal(err)
	}
	return id
}

func claimed(m *Machine, id string) planstore.ClaimInfo {
	m.Helper()
	m.M.Use()
	c, err := As(m, "x", "").ClaimByID(m.Context(), id)
	if err != nil {
		m.Fatal(err)
	}
	return c
}

// TestCompact goes through the life of the events of a plan with a fixed clock.
func TestCompact(t *testing.T) {
	w := Start(t)
	a, b := w.A, w.B
	a.Quiet(func() {
		for _, s := range []string{"in_progress", "todo", "in_progress", "done"} {
			Set(a, "ana", "T1", s)
		}
		Query(a, "ana", "INSERT INTO ticket_sessions (ticket_id, session_id, started_at, last_seen_at) VALUES ('T1', 's1', 'a', 'a')")
		Query(a, "ana", "UPDATE ticket_sessions SET last_seen_at = 'b'")
	})
	b.Quiet(nil)
	// b goes offline with a change that is older than what comes next.
	if said := b.Command(true, func() { Set(b, "ben", "T2", "in_progress") }); said != "" {
		t.Fatal(said)
	}
	before := State(a)
	if n := len(Files(a, Events)); n != 6 {
		t.Fatalf("%d events", n)
	}

	// A dry run changes nothing.
	want := planstore.CompactReport{Folded: 6, Counting: 3, Snapshots: 1, Retention: 30}
	if rep := Compact(a, true); rep != want {
		t.Errorf("dry run: %+v, want %+v", rep, want)
	}
	if out := a.Git("status", "--porcelain", "--ignored"); out != "" {
		t.Errorf("a dry run changed:\n%s", out)
	}

	// Both compact at once. The unpushed event of b stays out.
	if said := b.Command(true, func() {
		want := want
		want.Unpushed = 1
		if rep := Compact(b, false); rep != want {
			t.Errorf("b: %+v, want %+v", rep, want)
		}
	}); said != "" {
		t.Error(said)
	}
	a.Quiet(func() {
		if rep := Compact(a, false); rep != want {
			t.Errorf("a: %+v, want %+v", rep, want)
		}
		if rep := Compact(a, false); rep.Folded != 0 || rep.Deleted != 0 || rep.Waiting != 6 {
			t.Errorf("again: %+v", rep)
		}
	})
	if got := State(a); !reflect.DeepEqual(got, before) {
		t.Errorf("after a compaction a reads %v", got)
	}
	b.Quiet(nil)
	a.Quiet(nil)
	after := State(b)
	if after[0][1][2] != "in_progress" || !reflect.DeepEqual(after[0][0], before[0][0]) {
		t.Errorf("the change of b: %v", after)
	}
	w.Same(t, after)
	if n, m := len(Files(a, Events)), len(Files(a, Snapshots)); n != 7 || m != 2 {
		t.Errorf("%d events and %d snapshots", n, m)
	}

	// Before the end of the retention period nothing goes. The event of b is folded now.
	*w.Clock = w.Clock.Add(29 * Day)
	a.Quiet(func() {
		if rep := Compact(a, false); rep.Deleted != 0 || rep.Folded != 1 || rep.Waiting != 6 {
			t.Errorf("after 29 days: %+v", rep)
		}
	})
	// After it the older ones go, and the one that was folded later stays. b has a new event that waits.
	b.Quiet(nil)
	if said := b.Command(true, func() { Query(b, "ben", "UPDATE tickets SET pr_url = 'http://b' WHERE id = 'T1'") }); said != "" {
		t.Error(said)
	}
	*w.Clock = w.Clock.Add(2 * Day)
	a.Quiet(func() {
		if rep := Compact(a, true); rep.Deleted != 6 {
			t.Errorf("dry run after 31 days: %+v", rep)
		}
		if n := len(Files(a, Events)); n != 7 {
			t.Errorf("the dry run left %d events", n)
		}
		if rep := Compact(a, false); rep.Deleted != 6 || rep.Folded != 0 || rep.Waiting != 1 {
			t.Errorf("after 31 days: %+v", rep)
		}
	})
	if n := len(Files(a, Events)); n != 1 {
		t.Errorf("%d events are left", n)
	}
	if got := State(a); !reflect.DeepEqual(got, after) {
		t.Errorf("after the deletion a reads %v, want %v", got, after)
	}
	after[0][0][3] = "http://b"
	w.Same(t, after)
	if n := len(Files(b, Events)); n != 2 {
		t.Errorf("b has %d events", n)
	}
	// Life goes on, also in a clone without any event file.
	b.Quiet(func() { Set(b, "ben", "T1", "todo") })
	after[0][0][2] = "todo"
	w.Same(t, after)
}

// TestCompactOfAReadablePlan: agi v0.37.1 cannot read a plan with readable ids, but it does not refuse to compact one,
// and writes the same snapshot as this test. Every table reads as before, also when the files of the events are gone.
func TestCompactOfAReadablePlan(t *testing.T) {
	w := Start(t)
	a, b := w.A, w.B
	insert := func(sql string) string { return Query(a, "ana", sql+" RETURNING id").Rows[0][0].(string) }
	tables := func(m *Machine) (rows []string) {
		for _, table := range []string{"plan", "facts", "decisions", "epics", "tickets", "blocks", "findings", "ticket_sessions"} {
			rows = append(rows, fmt.Sprint(table, Query(m, "x", "SELECT * FROM "+table+" ORDER BY rowid").Rows))
		}
		return rows
	}
	a.Quiet(func() {
		a.Write(Plan+"plan.json", strings.Replace(a.Read(Plan+"plan.json"), "{", `{"prefix": "SHO", `, 1))
		epic := insert("INSERT INTO epics (title, goal, done_when, position) VALUES ('e', 'g', 'd', 1)")
		first := insert("INSERT INTO tickets (epic_id, title, outcome, done_when, size, touches) VALUES ('" + epic + "', 'one', 'o', 'd', 'P1', 'x')")
		second := insert("INSERT INTO tickets (title, outcome, done_when, size, touches) VALUES ('two', 'o', 'd', 'P1', 'x')")
		fact := insert("INSERT INTO facts (topic, fact, source) VALUES ('t', 'f', 's')")
		insert("INSERT INTO facts (topic, fact, source) VALUES ('t', 'stays', 's')")
		insert("INSERT INTO findings (kind, lens, detail, why) VALUES ('gap', 'l', 'd', 'w')")
		old := insert("INSERT INTO decisions (topic, question, answer, decided_by) VALUES ('t', 'q', 'a', 'user')")
		insert("INSERT INTO decisions (topic, question, answer, decided_by, supersedes) VALUES ('t', 'q', 'b', 'user', '" + old + "')")
		Query(a, "ana", "INSERT INTO blocks (blocker, blocked) VALUES ('"+first+"', '"+second+"')")
		Query(a, "ana", "INSERT INTO ticket_sessions (ticket_id, session_id, started_at, last_seen_at) VALUES ('"+first+"', 's1', 'a', 'a')")
		for _, status := range []string{"in_progress", "todo", "done"} {
			Set(a, "ana", first, status)
		}
		Query(a, "ana", "UPDATE epics SET title = 'later'")
		Query(a, "ana", "DELETE FROM facts WHERE id = '"+fact+"'")
	})
	before := tables(a)
	same := func(when string) {
		t.Helper()
		b.Quiet(nil)
		for _, m := range []*Machine{a, b} {
			if got := tables(m); !slices.Equal(got, before) {
				t.Errorf("%s %s reads\n%s\nwant\n%s", when, m.M.Name, strings.Join(got, "\n"), strings.Join(before, "\n"))
			}
		}
	}
	same("before the compaction")
	a.Quiet(func() {
		if rep := Compact(a, false); rep.Snapshots != 1 || rep.Folded == 0 || rep.Folded == rep.Counting {
			t.Errorf("%+v", rep)
		}
	})
	same("with a snapshot")
	*w.Clock = w.Clock.Add(31 * Day)
	a.Quiet(func() { Compact(a, false) })
	if n := len(Files(a, Events)); n != 0 {
		t.Errorf("%d events are left", n)
	}
	same("without the events")
}

// TestLateEvent: an event with an id below those of the snapshot, for a field that they set and for one that they do not.
func TestLateEvent(t *testing.T) {
	w := Start(t)
	write := func(m *Machine, id, field, value string) {
		m.Write(Events+id+".json", fmt.Sprintf(`{"table": "tickets", "key": {"id": "T1"}, "field": %q, "value": %q, "time": "2026-12-01T10:00:00.000Z", "actor": "ben"}`+"\n", field, value))
	}
	w.A.Quiet(func() {
		write(w.A, "01kcn40wg00005", "status", "in_progress")
		write(w.A, "01kcn40wg00007", "status", "done")
	})
	w.A.Quiet(func() { Compact(w.A, false) })
	*w.Clock = w.Clock.Add(31 * Day)
	w.A.Quiet(func() {
		if rep := Compact(w.A, false); rep.Deleted != 2 {
			t.Errorf("%+v", rep)
		}
	})
	w.B.Quiet(func() { write(w.B, "01kcn40wg00006", "status", "todo"); write(w.B, "01kcn40wg00001", "title", "late") })
	w.A.Quiet(nil)
	got := State(w.A)
	if got[0][0][1] != "late" || got[0][0][2] != "done" {
		t.Errorf("%v", got)
	}
	w.Same(t, got)
}

// TestClaimsSurvive: who owns a ticket stays the same when only snapshots hold the claims.
func TestClaimsSurvive(t *testing.T) {
	w := Start(t)
	a, b := w.A, w.B
	var first, taken, rival, back string
	a.Quiet(func() { first = claim(a, "ana", "s1", false) })
	b.Quiet(nil)
	*w.Clock = w.Clock.Add(2 * Day)
	// ben takes the stale claim over first, but he is offline, and cleo pushes hers.
	b.Command(true, func() { rival = claim(b, "ben", "s2", true) })
	a.Quiet(func() { taken = claim(a, "cleo", "s3", true) })
	a.Quiet(func() { Compact(a, false) })
	*w.Clock = w.Clock.Add(31 * Day)
	a.Quiet(func() {
		if rep := Compact(a, false); rep.Deleted != 2 {
			t.Errorf("%+v", rep)
		}
	})
	if len(Files(a, Events)) != 0 {
		t.Error("events are left")
	}
	Contains(t, b.Command(false, nil), "ticket T1 (Title T1) belongs to cleo (session s3), whose claim was pushed first; your claim is released")
	a.Quiet(nil)
	for _, m := range []*Machine{a, b} {
		m.M.Use()
		open, err := As(m, "x", "").OpenClaims(t.Context())
		if err != nil || len(open) != 1 || open[0].ID != taken || open[0].Actor != "cleo" || open[0].State != planstore.ClaimStale || !open[0].Sent {
			t.Errorf("%s: %+v, %v", m.M.Name, open, err)
		}
		if c := claimed(m, first); c.State != planstore.ClaimReleased || c.By == nil || c.By.ID != taken || !c.Sent {
			t.Errorf("%s: the first claim: %+v", m.M.Name, c)
		}
		if c := claimed(m, rival); c.State != planstore.ClaimLost || c.LostTo != taken {
			t.Errorf("%s: the rival: %+v", m.M.Name, c)
		}
	}
	// ana comes back. The takeover was pushed, so it stands, also while something of b waits and its file is gone.
	a.Quiet(func() { Set(a, "ana", "T2", "done") })
	b.Quiet(func() {
		Query(b, "ana", "UPDATE tickets SET status = 'todo' WHERE id = 'T2'")
		Query(b, "x", "SELECT 1")
	})
	b.Quiet(func() {
		p := As(b, "ana", "s1")
		if _, err := planstore.Query(t.Context(), p, "UPDATE tickets SET status = 'done' WHERE id = 'T2'", planstore.Options{}); err != nil {
			t.Error(err)
		}
	})
	if c := claimed(b, taken); c.LostTo != "" || c.Released {
		t.Errorf("a pushed takeover ended: %+v", c)
	}
	// The next claim follows from the ones in the snapshot.
	b.Quiet(func() { back = claim(b, "ana", "s1", true) })
	if c := claimed(b, back); c.State != planstore.ClaimHeld {
		t.Errorf("%+v", c)
	}
	if c := claimed(b, taken); c.State != planstore.ClaimReleased || c.By.ID != back {
		t.Errorf("%+v", c)
	}
}

// TestOwnerWhoCameBackKeeps: the sign that the owner came back, before a takeover was pushed, outlives its event.
func TestOwnerWhoCameBackKeeps(t *testing.T) {
	w := Start(t)
	a, b := w.A, w.B
	var first string
	a.Quiet(func() { first = claim(a, "ana", "s-ana", false) })
	b.Quiet(nil)
	*w.Clock = w.Clock.Add(2 * Day)
	b.Command(true, func() { claim(b, "ben", "s2", true) })
	*w.Clock = w.Clock.Add(time.Hour)
	a.Quiet(func() { Set(a, "ana", "T2", "done") })
	a.Quiet(func() { Set(a, "cleo", "T2", "todo") }) // the event of ana does not count any more for T2
	a.Quiet(func() { Compact(a, false) })
	*w.Clock = w.Clock.Add(31 * Day)
	a.Quiet(func() { Compact(a, false) })
	if len(Files(a, Events)) != 0 {
		t.Error("events are left")
	}
	Contains(t, b.Command(false, nil), "ticket T1 (Title T1) stays with ana (session s-ana), who came back before your claim was pushed")
	a.Quiet(nil)
	if c := claimed(a, first); c.Released || c.By != nil {
		t.Errorf("%+v", c)
	}
}

// TestCompactIsCutOff: a compaction that is killed after any of its steps, or whose sync is, loses nothing.
func TestCompactIsCutOff(t *testing.T) {
	t.Run("between two deletions", func(t *testing.T) {
		w, first, _ := Folded(t)
		want := State(w.A)
		Remove(w.A, first)
		w.Same(t, want)
		*w.Clock = w.Clock.Add(31 * Day)
		w.B.Quiet(func() {
			if rep := Compact(w.B, false); rep.Deleted != 1 {
				t.Errorf("%+v", rep)
			}
		})
		w.Same(t, want)
	})
	for _, point := range []string{"committed", "next", "removed", "branch"} {
		t.Run(point, func(t *testing.T) {
			w, _, _ := Folded(t)
			want := State(w.A)
			*w.Clock = w.Clock.Add(31 * Day)
			if point != "committed" {
				// The files change only when the other machine takes the deletion in.
				w.A.Quiet(func() { Compact(w.A, false) })
				w.B.Killed(point)
			} else {
				w.A.M.Use()
				Compact(w.A, false)
				w.A.Killed(point)
			}
			w.Same(t, want)
			if len(Files(w.A, Events))+len(Files(w.B, Events)) != 0 {
				t.Error("the events came back")
			}
		})
	}
}

// TestCompactDuringPlanning: a session that never pushes can compact, and the deletion waits until the snapshot is
// pushed, however old it is.
func TestCompactDuringPlanning(t *testing.T) {
	w := Start(t)
	w.A.Quiet(func() { Set(w.A, "ana", "T1", "in_progress"); Set(w.A, "ana", "T1", "done") })
	want := State(w.A)
	for range 2 {
		if said := w.A.Command(true, func() {
			if rep := Compact(w.A, false); rep.Deleted != 0 {
				t.Errorf("%+v", rep)
			}
		}); said != "" {
			t.Error(said)
		}
		*w.Clock = w.Clock.Add(31 * Day)
	}
	w.Same(t, want)
	w.B.Quiet(func() {
		if rep := Compact(w.B, false); rep.Deleted != 2 {
			t.Errorf("%+v", rep)
		}
	})
	w.Same(t, want)
}

// TestSnapshotIsCommittedAlone: agi was killed after it wrote the snapshot.
func TestSnapshotIsCommittedAlone(t *testing.T) {
	w := Start(t)
	w.A.Quiet(func() { Set(w.A, "ana", "T1", "done") })
	want := State(w.A)
	w.A.M.Use()
	Compact(w.A, false)
	planrepo.SetAt(t, func(string, string) error { return errors.New("killed") })
	_ = w.A.C.NewSync(false, TestLimit).After(t.Context())
	planrepo.SetAt(t, func(string, string) error { return nil })
	w.Same(t, want)
	if len(Files(w.B, Snapshots)) != 1 {
		t.Error("the snapshot did not arrive")
	}
}
