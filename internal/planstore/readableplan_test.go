package planstore

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/gitroot"
)

// The statements that make a record, for a plan of either kind.
const (
	makeFact     = "INSERT INTO facts (topic, fact, source) VALUES ('t', 'f', 's') RETURNING id"
	makeDecision = "INSERT INTO decisions (topic, question, answer, decided_by) VALUES ('t', 'q', 'a', 'user') RETURNING id"
	makeEpic     = "INSERT INTO epics (title, goal, done_when, position) VALUES ('e', 'g', 'd', 1) RETURNING id"
	makeTicket   = "INSERT INTO tickets (title, outcome, done_when, size, touches) VALUES ('t', 'o', 'd', 'P1', 'x') RETURNING id"
	makeFinding  = "INSERT INTO findings (kind, lens, detail, why) VALUES ('gap', 'l', 'd', 'w') RETURNING id"
)

func readablePlan(t *testing.T, info gitroot.Info, name, prefix string) Plan {
	t.Helper()
	o := newOpts()
	o.Name, o.Prefix = name, prefix
	rep, err := NewPlan(context.Background(), info, o)
	if err != nil {
		t.Fatal(err)
	}
	return rep.Plan
}

// columnsOf lists the columns of the engine by table, and its marker table.
func columnsOf(t *testing.T, p Plan) map[string][]string {
	t.Helper()
	db, err := Open(p.DB)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	out := map[string][]string{}
	for _, table := range append(KnownTables(), newerTable) {
		cols, err := tableColumns(context.Background(), db, table)
		if err != nil {
			t.Fatal(err)
		}
		if len(cols) > 0 {
			out[table] = slices.Sorted(slices.Values(cols))
		}
	}
	return out
}

func refuses(t *testing.T, p Plan, query, want string) {
	t.Helper()
	before := snapshot(t, p.Dir)
	_, err := Query(context.Background(), p, query, Options{})
	var refused *RefusedError
	if !errors.As(err, &refused) || !strings.Contains(err.Error(), want) {
		t.Errorf("%s: %v, want a refusal with %q", query, err, want)
	}
	if got := changedFiles(before, snapshot(t, p.Dir)); len(got) != 0 {
		t.Errorf("%s changed %v", query, got)
	}
}

// recordsOf is the files of a plan without its engine, which can be in the same folder.
func recordsOf(t *testing.T, p Plan) map[string]fileState {
	t.Helper()
	files := snapshot(t, p.Dir)
	delete(files, filepath.Base(p.DB))
	return files
}

// TestNewerTableHasARow: agi v0.37.1 stops at a table that it does not know only when the table has a row.
func TestNewerTableHasARow(t *testing.T) {
	t.Parallel()
	rep, err := NewPlan(context.Background(), testInfo(t, false), newOpts())
	if err != nil {
		t.Fatal(err)
	}
	db, err := Open(rep.Plan.DB)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var rows int
	if err := db.QueryRow("SELECT count(*) FROM " + quote(newerTable)).Scan(&rows); err != nil || rows != 1 {
		t.Errorf("%d rows, %v", rows, err)
	}
}

