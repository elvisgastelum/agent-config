// Package compact_test has two machines that compact the plans of one plan repo.
package compact_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	. "github.com/elvisgastelum/agent-config/internal/planrepotest"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

const (
	events    = Plan + "progress/events/"
	snapshots = Plan + "progress/snapshots/"
	day       = 24 * time.Hour
)

// team is two machines with a plan that agi can read, and a clock that the test moves.
type team struct {
	r     *Repo
	a, b  *Machine
	clock *time.Time
}

func start(t *testing.T) team {
	t.Helper()
	r, a, b := Machines(t)
	now := time.Now()
	planstore.SetClock(t, func() time.Time { return now })
	a.Quiet(func() {
		a.Write(Plan+"plan.json", `{"title": "Shop", "kind": "feat", "request": "r", "status": "written", "tracker": "store", "created_at": "2026-12-01 10:00:00"}`+"\n")
		for _, id := range []string{"T1", "T2"} {
			a.Write(Plan+"tickets/"+id+".json", fmt.Sprintf(`{"id": %q, "kind": "story", "title": %q, "outcome": "o", "done_when": "d", "size": "P1", "touches": "x"}`+"\n", id, "Title "+id))
		}
	})
	b.Quiet(nil)
	return team{r, a, b, &now}
}

// as is the plan on the machine for the person who in a session, with an engine that nobody used before.
func as(m *Machine, who, session string) planstore.Plan {
	return planstore.Plan{ID: "12-2026/shop", Format: planstore.FormatText, Dir: filepath.Join(m.C.Plans, "12-2026", "shop"),
		DB: filepath.Join(m.TempDir(), "plan.sqlite"), Repo: m.C, FieldEvents: true, Origin: planstore.Origin{Actor: who, Session: session}}
}

func query(m *Machine, who, sql string) planstore.Result {
	m.Helper()
	m.M.Use()
	res, err := planstore.Query(m.Context(), as(m, who, "s-"+who), sql, planstore.Options{})
	if err != nil {
		m.Fatalf("%s: %s: %v", m.M.Name, sql, err)
	}
	return res
}

func set(m *Machine, who, ticket, status string) {
	m.Helper()
	query(m, who, fmt.Sprintf("UPDATE tickets SET status = '%s' WHERE id = '%s'", status, ticket))
}

// state is what the machine reads from the files alone.
func state(m *Machine) [][][]any {
	m.Helper()
	return [][][]any{query(m, "x", "SELECT id, title, status, pr_url FROM tickets ORDER BY id").Rows,
		query(m, "x", "SELECT * FROM ticket_sessions ORDER BY 1, 2").Rows}
}

func compact(m *Machine, dry bool) planstore.CompactReport {
	m.Helper()
	m.M.Use()
	rep, err := as(m, "x", "").Compact(m.Context(), dry)
	if err != nil {
		m.Fatal(err)
	}
	return rep
}

func files(m *Machine, dir string) []string {
	m.Helper()
	names, err := filepath.Glob(filepath.Join(m.Path(dir), "*.json"))
	if err != nil {
		m.Fatal(err)
	}
	return names
}

func claim(m *Machine, who, session string, takeOver bool) string {
	m.Helper()
	id, _, err := as(m, who, session).Claim(m.Context(), "T1", planstore.ClaimOptions{Name: "T1", TakeOver: takeOver})
	if err != nil {
		m.Fatal(err)
	}
	return id
}

func claimed(m *Machine, id string) planstore.ClaimInfo {
	m.Helper()
	m.M.Use()
	c, err := as(m, "x", "").ClaimByID(m.Context(), id)
	if err != nil {
		m.Fatal(err)
	}
	return c
}

// same syncs both machines and checks that they read want.
func (w team) same(t *testing.T, want [][][]any) {
	t.Helper()
	for _, m := range []*Machine{w.a, w.b, w.a} {
		m.Quiet(nil)
	}
	for _, m := range []*Machine{w.a, w.b} {
		if got := state(m); !reflect.DeepEqual(got, want) {
			t.Errorf("%s reads\n%v, want\n%v", m.M.Name, got, want)
		}
		m.Clean()
	}
}

