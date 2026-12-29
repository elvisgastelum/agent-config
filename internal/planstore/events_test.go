package planstore

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var eventName = regexp.MustCompile(`^[0-9a-z]{14}$`)

// removeEngine deletes the plan's engine, so the next query rebuilds it from the JSON plan.
func removeEngine(t *testing.T, p Plan) {
	t.Helper()
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		if err := os.Remove(p.DB + suffix); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
}

// eventPaths lists, sorted, the paths under progress/events in a snapshot.
func eventPaths(files map[string]fileState) []string {
	var out []string
	for name := range files {
		if strings.HasPrefix(name, EventsDir+"/") {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// onlyEvents asserts every name is a new event file and returns the decoded events by path.
func onlyEvents(t *testing.T, p Plan, names []string) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	for _, name := range names {
		if !strings.HasPrefix(name, EventsDir+"/") || !strings.HasSuffix(name, ".json") {
			t.Fatalf("%s is not an event file", name)
		}
		base := strings.TrimSuffix(strings.TrimPrefix(name, EventsDir+"/"), ".json")
		if !eventName.MatchString(base) {
			t.Errorf("event name %q is not 14 lowercase letters and digits", base)
		}
		var obj map[string]any
		if err := json.Unmarshal([]byte(readFile(t, filepath.Join(p.Dir, filepath.FromSlash(name)))), &obj); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		keys := make([]string, 0, len(obj))
		for k := range obj {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		if !reflect.DeepEqual(keys, []string{"field", "key", "table", "time", "value"}) {
			t.Errorf("%s keys = %v", name, keys)
		}
		if s, ok := obj["time"].(string); !ok || s == "" {
			t.Errorf("%s time = %#v", name, obj["time"])
		}
		out[name] = obj
	}
	return out
}

func TestQueryTextProgressWritesOneEventPerChange(t *testing.T) {
	t.Parallel()
	p := textPlan(t)
	mustQuery(t, p, "SELECT 1")
	ageFiles(t, p.Dir)
	before := snapshot(t, p.Dir)
	res := mustQuery(t, p, "UPDATE tickets SET status = 'done', pr_url = 'u' WHERE id = 'T1'")
	if !res.Write || res.Changes != 1 {
		t.Fatalf("result = %+v", res)
	}
	after := snapshot(t, p.Dir)
	changed := changedFiles(before, after)
	if len(changed) != 2 {
		t.Fatalf("changed files = %v, want 2 new events", changed)
	}
	got := map[string]any{}
	for name, obj := range onlyEvents(t, p, changed) {
		if _, ok := before[name]; ok {
			t.Errorf("%s existed before", name)
		}
		if obj["table"] != "tickets" || !reflect.DeepEqual(obj["key"], map[string]any{"id": "T1"}) {
			t.Errorf("%s = %v", name, obj)
		}
		got[obj["field"].(string)] = obj["value"]
	}
	if !reflect.DeepEqual(got, map[string]any{"status": "done", "pr_url": "u"}) {
		t.Errorf("events set %v", got)
	}

	// The same value again, and a record-only change, write no event.
	ageFiles(t, p.Dir)
	before = snapshot(t, p.Dir)
	mustQuery(t, p, "UPDATE tickets SET status = 'done' WHERE id = 'T1'")
	if got := changedFiles(before, snapshot(t, p.Dir)); len(got) != 0 {
		t.Errorf("a no-op wrote %v", got)
	}
	mustQuery(t, p, "UPDATE tickets SET title = 'new' WHERE id = 'T1'")
	if got := changedFiles(before, snapshot(t, p.Dir)); !reflect.DeepEqual(got, []string{"tickets/T1.json"}) {
		t.Errorf("a record-only update changed %v", got)
	}

	// A later change adds one event and leaves the earlier ones alone.
	ageFiles(t, p.Dir)
	before = snapshot(t, p.Dir)
	mustQuery(t, p, "UPDATE tickets SET status = 'in_progress' WHERE id = 'T1'")
	changed = changedFiles(before, snapshot(t, p.Dir))
	if len(changed) != 1 {
		t.Fatalf("changed files = %v, want one event", changed)
	}
	for name, obj := range onlyEvents(t, p, changed) {
		if _, ok := before[name]; ok {
			t.Errorf("%s existed before", name)
		}
		if obj["field"] != "status" || obj["value"] != "in_progress" || obj["table"] != "tickets" {
			t.Errorf("%s = %v", name, obj)
		}
	}
	if n := len(eventPaths(snapshot(t, p.Dir))); n != 3 {
		t.Errorf("%d event files, want 3", n)
	}
}

func TestProgressNewestEventWins(t *testing.T) {
	t.Parallel()
	p := textPlan(t)
	mustQuery(t, p, "UPDATE tickets SET status = 'in_progress' WHERE id = 'T1'")
	mustQuery(t, p, "UPDATE tickets SET status = 'done' WHERE id = 'T1'")
	if n := len(eventPaths(snapshot(t, p.Dir))); n != 2 {
		t.Fatalf("%d event files, want 2", n)
	}
	removeEngine(t, p)
	if res := mustQuery(t, p, "SELECT status FROM tickets WHERE id = 'T1'"); res.Rows[0][0] != "done" {
		t.Fatalf("status = %v, want done", res.Rows[0][0])
	}
	// An event with a smaller id than both loses, whatever its file time: id order decides.
	older, err := encodeEvent(Event{ID: "0000000000000a", Table: "tickets", Key: map[string]any{"id": "T1"}, Field: "status", Value: "todo", Time: "2020-01-01T00:00:00.000Z"})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(p.Dir, "progress", "events", "0000000000000a.json"), string(older))
	removeEngine(t, p)
	if res := mustQuery(t, p, "SELECT status FROM tickets WHERE id = 'T1'"); res.Rows[0][0] != "done" {
		t.Errorf("status = %v, want done (the smaller id is older)", res.Rows[0][0])
	}
	// The one query that sees a bigger id wins instead.
	newer, err := encodeEvent(Event{ID: "zzzzzzzzzzzzzz", Table: "tickets", Key: map[string]any{"id": "T1"}, Field: "status", Value: "todo", Time: "2099-01-01T00:00:00.000Z"})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(p.Dir, "progress", "events", "zzzzzzzzzzzzzz.json"), string(newer))
	removeEngine(t, p)
	if res := mustQuery(t, p, "SELECT status FROM tickets WHERE id = 'T1'"); res.Rows[0][0] != "todo" {
		t.Errorf("status = %v, want todo (the bigger id is newer)", res.Rows[0][0])
	}
}

func TestProgressSessionEvents(t *testing.T) {
	t.Parallel()
	p := textPlan(t)
	mustQuery(t, p, "SELECT 1")
	const rows = "SELECT ticket_id, session_id, started_at, last_seen_at, ended_at FROM ticket_sessions ORDER BY 1, 2"
	step := func(sql string) map[string]map[string]any {
		t.Helper()
		ageFiles(t, p.Dir)
		before := snapshot(t, p.Dir)
		mustQuery(t, p, sql)
		return onlyEvents(t, p, changedFiles(before, snapshot(t, p.Dir)))
	}
	one := func(evs map[string]map[string]any) map[string]any {
		t.Helper()
		if len(evs) != 1 {
			t.Fatalf("%d events, want 1: %v", len(evs), evs)
		}
		for _, e := range evs {
			return e
		}
		return nil
	}
	key := map[string]any{"ticket_id": "T1", "session_id": "s1"}

	e := one(step("INSERT INTO ticket_sessions (ticket_id, session_id, started_at, last_seen_at) VALUES ('T1', 's1', 'a', 'b')"))
	val, ok := e["value"].(map[string]any)
	if e["table"] != "ticket_sessions" || e["field"] != "*" || !reflect.DeepEqual(e["key"], key) || !ok ||
		val["started_at"] != "a" || val["last_seen_at"] != "b" || val["ended_at"] != nil || len(val) != 3 {
		t.Errorf("insert event = %v", e)
	}
	e = one(step("UPDATE ticket_sessions SET ended_at = 'c' WHERE session_id = 's1'"))
	if e["table"] != "ticket_sessions" || e["field"] != "ended_at" || e["value"] != "c" || !reflect.DeepEqual(e["key"], key) {
		t.Errorf("update event = %v", e)
	}
	want := mustQuery(t, p, rows).Rows
	if len(want) != 1 {
		t.Fatalf("sessions = %v", want)
	}
	removeEngine(t, p)
	if got := mustQuery(t, p, rows).Rows; !reflect.DeepEqual(got, want) {
		t.Errorf("rebuilt sessions = %v, want %v", got, want)
	}
	e = one(step("DELETE FROM ticket_sessions WHERE session_id = 's1'"))
	if e["field"] != "*" || e["value"] != nil || !reflect.DeepEqual(e["key"], key) {
		t.Errorf("delete event = %v", e)
	}
	removeEngine(t, p)
	if got := mustQuery(t, p, rows).Rows; len(got) != 0 {
		t.Errorf("rebuilt sessions = %v, want none", got)
	}

	// Deleting a ticket takes its sessions with it, and logs nothing about them.
	step("INSERT INTO ticket_sessions (ticket_id, session_id, started_at, last_seen_at) VALUES ('T2', 's2', 'a', 'b')")
	mustQuery(t, p, "DELETE FROM blocks WHERE blocked = 'T2'")
	ageFiles(t, p.Dir)
	before := snapshot(t, p.Dir)
	mustQuery(t, p, "DELETE FROM tickets WHERE id = 'T2'")
	if got := changedFiles(before, snapshot(t, p.Dir)); !reflect.DeepEqual(got, []string{"tickets/T2.json"}) {
		t.Errorf("deleting a ticket changed %v, want only its record", got)
	}
	if got := mustQuery(t, p, "SELECT count(*) FROM ticket_sessions").Rows[0][0]; got != int64(0) {
		t.Errorf("sessions = %v, want the cascade", got)
	}
}

// copyPlan returns a plan with the same engine and a copy of p's files in a new directory.
func copyPlan(t *testing.T, p Plan) Plan {
	t.Helper()
	q := p
	q.Dir = t.TempDir()
	for rel, st := range snapshot(t, p.Dir) {
		writeFile(t, filepath.Join(q.Dir, filepath.FromSlash(rel)), st.data)
	}
	return q
}

func TestEventsSharedAcrossCheckouts(t *testing.T) {
	t.Parallel()
	a := textPlan(t)
	b := copyPlan(t, a)
	status := "SELECT status FROM tickets WHERE id = 'T1'"
	mustQuery(t, a, "UPDATE tickets SET status = 'done' WHERE id = 'T1'")
	// B has no such event file, and the engine does: B sees it at once and is not diverged.
	if res := mustQuery(t, b, status); res.Rows[0][0] != "done" {
		t.Fatalf("B sees %v, want done", res.Rows[0][0])
	}
	if n := len(eventPaths(snapshot(t, b.Dir))); n != 0 {
		t.Errorf("B holds %d event files, want none", n)
	}
	// B edits a record: the engine rebuilds from B's files and keeps A's event.
	t2 := filepath.Join(b.Dir, "tickets", "T2.json")
	writeFile(t, t2, strings.Replace(readFile(t, t2), `"title": "t"`, `"title": "edited"`, 1))
	if res := mustQuery(t, b, status); res.Rows[0][0] != "done" {
		t.Errorf("after B's rebuild: %v, want done", res.Rows[0][0])
	}
	if res := mustQuery(t, b, "SELECT count(*) FROM agi_events"); res.Rows[0][0] != int64(1) {
		t.Errorf("agi_events = %v, want A's event", res.Rows[0][0])
	}
	if res := mustQuery(t, b, "SELECT title FROM tickets WHERE id = 'T2'"); res.Rows[0][0] != "edited" {
		t.Errorf("B's title = %v", res.Rows[0][0])
	}
	// A rebuilds from its own files and its own event.
	if res := mustQuery(t, a, status); res.Rows[0][0] != "done" {
		t.Errorf("after A's rebuild: %v, want done", res.Rows[0][0])
	}
	if res := mustQuery(t, a, "SELECT title FROM tickets WHERE id = 'T2'"); res.Rows[0][0] != "t" {
		t.Errorf("A's title = %v", res.Rows[0][0])
	}
}

func TestEventMergeHasNoConflict(t *testing.T) {
	t.Parallel()
	repo := t.TempDir()
	p := Plan{ID: "12-2026/text", Month: "12-2026", Slug: "text", Format: FormatText,
		Dir: filepath.Join(repo, ".plans", "12-2026", "text"), DB: filepath.Join(t.TempDir(), "plan.sqlite")}
	db := applied(t)
	seedPlan(t, db)
	if _, err := WriteRecordDir(context.Background(), db, p.Dir); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, repo, "init", "-b", "main")
	gitCmd(t, repo, "add", "-A")
	gitCmd(t, repo, "commit", "-m", "base")

	gitCmd(t, repo, "checkout", "-b", "x")
	mustQuery(t, p, "UPDATE tickets SET status = 'in_progress' WHERE id = 'T1'")
	gitCmd(t, repo, "add", "-A")
	gitCmd(t, repo, "commit", "-m", "x")
	gitCmd(t, repo, "checkout", "main")
	gitCmd(t, repo, "checkout", "-b", "y")
	mustQuery(t, p, "UPDATE tickets SET status = 'done' WHERE id = 'T1'")
	gitCmd(t, repo, "add", "-A")
	gitCmd(t, repo, "commit", "-m", "y")
	gitCmd(t, repo, "checkout", "x")
	if n := len(eventPaths(snapshot(t, p.Dir))); n != 1 {
		t.Fatalf("x holds %d events, want 1", n)
	}
	gitCmd(t, repo, "merge", "--no-edit", "y") // fails the test on a conflict
	if n := len(eventPaths(snapshot(t, p.Dir))); n != 2 {
		t.Fatalf("the merge holds %d events, want both", n)
	}
	removeEngine(t, p)
	if res := mustQuery(t, p, "SELECT status FROM tickets WHERE id = 'T1'"); res.Rows[0][0] != "done" {
		t.Errorf("status = %v, want done (y's event is newer)", res.Rows[0][0])
	}
}

