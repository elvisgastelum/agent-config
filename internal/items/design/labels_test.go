package design_test

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/items/design"
)

// ACG-76: the labels are tool-neutral; the Figma names stay accepted as aliases.
func TestNeutralLabels(t *testing.T) {
	if design.GateLine != "Design gate:" {
		t.Errorf("GateLine = %q, want %q", design.GateLine, "Design gate:")
	}
	if design.LegacyGateLine != "Figma gate:" {
		t.Errorf("LegacyGateLine = %q, want %q", design.LegacyGateLine, "Figma gate:")
	}
	if design.OriginNotInDesign != "not_in_design" || design.LegacyOriginNotInDesign != "not_in_figma" {
		t.Errorf("origins = %q, %q", design.OriginNotInDesign, design.LegacyOriginNotInDesign)
	}
	s := design.Settings(config.Settings{})
	skill := design.SkillMarkdown(s)
	contains(t, "skill", skill,
		"`design=required`", "`figma=required`",
		"`origin = 'not_in_design'`", "`not_in_figma`",
		"`Design: <node links>`", "`Figma:`",
		"\nDesign gate: passed", "`Figma gate:`")
	notContains(t, "skill", skill, design.OriginCheck, "\nFigma gate: passed", "the label stays `Figma:`", "`origin = 'not_in_figma'`")
	if !strings.Contains(design.BriefDesignTemplate, "\nDesign gate: passed") {
		t.Error("brief template does not write Design gate:")
	}

	cont := design.ContinueSection(s)
	contains(t, "continue section", cont, "`Design:`", "`Figma:`")

	plan := design.PlanningSection(s)
	contains(t, "planning section", plan, "the line `Design: with "+design.PlanningStoreQuery+" \"<SQL>\", record each story's track", "origin 'not_in_design'")
	notContains(t, "planning section", plan, "`Figma: record", "`Figma: with", "or origin 'not_in_figma'")
}

// agi migrates a store by itself, so no text tells an agent to do it by hand.
func TestNoManualMigration(t *testing.T) {
	s := design.Settings(config.Settings{})
	skill := design.SkillMarkdown(s)
	contains(t, "skill", skill, "never migrate a store by hand")
	for name, text := range map[string]string{
		"skill":    skill,
		"planning": design.PlanningSection(s),
		"brief":    design.BriefSection(s),
		"continue": design.ContinueSection(s),
	} {
		notContains(t, name, text, "sqlite3", "VACUUM", "BEGIN IMMEDIATE", "DROP TABLE")
	}
}

// ACG-76: a new store accepts both origins and the coverage view treats them the same.
func TestStoreAcceptsBothOrigins(t *testing.T) {
	db := openDB(t, filepath.Join(t.TempDir(), "plan.sqlite"))
	mustExec(t, db, planTables)
	mustExec(t, db, design.Schema())
	mustExec(t, db, `INSERT INTO design_requirements VALUES
  ('R1', 'T1', 'Audit export', 'not_in_design', 'user', 1),
  ('R2', 'T1', 'Audit import', 'not_in_figma', 'user', 1),
  ('R3', 'T1', 'Show copy', 'figma', NULL, NULL);`)
	// Undecided rows are still refused under either name.
	for _, origin := range []string{"not_in_design", "not_in_figma"} {
		if _, err := db.Exec(`INSERT INTO design_requirements VALUES ('X', 'T1', 's', ?, NULL, NULL)`, origin); err == nil {
			t.Errorf("origin %s without decided_by was accepted", origin)
		}
	}
	if _, err := db.Exec(`INSERT INTO design_requirements VALUES ('X', 'T1', 's', 'not_in_tool', 'user', NULL)`); err == nil {
		t.Error("an unknown origin was accepted")
	}
	rows := coverageItems(t, db, "untraced_requirement")
	if len(rows) != 1 || rows[0] != "R3" {
		t.Errorf("untraced requirements = %v, want [R3]", rows)
	}
	if n := originCheck(t, db); n == 0 {
		t.Error("OriginCheck returns 0 on a new store")
	}
}

// ACG-76: a store made before the rename keeps working: it holds not_in_figma, OriginCheck
// detects it, and the figma_ migration moves it to a schema that takes both.
func TestOldStoreOrigins(t *testing.T) {
	db := openDB(t, filepath.Join(t.TempDir(), "plan.sqlite"))
	mustExec(t, db, planTables)
	old := strings.Replace(design.Schema(), "CHECK (origin IN ('figma', 'not_in_design', 'not_in_figma'))", "CHECK (origin IN ('figma', 'not_in_figma'))", 1)
	if old == design.Schema() {
		t.Fatal("schema has no origin CHECK to downgrade")
	}
	mustExec(t, db, old)
	if n := originCheck(t, db); n != 0 {
		t.Errorf("OriginCheck = %d on an old store, want 0", n)
	}
	mustExec(t, db, `INSERT INTO design_requirements VALUES ('R1', 'T1', 'Audit', 'not_in_figma', 'user', 1);`)

	legacy := openDB(t, filepath.Join(t.TempDir(), "legacy.sqlite"))
	mustExec(t, legacy, planTables)
	mustExec(t, legacy, readFixture(t))
	mustExec(t, legacy, legacyRows)
	mustExec(t, legacy, "BEGIN IMMEDIATE;\n"+design.MigrationBody()+"\nCOMMIT;")
	if n := originCheck(t, legacy); n == 0 {
		t.Error("OriginCheck returns 0 after the figma_ migration")
	}
	mustExec(t, legacy, `INSERT INTO design_requirements VALUES ('R9', 'T1', 'New', 'not_in_design', 'user', 1);`)
}

