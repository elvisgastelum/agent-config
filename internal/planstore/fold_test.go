package planstore

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/items/design"
)

// eventPlan is textPlan as a plan repo opens it: every change is an event.
func eventPlan(t *testing.T) Plan {
	t.Helper()
	p := textPlan(t)
	p.FieldEvents = true
	return p
}

// addEvent writes one event file by hand, as a pull from another machine would.
func addEvent(t *testing.T, p Plan, id, table, key, field, value string) {
	t.Helper()
	writeFile(t, filepath.Join(p.Dir, "progress", "events", id+".json"),
		fmt.Sprintf(`{"field":%q,"key":%s,"table":%q,"time":"2026-01-01T00:00:00.000Z","value":%s}`, field, key, table, value))
}

// planRows is every row of the plan as text, by table, for comparing two states.
func planRows(t *testing.T, p Plan) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, table := range KnownTables() {
		res := mustQuery(t, p, "SELECT * FROM "+table)
		k, _ := kindOf(table)
		rows := make([]string, len(res.Rows))
		for i, r := range res.Rows {
			r = slices.Clone(r)
			for c := len(r) - 1; c >= 0; c-- {
				if r[c] == nil && slices.Contains(k.Extra, res.Columns[c]) {
					r = slices.Delete(r, c, c+1) // the engine has these columns only when it needs them
				}
			}
			rows[i] = fmt.Sprintf("%#v", r)
		}
		sort.Strings(rows)
		out[table] = strings.Join(rows, "\n")
	}
	return out
}

// sameAfterRebuild checks that the files alone hold what the engine shows.
func sameAfterRebuild(t *testing.T, p Plan) {
	t.Helper()
	before := planRows(t, p)
	removeEngine(t, p)
	if after := planRows(t, p); !reflect.DeepEqual(before, after) {
		t.Errorf("a rebuild from the files changed the plan:\n%v\nwant\n%v", after, before)
	}
}

func one(t *testing.T, p Plan, query string) any {
	t.Helper()
	res := mustQuery(t, p, query)
	if len(res.Rows) != 1 || len(res.Rows[0]) != 1 {
		t.Fatalf("%s: rows = %v, want one value", query, res.Rows)
	}
	return res.Rows[0][0]
}

// TestEveryColumnIsListed fails when a column is added to the schema without deciding whether it
// can change: it is a key, in Kind.Mutable, or one of the fixed columns here.
func TestEveryColumnIsListed(t *testing.T) {
	t.Parallel()
	fixed := map[string][]string{
		"plan":      {"created_at"},
		"decisions": {"topic", "question", "answer", "why", "decided_by", "actor", "repo", "session", "scope", "supersedes"},
	}
	p := eventPlan(t) // it has the extra columns
	for _, k := range Kinds() {
		var cols []string
		for _, r := range mustQuery(t, p, "SELECT name FROM pragma_table_info('"+k.Table+"')").Rows {
			cols = append(cols, r[0].(string))
		}
		var listed []string
		listed = append(append(append(listed, k.Key...), k.Mutable...), fixed[k.Table]...)
		if k.Body {
			listed = append(listed, bodyColumn)
		}
		sort.Strings(cols)
		sort.Strings(listed)
		if !reflect.DeepEqual(cols, listed) {
			t.Errorf("%s has the columns %v, listed are %v", k.Table, cols, listed)
		}
		for _, c := range k.Progress {
			if !slices.Contains(k.Mutable, c) {
				t.Errorf("%s.%s is progress and not mutable", k.Table, c)
			}
		}
	}
	for table, field := range map[string]string{"findings": "status", "plan": "status"} {
		if k, _ := kindOf(table); !slices.Contains(k.Mutable, field) {
			t.Errorf("%s.%s is not mutable", table, field)
		}
	}
}

func TestEventsFoldOverTheRecord(t *testing.T) {
	t.Parallel()
	p := textPlan(t)
	addEvent(t, p, "0000000000000b", "tickets", `{"id":"T1"}`, "title", `"older"`)
	addEvent(t, p, "0000000000000c", "tickets", `{"id":"T1"}`, "title", `"newer"`)
	addEvent(t, p, "0000000000000d", "findings", `{"id":1}`, "status", `"resolved"`)
	addEvent(t, p, "0000000000000e", "plan", `{"id":1}`, "status", `"written"`)
	addEvent(t, p, "0000000000000f", "tickets", `{"id":"T1"}`, "status", `"done"`)
	res := mustQuery(t, p, "SELECT title, outcome, done_when, touches, status FROM tickets ORDER BY id")
	want := [][]any{{"newer", "o", "d", "x", "done"}, {"t", "o", "d", "x", "todo"}}
	if !reflect.DeepEqual(res.Rows, want) {
		t.Errorf("tickets = %v, want %v", res.Rows, want)
	}
	res = mustQuery(t, p, "SELECT f.status, f.detail, p.status, p.title, p.request FROM findings f, plan p")
	if want := [][]any{{"resolved", "d", "written", "P <&>", "r"}}; !reflect.DeepEqual(res.Rows, want) {
		t.Errorf("finding and plan = %v, want %v", res.Rows, want)
	}
	// An event pulled later applies to an engine that is already there.
	addEvent(t, p, "0000000000000g", "epics", `{"id":"E1"}`, "goal", `"pulled"`)
	if got := one(t, p, "SELECT goal || title FROM epics"); got != "pulledt" {
		t.Errorf("epic = %v, want the pulled goal and the title of the record", got)
	}
}

