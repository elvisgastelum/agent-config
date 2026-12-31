package planstore

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func TestExportPlan(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	info := testInfo(t, true)
	p := importedPlan(t, info, "alpha")
	out := filepath.Join(p.Dir, ExportFile)

	rep, err := ExportPlan(ctx, p, "")
	if err != nil {
		t.Fatal(err)
	}
	if rep.Path != out || rep.Records != 8 || rep.Events != 7 {
		t.Errorf("report = %+v", rep)
	}
	if ok, err := IsExport(out); err != nil || !ok {
		t.Errorf("IsExport = %v, %v", ok, err)
	}
	if ok, err := IsCache(out); err != nil || ok {
		t.Errorf("IsCache = %v, %v", ok, err)
	}
	plans, err := ListPlans(info)
	if err != nil {
		t.Fatal(err)
	}
	if len(plans) != 1 || plans[0].ID != p.ID {
		t.Errorf("plans = %+v, want only %s", plans, p.ID)
	}
	db, err := Open(out)
	if err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, "SELECT count(*) FROM tickets"); n != 2 {
		t.Errorf("tickets = %d", n)
	}
	if n := count(t, db, "SELECT count(*) FROM tickets WHERE id = 'T1' AND status = 'done'"); n != 1 {
		t.Error("T1 is not done in the export")
	}
	if n := count(t, db, "SELECT count(*) FROM ticket_sessions WHERE session_id = 's1'"); n != 1 {
		t.Error("session s1 missing from the export")
	}
	if w := waves(t, db); len(w) != 0 {
		t.Errorf("waves = %v, want none while every ticket is done", w)
	}
	db.Close()

	v, err := LoadView(ctx, info, p)
	if err != nil {
		t.Fatal(err)
	}
	if v.Export != ExportCurrent || v.ExportedAt.IsZero() {
		t.Errorf("Export = %v at %v", v.Export, v.ExportedAt)
	}

	// A new event outdates it; exporting again replaces it.
	old := fileBytes(t, out)
	if err := SetTicketStatus(ctx, p, "T1", "in_progress"); err != nil {
		t.Fatal(err)
	}
	if v, err = LoadView(ctx, info, p); err != nil {
		t.Fatal(err)
	} else if v.Export != ExportOutdated {
		t.Errorf("Export after an event = %v, want ExportOutdated", v.Export)
	}
	if _, err := ExportPlan(ctx, p, ""); err != nil {
		t.Fatal(err)
	}
	if v, err = LoadView(ctx, info, p); err != nil {
		t.Fatal(err)
	} else if v.Export != ExportCurrent {
		t.Errorf("Export after re-export = %v, want ExportCurrent", v.Export)
	}
	if bytes.Equal(old, fileBytes(t, out)) {
		t.Error("the export was not replaced")
	}
	db, err = Open(out)
	if err != nil {
		t.Fatal(err)
	}
	if n := count(t, db, "SELECT count(*) FROM tickets WHERE id = 'T1' AND status = 'in_progress'"); n != 1 {
		t.Error("the new export lacks the new status")
	}
	if w := waves(t, db); len(w) != 1 || w[0] != (wave{"T1", 1}) {
		t.Errorf("waves = %v, want T1 in wave 1", w)
	}
	db.Close()
	noTempFiles(t, p.Dir)

	// --out elsewhere.
	other := filepath.Join(t.TempDir(), "deep", "mine.sqlite")
	if rep, err = ExportPlan(ctx, p, other); err != nil {
		t.Fatal(err)
	}
	if rep.Path != other {
		t.Errorf("Path = %s", rep.Path)
	}
	if ok, err := IsExport(other); err != nil || !ok {
		t.Errorf("IsExport(other) = %v, %v", ok, err)
	}
	noTempFiles(t, filepath.Dir(other))
}

func TestExportPlanRefusals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	info := testInfo(t, true)
	p := importedPlan(t, info, "alpha")
	legacy := legacyPlan(t, info.MainCheckout, "beta")

	if _, err := ExportPlan(ctx, legacy, ""); err == nil {
		t.Error("a SQLite plan was exported")
	}
	if _, err := os.Stat(filepath.Join(legacy.Dir, ExportFile)); err == nil {
		t.Error("an export was written for a SQLite plan")
	}
	engine := hashFile(t, p.DB)
	if _, err := ExportPlan(ctx, p, p.DB); err == nil {
		t.Error("the engine path was accepted as out")
	}
	if hashFile(t, p.DB) != engine {
		t.Error("the engine changed")
	}
	elsewhere := filepath.Join(t.TempDir(), "plan.sqlite")
	if _, err := ExportPlan(ctx, p, elsewhere); err == nil {
		t.Error("a plan.sqlite name was accepted as out")
	}
	if _, err := os.Stat(elsewhere); err == nil {
		t.Error("plan.sqlite was written")
	}
	file := filepath.Join(t.TempDir(), "notes.sqlite")
	writeFile(t, file, "not an export\n")
	before := fileBytes(t, file)
	if _, err := ExportPlan(ctx, p, file); err == nil {
		t.Error("an existing non-export file was replaced")
	}
	sameBytes(t, file, before)
	noTempFiles(t, p.Dir)
	noTempFiles(t, filepath.Dir(file))
}