// TestOldPlansStayAsTheyAre: a plan without a prefix keeps its files byte for byte, its engine that every release
// shares, and its kind of ids, whatever a statement names.
func TestOldPlansStayAsTheyAre(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, name := range []string{"code repo", "plan repo"} {
		info, p := jsonPlanWithEngine(t)
		if name == "plan repo" {
			p.FieldEvents, p.Origin = true, testOrigin
			mustQuery(t, p, "SELECT 1")
		}
		files, columns := recordsOf(t, p), columnsOf(t, p)
		if columns[newerTable] != nil || slices.Contains(columns["tickets"], createdColumn) || slices.Contains(columns["plan"], prefixColumn) {
			t.Fatalf("%s: the engine has %v", name, columns)
		}
		for step, do := range map[string]func(){
			"read": func() {
				for _, table := range KnownTables() {
					mustQuery(t, p, "SELECT * FROM "+table)
				}
			},
			// The answers of v0.37.1: created_at is only a column of the plan.
			"names created_at": func() {
				for query, want := range map[string]string{
					"SELECT t.id, created_at > '2000' FROM tickets t, plan ORDER BY t.rowid":           "[[T1 1] [T2 1]]",
					"SELECT (SELECT count(*) FROM tickets WHERE created_at > '2000') FROM plan":        "[[2]]",
					"SELECT id FROM tickets ORDER BY rowid":                                            "[[T1] [T2]]",
					"SELECT w.wave FROM waves w JOIN tickets t ON t.id = w.ticket_id ORDER BY t.rowid": "[[1] [2]]",
				} {
					if got := fmt.Sprint(mustQuery(t, p, query).Rows); got != want {
						t.Errorf("%s: %s = %s, want %s", name, query, got, want)
					}
				}
				for _, query := range []string{"SELECT id FROM tickets ORDER BY created_at, id", "UPDATE tickets SET created_at = NULL", "SELECT prefix FROM plan"} {
					if _, err := Query(ctx, p, query, Options{}); err == nil || !strings.Contains(err.Error(), "no such column") {
						t.Errorf("%s: %s: %v", name, query, err)
					}
				}
			},
			"write that changes nothing": func() { mustQuery(t, p, "UPDATE tickets SET title = title") },
			"rebuild":                    func() { removeEngine(t, p); mustQuery(t, p, "SELECT 1") },
			"import": func() {
				if _, err := ImportPlan(ctx, info.Root, p); err != nil {
					t.Error(err)
				}
				mustQuery(t, p, "SELECT 1") // it gives a plan repo its extra columns again
			},
			"export": func() {
				out := filepath.Join(t.TempDir(), "x.sqlite")
				if _, err := ExportPlan(ctx, p, out); err != nil {
					t.Fatal(err)
				}
				db, err := Open(out)
				if err != nil {
					t.Fatal(err)
				}
				defer db.Close()
				dir := t.TempDir()
				if _, err := WriteRecordDir(ctx, db, dir); err != nil {
					t.Fatal(err)
				}
				for file, want := range files {
					if got := readFile(t, filepath.Join(dir, filepath.FromSlash(file))); got != want.data {
						t.Errorf("%s: %s from the export = %s, want %s", name, file, got, want.data)
					}
				}
			},
		} {
			do()
			if got := changedFiles(files, recordsOf(t, p)); len(got) != 0 {
				t.Errorf("%s: %s changed %v", name, step, got)
			}
			if got := columnsOf(t, p); fmt.Sprint(got) != fmt.Sprint(columns) {
				t.Errorf("%s: after %s the engine has %v, want %v", name, step, got, columns)
			}
		}

		// New records have the old kind of id and none of the new fields.
		for table, query := range map[string]string{"facts": makeFact, "decisions": makeDecision, "epics": makeEpic, "tickets": makeTicket, "findings": makeFinding} {
			id := one(t, p, query)
			if _, isInt := id.(int64); isInt != slices.Contains(integerKeys, table) || strings.Contains(fmt.Sprint(id), "-") {
				t.Errorf("%s: a new id in %s: %v", name, table, id)
			}
			if rec := jsonFile(t, filepath.Join(p.Dir, table, fmt.Sprint(id)+".json")); rec[createdColumn] != nil || rec[prefixColumn] != nil {
				t.Errorf("%s: a new record in %s: %v", name, table, rec)
			}
		}
		if got := changedFiles(files, recordsOf(t, p)); slices.ContainsFunc(got, func(f string) bool { _, old := files[f]; return old }) {
			t.Errorf("%s: new records changed old files: %v", name, got)
		}
		sameAfterRebuild(t, p)
	}
}

