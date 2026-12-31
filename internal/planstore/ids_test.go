package planstore

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

var textIDShape = regexp.MustCompile(`^[0-9a-hjkmnp-tv-z]{14}$`)

func fakeGen(ms *int64, rnd *uint64) *idGen {
	return &idGen{
		now:    func() time.Time { return time.UnixMilli(*ms) },
		random: func() uint64 { return *rnd },
	}
}

func TestIDGenShapes(t *testing.T) {
	t.Parallel()
	ms, rnd := int64(1_800_000_000_000), uint64(1000)
	g := fakeGen(&ms, &rnd)

	a := g.int()
	if a <= 0 || a <= 1<<53 {
		t.Errorf("int id %d is not a positive id above 2^53", a)
	}
	ms++
	if b := g.int(); b <= a {
		t.Errorf("later millisecond: %d <= %d", b, a)
	}
	prev := g.int()
	rnd = 3 // smaller random in the same millisecond
	if c := g.int(); c <= prev {
		t.Errorf("same millisecond with smaller random: %d <= %d", c, prev)
	}

	ms, rnd = 1_800_000_000_000, 1000
	g = fakeGen(&ms, &rnd)
	x := g.text()
	if len(x) != 14 {
		t.Fatalf("text id %q has length %d", x, len(x))
	}
	for _, c := range x {
		if !strings.ContainsRune(base32Digits, c) {
			t.Errorf("text id %q has %q outside the alphabet", x, c)
		}
	}
	ms++
	y := g.text()
	if y <= x {
		t.Errorf("later millisecond: %q <= %q", y, x)
	}
	rnd = 3
	z := g.text()
	if z <= y {
		t.Errorf("same millisecond with smaller random: %q <= %q", z, y)
	}

	var lastInt int64
	var lastText string
	seen := map[any]bool{}
	for i := 0; i < 10000; i++ {
		n, s := ids.int(), ids.text()
		if n <= lastInt || s <= lastText {
			t.Fatalf("ids do not strictly grow at %d: %d after %d, %q after %q", i, n, lastInt, s, lastText)
		}
		lastInt, lastText = n, s
		seen[n], seen[s] = true, true
	}
	if len(seen) != 20000 {
		t.Errorf("distinct ids: %d, want 20000", len(seen))
	}
}

func TestQueryNewIDsEveryKind(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, _ := queryStore(t)
	seedFigma(t, db)
	cases := []struct {
		table  string
		isText bool
		insert string
	}{
		{"epics", true, "INSERT INTO epics (title, goal, done_when, position) VALUES ('t', 'g', 'd', 2)"},
		{"tickets", true, "INSERT INTO tickets (epic_id, title, outcome, done_when, size, touches) VALUES ('E1', 't', 'o', 'd', 'P2', 'x')"},
		{"design_designs", true, "INSERT INTO design_designs (url, file_key, scope_kind, name) VALUES ('http://x', 'fk', 'page', 'n')"},
		{"design_elements", true, "INSERT INTO design_elements (design_id, node_id, kind, label) VALUES ('D1', '9:9', 'screen', 'L')"},
		{"design_requirements", true, "INSERT INTO design_requirements (statement, origin) VALUES ('s', 'figma')"},
		{"facts", false, "INSERT INTO facts (topic, fact, source) VALUES ('t', 'f', 's')"},
		{"decisions", false, "INSERT INTO decisions (topic, question, answer, decided_by) VALUES ('t', 'q', 'a', 'user')"},
		{"findings", false, "INSERT INTO findings (kind, lens, detail, why) VALUES ('gap', 'l', 'd', 'w')"},
		{"design_gates", false, "INSERT INTO design_gates (gate, scope, status) VALUES ('F1', 'plan', 'passed')"},
		{"design_gaps", false, "INSERT INTO design_gaps (element_id, kind, severity, action) VALUES ('E:1', 'missing', 'low', 'fix')"},
	}
	for _, c := range cases {
		t.Run(c.table, func(t *testing.T) {
			res, err := queryDB(ctx, db, c.insert+" RETURNING id")
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Rows) != 1 || len(res.Rows[0]) != 1 {
				t.Fatalf("rows = %v", res.Rows)
			}
			id := res.Rows[0][0]
			if c.isText {
				s, ok := id.(string)
				if !ok || !textIDShape.MatchString(s) {
					t.Fatalf("id = %#v, want 14 base32 chars", id)
				}
			} else if n, ok := id.(int64); !ok || n <= 1<<53 {
				t.Fatalf("id = %#v, want an int64 above 2^53", id)
			}
			if got := count(t, db, "SELECT count(*) FROM "+c.table+" WHERE id = ?", id); got != 1 {
				t.Errorf("rows with id %v: %d, want 1", id, got)
			}
		})
	}
}

