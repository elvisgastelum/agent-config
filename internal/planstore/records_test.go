package planstore

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/items/design"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

func seedPlan(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, "INSERT INTO plan (id, title, kind, request) VALUES (1, 'P <&>', 'feat', 'r')")
	mustExec(t, db, "INSERT INTO facts (id, topic, fact, source) VALUES (1, 't', 'f', 's')")
	mustExec(t, db, "INSERT INTO decisions (id, topic, question, answer, decided_by) VALUES (56, 't', 'q', 'a', 'user')")
	mustExec(t, db, "INSERT INTO epics (id, title, goal, done_when, position, pr_url, merged_at) VALUES ('E1', 't', 'g', 'd', 1, 'http://pr', '2026-01-01')")
	for _, id := range []string{"T1", "T2"} {
		mustExec(t, db, "INSERT INTO tickets (id, epic_id, title, outcome, done_when, size, touches, status, pr_url) VALUES (?, 'E1', 't', 'o', 'd', 'P2', 'x', 'done', 'http://t')", id)
	}
	mustExec(t, db, "INSERT INTO ticket_sessions (ticket_id, session_id, started_at, last_seen_at) VALUES ('T1', 's1', 'a', 'b')")
	mustExec(t, db, "INSERT INTO blocks (blocker, blocked) VALUES ('T1', 'T2')")
	mustExec(t, db, "INSERT INTO findings (id, kind, lens, detail, why) VALUES (1, 'gap', 'l', 'd', 'w')")
}

func readTree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		rel, _ := filepath.Rel(dir, p)
		out[filepath.ToSlash(rel)] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestRecordsRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := applied(t)
	seedPlan(t, db)
	dir := t.TempDir()
	res, err := WriteRecordDir(ctx, db, dir)
	if err != nil {
		t.Fatal(err)
	}
	if res.Records != 8 || res.Written != 8 || res.Removed != 0 {
		t.Fatalf("export result = %+v", res)
	}
	first := readTree(t, dir)
	for _, name := range []string{"plan.json", "facts/1.json", "decisions/56.json", "epics/E1.json", "tickets/T1.json", "tickets/T2.json", "blocks/T1--T2.json", "findings/1.json"} {
		if _, ok := first[name]; !ok {
			t.Errorf("missing %s; have %v", name, reflect.ValueOf(first).MapKeys())
		}
	}
	for name, body := range first {
		if !strings.HasPrefix(name, "tickets/") && !strings.HasPrefix(name, "epics/") {
			continue
		}
		for _, key := range []string{`"status"`, `"pr_url"`, `"merged_at"`, `"session_id"`} {
			if strings.Contains(body, key) {
				t.Errorf("%s holds progress key %s", name, key)
			}
		}
	}
	if strings.Contains(first["plan.json"], `"id"`) || !strings.Contains(first["plan.json"], "P <&>") {
		t.Errorf("plan.json = %s", first["plan.json"])
	}
	if res, err = WriteRecordDir(ctx, db, dir); err != nil || res.Written != 0 {
		t.Fatalf("second export = %+v, %v", res, err)
	}

	fresh := applied(t)
	imp, err := LoadRecordDir(ctx, dir, fresh)
	if err != nil || imp.Records != 8 {
		t.Fatalf("import = %+v, %v", imp, err)
	}
	if count(t, fresh, "SELECT count(*) FROM tickets WHERE status = 'todo' AND pr_url IS NULL") != 2 {
		t.Error("progress columns were imported")
	}
	other := t.TempDir()
	if _, err := WriteRecordDir(ctx, fresh, other); err != nil {
		t.Fatal(err)
	}
	if second := readTree(t, other); !reflect.DeepEqual(first, second) {
		t.Errorf("round trip changed files:\n%v\n%v", first, second)
	}

	// importing again over the original store keeps its progress.
	if _, err := LoadRecordDir(ctx, dir, db); err != nil {
		t.Fatal(err)
	}
	if count(t, db, "SELECT count(*) FROM tickets WHERE status = 'done' AND pr_url = 'http://t'") != 2 ||
		count(t, db, "SELECT count(*) FROM ticket_sessions") != 1 ||
		count(t, db, "SELECT count(*) FROM epics WHERE merged_at = '2026-01-01'") != 1 {
		t.Error("import lost local progress")
	}
}