func TestWavesFromEventStatus(t *testing.T) {
	t.Parallel()
	p := textPlan(t)
	mustQuery(t, p, "UPDATE tickets SET status = 'done' WHERE id = 'T1'")
	removeEngine(t, p)
	res := mustQuery(t, p, "SELECT ticket_id, wave FROM waves ORDER BY ticket_id")
	if len(res.Rows) != 1 || res.Rows[0][0] != "T2" || res.Rows[0][1] != int64(1) {
		t.Errorf("waves = %v, want T2 in wave 1", res.Rows)
	}
}

func TestEventFileRefusals(t *testing.T) {
	t.Parallel()
	const valid = `{"field":"status","key":{"id":"T1"},"table":"tickets","time":"2026-01-01T00:00:00.000Z","value":"done"}`
	for _, tc := range []struct{ name, file, body string }{
		{"invalid JSON", "0000000000000b.json", "{ nope"},
		{"key field", "0000000000000b.json", strings.Replace(valid, `"status"`, `"id"`, 1)},
		{"unknown table", "0000000000000b.json", strings.Replace(valid, `"tickets"`, `"agi_events"`, 1)},
		{"field of a decision", "0000000000000b.json", `{"field":"answer","key":{"id":56},"table":"decisions","time":"x","value":"b"}`},
		{"when the plan was made", "0000000000000b.json", `{"field":"created_at","key":{"id":1},"table":"plan","time":"x","value":"b"}`},
		{"deleted plan", "0000000000000b.json", `{"field":"*","key":{"id":1},"table":"plan","time":"x","value":null}`},
		{"restore with columns", "0000000000000b.json", `{"field":"*","key":{"id":"T1"},"table":"tickets","time":"x","value":{"title":"b"}}`},
		{"bad file name", "Bad-Name.json", valid},
		{"hand-made id", "fix1.json", valid},
		{"letter agi never uses", "0000000000000i.json", valid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := textPlan(t)
			writeFile(t, filepath.Join(p.Dir, "progress", "events", tc.file), tc.body)
			ageFiles(t, p.Dir)
			before := snapshot(t, p.Dir)
			_, err := Query(context.Background(), p, "SELECT 1", Options{})
			if err == nil || !strings.Contains(err.Error(), tc.file) {
				t.Fatalf("err = %v, want one naming %s", err, tc.file)
			}
			if got := changedFiles(before, snapshot(t, p.Dir)); len(got) != 0 {
				t.Errorf("files changed: %v", got)
			}
			noTempFiles(t, p.Dir)
		})
	}
}

