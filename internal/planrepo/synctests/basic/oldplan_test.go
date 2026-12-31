package basic_test

import (
	"strings"
	"testing"

	. "github.com/elvisgastelum/agent-config/internal/planrepotest"
)

// TestSyncLeavesAnOldPlanAsItIs: a plan of an agi before 0.38.0 that two machines read, change and sync keeps its files,
// and a new record has none of the fields of a plan with readable ids.
func TestSyncLeavesAnOldPlanAsItIs(t *testing.T) {
	w := Start(t)
	files := []string{"plan.json", "tickets/T1.json", "tickets/T2.json"}
	before := map[string]string{}
	for _, name := range files {
		before[name] = w.A.Read(Plan + name)
	}
	for _, m := range []*Machine{w.B, w.A, w.B} {
		m.Quiet(func() {
			Query(m, "ben", "SELECT t.id, t.created_at FROM tickets t ORDER BY t.created_at, t.id")
			Query(m, "ben", "UPDATE tickets SET title = title || '.', status = 'in_progress' WHERE id = 'T1'")
			Query(m, "ben", "INSERT INTO decisions (topic, question, answer, decided_by, scope) VALUES ('t', 'q', 'a', 'user', 'ticket:T1')")
		})
	}
	w.A.Quiet(nil)
	for _, m := range []*Machine{w.A, w.B} {
		for _, name := range files {
			if got := m.Read(Plan + name); got != before[name] {
				t.Errorf("%s: %s is now %s, want %s", m.M.Name, name, got, before[name])
			}
		}
		if rows := Query(m, "ben", "SELECT title, (SELECT count(*) FROM decisions) FROM tickets WHERE id = 'T1'").Rows; rows[0][0] != "Title T1..." || rows[0][1] != int64(3) {
			t.Errorf("%s: %v", m.M.Name, rows)
		}
	}
	for _, name := range strings.Fields(w.A.Git("ls-files", Plan+"decisions")) {
		if text := w.A.Read(name); strings.Contains(text, "created_at") || strings.Contains(text, `"id": "`) {
			t.Errorf("%s is %s", name, text)
		}
	}
}