func TestQueryNewIDsKeepGivenIDs(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, _ := queryStore(t)
	q := func(s string) Result {
		t.Helper()
		res, err := queryDB(ctx, db, s)
		if err != nil {
			t.Fatalf("%s: %v", s, err)
		}
		return res
	}

	res := q("INSERT INTO decisions (id, topic, question, answer, decided_by) VALUES (7, 't', 'q', 'a', 'user') RETURNING id")
	if res.Rows[0][0] != int64(7) {
		t.Errorf("decision id = %v, want 7", res.Rows[0][0])
	}
	res = q("INSERT INTO tickets (id, epic_id, title, outcome, done_when, size, touches) VALUES ('T9', 'E1', 't', 'o', 'd', 'P2', 'x') RETURNING id")
	if res.Rows[0][0] != "T9" {
		t.Errorf("ticket id = %v, want T9", res.Rows[0][0])
	}

	// An explicit id and a NULL id in one statement.
	res = q("INSERT INTO decisions (id, topic, question, answer, decided_by) VALUES (8, 'm1', 'q', 'a', 'user'), (NULL, 'm2', 'q', 'a', 'user') RETURNING id, topic")
	if len(res.Rows) != 2 {
		t.Fatalf("rows = %v", res.Rows)
	}
	for _, r := range res.Rows {
		switch r[1] {
		case "m1":
			if r[0] != int64(8) {
				t.Errorf("explicit id = %v, want 8", r[0])
			}
		case "m2":
			if n, ok := r[0].(int64); !ok || n <= 1<<53 {
				t.Errorf("NULL id became %#v", r[0])
			}
		}
	}

	// No column list.
	cols := count(t, db, "SELECT count(*) FROM pragma_table_info('epics')")
	vals := []string{"NULL", "'t'", "'g'", "'d'", "3"}
	for len(vals) < cols {
		vals = append(vals, "NULL")
	}
	res = q("INSERT INTO epics VALUES (" + strings.Join(vals, ", ") + ") RETURNING id")
	if s, ok := res.Rows[0][0].(string); !ok || !textIDShape.MatchString(s) {
		t.Errorf("epic id = %#v", res.Rows[0][0])
	}

	// A leading WITH.
	res = q("WITH x(t) AS (VALUES ('z')) INSERT INTO facts (topic, fact, source) SELECT t, 'f', 's' FROM x RETURNING id")
	if n, ok := res.Rows[0][0].(int64); !ok || n <= 1<<53 {
		t.Errorf("fact id = %#v", res.Rows[0][0])
	}

	// An upsert.
	res = q("INSERT INTO tickets (id, epic_id, title, outcome, done_when, size, touches) VALUES ('T1', 'E1', 'new title', 'o', 'd', 'P2', 'x') ON CONFLICT(id) DO UPDATE SET title = excluded.title RETURNING id, title")
	if len(res.Rows) != 1 || res.Rows[0][0] != "T1" || res.Rows[0][1] != "new title" {
		t.Errorf("upsert returned %v", res.Rows)
	}

	// Existing ids are unchanged.
	if got := count(t, db, "SELECT count(*) FROM decisions WHERE id = 56 AND topic = 't'"); got != 1 {
		t.Errorf("decision 56 changed")
	}
	if got := count(t, db, "SELECT count(*) FROM tickets WHERE id IN ('T1', 'T2')"); got != 2 {
		t.Errorf("tickets T1/T2 changed")
	}
	if got := count(t, db, "SELECT count(*) FROM epics WHERE id = 'E1'"); got != 1 {
		t.Errorf("epic E1 changed")
	}
}