// TestReadablePlan: every record of a new plan has a readable id, and its order is the order they were made in.
func TestReadablePlan(t *testing.T) {
	t.Parallel()
	for _, events := range []bool{false, true} {
		p := readablePlan(t, testInfo(t, false), "rag", "")
		p.FieldEvents, p.Origin = events, testOrigin
		form := regexp.MustCompile(fmt.Sprintf(`^RAG-[%s]{%d}$`, codeDigits, codeLen))
		for table, query := range map[string]string{"facts": makeFact, "decisions": makeDecision, "epics": makeEpic, "tickets": makeTicket, "findings": makeFinding} {
			var made []string
			for range 5 { // the times of records made in one millisecond differ too
				made = append(made, one(t, p, query).(string))
			}
			for _, id := range made {
				if !form.MatchString(id) {
					t.Errorf("%s: id %q", table, id)
				}
			}
			for _, state := range []string{"engine", "files"} {
				var got []string
				last := ""
				for _, r := range mustQuery(t, p, "SELECT id, created_at FROM "+table+" ORDER BY rowid").Rows {
					got = append(got, r[0].(string))
					if at := r[1].(string); at <= last || len(at) != len(createdLayout) {
						t.Errorf("%s from the %s: created_at %q after %q", table, state, at, last)
					} else {
						last = at
					}
				}
				if !slices.Equal(got, made) {
					t.Errorf("%s from the %s: %v, want %v", table, state, got, made)
				}
				// A statement that names no order shows it as well.
				if rows := mustQuery(t, p, "SELECT * FROM "+table).Rows; len(rows) != len(made) || rows[0][0] != made[0] || rows[len(rows)-1][0] != made[len(made)-1] {
					t.Errorf("%s from the %s without an order: %v", table, state, rows)
				}
				removeEngine(t, p)
			}
		}
		sameAfterRebuild(t, p)
		if got := one(t, p, "SELECT prefix FROM plan"); got != "RAG" {
			t.Errorf("prefix = %v", got)
		}
	}
}

// TestSeveralRowsKeepTheirOrder: one INSERT makes several records.
func TestSeveralRowsKeepTheirOrder(t *testing.T) {
	t.Parallel()
	p := readablePlan(t, testInfo(t, false), "rag", "")
	mustQuery(t, p, "INSERT INTO facts (topic, fact, source) VALUES ('1', 'f', 's'), ('2', 'f', 's'), ('3', 'f', 's')")
	mustQuery(t, p, "WITH n(i) AS (VALUES (4), (5), (6)) INSERT INTO facts (topic, fact, source) SELECT i, 'f', 's' FROM n ORDER BY i")
	removeEngine(t, p)
	if got := fmt.Sprint(mustQuery(t, p, "SELECT topic FROM facts ORDER BY created_at, id").Rows); got != "[[1] [2] [3] [4] [5] [6]]" {
		t.Error(got)
	}
}

func TestReadablePlanRefusals(t *testing.T) {
	t.Parallel()
	p := readablePlan(t, testInfo(t, false), "rag", "")
	epic := one(t, p, makeEpic).(string)
	const plan = "REPLACE INTO plan (id, title, kind, request, tracker, created_at"
	for query, want := range map[string]string{
		"INSERT INTO epics (id, title, goal, done_when, position) VALUES ('E1', 't', 'g', 'd', 1)":                               "an id for epics is refused",
		"INSERT INTO facts (id, topic, fact, source) VALUES ('RAG-AAAAA', 't', 'f', 's')":                                        "RETURNING id",
		"INSERT INTO facts (id, topic, fact, source) VALUES (7, 't', 'f', 's')":                                                  "an id for facts",
		"INSERT INTO epics (id, title, goal, done_when, position) SELECT lower(id), title, goal, done_when, position FROM epics": "agi makes the ids",
		"UPDATE epics SET id = 'E1'":                                           "changing epics.id is refused",
		"UPDATE epics SET created_at = NULL":                                   "changing epics.created_at is refused",
		"UPDATE plan SET prefix = 'FEX'":                                       "changing plan.prefix is refused",
		plan + ") VALUES (1, 't', 'feat', 'r', 'store', 'now')":                "takes the prefix RAG from the plan",
		plan + ", prefix) VALUES (1, 't', 'feat', 'r', 'store', 'now', 'FEX')": "takes the prefix RAG from the plan",
		"DELETE FROM plan":                                                     "takes the prefix RAG from the plan",
		"DELETE FROM \"" + newerTable + "\"":                                   "writing to needs agi",
	} {
		refuses(t, p, query, want)
	}
	mustQuery(t, p, plan+", prefix) VALUES (1, 'new', 'feat', 'r', 'store', 'now', 'RAG')")
	// A time that somebody gives is not kept.
	at := one(t, p, strings.NewReplacer("(title", "(created_at, title", "('e'", "('1999-01-01', 'e'").Replace(makeEpic))
	if got := one(t, p, "SELECT created_at FROM epics WHERE id = '"+at.(string)+"'"); got.(string) < "2026" {
		t.Errorf("created_at = %v", got)
	}
	if got := one(t, p, "SELECT id FROM epics ORDER BY created_at LIMIT 1"); got != epic {
		t.Errorf("the first epic is %v, want %s", got, epic)
	}
}

