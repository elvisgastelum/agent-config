package planstore

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// testOrigin is who the tests write as.
var testOrigin = Origin{Actor: "ada", Repo: "git.example.com/team/app", Session: "s-1"}

const addDecision = "INSERT INTO decisions (id, topic, question, answer, decided_by) VALUES (7, 't', 'q', 'a', 'user')"

func jsonFile(t *testing.T, path string) map[string]any {
	t.Helper()
	var obj map[string]any
	if err := json.Unmarshal([]byte(readFile(t, path)), &obj); err != nil {
		t.Fatal(err)
	}
	return obj
}

func originIn(obj map[string]any) [3]any {
	return [3]any{obj["actor"], obj["repo"], obj["session"]}
}

func TestEventOriginRoundTrip(t *testing.T) {
	t.Parallel()
	for _, o := range []Origin{testOrigin, {Actor: "ada"}, {}} {
		e := Event{ID: "0000000000000b", Table: "tickets", Key: map[string]any{"id": "T1"}, Field: "status", Value: "done", Time: "x", Origin: o}
		data, err := encodeEvent(e)
		if err != nil {
			t.Fatal(err)
		}
		if o == (Origin{}) && (strings.Contains(string(data), "actor") || strings.Contains(string(data), "null")) {
			t.Errorf("an event without an origin holds its keys: %s", data)
		}
		got, err := decodeEvent(e.ID, "x", data)
		if err != nil || !reflect.DeepEqual(got, e) {
			t.Errorf("round trip = %+v, %v, want %+v", got, err, e)
		}
	}
}

// TestEventForeignKeys: keys of a newer agi, and origins agi would not write, never fail a plan.
func TestEventForeignKeys(t *testing.T) {
	t.Parallel()
	p := textPlan(t)
	path := filepath.Join(p.Dir, "progress", "events", "0000000000000b.json")
	body := `{"actor":"ada@example.com","repo":["x"],"session":"/home/jane/s","newer":{"a":[1]},` +
		`"field":"status","key":{"id":"T1"},"table":"tickets","time":"2026-01-01T00:00:00.000Z","value":"done"}`
	writeFile(t, path, body)
	if got := one(t, p, "SELECT status FROM tickets WHERE id = 'T1'"); got != "done" {
		t.Errorf("status = %v, want done", got)
	}
	e, err := decodeEvent("0000000000000b", "x", []byte(body))
	if err != nil || e.Origin != (Origin{}) {
		t.Errorf("origin = %+v, %v, want none", e.Origin, err)
	}
	mustQuery(t, p, "UPDATE tickets SET status = 'todo' WHERE id = 'T1'")
	if readFile(t, path) != body {
		t.Error("the event file was rewritten")
	}
}