func TestQueryNewIDsReturning(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, _ := queryStore(t)
	res, err := queryDB(ctx, db, "INSERT INTO decisions (topic, question, answer, decided_by) VALUES ('r1', 'q', 'a', 'user'), ('r2', 'q', 'a', 'user'), ('r3', 'q', 'a', 'user') RETURNING id, topic")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != 3 {
		t.Fatalf("rows = %v", res.Rows)
	}
	var last int64
	seen := map[int64]bool{}
	for i, r := range res.Rows {
		id, ok := r[0].(int64)
		if !ok {
			t.Fatalf("id = %#v", r[0])
		}
		if want := fmt.Sprintf("r%d", i+1); r[1] != want {
			t.Errorf("row %d topic = %v, want %s", i, r[1], want)
		}
		if id <= last {
			t.Errorf("ids do not grow in row order: %d after %d", id, last)
		}
		last = id
		seen[id] = true
		var stored int64
		if err := db.QueryRow("SELECT id FROM decisions WHERE topic = ?", r[1]).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		if stored != id {
			t.Errorf("topic %v: returned %d, stored %d", r[1], id, stored)
		}
	}
	if len(seen) != 3 {
		t.Errorf("ids are not distinct: %v", res.Rows)
	}
}

func TestWithNewIDsLeavesOtherStatements(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	db, _ := queryStore(t)
	seedFigma(t, db)
	same := []string{
		"INSERT INTO plan (id, title, kind, request) VALUES (1, 't', 'feat', 'r')",
		"INSERT INTO blocks (blocker, blocked) VALUES ('T2', 'T1')",
		"INSERT INTO ticket_sessions (ticket_id, session_id, started_at, last_seen_at) VALUES ('T2', 's', 'a', 'b')",
		"INSERT INTO design_tracks (scope, track, reason, decided_by) VALUES ('x', 'frontend', 'r', 'user')",
		"INSERT INTO design_states (screen_id, state, source) VALUES ('E:1', 'error', 'not_applicable')",
		"INSERT INTO design_trace (requirement_id, element_id) VALUES ('R1', 'E:1')",
		"SELECT * FROM decisions",
		"UPDATE decisions SET topic = 'x'",
		"WITH x AS (SELECT 1) SELECT * FROM x",
	}
	for _, s := range same {
		got, err := withNewIDs(ctx, db, s, "")
		if err != nil || got != s {
			t.Errorf("withNewIDs(%q) = %q, %v; want it unchanged", s, got, err)
		}
	}
	got, err := withNewIDs(ctx, db, "INSERT INTO decisions DEFAULT VALUES", "")
	if err != nil || !strings.Contains(got, "agi_new_int_id()") {
		t.Errorf("DEFAULT VALUES = %q, %v", got, err)
	}
}