// TestCompact goes through the life of the events of a plan with a fixed clock.
func TestCompact(t *testing.T) {
	w := start(t)
	a, b := w.a, w.b
	a.Quiet(func() {
		for _, s := range []string{"in_progress", "todo", "in_progress", "done"} {
			set(a, "ana", "T1", s)
		}
		query(a, "ana", "INSERT INTO ticket_sessions (ticket_id, session_id, started_at, last_seen_at) VALUES ('T1', 's1', 'a', 'a')")
		query(a, "ana", "UPDATE ticket_sessions SET last_seen_at = 'b'")
	})
	b.Quiet(nil)
	// b goes offline with a change that is older than what comes next.
	if said := b.Command(true, func() { set(b, "ben", "T2", "in_progress") }); said != "" {
		t.Fatal(said)
	}
	before := state(a)
	if n := len(files(a, events)); n != 6 {
		t.Fatalf("%d events", n)
	}

	// A dry run changes nothing.
	want := planstore.CompactReport{Folded: 6, Counting: 3, Snapshots: 1, Retention: 30}
	if rep := compact(a, true); rep != want {
		t.Errorf("dry run: %+v, want %+v", rep, want)
	}
	if out := a.Git("status", "--porcelain", "--ignored"); out != "" {
		t.Errorf("a dry run changed:\n%s", out)
	}

	// Both compact at once. The unpushed event of b stays out.
	if said := b.Command(true, func() {
		want := want
		want.Unpushed = 1
		if rep := compact(b, false); rep != want {
			t.Errorf("b: %+v, want %+v", rep, want)
		}
	}); said != "" {
		t.Error(said)
	}
	a.Quiet(func() {
		if rep := compact(a, false); rep != want {
			t.Errorf("a: %+v, want %+v", rep, want)
		}
		if rep := compact(a, false); rep.Folded != 0 || rep.Deleted != 0 || rep.Waiting != 6 {
			t.Errorf("again: %+v", rep)
		}
	})
	if got := state(a); !reflect.DeepEqual(got, before) {
		t.Errorf("after a compaction a reads %v", got)
	}
	b.Quiet(nil)
	a.Quiet(nil)
	after := state(b)
	if after[0][1][2] != "in_progress" || !reflect.DeepEqual(after[0][0], before[0][0]) {
		t.Errorf("the change of b: %v", after)
	}
	w.same(t, after)
	if n, m := len(files(a, events)), len(files(a, snapshots)); n != 7 || m != 2 {
		t.Errorf("%d events and %d snapshots", n, m)
	}

	// Before the end of the retention period nothing goes. The event of b is folded now.
	*w.clock = w.clock.Add(29 * day)
	a.Quiet(func() {
		if rep := compact(a, false); rep.Deleted != 0 || rep.Folded != 1 || rep.Waiting != 6 {
			t.Errorf("after 29 days: %+v", rep)
		}
	})
	// After it the older ones go, and the one that was folded later stays. b has a new event that waits.
	b.Quiet(nil)
	if said := b.Command(true, func() { query(b, "ben", "UPDATE tickets SET pr_url = 'http://b' WHERE id = 'T1'") }); said != "" {
		t.Error(said)
	}
	*w.clock = w.clock.Add(2 * day)
	a.Quiet(func() {
		if rep := compact(a, true); rep.Deleted != 6 {
			t.Errorf("dry run after 31 days: %+v", rep)
		}
		if n := len(files(a, events)); n != 7 {
			t.Errorf("the dry run left %d events", n)
		}
		if rep := compact(a, false); rep.Deleted != 6 || rep.Folded != 0 || rep.Waiting != 1 {
			t.Errorf("after 31 days: %+v", rep)
		}
	})
	if n := len(files(a, events)); n != 1 {
		t.Errorf("%d events are left", n)
	}
	if got := state(a); !reflect.DeepEqual(got, after) {
		t.Errorf("after the deletion a reads %v, want %v", got, after)
	}
	after[0][0][3] = "http://b"
	w.same(t, after)
	if n := len(files(b, events)); n != 2 {
		t.Errorf("b has %d events", n)
	}
	// Life goes on, also in a clone without any event file.
	b.Quiet(func() { set(b, "ben", "T1", "todo") })
	after[0][0][2] = "todo"
	w.same(t, after)
}

