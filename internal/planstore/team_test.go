package planstore_test

import (
	"testing"
	"time"

	. "github.com/elvisgastelum/agent-config/internal/planrepotest"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// teamOf reads the only plan of the plan repo of m.
func teamOf(m *Machine) planstore.TeamPlan {
	m.Helper()
	m.M.Use()
	plans, err := planstore.Store{Repo: m.C}.Team(m.Context(), nil)
	if err != nil || len(plans) != 1 || plans[0].Err != nil {
		m.Fatalf("%+v, %v", plans, err)
	}
	return plans[0]
}

func TestSetTicketSprint(t *testing.T) {
	w := Start(t)
	a := w.A
	set := func(sprint string, want int64, tickets ...string) {
		t.Helper()
		a.M.Use()
		n, err := planstore.SetTicketSprint(a.Context(), As(a, "ana", "s-ana"), tickets, sprint)
		if err != nil || n != want {
			t.Errorf("%q %q: %d, %v; want %d", sprint, tickets, n, err, want)
		}
	}
	a.Quiet(func() {
		set("sprint-2026-01", 2, "T1", "T2")
		set("sprint-2026-01", 0, "T1")
		set("sprint-2026-02", 1, "T1")
		// An id is a text, never a part of the statement.
		set("sprint-2026-03", 0, "x') OR ('1'='1")
		set("", 1, "T2")
		set("", 0, "T2")
	})
	if got := teamOf(a).Tickets; got["T1"].Sprint != "sprint-2026-02" || got["T2"].Sprint != "" {
		t.Errorf("tickets = %+v", got)
	}
	rows := Query(a, "x", "SELECT id FROM tickets WHERE sprint IS NULL").Rows
	if len(rows) != 1 || rows[0][0] != "T2" {
		t.Errorf("rows without a sprint = %v", rows)
	}
}

func TestTeamPointsAndStatusAt(t *testing.T) {
	w := Start(t)
	a := w.A
	a.Quiet(func() { Query(a, "ana", "UPDATE tickets SET points = 8 WHERE id = 'T2'") })
	got := teamOf(a).Tickets
	// T1 has no points, so the number in its size counts.
	if got["T1"].Points != 1 || got["T2"].Points != 8 || !got["T1"].StatusAt.IsZero() {
		t.Errorf("tickets = %+v", got)
	}

	a.Quiet(func() { Set(a, "ana", "T1", "in_progress") })
	*w.Clock = w.Clock.Add(time.Hour)
	a.Quiet(func() { Set(a, "ana", "T1", "done") })
	done := w.Clock.UTC().Truncate(time.Millisecond)
	check := func(when string) {
		t.Helper()
		if at := teamOf(a).Tickets["T1"].StatusAt; !at.Equal(done) {
			t.Errorf("%s: StatusAt = %v, want %v", when, at, done)
		}
	}
	check("with the events")
	a.Quiet(func() { Compact(a, false) })
	*w.Clock = w.Clock.Add(31 * Day)
	a.Quiet(func() { Compact(a, false) })
	if names := Files(a, Events); len(names) != 0 {
		t.Fatalf("events are left: %v", names)
	}
	check("after a compaction")
}