// TestRecordProgressIsTheBase: a progress field a record file does hold is the base, and rewriting
// the file keeps it.
func TestRecordProgressIsTheBase(t *testing.T) {
	t.Parallel()
	p := textPlan(t)
	path := filepath.Join(p.Dir, "tickets", "T1.json")
	writeFile(t, path, strings.Replace(readFile(t, path), "{", `{"status": "done",`, 1))
	if got := one(t, p, "SELECT status FROM tickets WHERE id = 'T1'"); got != "done" {
		t.Errorf("status = %v, want the record's", got)
	}
	mustQuery(t, p, "UPDATE tickets SET title = 'new' WHERE id = 'T1'")
	if n := len(eventPaths(snapshot(t, p.Dir))); n != 0 {
		t.Errorf("the title change wrote %d events, want none", n)
	}
	sameAfterRebuild(t, p)
	if got := one(t, p, "SELECT title || status FROM tickets WHERE id = 'T1'"); got != "newdone" {
		t.Errorf("T1 = %v, want newdone", got)
	}
}

// TestFieldEventsOff: without FieldEvents a plan writes what v0.36.0 writes: record files for
// record changes, no file for a deleted record, and events for progress only.
func TestFieldEventsOff(t *testing.T) {
	t.Parallel()
	p := textPlan(t)
	for _, q := range []string{
		"UPDATE tickets SET title = 'new', epic_id = NULL WHERE id = 'T1'",
		"UPDATE plan SET status = 'review'",
		"UPDATE findings SET status = 'resolved'",
		"UPDATE decisions SET answer = 'b'",
		"DELETE FROM blocks",
		"DELETE FROM tickets WHERE id = 'T2'",
	} {
		mustQuery(t, p, q)
	}
	files := snapshot(t, p.Dir)
	if got := eventPaths(files); len(got) != 0 {
		t.Errorf("events = %v, want none", got)
	}
	for _, gone := range []string{"tickets/T2.json", "blocks/T1--T2.json"} {
		if _, ok := files[gone]; ok {
			t.Errorf("%s is still there", gone)
		}
	}
	sameAfterRebuild(t, p)
}

func TestFieldEventsWrite(t *testing.T) {
	t.Parallel()
	p := eventPlan(t)
	mustQuery(t, p, "SELECT 1")
	ageFiles(t, p.Dir)
	start := snapshot(t, p.Dir)
	for _, q := range []string{
		"UPDATE tickets SET title = 'new', status = 'done', epic_id = NULL WHERE id = 'T1'",
		"UPDATE plan SET status = 'review'",
		"UPDATE findings SET status = 'resolved', resolution = 'r'",
		"UPDATE facts SET fact = 'g'",
		"DELETE FROM blocks",
		"DELETE FROM tickets WHERE id = 'T2'",
	} {
		mustQuery(t, p, q)
	}
	now := snapshot(t, p.Dir)
	changed := changedFiles(start, now)
	if len(changed) != 9 || !reflect.DeepEqual(changed, eventPaths(now)) {
		t.Errorf("changed %v, want nine new events and no record file", changed)
	}
	sameAfterRebuild(t, p)
	if n := one(t, p, "SELECT (SELECT count(*) FROM tickets) * 10 + (SELECT count(*) FROM blocks)"); n != int64(10) {
		t.Errorf("tickets and blocks = %v, want one ticket and no block", n)
	}

	// A new record gets its file, and later changes to it are events.
	mustQuery(t, p, "INSERT INTO tickets (id, title, outcome, done_when, size, touches, status) VALUES ('T3', 'a', 'o', 'd', 'P1', 'x', 'in_progress')")
	path := filepath.Join(p.Dir, "tickets", "T3.json")
	made := readFile(t, path)
	mustQuery(t, p, "UPDATE tickets SET title = 'b' WHERE id = 'T3'")
	if readFile(t, path) != made {
		t.Error("the change rewrote the record file")
	}
	// A deleted record can come back, with other values.
	mustQuery(t, p, "INSERT INTO tickets (id, title, outcome, done_when, size, touches) VALUES ('T2', 'back', 'o', 'd', 'P2', 'x')")
	mustQuery(t, p, "INSERT INTO blocks (blocker, blocked) VALUES ('T1', 'T2')")
	sameAfterRebuild(t, p)
	if got := one(t, p, "SELECT group_concat(id || title || status) FROM (SELECT * FROM tickets ORDER BY id)"); got != "T1newdone,T2backtodo,T3bin_progress" {
		t.Errorf("tickets = %v", got)
	}
	if n := one(t, p, "SELECT count(*) FROM blocks"); n != int64(1) {
		t.Errorf("blocks = %v, want the one that came back", n)
	}
}