func TestWritesRecordTheirOrigin(t *testing.T) {
	t.Parallel()
	want := [3]any{testOrigin.Actor, testOrigin.Repo, testOrigin.Session}
	p := eventPlan(t)
	mustQuery(t, p, "UPDATE tickets SET title = 'new', status = 'done' WHERE id = 'T1'")
	mustQuery(t, p, "INSERT INTO ticket_sessions (ticket_id, session_id, started_at, last_seen_at) VALUES ('T1', 's', 'a', 'b')")
	mustQuery(t, p, "DELETE FROM facts")
	events := eventPaths(snapshot(t, p.Dir))
	if len(events) != 4 {
		t.Fatalf("events = %v, want 4", events)
	}
	for _, rel := range events {
		if got := originIn(jsonFile(t, filepath.Join(p.Dir, filepath.FromSlash(rel)))); got != want {
			t.Errorf("%s: origin = %v, want %v", rel, got, want)
		}
	}

	// What the statement claims does not count.
	mustQuery(t, p, "INSERT INTO decisions (id, topic, question, answer, decided_by, actor) VALUES (7, 't', 'q', 'a', 'user', 'eve@example.com')")
	path := filepath.Join(p.Dir, "decisions", "7.json")
	if got := originIn(jsonFile(t, path)); got != want {
		t.Errorf("decision origin = %v, want %v", got, want)
	}
	old := one(t, p, "SELECT count(*) FROM decisions WHERE actor IS NULL AND id <> 7")
	if old != int64(1) {
		t.Errorf("%v old decisions without an actor, want 1", old)
	}
	if _, err := Query(context.Background(), p, "UPDATE decisions SET actor = 'eve' WHERE id = 7", Options{}); !errors.Is(err, ErrFixedField) {
		t.Errorf("changing the actor: err = %v, want ErrFixedField", err)
	}

	before := snapshot(t, p.Dir)
	mustQuery(t, p, strings.Replace(addDecision, "INSERT", "INSERT OR REPLACE", 1))
	if got := changedFiles(before, snapshot(t, p.Dir)); len(got) != 0 {
		t.Errorf("the same decision again changed %v", got)
	}
	if got := one(t, p, "SELECT actor FROM decisions WHERE id = 7"); got != "ada" {
		t.Errorf("actor after the same decision again = %v, want ada", got)
	}

	// Someone else brings a deleted decision back: it keeps its maker, the event names who did it.
	made := readFile(t, path)
	mustQuery(t, p, "DELETE FROM decisions WHERE id = 7")
	p.Origin = Origin{Actor: "ben"}
	mustQuery(t, p, addDecision)
	if got := one(t, p, "SELECT actor || ' ' || repo FROM decisions WHERE id = 7"); got != "ada "+testOrigin.Repo || readFile(t, path) != made {
		t.Errorf("restored decision is by %v", got)
	}
	events = eventPaths(snapshot(t, p.Dir))
	last := jsonFile(t, filepath.Join(p.Dir, filepath.FromSlash(events[len(events)-1])))
	if originIn(last) != [3]any{"ben", nil, nil} || last["field"] != "*" {
		t.Errorf("restoring event = %v", last)
	}
	sameAfterRebuild(t, p)

	// A plan with recorded origins reads, exports and takes writes without FieldEvents too.
	p.FieldEvents, p.Origin = false, Origin{}
	removeEngine(t, p)
	if got := one(t, p, "SELECT actor FROM decisions WHERE id = 7"); got != "ada" {
		t.Errorf("actor = %v, want ada", got)
	}
	if _, err := ExportPlan(context.Background(), p, filepath.Join(t.TempDir(), "out.sqlite")); err != nil {
		t.Error(err)
	}
	mustQuery(t, p, "UPDATE decisions SET answer = 'b' WHERE id = 7")
	if got := jsonFile(t, path); got["answer"] != "b" || originIn(got) != want {
		t.Errorf("rewritten decision = %v", got)
	}
}

// TestOriginOff: a plan of a code repo gets exactly what agi v0.36.0 reads, in its files and in the
// engine that v0.36.0 may share.
func TestOriginOff(t *testing.T) {
	t.Parallel()
	p := textPlan(t) // has an Origin, but no FieldEvents
	mustQuery(t, p, "UPDATE tickets SET status = 'done' WHERE id = 'T1'")
	mustQuery(t, p, addDecision)
	for _, rel := range append(eventPaths(snapshot(t, p.Dir)), "decisions/7.json") {
		obj := jsonFile(t, filepath.Join(p.Dir, filepath.FromSlash(rel)))
		for _, c := range originFields {
			if _, ok := obj[c]; ok {
				t.Errorf("%s holds %s", rel, c)
			}
		}
	}
	if n := one(t, p, "SELECT count(*) FROM pragma_table_info('decisions') WHERE name IN ('actor', 'repo', 'session')"); n != int64(0) {
		t.Errorf("the engine has %v origin columns, want none", n)
	}
}

func TestWriteWithoutAnActor(t *testing.T) {
	t.Parallel()
	for _, actor := range []string{"", "ada@example.com", "Ada Lovelace"} {
		p := eventPlan(t)
		p.Origin.Actor = actor
		mustQuery(t, p, "SELECT * FROM decisions") // reading needs no actor
		before := snapshot(t, p.Dir)
		for _, q := range []string{
			addDecision,
			"UPDATE tickets SET status = 'done' WHERE id = 'T1'",
			"INSERT INTO facts (id, topic, fact, source) VALUES (9, 't', 'f', 's')",
		} {
			_, err := Query(context.Background(), p, q, Options{})
			if !errors.Is(err, ErrNoActor) || (actor != "" && strings.Contains(err.Error(), actor)) {
				t.Errorf("%q, %s: err = %v, want ErrNoActor without the value", actor, q, err)
			}
		}
		if got := changedFiles(before, snapshot(t, p.Dir)); len(got) != 0 {
			t.Errorf("%q: files changed: %v", actor, got)
		}
	}
}