func TestExportTempIsNotAQueryLeftover(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	info := testInfo(t, true)
	p := importedPlan(t, info, "alpha")
	planted := filepath.Join(p.Dir, ".export.sqlite.agi-export-123")
	writeFile(t, planted, "an export being written\n")

	mustQuery(t, p, "UPDATE tickets SET title = 'x' WHERE id = 'T1'")
	if _, err := os.Stat(planted); err != nil {
		t.Fatalf("agi run query removed the export temp file: %v", err)
	}
	if _, err := ExportPlan(ctx, p, ""); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(p.Dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), ".agi-export-") && filepath.Join(p.Dir, e.Name()) != planted {
			t.Errorf("ExportPlan left %s behind", e.Name())
		}
	}
}

// tableRows renders every row of table with its columns sorted by name and the rows ordered by
// the table's key, so two stores compare equal whatever their column order. A table the store does
// not hold counts as zero rows.
func tableRows(t *testing.T, db *sql.DB, table string) string {
	t.Helper()
	if n := count(t, db, "SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = '"+table+"'"); n == 0 {
		return ""
	}
	rows, err := db.Query("PRAGMA table_info(" + table + ")")
	if err != nil {
		t.Fatal(err)
	}
	var cols []string
	for rows.Next() {
		var cid, notnull, pk int
		var name, typ string
		var dflt any
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			t.Fatal(err)
		}
		cols = append(cols, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	rows.Close()
	sort.Strings(cols)
	order := []string{"ticket_id", "session_id"}
	for _, k := range Kinds() {
		if k.Table == table {
			order = k.Key
		}
	}
	return sqlRows(t, db, "SELECT "+strings.Join(cols, ", ")+" FROM "+table+" ORDER BY "+strings.Join(order, ", "))
}

// treeDiff names the keys on which two file trees differ.
func treeDiff(got, want map[string]string) []string {
	var out []string
	for k, w := range want {
		if g, ok := got[k]; !ok {
			out = append(out, "missing "+k)
		} else if g != w {
			out = append(out, "differs "+k)
		}
	}
	for k := range got {
		if _, ok := want[k]; !ok {
			out = append(out, "extra "+k)
		}
	}
	sort.Strings(out)
	return out
}

func TestExportPlanRowForRow(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	info := testInfo(t, false)
	legacy := legacyPlan(t, info.MainCheckout, "alpha")

	ldb, err := Open(legacy.DB)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{}
	for _, table := range KnownTables() {
		want[table] = tableRows(t, ldb, table)
	}
	ldb.Close()
	optional := map[string]bool{}
	for _, k := range Kinds() {
		optional[k.Table] = k.Optional
	}
	for _, table := range KnownTables() {
		if !optional[table] && (want[table] == "" || want[table] == "[]") {
			t.Errorf("legacy %s has no rows; the comparison would be vacuous", table)
		}
	}

	if _, err := ImportPlan(ctx, info.Root, legacy); err != nil {
		t.Fatal(err)
	}
	p := findPlan(t, info, "alpha")
	if p.Format != FormatText {
		t.Fatalf("format after import = %s", p.Format)
	}
	out := filepath.Join(t.TempDir(), "standalone.sqlite")
	if _, err := ExportPlan(ctx, p, out); err != nil {
		t.Fatal(err)
	}
	edb, err := Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer edb.Close()
	for _, table := range KnownTables() {
		if got := tableRows(t, edb, table); got != want[table] {
			t.Errorf("%s differs\ngot:  %s\nwant: %s", table, got, want[table])
		}
	}

	planTree := map[string]string{}
	for rel, body := range readTree(t, p.Dir) {
		// Progress events and the engine cache are not record files: the table comparison above
		// covers the progress they hold.
		if strings.HasPrefix(rel, "progress/events/") || strings.HasSuffix(rel, ".sqlite") ||
			strings.HasSuffix(rel, ".sqlite-journal") || strings.HasSuffix(rel, ".sqlite-wal") ||
			strings.HasSuffix(rel, ".sqlite-shm") {
			continue
		}
		planTree[rel] = body
	}
	if len(planTree) == 0 {
		t.Fatal("plan dir holds no record files")
	}
	dirA := t.TempDir()
	if _, err := WriteRecordDir(ctx, edb, dirA); err != nil {
		t.Fatal(err)
	}
	if d := treeDiff(readTree(t, dirA), planTree); len(d) > 0 {
		t.Errorf("records written from the export differ from the plan dir: %v", d)
	}
	db := applied(t)
	if _, err := LoadRecordDir(ctx, dirA, db); err != nil {
		t.Fatal(err)
	}
	dirB := t.TempDir()
	if _, err := WriteRecordDir(ctx, db, dirB); err != nil {
		t.Fatal(err)
	}
	gotB := readTree(t, dirB)
	if !reflect.DeepEqual(gotB, planTree) {
		t.Errorf("records after reload differ from the plan dir: %v", treeDiff(gotB, planTree))
	}
}

// KnownID says that no new readable id can be id, which this program did not make.
func KnownID(id string) bool {
	ids.mu.Lock()
	defer ids.mu.Unlock()
	made, known := ids.used[id]
	return known && !made
}