// TestDecisionsInALoop: agi refuses to close one, whatever the times are, and one that came with a sync stops no work.
func TestDecisionsInALoop(t *testing.T) {
	t.Parallel()
	p := readablePlan(t, testInfo(t, false), "rag", "")
	var d [4]string
	for i := range d {
		d[i] = one(t, p, makeDecision).(string)
	}
	replace := func(newer, older int) string {
		return fmt.Sprintf("UPDATE decisions SET supersedes = '%s' WHERE id = '%s'", d[older], d[newer])
	}
	if _, err := Query(context.Background(), p, replace(0, 0), Options{}); err == nil || !strings.Contains(err.Error(), "a decision cannot supersede itself") {
		t.Errorf("itself: %v", err)
	}
	mustQuery(t, p, replace(0, 1)) // the clock was wrong when agi made one of them
	mustQuery(t, p, replace(1, 2))
	const loop = "supersede each other in a loop"
	refuses(t, p, replace(2, 0), loop)
	refuses(t, p, "REPLACE INTO decisions (id, topic, question, answer, decided_by, supersedes) VALUES ('"+d[2]+"', 't', 'q', 'a', 'user', '"+d[0]+"')", loop)

	file := filepath.Join(p.Dir, "decisions", d[2]+".json")
	writeFile(t, file, strings.Replace(readFile(t, file), "{", `{"supersedes": "`+d[0]+`",`, 1))
	one(t, p, makeTicket)
	mustQuery(t, p, "UPDATE tickets SET title = 'new'")
	one(t, p, makeDecision)
	mustQuery(t, p, replace(3, 0))
	mustQuery(t, p, "UPDATE decisions SET answer = 'b'")
	mustQuery(t, p, "UPDATE decisions SET supersedes = NULL WHERE id = '"+d[2]+"'")
	refuses(t, p, replace(2, 0), loop)
}

// TestReplaceKeepsThePlace: SQLite gives a record that REPLACE writes again a new rowid, and queries sort by it.
func TestReplaceKeepsThePlace(t *testing.T) {
	t.Parallel()
	p := readablePlan(t, testInfo(t, false), "rag", "")
	want := []any{one(t, p, makeEpic), one(t, p, makeEpic), one(t, p, makeEpic)}
	replace := "REPLACE INTO epics (id, title, goal, done_when, position) SELECT id, title, 'new', done_when, position FROM epics WHERE id IN ('%s', '%s')"
	mustQuery(t, p, fmt.Sprintf(replace, want[0], want[2]))
	want = append(want, one(t, p, makeEpic))
	cacheSQL(t, p, "VACUUM")
	for range 2 {
		var got []any
		for _, r := range mustQuery(t, p, "SELECT id FROM epics ORDER BY rowid").Rows {
			got = append(got, r[0])
		}
		if !slices.Equal(got, want) {
			t.Errorf("epics = %v, want %v", got, want)
		}
		removeEngine(t, p)
	}
}

// TestRecordsKeepTheirTime: REPLACE and an upsert write a record again, and a plan repo brings a deleted one back.
func TestRecordsKeepTheirTime(t *testing.T) {
	t.Parallel()
	p := readablePlan(t, testInfo(t, false), "rag", "")
	p.FieldEvents, p.Origin = true, testOrigin
	id := one(t, p, makeEpic).(string)
	mustQuery(t, p, makeEpic)
	file := filepath.Join(p.Dir, "epics", id+".json")
	made := readFile(t, file)
	for _, query := range []string{
		"INSERT OR REPLACE INTO epics (id, title, goal, done_when, position) VALUES ('%s', 'new', 'g', 'd', 1)",
		"INSERT INTO epics (id, title, goal, done_when, position) VALUES ('%s', 'x', 'g', 'd', 1) ON CONFLICT (id) DO UPDATE SET title = 'newer'",
		"DELETE FROM epics WHERE id = '%s'",
		"INSERT INTO epics (id, title, goal, done_when, position) VALUES ('%s', 'back', 'g', 'd', 1)",
	} {
		mustQuery(t, p, fmt.Sprintf(query, id))
		if got := readFile(t, file); got != made {
			t.Errorf("%s: the record = %s, want %s", query, got, made)
		}
		if strings.HasPrefix(query, "INSERT") {
			if got := one(t, p, "SELECT id FROM epics ORDER BY created_at LIMIT 1"); got != id {
				t.Errorf("%s: the first epic is %v", query, got)
			}
		}
		sameAfterRebuild(t, p)
	}
}