func TestExportRefusesUnknownTables(t *testing.T) {
	t.Parallel()
	db := applied(t)
	seedPlan(t, db)
	mustExec(t, db, "CREATE TABLE zeta (a)")
	mustExec(t, db, "CREATE TABLE alpha (a)")
	mustExec(t, db, "CREATE TABLE empty_one (a)")
	mustExec(t, db, "INSERT INTO zeta VALUES (1)")
	mustExec(t, db, "INSERT INTO alpha VALUES (1)")
	dir := t.TempDir()
	_, err := WriteRecordDir(context.Background(), db, dir)
	if err == nil || !strings.Contains(err.Error(), "alpha, zeta") || strings.Contains(err.Error(), "empty_one") {
		t.Fatalf("err = %v", err)
	}
	if len(readTree(t, dir)) != 0 {
		t.Error("export wrote files despite the refusal")
	}
}

func TestFileNameEscapes(t *testing.T) {
	t.Parallel()
	k := Kind{Table: "tickets", Key: []string{"id"}}
	got, err := FileName(k, []any{"a/b\\c:d%"})
	if err != nil || got != "tickets/a%2Fb%5Cc%3Ad%25.json" {
		t.Errorf("FileName = %q, %v", got, err)
	}
	for _, bad := range []any{"", ".", ".."} {
		if _, err := FileName(k, []any{bad}); err == nil {
			t.Errorf("FileName accepted %q", bad)
		}
	}
}