func TestFieldEventsRefuseFixedFields(t *testing.T) {
	t.Parallel()
	p := eventPlan(t)
	mustQuery(t, p, "SELECT 1")
	before := snapshot(t, p.Dir)
	for _, q := range []string{"UPDATE decisions SET answer = 'b'", "UPDATE plan SET created_at = 'x'"} {
		if _, err := Query(context.Background(), p, q, Options{}); !errors.Is(err, ErrFixedField) {
			t.Errorf("%s: err = %v, want ErrFixedField", q, err)
		}
	}
	if got := changedFiles(before, snapshot(t, p.Dir)); len(got) != 0 {
		t.Errorf("files changed: %v", got)
	}
	if got := one(t, p, "SELECT answer FROM decisions"); got != "a" {
		t.Errorf("answer = %v, want a", got)
	}
	mustQuery(t, p, "DELETE FROM decisions")
	sameAfterRebuild(t, p)
}

// TestDeleteBesideNewBlock is the race that used to make the plan unreadable: one branch deletes a
// ticket while another adds a block and a finding that name it.
func TestDeleteBesideNewBlock(t *testing.T) {
	t.Parallel()
	for _, tombstone := range []bool{true, false} {
		t.Run(fmt.Sprintf("tombstone=%v", tombstone), func(t *testing.T) {
			repo := t.TempDir()
			p := Plan{ID: "12-2026/text", Month: "12-2026", Slug: "text", Format: FormatText, FieldEvents: tombstone, Origin: testOrigin,
				Dir: filepath.Join(repo, ".plans", "12-2026", "text"), DB: filepath.Join(t.TempDir(), "plan.sqlite")}
			db := applied(t)
			seedPlan(t, db)
			mustExec(t, db, "INSERT INTO tickets (id, epic_id, title, outcome, done_when, size, touches) VALUES ('T3', 'E1', 't', 'o', 'd', 'P2', 'x')")
			if _, err := WriteRecordDir(context.Background(), db, p.Dir); err != nil {
				t.Fatal(err)
			}
			commit := func(msg string) {
				gitCmd(t, repo, "add", "-A")
				gitCmd(t, repo, "commit", "-m", msg)
				removeEngine(t, p) // another clone has its own engine
			}
			gitCmd(t, repo, "init", "-b", "main")
			commit("base")
			gitCmd(t, repo, "checkout", "-b", "deletes")
			mustQuery(t, p, "DELETE FROM tickets WHERE id = 'T3'")
			commit("deletes")
			gitCmd(t, repo, "checkout", "-b", "adds", "main")
			mustQuery(t, p, "INSERT INTO blocks (blocker, blocked) VALUES ('T3', 'T2')")
			mustQuery(t, p, "UPDATE findings SET ticket_id = 'T3'")
			commit("adds")
			gitCmd(t, repo, "merge", "--no-edit", "deletes") // fails the test on a conflict

			want := []SetAside{
				{Table: "blocks", Key: map[string]any{"blocker": "T3", "blocked": "T2"}, Field: "blocker", Value: "T3", Parent: "tickets", Deleted: tombstone, Row: true},
				{Table: "findings", Key: map[string]any{"id": int64(1)}, Field: "ticket_id", Value: "T3", Parent: "tickets", Deleted: tombstone},
			}
			for range 2 { // from the files, then from the engine
				if res := mustQuery(t, p, "SELECT id FROM tickets ORDER BY id"); len(res.Rows) != 2 || !reflect.DeepEqual(res.SetAside, want) {
					t.Fatalf("tickets = %v, set aside = %+v, want T1 and T2, and %+v", res.Rows, res.SetAside, want)
				}
			}
			if n := one(t, p, "SELECT count(*) FROM blocks"); n != int64(1) {
				t.Errorf("blocks = %v, want the one of T1 and T2", n)
			}
			rep, err := ExportPlan(context.Background(), p, filepath.Join(t.TempDir(), "out.sqlite"))
			if err != nil || !reflect.DeepEqual(rep.SetAside, want) {
				t.Errorf("export: %+v, %v", rep.SetAside, err)
			}

			// A write beside them leaves them alone, also in the rewritten file.
			before := snapshot(t, p.Dir)
			mustQuery(t, p, "UPDATE findings SET detail = 'changed'")
			got := changedFiles(before, snapshot(t, p.Dir))
			if len(got) != 1 || (got[0] == "findings/1.json") == tombstone {
				t.Errorf("the write changed %v, want one file of the finding", got)
			}
			if body := readFile(t, filepath.Join(p.Dir, "findings", "1.json")); !strings.Contains(body, `"T3"`) && !tombstone {
				t.Errorf("the finding lost its reference: %s", body)
			}
			sameAfterRebuild(t, p)

			// Once the ticket is back, so are the references, at once and after a rebuild.
			mustQuery(t, p, "INSERT INTO tickets (id, epic_id, title, outcome, done_when, size, touches) VALUES ('T3', 'E1', 'back', 'o', 'd', 'P2', 'x')")
			res := mustQuery(t, p, "SELECT count(*), (SELECT ticket_id FROM findings) FROM blocks")
			if res.Rows[0][0] != int64(2) || res.Rows[0][1] != "T3" || len(res.SetAside) != 0 {
				t.Errorf("after the ticket came back: %v, set aside %+v", res.Rows, res.SetAside)
			}
			sameAfterRebuild(t, p)
		})
	}
}