func TestImportRecordsItsOrigin(t *testing.T) {
	t.Parallel()
	info, p := jsonPlanWithEngine(t)
	p.FieldEvents = true
	cacheSQL(t, p, addDecision)
	cacheSQL(t, p, "UPDATE tickets SET title = 'outside' WHERE id = 'T1'")
	before := snapshot(t, p.Dir)
	if _, err := ImportPlan(context.Background(), info.Root, p); !errors.Is(err, ErrNoActor) {
		t.Fatalf("err = %v, want ErrNoActor", err)
	}
	if got := changedFiles(before, snapshot(t, p.Dir)); len(got) != 0 {
		t.Errorf("files changed: %v", got)
	}
	p.Origin = testOrigin
	rep, err := ImportPlan(context.Background(), info.Root, p)
	if err != nil || rep.Events != 1 || rep.Written != 1 {
		t.Fatalf("report = %+v, %v, want one event and one record", rep, err)
	}
	want := [3]any{testOrigin.Actor, testOrigin.Repo, testOrigin.Session}
	for _, rel := range append(eventPaths(snapshot(t, p.Dir)), "decisions/7.json") {
		if got := originIn(jsonFile(t, filepath.Join(p.Dir, filepath.FromSlash(rel)))); got != want {
			t.Errorf("%s: origin = %v, want %v", rel, got, want)
		}
	}
	if rep, err := ImportPlan(context.Background(), info.Root, p); err != nil || !rep.InSync {
		t.Errorf("importing again: %+v, %v", rep, err)
	}
	sameAfterRebuild(t, p)
}

// TestInSession: a session that a runtime names in a message counts, unless T3 Code or a rule says otherwise.
func TestInSession(t *testing.T) {
	for _, tc := range []struct{ thread, id, want string }{
		{"", "s2", "s2"}, {"", "", "s1"}, {"", "/home/jane/s", "s1"}, {"t1", "s2", "s1"},
	} {
		t.Setenv(sessionVars[0], tc.thread)
		if got := (Store{origin: Origin{Session: "s1"}}).InSession(tc.id).Me().Session; got != tc.want {
			t.Errorf("thread %q, id %q: session %q, want %q", tc.thread, tc.id, got, tc.want)
		}
	}
}