// legacyFixture is an engine made by an agi before progress events: no format and checkout rows,
// no events table, and a knowledge hash over the record rows only.
func legacyFixture(t *testing.T) (string, Plan) {
	t.Helper()
	ctx := context.Background()
	root, p := importLayout(t, textPlan(t))
	mustQuery(t, p, "SELECT 1")
	db, err := OpenCache(p.DB)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	render, _, err := renderRecords(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	legacy, err := legacyRecords(render)
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, "DELETE FROM agi_cache WHERE key IN ('format', 'checkout')")
	mustExec(t, db, "DROP TABLE agi_events")
	mustExec(t, db, "UPDATE agi_cache SET value = ? WHERE key = 'knowledge'", hashFiles(legacy))
	return root, p
}

func TestLegacyCacheUpgrade(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	t.Run("default progress", func(t *testing.T) {
		_, p := legacyFixture(t)
		if res := mustQuery(t, p, "SELECT count(*) FROM tickets"); res.Rows[0][0] != int64(2) {
			t.Errorf("rows = %v", res.Rows)
		}
		if res := mustQuery(t, p, "SELECT value FROM agi_cache WHERE key = 'format'"); len(res.Rows) != 1 || res.Rows[0][0] != "2" {
			t.Errorf("format = %v, want 2", res.Rows)
		}
		if res := mustQuery(t, p, "SELECT count(*) FROM agi_cache"); res.Rows[0][0] != int64(5) {
			t.Errorf("agi_cache rows = %v, want 5", res.Rows)
		}
	})
	t.Run("progress the plan lacks", func(t *testing.T) {
		root, p := legacyFixture(t)
		cacheSQL(t, p, "UPDATE tickets SET status = 'done' WHERE id = 'T1'")
		before := snapshot(t, p.Dir)
		_, err := Query(ctx, p, "SELECT 1", Options{})
		var cse *CacheStateError
		if !errors.As(err, &cse) || cse.Reason != CacheLegacyProgress {
			t.Fatalf("err = %v, want CacheLegacyProgress", err)
		}
		if !strings.Contains(err.Error(), "agi run plan import") {
			t.Errorf("message does not name agi run plan import: %v", err)
		}
		if got := changedFiles(before, snapshot(t, p.Dir)); len(got) != 0 {
			t.Errorf("the refused query changed %v", got)
		}
		rep, err := ImportPlan(ctx, root, p)
		if err != nil {
			t.Fatal(err)
		}
		if rep.Events != 1 || rep.Written != 0 || rep.Removed != 0 {
			t.Errorf("report = %+v, want one event", rep)
		}
		if got := changedFiles(before, snapshot(t, p.Dir)); len(got) != 1 || !strings.HasPrefix(got[0], EventsDir+"/") {
			t.Errorf("import changed %v, want one event", got)
		}
		if res := mustQuery(t, p, "SELECT status FROM tickets WHERE id = 'T1'"); res.Rows[0][0] != "done" {
			t.Errorf("status = %v, want done", res.Rows[0][0])
		}
		removeEngine(t, p)
		if res := mustQuery(t, p, "SELECT status FROM tickets WHERE id = 'T1'"); res.Rows[0][0] != "done" {
			t.Errorf("status after a rebuild = %v, want done", res.Rows[0][0])
		}
	})
}