// TestSetAsideCascades: leaving out a record leaves out the records that need it.
func TestSetAsideCascades(t *testing.T) {
	t.Parallel()
	p := textPlan(t)
	writeFile(t, filepath.Join(p.Dir, "design_elements", "D1.json"), `{"id":"D1","design_id":"GONE","node_id":"n","kind":"screen","label":"l"}`)
	writeFile(t, filepath.Join(p.Dir, "design_states", "D1--empty.json"), `{"screen_id":"D1","state":"empty","source":"node"}`)
	res := mustQuery(t, p, "SELECT (SELECT count(*) FROM design_elements) + (SELECT count(*) FROM design_states)")
	if res.Rows[0][0] != int64(0) || len(res.SetAside) != 2 || !res.SetAside[0].Row || !res.SetAside[1].Row {
		t.Errorf("rows = %v, set aside = %+v, want both records left out", res.Rows, res.SetAside)
	}
	if got, want := res.SetAside[0].String(), "design_elements D1: design_id names the missing design_designs GONE; the record is left out"; got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
	mustQuery(t, p, "UPDATE tickets SET title = 'x'")
	if _, err := os.Stat(filepath.Join(p.Dir, "design_states", "D1--empty.json")); err != nil {
		t.Errorf("the write removed a set aside record: %v", err)
	}
}

// TestTombstoneBeatsLaterEdit: a change to a deleted record does not bring it back.
func TestTombstoneBeatsLaterEdit(t *testing.T) {
	t.Parallel()
	p := eventPlan(t)
	mustQuery(t, p, "DELETE FROM findings")
	mustQuery(t, p, "SELECT 1")
	addEvent(t, p, "zzzzzzzzzzzzz0", "findings", `{"id":1}`, "detail", `"late"`)
	if n := one(t, p, "SELECT count(*) FROM findings"); n != int64(0) {
		t.Errorf("findings = %v, want none", n)
	}
	// Without FieldEvents the tombstone still counts and its file stays through other writes.
	p.FieldEvents = false
	mustQuery(t, p, "UPDATE facts SET fact = 'g'")
	if _, err := os.Stat(filepath.Join(p.Dir, "findings", "1.json")); err != nil {
		t.Error(err)
	}
	sameAfterRebuild(t, p)
}

// TestEngineOfAnOlderRelease: v0.36.0 leaves the fold row alone when it writes, so the row no
// longer goes with the records and the engine is loaded again.
func TestEngineOfAnOlderRelease(t *testing.T) {
	t.Parallel()
	p := textPlan(t)
	mustQuery(t, p, "SELECT 1")
	mustQuery(t, p, "SELECT 1")
	cacheSQL(t, p, `UPDATE agi_cache SET value = '{"records":"old","set_aside":[{"table":"blocks","key":{"blocker":"T1","blocked":"T2"},"row":true}]}' WHERE key = 'fold'`)
	if res := mustQuery(t, p, "SELECT count(*) FROM blocks"); res.Rows[0][0] != int64(1) || len(res.SetAside) != 0 {
		t.Errorf("rows = %v, set aside = %+v, want nothing set aside", res.Rows, res.SetAside)
	}
	if got := one(t, p, "SELECT count(*) FROM agi_cache WHERE key = 'fold' AND value LIKE '%\"old\"%'"); got != int64(0) {
		t.Error("the fold row was not replaced")
	}
}