func originCheck(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow(design.OriginCheck).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func coverageItems(t *testing.T, db *sql.DB, problem string) []string {
	t.Helper()
	rows, err := db.Query(`SELECT item FROM `+design.CoverageView+` WHERE problem = ? ORDER BY item`, problem)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

// oldOriginStore is a store whose design tables predate ACG-76: its design_requirements CHECK
// accepts only not_in_figma. It holds a requirement of each origin and their trace.
func oldOriginStore(t *testing.T, path string) *sql.DB {
	t.Helper()
	db := openDB(t, path)
	mustExec(t, db, planTables)
	old := strings.Replace(design.Schema(), "CHECK (origin IN ('figma', 'not_in_design', 'not_in_figma'))", "CHECK (origin IN ('figma', 'not_in_figma'))", 1)
	mustExec(t, db, old)
	mustExec(t, db, `INSERT INTO design_designs (id, url, file_key, node_id, scope_kind, name) VALUES ('D1', 'u', 'k', '1:2', 'frame', 'Invoices');
INSERT INTO design_elements (id, design_id, node_id, kind, label) VALUES ('E1', 'D1', '1:3', 'screen', 'List');
INSERT INTO design_requirements VALUES ('R1', 'T1', 'Show list', 'figma', NULL, NULL), ('R2', 'T1', 'Audit', 'not_in_figma', 'user', 1);
INSERT INTO design_trace VALUES ('R1', 'E1');`)
	return db
}

func checkRebuilt(t *testing.T, db *sql.DB) {
	t.Helper()
	if n := originCheck(t, db); n == 0 {
		t.Fatal("design_requirements still rejects not_in_design")
	}
	var reqs, trace int
	if err := db.QueryRow(`SELECT count(*) FROM design_requirements WHERE (id, origin) IN (VALUES ('R1', 'figma'), ('R2', 'not_in_figma'))`).Scan(&reqs); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM design_trace WHERE requirement_id = 'R1' AND element_id = 'E1'`).Scan(&trace); err != nil {
		t.Fatal(err)
	}
	if reqs != 2 || trace != 1 {
		t.Errorf("after the rebuild: %d requirements, %d trace rows; want 2 and 1", reqs, trace)
	}
	mustExec(t, db, `INSERT INTO design_requirements VALUES ('R3', 'T1', 'New', 'not_in_design', 'user', 1);`)
	// The cascade from tickets still reaches the requirements and their trace.
	mustExec(t, db, `DELETE FROM tickets WHERE id = 'T1';`)
	if err := db.QueryRow(`SELECT (SELECT count(*) FROM design_requirements) + (SELECT count(*) FROM design_trace)`).Scan(&reqs); err != nil || reqs != 0 {
		t.Errorf("cascade left %d rows (%v)", reqs, err)
	}
	var tmp int
	if err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name LIKE '%acg76%'`).Scan(&tmp); err != nil || tmp != 0 {
		t.Errorf("%d leftover rebuild tables (%v)", tmp, err)
	}
}

// ACG-76: agi rebuilds an old design_requirements so a JSON plan's records holding
// not_in_design load into every checkout's cache.
func TestMigrateRebuildsOldOrigins(t *testing.T) {
	path := filepath.Join(t.TempDir(), "plan.sqlite")
	db := oldOriginStore(t, path)
	backup, err := design.Migrate(t.Context(), db, path)
	if err != nil {
		t.Fatal(err)
	}
	if backup == "" {
		t.Error("no backup for the rebuild")
	}
	checkRebuilt(t, db)
	if backup, err := design.Migrate(t.Context(), db, path); err != nil || backup != "" {
		t.Errorf("second Migrate = %q, %v; want nothing to do", backup, err)
	}
}

func TestMigrateTxRebuildsOldOrigins(t *testing.T) {
	db := oldOriginStore(t, filepath.Join(t.TempDir(), "plan.sqlite"))
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	did, err := design.MigrateTx(t.Context(), tx)
	if err != nil || !did {
		t.Fatalf("MigrateTx = %v, %v", did, err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	checkRebuilt(t, db)
}