// TestFastClockDoesNotStick: a record of a machine whose clock is years ahead does not date the records after it.
func TestFastClockDoesNotStick(t *testing.T) {
	t.Parallel()
	p := readablePlan(t, testInfo(t, false), "rag", "")
	at := func(id string) string { return one(t, p, "SELECT created_at FROM facts WHERE id = '"+id+"'").(string) }
	move := func(id string, to time.Time) {
		file := filepath.Join(p.Dir, "facts", id+".json")
		writeFile(t, file, strings.Replace(readFile(t, file), at(id), to.UTC().Format(createdLayout), 1))
	}
	hour := one(t, p, makeFact).(string)
	move(hour, time.Now().Add(time.Hour))
	if next := one(t, p, makeFact).(string); at(next) <= at(hour) {
		t.Errorf("%s after %s", at(next), at(hour))
	}
	move(hour, time.Now().AddDate(9, 0, 0))
	if next := one(t, p, makeFact).(string); at(next) >= at(hour) {
		t.Errorf("%s took the time of a wrong clock", at(next))
	}
}

// TestEngineChangesFormat: two branches have a plan with one name, one with readable ids and one without, and
// their checkouts share the engine.
func TestEngineChangesFormat(t *testing.T) {
	t.Parallel()
	old, readable := textPlan(t), readablePlan(t, testInfo(t, false), "rag", "")
	readable.DB = old.DB
	mustQuery(t, old, "SELECT 1")
	columns := columnsOf(t, old)
	one(t, readable, makeFact)
	oldFiles, readableFiles := snapshot(t, old.Dir), snapshot(t, readable.Dir)
	for range 2 {
		if got := one(t, old, "SELECT max(id) FROM decisions"); got != int64(56) {
			t.Errorf("the old plan has decision %v", got)
		}
		if got := columnsOf(t, old); fmt.Sprint(got) != fmt.Sprint(columns) {
			t.Errorf("the engine has %v, want %v", got, columns)
		}
		if got := one(t, readable, "SELECT count(*) FROM facts WHERE id LIKE 'RAG-%'"); got != int64(1) {
			t.Errorf("the new plan has %v facts", got)
		}
	}
	if a, b := changedFiles(oldFiles, snapshot(t, old.Dir)), changedFiles(readableFiles, snapshot(t, readable.Dir)); len(a)+len(b) != 0 {
		t.Errorf("changed %v and %v", a, b)
	}
}

// TestPrefixIsNewInTheProject: the letters differ from those of every plan, also of one that only an engine has.
func TestPrefixIsNewInTheProject(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	info := testInfo(t, true)
	first := readablePlan(t, info, "rag", "")
	one(t, first, makeFact)
	if second := readablePlan(t, info, "rag-time", ""); filePrefix(second.Dir) != "RAT" {
		t.Errorf("the second plan has %s", filePrefix(second.Dir))
	}
	taken := func(prefix string) {
		t.Helper()
		o := newOpts()
		o.Name, o.Prefix = "other", prefix
		_, err := NewPlan(ctx, info, o)
		if e := new(PrefixTakenError); !errors.As(err, &e) || e.Plan != first.ID || e.Prefix != "RAG" {
			t.Errorf("%s: %v", prefix, err)
		}
	}
	taken("rag")
	if err := os.RemoveAll(first.Dir); err != nil { // another branch
		t.Fatal(err)
	}
	taken("RAG")
	if p := readablePlan(t, info, "other", "fex"); filePrefix(p.Dir) != "FEX" {
		t.Errorf("the chosen letters: %s", filePrefix(p.Dir))
	}
}