func TestFileNameEscapesWindowsNames(t *testing.T) {
	t.Parallel()
	k := Kind{Table: "tickets", Key: []string{"id"}}
	for in, want := range map[string]string{
		"CON":   "tickets/%43ON.json",
		"nul.x": "tickets/%6Eul.x.json",
		"Com1":  "tickets/%43om1.json",
		"ok.":   "tickets/ok%2E.json",
		"com":   "tickets/com.json",
	} {
		got, err := FileName(k, []any{in})
		if err != nil || got != want {
			t.Errorf("FileName(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestExportRefusesCaseOnlyIDs(t *testing.T) {
	t.Parallel()
	db := applied(t)
	seedPlan(t, db)
	mustExec(t, db, "INSERT INTO tickets (id, epic_id, title, outcome, done_when, size, touches) VALUES ('t1', 'E1', 't', 'o', 'd', 'P2', 'x')")
	dir := t.TempDir()
	_, err := WriteRecordDir(context.Background(), db, dir)
	if err == nil || !strings.Contains(err.Error(), "differ only in letter case") {
		t.Fatalf("err = %v", err)
	}
	if len(readTree(t, dir)) != 0 {
		t.Error("export wrote files despite the refusal")
	}
}

func TestImportNamesBothDuplicateFiles(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := applied(t)
	seedPlan(t, db)
	dir := t.TempDir()
	if _, err := WriteRecordDir(ctx, db, dir); err != nil {
		t.Fatal(err)
	}
	body, _ := os.ReadFile(filepath.Join(dir, "tickets", "T1.json"))
	if err := os.WriteFile(filepath.Join(dir, "tickets", "T1-copy.json"), body, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := LoadRecordDir(ctx, dir, applied(t))
	if err == nil || !strings.Contains(err.Error(), "tickets/T1-copy.json and tickets/T1.json both hold tickets id T1") {
		t.Fatalf("err = %v", err)
	}
}

func TestEnsureGitignore(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, ".gitignore")
	if wrote, err := EnsureGitignore(dir); err != nil || !wrote {
		t.Fatalf("create = %v, %v", wrote, err)
	}
	if wrote, err := EnsureGitignore(dir); err != nil || wrote {
		t.Fatalf("again = %v, %v", wrote, err)
	}
	if err := os.WriteFile(path, []byte("keep\r\nsettings.local.json \r\n*.sqlite*"), 0o644); err != nil {
		t.Fatal(err)
	}
	if wrote, err := EnsureGitignore(dir); err != nil || wrote {
		t.Fatalf("complete file = %v, %v", wrote, err)
	}
	if err := os.WriteFile(path, []byte("keep\nsettings.local.json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if wrote, err := EnsureGitignore(dir); err != nil || !wrote {
		t.Fatalf("append = %v, %v", wrote, err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != "keep\nsettings.local.json\n*.sqlite*\n" {
		t.Errorf("gitignore = %q", got)
	}
}

func seedFigma(t *testing.T, db *sql.DB) {
	t.Helper()
	mustExec(t, db, design.Schema())
	mustExec(t, db, "INSERT INTO design_tracks (scope, track, reason, decided_by) VALUES ('plan', 'frontend', 'r', 'user')")
	mustExec(t, db, "INSERT INTO design_designs (id, url, file_key, node_id, scope_kind, name) VALUES ('D1', 'http://f', 'fk', '1:2', 'page', 'n')")
	mustExec(t, db, "INSERT INTO design_elements (id, design_id, node_id, kind, label) VALUES ('E:1', 'D1', '1:3', 'screen', 'Home')")
	mustExec(t, db, "INSERT INTO design_states (screen_id, state, source, decision_id) VALUES ('E:1', 'empty', 'decision', 56)")
	mustExec(t, db, "INSERT INTO design_requirements (id, ticket_id, statement, origin) VALUES ('R1', 'T1', 's', 'figma')")
	mustExec(t, db, "INSERT INTO design_trace (requirement_id, element_id) VALUES ('R1', 'E:1')")
	mustExec(t, db, "INSERT INTO design_gates (id, gate, scope, status) VALUES (1, 'F1', 'plan', 'passed')")
	mustExec(t, db, "INSERT INTO design_gaps (id, element_id, kind, severity, action) VALUES (1, 'E:1', 'missing', 'low', 'fix')")
}

func TestFigmaRecordsRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := applied(t)
	seedPlan(t, db)
	seedFigma(t, db)
	dir := t.TempDir()
	if _, err := WriteRecordDir(ctx, db, dir); err != nil {
		t.Fatal(err)
	}
	first := readTree(t, dir)
	for _, name := range []string{
		"design_tracks/plan.json", "design_designs/D1.json", "design_elements/E%3A1.json",
		"design_states/E%3A1--empty.json", "design_requirements/R1.json",
		"design_trace/R1--E%3A1.json", "design_gates/1.json", "design_gaps/1.json",
	} {
		if _, ok := first[name]; !ok {
			t.Errorf("missing %s; have %v", name, reflect.ValueOf(first).MapKeys())
		}
	}
	for _, tb := range design.Tables() {
		found := false
		for name := range first {
			if strings.HasPrefix(name, tb.Name+"/") {
				found = true
			}
		}
		if !found {
			t.Errorf("no directory for %s", tb.Name)
		}
	}

	fresh := applied(t)
	if count(t, fresh, "SELECT count(*) FROM sqlite_master WHERE name = 'design_elements'") != 0 {
		t.Fatal("fresh store already has figma tables")
	}
	if _, err := LoadRecordDir(ctx, dir, fresh); err != nil {
		t.Fatal(err)
	}
	for _, tb := range design.Tables() {
		if dumpTable(t, db, tb.Name, nil) != dumpTable(t, fresh, tb.Name, nil) {
			t.Errorf("%s rows differ:\n%s\n%s", tb.Name, dumpTable(t, db, tb.Name, nil), dumpTable(t, fresh, tb.Name, nil))
		}
	}
	other := t.TempDir()
	if _, err := WriteRecordDir(ctx, fresh, other); err != nil {
		t.Fatal(err)
	}
	if second := readTree(t, other); !reflect.DeepEqual(first, second) {
		t.Errorf("round trip changed files:\n%v\n%v", first, second)
	}
}

// dumpTable renders every row of a table, minus the skipped columns, in a stable order.
func dumpTable(t *testing.T, db *sql.DB, table string, skip []string) string {
	t.Helper()
	rows, err := db.Query("SELECT name FROM pragma_table_info(?) ORDER BY cid", table)
	if err != nil {
		t.Fatal(err)
	}
	var cols []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(skip, c) {
			cols = append(cols, `"`+c+`"`)
		}
	}
	rows.Close()
	list := strings.Join(cols, ", ")
	data, err := db.Query("SELECT " + list + " FROM \"" + table + "\" ORDER BY " + list)
	if err != nil {
		t.Fatal(err)
	}
	defer data.Close()
	var b strings.Builder
	for data.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := data.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&b, "%#v\n", vals)
	}
	return b.String()
}

func TestExportKnowledgeRowsIdentical(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := applied(t)
	seedPlan(t, db)
	dir := t.TempDir()
	if _, err := WriteRecordDir(ctx, db, dir); err != nil {
		t.Fatal(err)
	}
	fresh := applied(t)
	if _, err := LoadRecordDir(ctx, dir, fresh); err != nil {
		t.Fatal(err)
	}
	skip := map[string][]string{"tickets": {"status", "pr_url"}, "epics": {"pr_url", "merged_at"}}
	for _, tb := range []string{"plan", "facts", "decisions", "epics", "tickets", "blocks", "findings"} {
		a, b := dumpTable(t, db, tb, skip[tb]), dumpTable(t, fresh, tb, skip[tb])
		if a == "" {
			t.Errorf("%s has no rows to compare", tb)
		}
		if a != b {
			t.Errorf("%s differs:\n%s\n%s", tb, a, b)
		}
	}
}

func TestLargeIntegerIDs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := applied(t)
	seedPlan(t, db)
	mustExec(t, db, "INSERT INTO decisions (id, topic, question, answer, decided_by) VALUES (9007199254740993, 't', 'q', 'a', 'user')")
	mustExec(t, db, "INSERT INTO facts (id, topic, fact, source) VALUES (9223372036854775807, 't', 'f', 's')")
	dir := t.TempDir()
	if _, err := WriteRecordDir(ctx, db, dir); err != nil {
		t.Fatal(err)
	}
	tree := readTree(t, dir)
	if _, ok := tree["decisions/9007199254740993.json"]; !ok {
		t.Errorf("no decisions/9007199254740993.json; have %v", reflect.ValueOf(tree).MapKeys())
	}
	if _, ok := tree["facts/9223372036854775807.json"]; !ok {
		t.Errorf("no facts/9223372036854775807.json")
	}
	fresh := applied(t)
	if _, err := LoadRecordDir(ctx, dir, fresh); err != nil {
		t.Fatal(err)
	}
	var d, f int64
	if err := fresh.QueryRow("SELECT id FROM decisions WHERE id = 9007199254740993").Scan(&d); err != nil || d != 9007199254740993 {
		t.Errorf("decision id = %d, %v", d, err)
	}
	if err := fresh.QueryRow("SELECT id FROM facts WHERE id = 9223372036854775807").Scan(&f); err != nil || f != math.MaxInt64 {
		t.Errorf("fact id = %d, %v", f, err)
	}
}

func TestExportPrunesRemovedRecords(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := applied(t)
	seedPlan(t, db)
	dir := t.TempDir()
	if _, err := WriteRecordDir(ctx, db, dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"settings.local.json", "plan.sqlite-wal"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("keep"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(t, db, "DELETE FROM facts")
	mustExec(t, db, "DELETE FROM blocks")
	res, err := WriteRecordDir(ctx, db, dir)
	if err != nil {
		t.Fatal(err)
	}
	if res.Removed != 2 {
		t.Errorf("Removed = %d", res.Removed)
	}
	for _, gone := range []string{"facts", "blocks"} {
		if _, err := os.Stat(filepath.Join(dir, gone)); !os.IsNotExist(err) {
			t.Errorf("%s still exists: %v", gone, err)
		}
	}
	for _, name := range []string{"settings.local.json", "plan.sqlite-wal"} {
		if b, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(b) != "keep" {
			t.Errorf("%s = %q, %v", name, b, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "tickets", "T1.json")); err != nil {
		t.Errorf("tickets/T1.json: %v", err)
	}
}

// storeCounts is the row count of every table, to prove a failed import changed nothing.
func storeCounts(t *testing.T, db *sql.DB) map[string]int {
	t.Helper()
	out := map[string]int{}
	for _, tb := range KnownTables() {
		if count(t, db, "SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?", tb) == 0 {
			continue
		}
		out[tb] = count(t, db, `SELECT count(*) FROM "`+tb+`"`)
	}
	return out
}

func TestImportRefusesUnknownKey(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := applied(t)
	seedPlan(t, db)
	dir := t.TempDir()
	if _, err := WriteRecordDir(ctx, db, dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "tickets", "T1.json")
	body, _ := os.ReadFile(path)
	body = []byte(strings.Replace(string(body), "{", "{\n  \"bogus\": \"x\",", 1))
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	before := storeCounts(t, db)
	_, err := LoadRecordDir(ctx, dir, db)
	if err == nil || !strings.Contains(err.Error(), "bogus") {
		t.Fatalf("err = %v", err)
	}
	if after := storeCounts(t, db); !reflect.DeepEqual(before, after) {
		t.Errorf("store changed: %v -> %v", before, after)
	}
}

func TestImportSetsDanglingReferenceAside(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := applied(t)
	seedPlan(t, db)
	dir := t.TempDir()
	if _, err := WriteRecordDir(ctx, db, dir); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "tickets", "T1.json")
	body, _ := os.ReadFile(path)
	if !strings.Contains(string(body), `"epic_id": "E1"`) {
		t.Fatalf("unexpected ticket file: %s", body)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(string(body), `"epic_id": "E1"`, `"epic_id": "NOPE"`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	before := storeCounts(t, db)
	res, err := LoadRecordDir(ctx, dir, db)
	if err != nil {
		t.Fatal(err)
	}
	want := []SetAside{{Table: "tickets", Key: map[string]any{"id": "T1"}, Field: "epic_id", Value: "NOPE", Parent: "epics"}}
	if !reflect.DeepEqual(res.SetAside, want) {
		t.Errorf("set aside = %+v, want %+v", res.SetAside, want)
	}
	if after := storeCounts(t, db); !reflect.DeepEqual(before, after) {
		t.Errorf("rows changed: %v -> %v", before, after)
	}
	if count(t, db, "SELECT count(*) FROM tickets WHERE id = 'T1' AND epic_id IS NULL AND status = 'done'") != 1 {
		t.Error("T1 is not there without its epic and with its progress")
	}
}

func TestImportKeepsProgressForNewAndRemovedTickets(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db := applied(t)
	seedPlan(t, db)
	mustExec(t, db, "UPDATE tickets SET status = 'in_progress', pr_url = NULL WHERE id = 'T2'")
	mustExec(t, db, "INSERT INTO ticket_sessions (ticket_id, session_id, started_at, last_seen_at) VALUES ('T2', 's2', 'a', 'b')")
	dir := t.TempDir()
	if _, err := WriteRecordDir(ctx, db, dir); err != nil {
		t.Fatal(err)
	}
	body, _ := os.ReadFile(filepath.Join(dir, "tickets", "T1.json"))
	if err := os.WriteFile(filepath.Join(dir, "tickets", "T3.json"), []byte(strings.Replace(string(body), `"id": "T1"`, `"id": "T3"`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "tickets", "T2.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "blocks", "T1--T2.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRecordDir(ctx, dir, db); err != nil {
		t.Fatal(err)
	}
	if count(t, db, "SELECT count(*) FROM tickets WHERE id = 'T1' AND status = 'done' AND pr_url = 'http://t'") != 1 {
		t.Error("T1 lost its progress")
	}
	if count(t, db, "SELECT count(*) FROM ticket_sessions WHERE ticket_id = 'T1' AND session_id = 's1'") != 1 {
		t.Error("T1 lost its session")
	}
	if count(t, db, "SELECT count(*) FROM tickets WHERE id = 'T3' AND status = 'todo' AND pr_url IS NULL") != 1 {
		t.Error("T3 is not a fresh todo ticket")
	}
	if count(t, db, "SELECT count(*) FROM tickets WHERE id = 'T2'") != 0 || count(t, db, "SELECT count(*) FROM ticket_sessions WHERE ticket_id = 'T2'") != 0 {
		t.Error("T2 or its session survived")
	}
}

// TestSyncKnowsEveryTable: the sync of a plan repo commits files in the folders of the tables only.
func TestSyncKnowsEveryTable(t *testing.T) {
	want := map[string]bool{EventsDir: true, planrepo.SnapshotsDir: true}
	for _, k := range Kinds() {
		if k.File == "" {
			want[k.Table] = true
		}
		if k.Legacy != "" {
			want[k.Legacy] = true
		}
	}
	for _, dir := range planrepo.RecordDirs {
		if !want[dir] {
			t.Errorf("%s holds no table", dir)
		}
		delete(want, dir)
	}
	if len(want) > 0 {
		t.Errorf("planrepo.RecordDirs lacks %v", want)
	}
}
