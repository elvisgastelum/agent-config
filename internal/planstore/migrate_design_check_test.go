package planstore

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/items/design"
)

// ACG-76: a plan.sqlite whose design_requirements CHECK predates not_in_design is rebuilt by the
// public Query path with its rows and trace kept, and then takes both origin values.
func TestQuerySQLiteRebuildsOldOriginCheck(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "plan.sqlite")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := Apply(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	seedPlan(t, db)
	seedFigma(t, db)
	// Put the design tables back as an older agi wrote them: the CHECK lists only not_in_figma.
	for _, kind := range []string{"view", "table"} {
		rows, err := db.Query("SELECT name FROM sqlite_master WHERE type = ? AND name LIKE 'design\\_%' ESCAPE '\\'", kind)
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				t.Fatal(err)
			}
			names = append(names, n)
		}
		rows.Close()
		if kind == "table" {
			tables := design.Tables()
			names = names[:0]
			for i := len(tables) - 1; i >= 0; i-- {
				names = append(names, tables[i].Name)
			}
		}
		for _, n := range names {
			mustExec(t, db, "DROP "+strings.ToUpper(kind)+" IF EXISTS "+n)
		}
	}
	old := strings.Replace(design.Schema(), "CHECK (origin IN ('figma', 'not_in_design', 'not_in_figma'))", "CHECK (origin IN ('figma', 'not_in_figma'))", 1)
	if old == design.Schema() {
		t.Fatal("the old CHECK was not substituted")
	}
	mustExec(t, db, old)
	mustExec(t, db, "INSERT INTO design_designs (id, url, file_key, node_id, scope_kind, name) VALUES ('D1', 'u', 'k', '1:2', 'page', 'n')")
	mustExec(t, db, "INSERT INTO design_elements (id, design_id, node_id, kind, label) VALUES ('E:1', 'D1', '1:3', 'screen', 'Home')")
	mustExec(t, db, "INSERT INTO design_requirements VALUES ('R1', 'T1', 'Show', 'figma', NULL, NULL), ('R2', 'T1', 'Audit', 'not_in_figma', 'user', 56)")
	mustExec(t, db, "INSERT INTO design_trace VALUES ('R1', 'E:1')")
	if err := exec(t, db, "INSERT INTO design_requirements VALUES ('RX', 'T1', 'x', 'not_in_design', 'user', 56)"); err == nil {
		t.Fatal("the old store already accepts not_in_design")
	}
	db.Close()

	p := Plan{ID: "12-2026/sqlite", Format: FormatSQLite, DB: path}
	res := mustQuery(t, p, "SELECT count(*) FROM design_requirements")
	if res.Rows[0][0] != int64(2) {
		t.Errorf("design_requirements rows = %v, want 2", res.Rows[0][0])
	}
	res = mustQuery(t, p, "SELECT count(*) FROM design_trace WHERE requirement_id = 'R1' AND element_id = 'E:1'")
	if res.Rows[0][0] != int64(1) {
		t.Errorf("design_trace rows for R1 = %v, want 1", res.Rows[0][0])
	}
	mustQuery(t, p, "INSERT INTO design_requirements (id, ticket_id, statement, origin, decided_by, decision_id) VALUES ('R3', 'T1', 'New', 'not_in_design', 'user', 56)")
	mustQuery(t, p, "INSERT INTO design_requirements (id, ticket_id, statement, origin, decided_by, decision_id) VALUES ('R4', 'T1', 'Alias', 'not_in_figma', 'user', 56)")
	res = mustQuery(t, p, "SELECT count(*) FROM design_requirements WHERE (id, origin) IN (VALUES ('R2', 'not_in_figma'), ('R3', 'not_in_design'), ('R4', 'not_in_figma'))")
	if res.Rows[0][0] != int64(3) {
		t.Errorf("origin rows after the rebuild = %v, want 3", res.Rows[0][0])
	}
}