// TestImportPlanFieldEvents: changes made to the engine outside agi run query come in as events and
// tombstones, and importing again changes nothing.
func TestImportPlanFieldEvents(t *testing.T) {
	t.Parallel()
	info, p := jsonPlanWithEngine(t)
	p.FieldEvents, p.Origin = true, testOrigin
	before := snapshot(t, p.Dir)
	cacheSQL(t, p, "UPDATE tickets SET title = 'outside' WHERE id = 'T1'")
	cacheSQL(t, p, "DELETE FROM blocks")
	rep, err := ImportPlan(context.Background(), info.Root, p)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Events != 2 || rep.Written != 0 || rep.Removed != 0 {
		t.Errorf("report = %+v, want two events and no record file", rep)
	}
	for _, name := range changedFiles(before, snapshot(t, p.Dir)) {
		if strings.HasSuffix(name, ".json") && !strings.HasPrefix(name, EventsDir) {
			t.Errorf("import changed %s", name)
		}
	}
	for _, fieldEvents := range []bool{true, false} {
		p.FieldEvents = fieldEvents
		if rep, err := ImportPlan(context.Background(), info.Root, p); err != nil || !rep.InSync {
			t.Errorf("importing again with FieldEvents %v: %+v, %v", fieldEvents, rep, err)
		}
	}
	sameAfterRebuild(t, p)
	if got := one(t, p, "SELECT title FROM tickets WHERE id = 'T1'"); got != "outside" {
		t.Errorf("title = %v", got)
	}
}

// TestRandomWritesSurviveARebuild runs random writes, switching FieldEvents, and checks that the
// files alone always hold what the engine shows.
func TestRandomWritesSurviveARebuild(t *testing.T) {
	t.Parallel()
	const seed = 51
	r := rand.New(rand.NewSource(seed))
	p := textPlan(t)
	ticket := func() string { return fmt.Sprintf("'T%d'", 1+r.Intn(4)) }
	for i := range 40 {
		p.FieldEvents = r.Intn(3) > 0
		var q string
		switch r.Intn(9) {
		case 0:
			q = "DELETE FROM tickets WHERE id = " + ticket()
		case 1:
			q = "DELETE FROM blocks WHERE blocker = " + ticket()
		case 2:
			q = fmt.Sprintf("INSERT OR IGNORE INTO blocks (blocker, blocked) VALUES (%s, %s)", ticket(), ticket())
		case 3:
			q = fmt.Sprintf("INSERT OR REPLACE INTO tickets (id, title, outcome, done_when, size, touches) VALUES (%s, 'i%d', 'o', 'd', 'P1', 'x')", ticket(), i)
		case 4:
			q = fmt.Sprintf("UPDATE tickets SET title = 'u%d', status = 'done' WHERE id = %s", i, ticket())
		case 5:
			q = fmt.Sprintf("UPDATE findings SET detail = 'd%d', ticket_id = (SELECT min(id) FROM tickets)", i)
		case 6:
			q = fmt.Sprintf("INSERT OR IGNORE INTO findings (id, kind, lens, detail, why) VALUES (1, 'gap', 'l', 'n%d', 'w')", i)
		case 7:
			q = "DELETE FROM decisions WHERE id = 2"
		case 8:
			q = "INSERT OR IGNORE INTO decisions (id, topic, question, answer, decided_by) VALUES (2, 't', 'q', 'a', 'user')"
		}
		if _, err := Query(context.Background(), p, q, Options{}); err != nil && !strings.Contains(err.Error(), "constraint") && !strings.Contains(err.Error(), "foreign key") {
			t.Fatalf("seed %d, step %d, %s: %v", seed, i, q, err)
		}
		if i%4 == 3 {
			sameAfterRebuild(t, p)
		}
		if t.Failed() {
			t.Fatalf("seed %d, step %d: %s", seed, i, q)
		}
	}
}

// olderRelease changes the engine the way agi v0.36.0 does when it writes: it stores new hashes and
// leaves the fold row alone.
func olderRelease(t *testing.T, p Plan, stmts ...string) {
	t.Helper()
	for _, q := range stmts {
		cacheSQL(t, p, q)
	}
	db, err := OpenCache(p.DB)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	render, _, err := renderRecords(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	knowledge, err := knowledgeHash(context.Background(), db, render)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, "UPDATE agi_cache SET value = ? WHERE key = 'knowledge'", knowledge)
}