func TestNewEventSortsAfterAFutureEvent(t *testing.T) {
	t.Parallel()
	p := textPlan(t)
	mustQuery(t, p, "SELECT 1")

	// An id two digits ahead of the clock, as another machine with a fast clock would make.
	future := ids.text()
	i := strings.IndexByte(base32Digits, future[0])
	if i < 0 || i+2 >= len(base32Digits) {
		t.Fatalf("cannot move %q ahead", future)
	}
	future = string(base32Digits[i+2]) + future[1:]
	body, err := encodeEvent(Event{ID: future, Table: "tickets", Key: map[string]any{"id": "T1"}, Field: "status", Value: "in_progress", Time: "2026-01-01T00:00:00.000Z"})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(p.Dir, EventsDir, future+".json"), string(body))
	const status = "SELECT status FROM tickets WHERE id = 'T1'"
	if res := mustQuery(t, p, status); res.Rows[0][0] != "in_progress" {
		t.Fatalf("status = %v, want in_progress", res.Rows[0][0])
	}

	ageFiles(t, p.Dir)
	before := snapshot(t, p.Dir)
	mustQuery(t, p, "UPDATE tickets SET status = 'done' WHERE id = 'T1'")
	changed := changedFiles(before, snapshot(t, p.Dir))
	if len(changed) != 1 {
		t.Fatalf("changed = %v, want one new event", changed)
	}
	name := strings.TrimSuffix(strings.TrimPrefix(changed[0], EventsDir+"/"), ".json")
	if !strings.HasPrefix(changed[0], EventsDir+"/") || name <= future {
		t.Errorf("new event %s does not sort after %s", changed[0], future)
	}
	if res := mustQuery(t, p, status); res.Rows[0][0] != "done" {
		t.Errorf("status = %v, want done", res.Rows[0][0])
	}
	removeEngine(t, p)
	if res := mustQuery(t, p, status); res.Rows[0][0] != "done" {
		t.Errorf("status after a rebuild = %v, want done", res.Rows[0][0])
	}
}