func TestNewIDAboveTwoTo53RoundTripsByteForByte(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := textPlan(t)
	res := mustQuery(t, p, "INSERT INTO decisions (topic, question, answer, decided_by) VALUES ('big', 'q', 'a', 'user') RETURNING id")
	id, ok := res.Rows[0][0].(int64)
	if !ok || id <= 1<<53 {
		t.Fatalf("id = %#v", res.Rows[0][0])
	}
	file := filepath.Join(p.Dir, "decisions", fmt.Sprintf("%d.json", id))
	if got := readFile(t, file); !strings.Contains(got, fmt.Sprintf(`"id": %d`, id)) {
		t.Fatalf("%s lacks the exact id:\n%s", file, got)
	}
	before := readTree(t, p.Dir)
	file = filepath.Join(p.Dir, "decisions", fmt.Sprintf("%d.json", id))
	want := readFile(t, file)

	// (a) a legacy SQLite plan holding the id, imported into a checkout as a JSON plan.
	legacy := filepath.Join(t.TempDir(), "plan.sqlite")
	ldb, err := Open(legacy)
	if err != nil {
		t.Fatal(err)
	}
	defer ldb.Close()
	if err := Apply(ctx, ldb); err != nil {
		t.Fatal(err)
	}
	seedPlan(t, ldb)
	mustExec(t, ldb, "INSERT INTO decisions (id, topic, question, answer, decided_by) VALUES (?, 'big', 'q', 'a', 'user')", id)
	root := t.TempDir()
	lp := Plan{ID: "12-2026/big", Month: "12-2026", Slug: "big", Format: FormatSQLite, Dir: filepath.Dir(legacy), DB: legacy}
	if _, err := ImportPlan(ctx, root, lp); err != nil {
		t.Fatal(err)
	}
	imported := filepath.Join(root, ".plans", "12-2026", "big", "decisions", fmt.Sprintf("%d.json", id))
	if got := readFile(t, imported); got != want {
		t.Errorf("import wrote %q, want %q", got, want)
	}

	// (b) drop the cache and let a query rebuild it.
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(p.DB + suffix); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	res = mustQuery(t, p, "SELECT id FROM decisions WHERE topic = 'big'")
	if len(res.Rows) != 1 || res.Rows[0][0] != id {
		t.Fatalf("rebuilt id = %v, want %d", res.Rows, id)
	}
	if after := readTree(t, p.Dir); !reflect.DeepEqual(after, before) {
		t.Errorf("the rebuild changed the records:\nbefore %v\nafter  %v", keys(before), keys(after))
	}

	// (c) export to a standalone SQLite file.
	out := filepath.Join(t.TempDir(), "x.sqlite")
	if _, err := ExportPlan(ctx, p, out); err != nil {
		t.Fatal(err)
	}
	edb, err := Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer edb.Close()
	var got int64
	if err := edb.QueryRow("SELECT id FROM decisions WHERE topic = 'big'").Scan(&got); err != nil || got != id {
		t.Errorf("exported id = %d, %v, want %d", got, err, id)
	}
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestNewIDsMergeTwoBranchesWithoutConflict(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := t.TempDir()
	planDir := filepath.Join(repo, ".plans", "12-2026", "demo")
	if err := os.MkdirAll(planDir, 0o755); err != nil {
		t.Fatal(err)
	}
	db := applied(t)
	seedPlan(t, db)
	if _, err := WriteRecordDir(ctx, db, planDir); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, repo, "init")
	gitCmd(t, repo, "add", "-A")
	gitCmd(t, repo, "commit", "-m", "base")

	branch := func(name, tag string) {
		gitCmd(t, repo, "checkout", "main")
		gitCmd(t, repo, "checkout", "-b", name)
		p := Plan{ID: "12-2026/demo", Format: FormatText, Dir: planDir, DB: filepath.Join(t.TempDir(), "plan.sqlite")}
		mustQuery(t, p, "INSERT INTO decisions (topic, question, answer, decided_by) VALUES ('"+tag+"', 'q', 'a', 'user')")
		mustQuery(t, p, "INSERT INTO tickets (epic_id, title, outcome, done_when, size, touches) VALUES ('E1', '"+tag+"', 'o', 'd', 'P2', 'x')")
		gitCmd(t, repo, "add", "-A", ".plans")
		gitCmd(t, repo, "commit", "-m", tag)
	}
	branch("a", "from a")
	branch("b", "from b")
	gitCmd(t, repo, "checkout", "main")
	gitCmd(t, repo, "merge", "--no-edit", "a")
	gitCmd(t, repo, "merge", "--no-edit", "b")

	merged := Plan{ID: "12-2026/demo", Format: FormatText, Dir: planDir, DB: filepath.Join(t.TempDir(), "merged.sqlite")}
	for table, want := range map[string]int64{"decisions": 3, "tickets": 4} {
		if res := mustQuery(t, merged, "SELECT count(*) FROM "+table); res.Rows[0][0] != want {
			t.Errorf("%s: %v rows, want %d", table, res.Rows[0][0], want)
		}
	}
}