// TestOlderReleaseKeepsTheRecordBase: a record holds a progress value, which v0.36.0 ignores and
// resets in the engine. No event may turn that reset into the plan's value.
func TestOlderReleaseKeepsTheRecordBase(t *testing.T) {
	t.Parallel()
	info, p := jsonPlanWithEngine(t)
	path := filepath.Join(p.Dir, "tickets", "T1.json")
	writeFile(t, path, strings.Replace(readFile(t, path), "{", `{"status": "done",`, 1))
	reset := "UPDATE tickets SET status = 'todo' WHERE id = 'T1'"
	events := len(eventPaths(snapshot(t, p.Dir)))
	check := func(step string) {
		t.Helper()
		if got := one(t, p, "SELECT status FROM tickets WHERE id = 'T1'"); got != "done" {
			t.Errorf("%s: status = %v, want the record's", step, got)
		}
		if n := len(eventPaths(snapshot(t, p.Dir))); n != events {
			t.Errorf("%s: %d events, want %d", step, n, events)
		}
	}
	// The events of the fixture set the status; drop them so the record's value shows.
	if err := os.RemoveAll(filepath.Join(p.Dir, "progress")); err != nil {
		t.Fatal(err)
	}
	removeEngine(t, p)
	events = 0
	check("start")
	olderRelease(t, p, reset)
	mustQuery(t, p, "UPDATE tickets SET title = 'new' WHERE id = 'T2'")
	check("query")
	olderRelease(t, p, reset)
	if _, err := ImportPlan(context.Background(), info.Root, p); err != nil {
		t.Fatal(err)
	}
	check("import")
	olderRelease(t, p, reset)
	cacheSQL(t, p, "UPDATE tickets SET title = 'outside' WHERE id = 'T2'")
	if _, err := ImportPlan(context.Background(), info.Root, p); err != nil {
		t.Fatal(err)
	}
	check("import of a changed engine")
}