// TestNoIDOfAnotherPlan: two branches can choose equal letters, so a new id is looked up in both plans, and in the
// events, which know the deleted ones.
func TestNoIDOfAnotherPlan(t *testing.T) {
	t.Parallel()
	main := testInfo(t, false)
	p, other := readablePlan(t, main, "rag", ""), readablePlan(t, testInfo(t, false), "raging", "RAG")
	p.FieldEvents, p.Origin = true, testOrigin
	moved := filepath.Join(filepath.Dir(p.Dir), "raging")
	if err := os.Rename(other.Dir, moved); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(moved, "facts", "RAG-0THER.json"), "{}")
	addEvent(t, p, "00000000000001", "facts", `{"id":"RAG-0GQNE"}`, rowField, "null")
	one(t, p, makeFact)
	for _, id := range []string{"RAG-0THER", "RAG-0GQNE"} {
		if !KnownID(id) {
			t.Errorf("%s could be made again", id)
		}
	}
}

// TestDesignRowsNameAReadableDecision: the design tables have an INTEGER column for a decision.
func TestDesignRowsNameAReadableDecision(t *testing.T) {
	t.Parallel()
	p := readablePlan(t, testInfo(t, false), "rag", "")
	id := one(t, p, makeDecision).(string)
	insert := "INSERT INTO design_requirements (id, statement, origin, decided_by, decision_id) VALUES ('%s', 's', 'not_in_design', 'user', '%s')"
	if _, err := Query(context.Background(), p, fmt.Sprintf(insert, "R1", "RAG-00000"), Options{}); err == nil || !strings.Contains(err.Error(), "FOREIGN KEY") {
		t.Errorf("a decision that is not there: %v", err)
	}
	mustQuery(t, p, fmt.Sprintf(insert, "R1", id))
	for range 2 {
		if got := one(t, p, "SELECT d.id FROM design_requirements r JOIN decisions d ON d.id = r.decision_id"); got != id {
			t.Errorf("the decision = %v, want %s", got, id)
		}
		removeEngine(t, p)
	}
}

// TestLostPrefix: somebody took the line out of plan.json, and the message says what to put back.
func TestLostPrefix(t *testing.T) {
	t.Parallel()
	p := readablePlan(t, testInfo(t, false), "rag", "")
	one(t, p, makeEpic)
	file := filepath.Join(p.Dir, PlanJSON)
	text, line := readFile(t, file), "  \"prefix\": \"RAG\",\n"
	writeFile(t, file, strings.Replace(text, line, "", 1))
	if _, err := Query(context.Background(), p, "SELECT 1", Options{}); err == nil || !strings.Contains(err.Error(), "plan.json has lost the letters of the plan: put the line \"prefix\": \"RAG\" back in it") {
		t.Errorf("without the prefix: %v", err)
	}
	writeFile(t, file, text)
	one(t, p, makeEpic)
}

// TestReadablePlanExports: an export has all of the plan, and is a store of its own that can be read.
func TestReadablePlanExports(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := readablePlan(t, testInfo(t, false), "rag", "")
	for _, query := range []string{makeFact, makeDecision, makeEpic, makeTicket, makeFinding} {
		one(t, p, query)
	}
	out := filepath.Join(t.TempDir(), "x.sqlite")
	if _, err := ExportPlan(ctx, p, out); err != nil {
		t.Fatal(err)
	}
	db, err := Open(out)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	dir := t.TempDir()
	if _, err := WriteRecordDir(ctx, db, dir); err != nil {
		t.Fatal(err)
	}
	removeEngine(t, p) // it is in the folder of the plan
	if got, want := readTree(t, dir), readTree(t, p.Dir); len(want) != 6 || !maps.Equal(got, want) {
		t.Errorf("the export has %v, want %v", got, want)
	}
}

// TestImportOfAReadablePlan brings what an engine alone knows to the files, as for any plan.
func TestImportOfAReadablePlan(t *testing.T) {
	t.Parallel()
	info := testInfo(t, false)
	p := readablePlan(t, info, "rag", "")
	id := one(t, p, makeTicket).(string)
	cacheSQL(t, p, "UPDATE tickets SET title = 'outside' WHERE id = ?", id)
	if _, err := ImportPlan(context.Background(), info.Root, p); err != nil {
		t.Fatal(err)
	}
	if rec := jsonFile(t, filepath.Join(p.Dir, "tickets", id+".json")); rec["title"] != "outside" || rec[createdColumn] == nil {
		t.Errorf("record = %v", rec)
	}
	sameAfterRebuild(t, p)
}