func TestOriginOf(t *testing.T) {
	home, repo := t.TempDir(), t.TempDir()
	config := filepath.Join(home, ".gitconfig")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	gitCmd(t, repo, "init", "-b", "main")
	for _, tc := range []struct {
		name, config, remote string
		env                  [3]string // the sessionVars
		want                 Origin
	}{
		{name: "nothing known"},
		{name: "only an email", config: "[user]\n\temail = ada@example.com\n"},
		{name: "email as name", config: "[user]\n\tname = ada@example.com\n\temail = ada@example.com\n"},
		{name: "full name", config: "[user]\n\tname = Ada Lovelace\n", want: Origin{Actor: "ada-lovelace"}},
		{name: "full own key", config: "[user]\n\tname = ada\n[agi]\n\tactor = Ada King\n", want: Origin{Actor: "ada-king"}},
		{name: "name without a Latin form", config: "[user]\n\tname = Ада\n"},
		{name: "name is a handle", config: "[user]\n\tname = ada\n", want: Origin{Actor: "ada"}},
		{name: "own key first", config: "[user]\n\tname = ada\n[agi]\n\tactor = ada-l\n", want: Origin{Actor: "ada-l"}},
		{name: "bad own key", config: "[user]\n\tname = ada\n[agi]\n\tactor = ada@example.com\n"},
		{name: "token in the remote", remote: "https://oauth2:secret@Git.example.com:8443/team/app.git", want: Origin{Repo: "git.example.com/team/app"}},
		{name: "token in an scp remote", remote: "oauth2:secret@git.example.com:team/app"},
		{name: "local remote", remote: "/home/jane/app"},
		{name: "shorthand", config: "[url \"https://git.example.com/\"]\n\tinsteadOf = gh:\n", remote: "gh:team/app", want: Origin{Repo: "git.example.com/team/app"}},
		{name: "thread first", env: [3]string{"thread:a:mcp%3Ab", "claude", "codex"}, want: Origin{Session: "thread:a:mcp%3Ab"}},
		{name: "a path is no session", env: [3]string{"/home/jane/s", `C:\Users\jane`, "codex"}, want: Origin{Session: "codex"}},
		{name: "an escaped path is no session", env: [3]string{"s%2Fhome%2fada", "ada%40example.com", ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(config, []byte(tc.config), 0o600); err != nil {
				t.Fatal(err)
			}
			for i, name := range sessionVars {
				t.Setenv(name, tc.env[i])
			}
			if tc.remote != "" {
				gitCmd(t, repo, "remote", "add", "origin", tc.remote)
				defer gitCmd(t, repo, "remote", "remove", "origin")
			}
			got, err := OriginOf(context.Background(), repo)
			if err != nil || got != tc.want {
				t.Errorf("OriginOf = %+v, %v, want %+v", got, err, tc.want)
			}
		})
	}
	if err := os.WriteFile(config, []byte("[user\n\temail = ada@example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OriginOf(context.Background(), repo); err == nil || strings.Contains(err.Error(), "ada") {
		t.Errorf("broken config: err = %v, want one without its text", err)
	}
}

func TestHandleFromName(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("a", 63)
	for name, want := range map[string]string{
		"ada": "ada", "Ada_L.2": "Ada_L.2",
		"Ana Lopez": "ana-lopez", "  Ana   M. López ": "ana-m-lopez", "Ana Lope\u0301z": "ana-lopez",
		"José": "jose", "Søren Straße": "soren-strasse", "Conan O'Brien": "conan-obrien",
		"Lopez, Ana (ACME)": "lopez-ana-acme", long + " b": long,
		// No handle: nothing left, an email address, or a letter that has no plain Latin form.
		"": "", "...": "", "ada@example.com": "", "Ada <ada@example.com>": "",
		"\u0430na": "", "Ana 王": "", "an\u200ba": "", "\uff41\uff4e\uff41": "",
	} {
		got, ok := HandleFromName(name)
		if ok != (want != "") || ok && got != want {
			t.Errorf("HandleFromName(%q) = %q, %v, want %q", name, got, ok, want)
		}
	}
}

// TestBlockOrigin: a new block gets one event that says who made it, and the block reads as before. Its record names
// nobody, so that two people who add the same block write the same file.
func TestBlockOrigin(t *testing.T) {
	t.Parallel()
	p := eventPlan(t)
	p.Origin = Origin{Actor: "ada", Session: "s1"}
	mustQuery(t, p, addTicket("A", "", ""))
	mustQuery(t, p, addTicket("B", "", ""))
	blocks := func() (out []Event) {
		t.Helper()
		bodies, err := eventFiles(p.Dir)
		if err != nil {
			t.Fatal(err)
		}
		events, err := decodeEvents(bodies, fileWhere)
		if err != nil {
			t.Fatal(err)
		}
		return slices.DeleteFunc(events, func(e Event) bool { return e.Table != "blocks" })
	}
	mustQuery(t, p, "INSERT INTO blocks (blocker, blocked) VALUES ('A', 'B')")
	if got := blocks(); len(got) != 1 || got[0].Origin != p.Origin || got[0].Field != rowField || got[0].Value == nil {
		t.Fatalf("events %+v", got)
	}
	record, err := os.ReadFile(filepath.Join(p.Dir, "blocks", "A--B.json"))
	if err != nil || strings.Contains(string(record), "ada") {
		t.Fatalf("record %s, %v", record, err)
	}
	mustQuery(t, p, "UPDATE tickets SET title = 'other' WHERE id = 'A'")
	mustQuery(t, p, "INSERT OR IGNORE INTO blocks (blocker, blocked) VALUES ('A', 'B')")
	if got := blocks(); len(got) != 1 {
		t.Errorf("events after writes that make no block: %+v", got)
	}
	mustQuery(t, p, "DELETE FROM blocks WHERE blocker = 'A'")
	if res := mustQuery(t, p, "SELECT * FROM blocks WHERE blocker = 'A'"); len(res.Rows) != 0 {
		t.Errorf("rows %v", res.Rows)
	}
	mustQuery(t, p, "INSERT INTO blocks (blocker, blocked) VALUES ('A', 'B')")
	if got := blocks(); len(got) != 3 {
		t.Errorf("events after it came back: %+v", got)
	}
	p.Origin = Origin{}
	mustFail := "INSERT INTO blocks (blocker, blocked) VALUES ('B', 'A')"
	if _, err := Query(t.Context(), p, mustFail, Options{}); !errors.Is(err, ErrNoActor) {
		t.Errorf("without a handle: %v", err)
	}
}