// TestQueryNewIDsEdgeForms: comments after the rows, broken column lists, a wrong number of
// values and a CTE named like the rewrite's behave as they would without the rewrite.
func TestQueryNewIDsEdgeForms(t *testing.T) {
	ctx := context.Background()
	db, _ := queryStore(t)
	cols := "INSERT INTO decisions (topic, question, answer, decided_by) "
	for _, q := range []string{
		cols + "VALUES ('c1', 'q', 'a', 'user') -- note",
		cols + "VALUES ('c2', 'q', 'a', 'user') -- note\nRETURNING id",
		cols + "VALUES ('c3', 'q', 'a', 'user') /* open",
		"INSERT INTO decisions (id, topic, question, answer, decided_by) VALUES (98, 'c4', 'q', 'a', 'user') -- note",
		"WITH agi_new_rows(t) AS (VALUES ('c5')) " + cols + "SELECT t, 'q', 'a', 'user' FROM agi_new_rows",
	} {
		if _, err := queryDB(ctx, db, q); err != nil {
			t.Errorf("%q: %v", q, err)
		}
	}
	var n int
	if err := db.QueryRow("SELECT count(*) FROM decisions WHERE topic IN ('c1', 'c2', 'c3', 'c4', 'c5') AND (id > 1 << 53 OR id = 98)").Scan(&n); err != nil || n != 5 {
		t.Errorf("rows with the right ids = %d, %v; want 5", n, err)
	}

	// A broken column list stays a syntax error.
	if _, err := queryDB(ctx, db, "INSERT INTO decisions (topic question, answer, decided_by) VALUES ('x', 'a', 'user')"); err == nil {
		t.Error("a column list without a comma was accepted")
	}
	// A wrong number of values gets SQLite's own message, not one about the rewrite's CTE.
	_, err := queryDB(ctx, db, cols+"VALUES ('x', 'q', 'a')")
	if err == nil || !strings.Contains(err.Error(), "3 values for 4 columns") || strings.Contains(err.Error(), "agi_new_rows") {
		t.Errorf("wrong value count error = %v", err)
	}
}

func TestTextAfter(t *testing.T) {
	t.Parallel()
	ms, n := int64(1_800_000_000_000), uint64(0)
	g := &idGen{
		now:    func() time.Time { return time.UnixMilli(ms) },
		random: func() uint64 { n++; return n },
	}
	must := func(floor string) string {
		t.Helper()
		id, err := g.textAfter(floor)
		if err != nil {
			t.Fatalf("textAfter(%q): %v", floor, err)
		}
		return id
	}

	if id := must(""); len(id) != 14 {
		t.Errorf("no floor: %q", id)
	}
	ahead := formatTextID(uint64(ms)+1_000_000, 5)
	a, b := must(ahead), must(ahead)
	if len(a) != 14 || len(b) != 14 || a <= ahead || b <= ahead {
		t.Errorf("ahead of the clock: %q, %q after %q", a, b, ahead)
	}
	if a == b {
		t.Errorf("two calls past one floor gave %q twice", a)
	}
	// Past the last id there is, or past an id the generator never makes, there is no new id.
	for _, floor := range []string{"zzzzzzzzzzzzzz", "zzzzzzzzzzzzzi", "fix1", strings.Repeat("z", 64)} {
		if id, err := g.textAfter(floor); err == nil {
			t.Errorf("textAfter(%q) = %q, want an error", floor, id)
		}
	}

	const wantMS, wantR = uint64(123456789012), uint64(0x1abcde)
	id := formatTextID(wantMS, wantR)
	if gotMS, gotR, ok := parseTextID(id); !ok || gotMS != wantMS || gotR != wantR {
		t.Errorf("parseTextID(%q) = %d, %d, %v", id, gotMS, gotR, ok)
	}
}

// TestOwnFunctionsAreRefused: with them a statement could make an id that looks like one of agi.
func TestOwnFunctionsAreRefused(t *testing.T) {
	t.Parallel()
	for _, p := range []Plan{textPlan(t), readablePlan(t, testInfo(t, false), "rag", "")} {
		for query, want := range map[string]string{
			"INSERT INTO facts (id, topic, fact, source) VALUES (agi_new_readable_id('../FEX'), 't', 'f', 's')": "agi_new_readable_id()",
			"UPDATE epics SET title = \"AGI_new_text_id\"()":                                                    "agi_new_text_id()",
			"SELECT agi_new_int_id()": "agi_new_int_id()",
		} {
			refuses(t, p, query, want+" is refused")
		}
		mustQuery(t, p, "INSERT INTO facts (topic, fact, source) VALUES ('t', 'agi_new_text_id()', 's')")
	}
}
