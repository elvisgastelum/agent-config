// Package team is the two machines of the tests that compact a plan.
package team

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	. "github.com/elvisgastelum/agent-config/internal/planrepotest"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

const (
	Events    = Plan + "progress/events/"
	Snapshots = Plan + "progress/snapshots/"
	Day       = 24 * time.Hour
)

// Team is two machines with a plan that agi can read, and a clock that the test moves.
type Team struct {
	R     *Repo
	A, B  *Machine
	Clock *time.Time
}

func Start(t *testing.T) Team {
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
	return Team{r, a, b, &now}
}

// As is the plan on the machine for the person who in a session, with an engine that nobody used before.
func As(m *Machine, who, session string) planstore.Plan {
	return planstore.Plan{ID: "12-2026/shop", Format: planstore.FormatText, Dir: filepath.Join(m.C.Plans, "12-2026", "shop"),
		DB: filepath.Join(m.TempDir(), "plan.sqlite"), Repo: m.C, FieldEvents: true, Origin: planstore.Origin{Actor: who, Session: session}}
}

func Query(m *Machine, who, sql string) planstore.Result {
	m.Helper()
	m.M.Use()
	res, err := planstore.Query(m.Context(), As(m, who, "s-"+who), sql, planstore.Options{})
	if err != nil {
		m.Fatalf("%s: %s: %v", m.M.Name, sql, err)
	}
	return res
}

func Set(m *Machine, who, ticket, status string) {
	m.Helper()
	Query(m, who, fmt.Sprintf("UPDATE tickets SET status = '%s' WHERE id = '%s'", status, ticket))
}

// State is what the machine reads from the files alone.
func State(m *Machine) [][][]any {
	m.Helper()
	return [][][]any{Query(m, "x", "SELECT id, title, status, pr_url FROM tickets ORDER BY id").Rows,
		Query(m, "x", "SELECT * FROM ticket_sessions ORDER BY 1, 2").Rows}
}

func Compact(m *Machine, dry bool) planstore.CompactReport {
	m.Helper()
	m.M.Use()
	rep, err := As(m, "x", "").Compact(m.Context(), dry)
	if err != nil {
		m.Fatal(err)
	}
	return rep
}

func Files(m *Machine, dir string) []string {
	m.Helper()
	names, err := filepath.Glob(filepath.Join(m.Path(dir), "*.json"))
	if err != nil {
		m.Fatal(err)
	}
	return names
}

// Same syncs both machines and checks that they read want.
func (w Team) Same(t *testing.T, want [][][]any) {
	t.Helper()
	for _, m := range []*Machine{w.A, w.B, w.A} {
		m.Quiet(nil)
	}
	for _, m := range []*Machine{w.A, w.B} {
		if got := State(m); !reflect.DeepEqual(got, want) {
			t.Errorf("%s reads\n%v, want\n%v", m.M.Name, got, want)
		}
		m.Clean()
	}
}

// Folded makes a plan with two events that a pushed snapshot folded.
func Folded(t *testing.T) (w Team, old, new string) {
	t.Helper()
	w = Start(t)
	w.A.Quiet(func() { Set(w.A, "ana", "T1", "in_progress"); Set(w.A, "ana", "T1", "done") })
	w.A.Quiet(func() { Compact(w.A, false) })
	w.B.Quiet(nil)
	names := Files(w.A, Events)
	if len(names) != 2 {
		t.Fatal(names)
	}
	return w, Events + filepath.Base(names[0]), Events + filepath.Base(names[1])
}

func Remove(m *Machine, names ...string) {
	m.Helper()
	for _, name := range names {
		if err := os.Remove(m.Path(name)); err != nil {
			m.Fatal(err)
		}
	}
}