// TestLateEvent: an event with an id below those of the snapshot, for a field that they set and for one that they do not.
func TestLateEvent(t *testing.T) {
	w := start(t)
	write := func(m *Machine, id, field, value string) {
		m.Write(events+id+".json", fmt.Sprintf(`{"table": "tickets", "key": {"id": "T1"}, "field": %q, "value": %q, "time": "2026-12-01T10:00:00.000Z", "actor": "ben"}`+"\n", field, value))
	}
	w.a.Quiet(func() {
		write(w.a, "01kcn40wg00005", "status", "in_progress")
		write(w.a, "01kcn40wg00007", "status", "done")
	})
	w.a.Quiet(func() { compact(w.a, false) })
	*w.clock = w.clock.Add(31 * day)
	w.a.Quiet(func() {
		if rep := compact(w.a, false); rep.Deleted != 2 {
			t.Errorf("%+v", rep)
		}
	})
	w.b.Quiet(func() { write(w.b, "01kcn40wg00006", "status", "todo"); write(w.b, "01kcn40wg00001", "title", "late") })
	w.a.Quiet(nil)
	got := state(w.a)
	if got[0][0][1] != "late" || got[0][0][2] != "done" {
		t.Errorf("%v", got)
	}
	w.same(t, got)
}

// TestClaimsSurvive: who owns a ticket stays the same when only snapshots hold the claims.
func TestClaimsSurvive(t *testing.T) {
	w := start(t)
	a, b := w.a, w.b
	var first, taken, rival, back string
	a.Quiet(func() { first = claim(a, "ana", "s1", false) })
	b.Quiet(nil)
	*w.clock = w.clock.Add(2 * day)
	// ben takes the stale claim over first, but he is offline, and cleo pushes hers.
	b.Command(true, func() { rival = claim(b, "ben", "s2", true) })
	a.Quiet(func() { taken = claim(a, "cleo", "s3", true) })
	a.Quiet(func() { compact(a, false) })
	*w.clock = w.clock.Add(31 * day)
	a.Quiet(func() {
		if rep := compact(a, false); rep.Deleted != 2 {
			t.Errorf("%+v", rep)
		}
	})
	if len(files(a, events)) != 0 {
		t.Error("events are left")
	}
	Contains(t, b.Command(false, nil), "ticket T1 (Title T1) belongs to cleo (session s3), whose claim was pushed first; your claim is released")
	a.Quiet(nil)
	for _, m := range []*Machine{a, b} {
		m.M.Use()
		open, err := as(m, "x", "").OpenClaims(t.Context())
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
	a.Quiet(func() { set(a, "ana", "T2", "done") })
	b.Quiet(func() {
		query(b, "ana", "UPDATE tickets SET status = 'todo' WHERE id = 'T2'")
		query(b, "x", "SELECT 1")
	})
	b.Quiet(func() {
		p := as(b, "ana", "s1")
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
	w := start(t)
	a, b := w.a, w.b
	var first string
	a.Quiet(func() { first = claim(a, "ana", "s-ana", false) })
	b.Quiet(nil)
	*w.clock = w.clock.Add(2 * day)
	b.Command(true, func() { claim(b, "ben", "s2", true) })
	*w.clock = w.clock.Add(time.Hour)
	a.Quiet(func() { set(a, "ana", "T2", "done") })
	a.Quiet(func() { set(a, "cleo", "T2", "todo") }) // the event of ana does not count any more for T2
	a.Quiet(func() { compact(a, false) })
	*w.clock = w.clock.Add(31 * day)
	a.Quiet(func() { compact(a, false) })
	if len(files(a, events)) != 0 {
		t.Error("events are left")
	}
	Contains(t, b.Command(false, nil), "ticket T1 (Title T1) stays with ana (session s-ana), who came back before your claim was pushed")
	a.Quiet(nil)
	if c := claimed(a, first); c.Released || c.By != nil {
		t.Errorf("%+v", c)
	}
}

// folded makes a plan with two events that a pushed snapshot folded.
func folded(t *testing.T) (w team, old, new string) {
	t.Helper()
	w = start(t)
	w.a.Quiet(func() { set(w.a, "ana", "T1", "in_progress"); set(w.a, "ana", "T1", "done") })
	w.a.Quiet(func() { compact(w.a, false) })
	w.b.Quiet(nil)
	names := files(w.a, events)
	if len(names) != 2 {
		t.Fatal(names)
	}
	return w, events + filepath.Base(names[0]), events + filepath.Base(names[1])
}

func remove(m *Machine, names ...string) {
	m.Helper()
	for _, name := range names {
		if err := os.Remove(m.Path(name)); err != nil {
			m.Fatal(err)
		}
	}
}

// TestOnlyFoldedEventsGo: the sync shares the deletion of an event only when a snapshot folded that very content.
func TestOnlyFoldedEventsGo(t *testing.T) {
	t.Run("not folded", func(t *testing.T) {
		w, _, last := folded(t)
		w.a.Quiet(func() { set(w.a, "ana", "T1", "todo") })
		want := state(w.a)
		names := files(w.a, events)
		remove(w.a, events+filepath.Base(names[2]), last)
		Contains(t, w.a.Command(false, nil), filepath.Base(names[2])+" "+BroughtBack)
		if len(files(w.a, events)) != 2 {
			t.Error(files(w.a, events))
		}
		w.same(t, want)
	})
	t.Run("another content", func(t *testing.T) {
		w, _, last := folded(t)
		w.a.Quiet(func() { w.a.Write(last, strings.Replace(w.a.Read(last), "done", "todo", 1)) })
		want := state(w.a)
		if want[0][0][2] != "todo" {
			t.Fatal(want)
		}
		remove(w.a, last)
		Contains(t, w.a.Command(false, nil), last+" "+BroughtBack)
		w.same(t, want)
		*w.clock = w.clock.Add(31 * day)
		w.a.Quiet(func() { // and a compaction folds it again before it can go
			if rep := compact(w.a, false); rep.Deleted != 1 || rep.Folded != 1 {
				t.Errorf("%+v", rep)
			}
		})
		w.same(t, want)
		*w.clock = w.clock.Add(31 * day)
		w.a.Quiet(func() {
			if rep := compact(w.a, false); rep.Deleted != 1 {
				t.Errorf("%+v", rep)
			}
		})
		w.same(t, want)
	})
	t.Run("the snapshot is deleted here", func(t *testing.T) {
		w, _, _ := folded(t)
		want := state(w.a)
		remove(w.a, snapshots+filepath.Base(files(w.a, snapshots)[0]))
		Contains(t, w.a.Command(false, nil), BroughtBack)
		w.same(t, want)
	})
	t.Run("the snapshot is deleted for everyone meanwhile", func(t *testing.T) {
		w, _, last := folded(t)
		want := state(w.a)
		*w.clock = w.clock.Add(31 * day)
		if said := w.a.Command(true, func() { compact(w.a, false) }); said != "" {
			t.Error(said)
		}
		if w.a.Read(last) != "" {
			t.Fatal("the event is there")
		}
		DeleteForEveryone(w.r, snapshots+filepath.Base(files(w.a, snapshots)[0]))
		Contains(t, w.a.Command(false, nil), BroughtBack)
		w.same(t, want)
	})
}

// TestCompactIsCutOff: a compaction that is killed after any of its steps, or whose sync is, loses nothing.
func TestCompactIsCutOff(t *testing.T) {
	t.Run("between two deletions", func(t *testing.T) {
		w, first, _ := folded(t)
		want := state(w.a)
		remove(w.a, first)
		w.same(t, want)
		*w.clock = w.clock.Add(31 * day)
		w.b.Quiet(func() {
			if rep := compact(w.b, false); rep.Deleted != 1 {
				t.Errorf("%+v", rep)
			}
		})
		w.same(t, want)
	})
	for _, point := range []string{"committed", "next", "removed", "branch"} {
		t.Run(point, func(t *testing.T) {
			w, _, _ := folded(t)
			want := state(w.a)
			*w.clock = w.clock.Add(31 * day)
			if point != "committed" {
				// The files change only when the other machine takes the deletion in.
				w.a.Quiet(func() { compact(w.a, false) })
				w.b.Killed(point)
			} else {
				w.a.M.Use()
				compact(w.a, false)
				w.a.Killed(point)
			}
			w.same(t, want)
			if len(files(w.a, events))+len(files(w.b, events)) != 0 {
				t.Error("the events came back")
			}
		})
	}
}

// TestCompactLeaves: what a compaction does not take.
func TestCompactLeaves(t *testing.T) {
	w := start(t)
	a := w.a
	token := "ghp_" + strings.Repeat("a1", 20)
	Upstream(w.r, func(git func(args ...string)) { // as a team that had it before the scan
		w.r.A.Write(events+"01kcn40wg00001.json", fmt.Sprintf(`{"table": "tickets", "key": {"id": "T1"}, "field": "title", "value": %q, "time": "2026-12-01T10:00:00.000Z"}`+"\n", token))
		w.r.A.Write(events+"01kcn40wg00002.json", fmt.Sprintf(`{"table": "tickets", "key": {"id": "T1"}, "field": "status", "value": "done", "time": %q}`+"\n", w.clock.Add(48*time.Hour).UTC().Format(time.RFC3339)))
		w.r.A.Write(events+"01kcn40wg00003.json", `{"table": "tickets", "key": {"id": "T2"}, "field": "status", "value": "done", "time": "2026-12-01T10:00:00.000Z"}`+"\n")
		git("add", "-A")
		git("commit", "-q", "-m", "by hand")
	})
	a.Quiet(func() {
		if rep := compact(a, false); rep.Folded != 1 || rep.Left != 2 {
			t.Errorf("%+v", rep)
		}
	})
	if text := a.Read(snapshots + filepath.Base(files(a, snapshots)[0])); strings.Contains(text, token) {
		t.Error("the secret is in the snapshot")
	}
	// A plan with a damaged event is not touched.
	a.Write(events+"01kcn40wg00004.json", "{}\n")
	a.M.Use()
	if _, err := as(a, "x", "").Compact(t.Context(), false); err == nil || !strings.Contains(err.Error(), "01kcn40wg00004") {
		t.Errorf("err = %v", err)
	}
	remove(a, events+"01kcn40wg00004.json")
	// Nor is one whose claims are not settled.
	at := w.clock.UTC().Format(time.RFC3339)
	for _, id := range []string{"01kcn40wg00005", "01kcn40wg00006"} {
		a.Write(events+id+".json", fmt.Sprintf(`{"table": "claims", "key": {"claim_id": %q, "ticket_id": "T1"}, "field": "*", "value": {}, "time": %q, "actor": "ana"}`+"\n", id, at))
	}
	if _, err := as(a, "x", "").Compact(t.Context(), false); err == nil || !strings.Contains(err.Error(), "more than one open claim") {
		t.Errorf("err = %v", err)
	}
}

// TestCompactDuringPlanning: a session that never pushes can compact, and the deletion waits until the snapshot is
// pushed, however old it is.
func TestCompactDuringPlanning(t *testing.T) {
	w := start(t)
	w.a.Quiet(func() { set(w.a, "ana", "T1", "in_progress"); set(w.a, "ana", "T1", "done") })
	want := state(w.a)
	for range 2 {
		if said := w.a.Command(true, func() {
			if rep := compact(w.a, false); rep.Deleted != 0 {
				t.Errorf("%+v", rep)
			}
		}); said != "" {
			t.Error(said)
		}
		*w.clock = w.clock.Add(31 * day)
	}
	w.same(t, want)
	w.b.Quiet(func() {
		if rep := compact(w.b, false); rep.Deleted != 2 {
			t.Errorf("%+v", rep)
		}
	})
	w.same(t, want)
}

// TestSnapshotIsCommittedAlone: agi was killed after it wrote the snapshot.
func TestSnapshotIsCommittedAlone(t *testing.T) {
	w := start(t)
	w.a.Quiet(func() { set(w.a, "ana", "T1", "done") })
	want := state(w.a)
	w.a.M.Use()
	compact(w.a, false)
	planrepo.SetAt(t, func(string, string) error { return errors.New("killed") })
	_ = w.a.C.NewSync(false, TestLimit).After(t.Context())
	planrepo.SetAt(t, func(string, string) error { return nil })
	w.same(t, want)
	if len(files(w.b, snapshots)) != 1 {
		t.Error("the snapshot did not arrive")
	}
}