// TestSetAsideHidesTheEngineFromOlderReleases: v0.36.0 compares the stored records hash with the
// files; a match would let it write an engine without the set aside records back to them.
func TestSetAsideHidesTheEngineFromOlderReleases(t *testing.T) {
	t.Parallel()
	info, p := jsonPlanWithEngine(t)
	if err := os.Remove(filepath.Join(p.Dir, "epics", "E1.json")); err != nil {
		t.Fatal(err)
	}
	if res := mustQuery(t, p, "SELECT 1"); len(res.SetAside) != 2 {
		t.Fatalf("set aside = %+v, want the epic of T1 and T2", res.SetAside)
	}
	files, err := recordFiles(p.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := one(t, p, "SELECT value FROM agi_cache WHERE key = 'records'"); got == hashFiles(files) {
		t.Error("v0.36.0 would take the engine as complete")
	}
	before := snapshot(t, p.Dir)
	rep, err := ImportPlan(context.Background(), info.Root, p)
	if err != nil || len(rep.SetAside) != 2 || rep.Written != 0 || rep.Removed != 0 || rep.Events != 0 {
		t.Errorf("import = %+v, %v, want nothing written", rep, err)
	}
	if got := changedJSON(before, snapshot(t, p.Dir)); len(got) != 0 {
		t.Errorf("import changed %v", got)
	}
}

func TestNewRowCannotReplaceASetAsideRecord(t *testing.T) {
	t.Parallel()
	for _, fieldEvents := range []bool{true, false} {
		p := textPlan(t)
		p.FieldEvents = fieldEvents
		writeFile(t, filepath.Join(p.Dir, "design_designs", "D2.json"), `{"id":"D2","url":"u","file_key":"f","scope_kind":"page","name":"n"}`)
		writeFile(t, filepath.Join(p.Dir, "design_elements", "L1.json"), `{"id":"L1","design_id":"GONE","node_id":"n","kind":"screen","label":"l"}`)
		mustQuery(t, p, "SELECT 1")
		before := snapshot(t, p.Dir)
		_, err := Query(context.Background(), p, "INSERT INTO design_elements (id, design_id, node_id, kind, label) VALUES ('L1', 'D2', 'n', 'screen', 'new')", Options{})
		if err == nil || !strings.Contains(err.Error(), "set aside") {
			t.Errorf("err = %v, want one naming the set aside record", err)
		}
		if got := changedFiles(before, snapshot(t, p.Dir)); len(got) != 0 {
			t.Errorf("files changed: %v", got)
		}
	}
}

// TestEventsThatBreakARuleTogether: one branch defers an element and another clears its reason.
func TestEventsThatBreakARuleTogether(t *testing.T) {
	t.Parallel()
	p := eventPlan(t)
	writeFile(t, filepath.Join(p.Dir, "design_designs", "D1.json"), `{"id":"D1","url":"u","file_key":"f","scope_kind":"page","name":"n","checked_at":"2026-01-01"}`)
	writeFile(t, filepath.Join(p.Dir, "design_elements", "L1.json"), `{"id":"L1","design_id":"D1","node_id":"n","kind":"screen","label":"l","reason":"why"}`)
	addEvent(t, p, "0000000000000b", "design_elements", `{"id":"L1"}`, "status", `"deferred"`)
	addEvent(t, p, "0000000000000c", "design_elements", `{"id":"L1"}`, "reason", `null`)
	addEvent(t, p, "0000000000000d", "design_elements", `{"id":"L1"}`, "label", `"newest"`)
	state := "SELECT status || ' ' || coalesce(reason, 'NULL') || ' ' || label FROM design_elements"
	want := []SetAside{{Table: "design_elements", Key: map[string]any{"id": "L1"}, Field: "reason", Reads: "why"}}
	for range 2 {
		if res := mustQuery(t, p, state); res.Rows[0][0] != "deferred why newest" || !reflect.DeepEqual(res.SetAside, want) {
			t.Fatalf("element = %v, set aside = %+v, want %+v", res.Rows, res.SetAside, want)
		}
	}
	// A write to another record leaves it alone. One to this record keeps what it leaves.
	n := len(eventPaths(snapshot(t, p.Dir)))
	mustQuery(t, p, "UPDATE facts SET fact = 'x'")
	if got := len(eventPaths(snapshot(t, p.Dir))); got != n+1 {
		t.Errorf("%d new events, want 1", got-n)
	}
	if res := mustQuery(t, p, "SELECT 1"); !reflect.DeepEqual(res.SetAside, want) {
		t.Errorf("set aside = %+v, want %+v", res.SetAside, want)
	}
	mustQuery(t, p, "UPDATE design_elements SET status = 'out_of_scope'")
	if res := mustQuery(t, p, state); res.Rows[0][0] != "out_of_scope why newest" || len(res.SetAside) != 0 {
		t.Errorf("element = %v, set aside = %+v, want the row the write left", res.Rows, res.SetAside)
	}
	sameAfterRebuild(t, p)
}

// TestWriteSettlesAHeldEvent: whatever a write changes in a record with a held event, and however
// the change is stored, the record stays as the write left it.
func TestWriteSettlesAHeldEvent(t *testing.T) {
	t.Parallel()
	const state = "SELECT status || ' ' || coalesce(decided_by, 'NULL') || ' ' || scope FROM design_gates"
	for _, fieldEvents := range []bool{true, false} {
		for set, want := range map[string]string{
			"decided_by = 'recommendation'":        "passed recommendation s",
			"scope = 'other'":                      "passed check other",
			"status = 'waived', decided_by='user'": "waived user s",
		} {
			t.Run(fmt.Sprintf("%s, FieldEvents %v", set, fieldEvents), func(t *testing.T) {
				p := textPlan(t)
				p.FieldEvents = fieldEvents
				writeFile(t, filepath.Join(p.Dir, "design_gates", "1.json"), `{"id":1,"gate":"`+design.GateIDs[0]+`","scope":"s","status":"passed","decided_by":"user","at":"2026-01-01"}`)
				addEvent(t, p, "0000000000000b", "design_gates", `{"id":1}`, "decided_by", `"check"`)
				addEvent(t, p, "0000000000000c", "design_gates", `{"id":1}`, "status", `"waived"`)
				if got := one(t, p, state); got != "passed check s" {
					t.Fatalf("gate = %v, want the waiver held back", got)
				}
				mustQuery(t, p, "UPDATE design_gates SET "+set)
				if got := one(t, p, state); got != want {
					t.Errorf("gate = %v, want %v", got, want)
				}
				sameAfterRebuild(t, p)
			})
		}
	}
}

// TestComputedDefaultIsKept: a record file without checked_at reads the time it was loaded; a write
// keeps the value the engine shows.
func TestComputedDefaultIsKept(t *testing.T) {
	t.Parallel()
	p := eventPlan(t)
	writeFile(t, filepath.Join(p.Dir, "design_designs", "D1.json"), `{"id":"D1","url":"u","file_key":"f","scope_kind":"page","name":"n"}`)
	mustQuery(t, p, "UPDATE design_designs SET checked_at = '2020-01-01'")
	if got := one(t, p, "SELECT checked_at FROM design_designs"); got != "2020-01-01" {
		t.Errorf("checked_at = %v", got)
	}
	sameAfterRebuild(t, p)
}

// TestImportOfNothingNewWritesNothing: a finding with both a set aside reference and an event.
func TestImportOfNothingNewWritesNothing(t *testing.T) {
	t.Parallel()
	info, p := jsonPlanWithEngine(t)
	writeFile(t, filepath.Join(p.Dir, "findings", "9.json"), `{"id":9,"kind":"gap","lens":"l","detail":"d","why":"w","recommendation":null,"status":"open","resolution":null,"ticket_id":"GONE"}`)
	addEvent(t, p, "0000000000000b", "findings", `{"id":9}`, "detail", `"pulled"`)
	if res := mustQuery(t, p, "SELECT detail FROM findings WHERE id = 9"); res.Rows[0][0] != "pulled" || len(res.SetAside) != 1 {
		t.Fatalf("finding = %v, set aside = %+v", res.Rows, res.SetAside)
	}
	before := snapshot(t, p.Dir)
	rep, err := ImportPlan(context.Background(), info.Root, p)
	if got := changedJSON(before, snapshot(t, p.Dir)); err != nil || !rep.InSync || len(got) != 0 {
		t.Errorf("import = %+v, %v, changed %v, want nothing", rep, err, got)
	}
}

// TestImportBeatsAPulledEvent: a change made to the engine outside agi run query wins over an event
// that was pulled meanwhile, also in a plan whose changes rewrite the record files.
func TestImportBeatsAPulledEvent(t *testing.T) {
	t.Parallel()
	info, p := jsonPlanWithEngine(t)
	// A record file without the column, as a plan made before the column was added.
	path := filepath.Join(p.Dir, "findings", "1.json")
	writeFile(t, path, strings.Replace(readFile(t, path), `  "resolution": null,`+"\n", "", 1))
	mustQuery(t, p, "SELECT 1")
	cacheSQL(t, p, "UPDATE findings SET resolution = 'outside'")
	addEvent(t, p, "0000000000000d", "findings", `{"id":1}`, "resolution", `"pulled"`)
	cacheSQL(t, p, "UPDATE tickets SET title = 'outside' WHERE id = 'T1'")
	addEvent(t, p, "0000000000000b", "tickets", `{"id":"T1"}`, "title", `"pulled"`)
	addEvent(t, p, "0000000000000c", "tickets", `{"id":"T2"}`, "title", `"pulled"`)
	if _, err := ImportPlan(context.Background(), info.Root, p); err != nil {
		t.Fatal(err)
	}
	if got := one(t, p, "SELECT group_concat(title) FROM (SELECT title FROM tickets ORDER BY id)"); got != "outside,pulled" {
		t.Errorf("titles = %v, want outside,pulled", got)
	}
	if got := one(t, p, "SELECT resolution FROM findings"); got != "outside" {
		t.Errorf("resolution = %v, want outside", got)
	}
	sameAfterRebuild(t, p)
}

func TestFilesThatDifferOnlyInCaseAreRefused(t *testing.T) {
	t.Parallel()
	p := eventPlan(t)
	mustQuery(t, p, "DELETE FROM blocks")
	mustQuery(t, p, "DELETE FROM tickets WHERE id = 'T1'")
	_, err := Query(context.Background(), p, "INSERT INTO tickets (id, title, outcome, done_when, size, touches) VALUES ('t1', 'a', 'o', 'd', 'P1', 'x')", Options{})
	if err == nil || !strings.Contains(err.Error(), "letter case") {
		t.Errorf("err = %v, want a refusal: T1.json stays", err)
	}
}

// TestImportNeverBeatsAPulledValueNobodyWrote: import adds events that only keep what the engine
// reads; a pulled event on the same column wins over those.
func TestImportNeverBeatsAPulledValueNobodyWrote(t *testing.T) {
	t.Parallel()
	const gate = "SELECT status || ' ' || decided_by || ' ' || scope FROM design_gates"
	for _, fieldEvents := range []bool{true, false} {
		for _, outside := range []bool{true, false} {
			t.Run(fmt.Sprintf("FieldEvents %v, outside change %v", fieldEvents, outside), func(t *testing.T) {
				info, p := jsonPlanWithEngine(t)
				p.FieldEvents, p.Origin = fieldEvents, testOrigin
				writeFile(t, filepath.Join(p.Dir, "design_designs", "D1.json"), `{"id":"D1","url":"u","file_key":"f","scope_kind":"page","name":"n"}`)
				writeFile(t, filepath.Join(p.Dir, "design_gates", "1.json"), `{"id":1,"gate":"`+design.GateIDs[0]+`","scope":"s","status":"passed","decided_by":"user","at":"2026-01-01"}`)
				addEvent(t, p, "0000000000000b", "design_gates", `{"id":1}`, "decided_by", `"check"`)
				addEvent(t, p, "0000000000000c", "design_gates", `{"id":1}`, "status", `"waived"`)
				want := "blocked check s"
				if got := one(t, p, gate); got != "passed check s" {
					t.Fatalf("gate = %v, want the waiver held back", got)
				}
				if outside {
					cacheSQL(t, p, "UPDATE design_gates SET scope = 'outside'")
					want = "blocked check outside"
				}
				addEvent(t, p, "0000000000000d", "design_gates", `{"id":1}`, "status", `"blocked"`)
				addEvent(t, p, "0000000000000e", "design_designs", `{"id":"D1"}`, "checked_at", `"2026-05-05"`)
				if _, err := ImportPlan(context.Background(), info.Root, p); err != nil {
					t.Fatal(err)
				}
				if got := one(t, p, gate); got != want {
					t.Errorf("gate = %v, want %v", got, want)
				}
				if got := one(t, p, "SELECT checked_at FROM design_designs"); got != "2026-05-05" {
					t.Errorf("checked_at = %v, want the pulled value", got)
				}
			})
		}
	}
}
