package planstore

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// extraIn lists the extra columns the engine of p has now, read past agi.
func extraIn(t *testing.T, p Plan) []string {
	t.Helper()
	db, err := Open(p.DB)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var out []string
	for _, k := range Kinds() {
		cols, err := tableColumns(context.Background(), db, k.Table)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cols {
			if slices.Contains(k.Extra, c) {
				out = append(out, k.Table+"."+c)
			}
		}
	}
	return out
}

func addTicket(id, cols, vals string) string {
	return "INSERT INTO tickets (id, title, outcome, done_when, size, touches" + cols + ") VALUES ('" + id + "', 't', 'o', 'd', 'P2', 'x'" + vals + ")"
}

const allTicketFields = "repo = 'github.com/team/app', assignee = 'ada', points = 3, due_date = '2026-12-31', sprint = 'sprint-2026-07'"

var allTicketValues = []any{"github.com/team/app", "ada", int64(3), "2026-12-31", "sprint-2026-07"}

func ticketValues(t *testing.T, p Plan, id string) []any {
	t.Helper()
	return mustQuery(t, p, "SELECT repo, assignee, points, due_date, sprint FROM tickets WHERE id = '"+id+"'").Rows[0]
}

func TestEveryExtraColumnIsDefined(t *testing.T) {
	t.Parallel()
	n := 0
	for _, k := range Kinds() {
		for _, c := range k.Extra {
			n++
			if extraColumns[k.Table+"."+c] == "" {
				t.Errorf("%s.%s has no definition", k.Table, c)
			}
		}
	}
	if n != len(extraColumns) {
		t.Errorf("%d extra columns, %d definitions", n, len(extraColumns))
	}
}

// TestUnusedExtraLeavesNoTrace: a plan of a code repo that uses no extra column keeps the engine and
// the files agi v0.36.0 reads, whatever a statement names.
func TestUnusedExtraLeavesNoTrace(t *testing.T) {
	t.Parallel()
	p := textPlan(t)
	mustQuery(t, p, "SELECT 1")
	before := snapshot(t, p.Dir)
	for _, q := range []string{
		"SELECT * FROM tickets WHERE repo IS NULL AND \"sprint\" IS NULL",
		"EXPLAIN UPDATE tickets SET points = 1",
		"UPDATE tickets SET repo = NULL",
		"SELECT p.body, t.body FROM plan p, tickets t",
		"UPDATE epics SET body = NULL",
		"SELECT * FROM decisions WHERE [supersedes] IS NULL",
	} {
		mustQuery(t, p, q)
		if got := extraIn(t, p); len(got) != 0 {
			t.Errorf("%s left the columns %v", q, got)
		}
	}
	if got := changedFiles(before, snapshot(t, p.Dir)); len(got) != 0 {
		t.Errorf("files changed: %v", got)
	}
	removeEngine(t, p) // the statement that builds the engine names one too
	mustQuery(t, p, "SELECT repo FROM tickets")
	if got := extraIn(t, p); len(got) != 0 {
		t.Errorf("a new engine has the columns %v", got)
	}
	// An INSERT without a column list still fits.
	mustQuery(t, p, "INSERT INTO decisions VALUES (NULL, 't', 'q', 'the scope', 'w', 'user')")
	mustQuery(t, p, addTicket("N1", "", ""))
	if rec := jsonFile(t, filepath.Join(p.Dir, "tickets", "N1.json")); len(rec) != 9 {
		t.Errorf("a new ticket = %v, want the 9 fields of v0.36.0", rec)
	}
}

// TestOldAgiRefusesUsedExtra: v0.36.0 takes the records hash as it is stored, and refuses to import an
// engine whose hash matches no files.
// engine whose hash matches no files. It takes the engine as its own when the knowledge hash matches,
// which must not happen either.
func TestOldAgiRefusesUsedExtra(t *testing.T) {
	t.Parallel()
	p := textPlan(t)
	stored := func(key string) string {
		db, err := Open(p.DB)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		var v string
		if err := db.QueryRow("SELECT value FROM "+cacheMetaTable+" WHERE key = ?", key).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, tc := range []struct {
		query string
		used  bool
	}{{"SELECT repo FROM tickets", false}, {"UPDATE tickets SET points = 1", true}, {"UPDATE tickets SET points = NULL", false}} {
		mustQuery(t, p, tc.query)
		for _, key := range []string{"records", "knowledge"} {
			if got := strings.HasPrefix(stored(key), asidePrefix); got != tc.used {
				t.Errorf("%s: the %s hash %q is hidden: %v, want %v", tc.query, key, stored(key), got, tc.used)
			}
		}
		hashesMatchFiles(t, p)
	}
}

func TestTicketFields(t *testing.T) {
	t.Parallel()
	for _, fieldEvents := range []bool{false, true} {
		t.Run(fmt.Sprint(fieldEvents), func(t *testing.T) {
			p := textPlan(t)
			p.FieldEvents = fieldEvents
			before := snapshot(t, p.Dir)
			mustQuery(t, p, "UPDATE tickets SET "+allTicketFields+" WHERE id = 'T1'")
			want := 1
			if fieldEvents {
				want = 5
			}
			if got := changedFiles(before, snapshot(t, p.Dir)); len(got) != want {
				t.Errorf("changed files = %v, want %d", got, want)
			}
			mustQuery(t, p, addTicket("N1", ", repo, points", ", 'github.com/team/web', 0"))
			rec := jsonFile(t, filepath.Join(p.Dir, "tickets", "N1.json"))
			if rec["repo"] != "github.com/team/web" || rec["points"] != float64(0) {
				t.Errorf("record = %v", rec)
			}
			if _, ok := rec["sprint"]; ok {
				t.Errorf("record holds a field that is not set: %v", rec)
			}
			sameAfterRebuild(t, p)
			if got := ticketValues(t, p, "T1"); !reflect.DeepEqual(got, allTicketValues) {
				t.Errorf("T1 = %v, want %v", got, allTicketValues)
			}

			// A standalone export holds them, and so does the plan imported from it.
			out := filepath.Join(t.TempDir(), "out.sqlite")
			if _, err := ExportPlan(context.Background(), p, out); err != nil {
				t.Fatal(err)
			}
			db, err := Open(out)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			dir := t.TempDir()
			if _, err := WriteRecordDir(context.Background(), db, dir); err != nil {
				t.Fatal(err)
			}
			q := Plan{ID: p.ID, Format: FormatText, Origin: testOrigin, Dir: dir, DB: filepath.Join(t.TempDir(), "plan.sqlite")}
			if got := ticketValues(t, q, "T1"); !reflect.DeepEqual(got, allTicketValues) {
				t.Errorf("T1 after export = %v, want %v", got, allTicketValues)
			}

			// Without a value left, a code repo's plan is again one that v0.36.0 reads.
			mustQuery(t, p, "UPDATE tickets SET repo = NULL, assignee = NULL, points = NULL, due_date = NULL, sprint = NULL")
			if got := ticketValues(t, p, "T1"); !reflect.DeepEqual(got, make([]any, 5)) {
				t.Errorf("T1 after clearing = %v", got)
			}
			sameAfterRebuild(t, p)
			if fieldEvents {
				return
			}
			if got := extraIn(t, p); len(got) != 0 {
				t.Errorf("columns left: %v", got)
			}
			if got := readFile(t, filepath.Join(p.Dir, "tickets", "T1.json")); got != before["tickets/T1.json"].data {
				t.Errorf("T1.json = %s, want it as it was", got)
			}
		})
	}
}

func TestImportBringsExtraFields(t *testing.T) {
	t.Parallel()
	info, p := jsonPlanWithEngine(t)
	mustQuery(t, p, "UPDATE tickets SET repo = 'github.com/team/app' WHERE id = 'T1'")
	cacheSQL(t, p, "UPDATE tickets SET repo = NULL, sprint = 'sprint-2026-02' WHERE id = 'T1'") // outside agi
	if _, err := ImportPlan(context.Background(), info.Root, p); err != nil {
		t.Fatal(err)
	}
	rec := jsonFile(t, filepath.Join(p.Dir, "tickets", "T1.json"))
	if _, ok := rec["repo"]; ok || rec["sprint"] != "sprint-2026-02" {
		t.Errorf("record = %v, want sprint and no repo", rec)
	}
	sameAfterRebuild(t, p)

	// The same change on a record that an event was already folded over.
	addEvent(t, p, "0000000000000b", "tickets", `{"id":"T1"}`, "title", `"pulled"`)
	mustQuery(t, p, "SELECT 1")
	cacheSQL(t, p, "UPDATE tickets SET sprint = NULL, repo = 'github.com/team/web' WHERE id = 'T1'")
	if _, err := ImportPlan(context.Background(), info.Root, p); err != nil {
		t.Fatal(err)
	}
	if got := ticketValues(t, p, "T1"); got[0] != "github.com/team/web" || got[4] != nil {
		t.Errorf("T1 = %v, want the repo and no sprint", got)
	}
	sameAfterRebuild(t, p)
}

// TestExtraEventsFold: events set fields the record file does not have, and one that breaks a rule is
// set aside like any other.
func TestExtraEventsFold(t *testing.T) {
	t.Parallel()
	p := textPlan(t)
	addEvent(t, p, "0000000000000b", "tickets", `{"id":"T1"}`, "repo", `"github.com/team/app"`)
	addEvent(t, p, "0000000000000c", "tickets", `{"id":"T1"}`, "assignee", `"ada@example.com"`)
	res := mustQuery(t, p, "SELECT repo, assignee FROM tickets WHERE id = 'T1'")
	if !reflect.DeepEqual(res.Rows, [][]any{{"github.com/team/app", nil}}) || len(res.SetAside) != 1 {
		t.Errorf("rows = %v, set aside = %v", res.Rows, res.SetAside)
	}
}

// TestClearingAFieldFromAnEvent: the only value of any extra column, set by a pulled event, is cleared
// in a plan of a code repo.
func TestClearingAFieldFromAnEvent(t *testing.T) {
	t.Parallel()
	p := textPlan(t)
	addEvent(t, p, "0000000000000b", "tickets", `{"id":"T1"}`, "repo", `"github.com/team/app"`)
	mustQuery(t, p, "UPDATE tickets SET repo = NULL WHERE id = 'T1'")
	if got := one(t, p, "SELECT repo FROM tickets WHERE id = 'T1'"); got != nil {
		t.Errorf("repo = %v, want none", got)
	}
	if got := extraIn(t, p); len(got) != 0 {
		t.Errorf("columns left: %v", got)
	}
	sameAfterRebuild(t, p)
}

// TestReadOnlyStoreGetsNoColumns: an alias that is also an extra column does not need them.
func TestReadOnlyStoreGetsNoColumns(t *testing.T) {
	t.Parallel()
	db := applied(t)
	seedPlan(t, db)
	if _, err := db.Exec("PRAGMA query_only = ON"); err != nil {
		t.Fatal(err)
	}
	st, err := parseStatement("SELECT count(*) AS points FROM tickets")
	if err != nil {
		t.Fatal(err)
	}
	st.readOnly = true
	if _, err := runStatement(context.Background(), db, st, nil); err != nil {
		t.Error(err)
	}
}

func TestExtraRules(t *testing.T) {
	t.Parallel()
	p := textPlan(t)
	repos := map[string]bool{
		"github.com/team/app": true, "git.example.com/a/b/C.d": true, "gl.example.com/a/x:y": true,
		"https://github.com/team/app": false, "git@github.com:team/app": false, "GitHub.com/team/app": false,
		"github.com/team/app.git": false, "github.com/team/app/": false, "github.com//app": false, "github.com": false,
		"github.com/a/../b": false, "github.com/./b": false, "github.com/a b": false, "github.com/a?b": false,
		`github.com/a\b`: false, "github.com/a#b": false, "c/x": false, "github.com:22/a": false, "": false,
		"github.com/a\x01b": false, "github.com/a\x7fb": false, "github.com/u@a": false, "github.com/" + strings.Repeat("a", 502): false,
	}
	cases := map[string]map[string]bool{
		"assignee": {"ada": true, "a.b-c_9": true, "ada@example.com": false, "Ada Lovelace": false, "": false, ".a": false, "a-": false,
			strings.Repeat("a", 64): true, strings.Repeat("a", 65): false},
		"due_date": {"2028-02-29": true, "2026-02-29": false, "2026-1-2": false, "tomorrow": false, "2026-12-31 10:00": false, "": false},
		"sprint":   {"sprint-2026-01": true, "sprint-2026-99": true, "sprint-2026-00": false, "2026-01": false, "sprint-2026-1": false},
		"points":   {"0": true, "100": true, "101": false, "-1": false, "1.5": false, "many": false},
		"repo":     repos,
	}
	try := func(query string, want bool, rule string) {
		t.Helper()
		_, err := Query(context.Background(), p, query, Options{})
		if (err == nil) != want || (err != nil && !strings.Contains(err.Error(), rule)) {
			t.Errorf("%s: err = %v, want ok %v", query, err, want)
		}
	}
	for col, values := range cases {
		for v, want := range values {
			try("UPDATE tickets SET "+col+" = '"+v+"' WHERE id = 'T1'", want, "tickets."+col+" is ")
			if col == "assignee" && ValidHandle(v) != want {
				t.Errorf("ValidHandle(%q) is not %v", v, want)
			}
		}
	}
	for v, want := range repos {
		if validRepo(v) != want {
			t.Errorf("validRepo(%q) is not %v", v, want)
		}
		try("UPDATE decisions SET scope = 'repo:"+v+"'", want, "decisions.scope is ")
	}
	try("UPDATE tickets SET assignee = 'ada' || char(0) || '@x'", false, "tickets.assignee is ")
	for v, want := range map[string]bool{"epic:E1": true, "ticket:T1": true, "epic:": false, "plan": false, "": false} {
		try("UPDATE decisions SET scope = '"+v+"'", want, "decisions.scope is ")
	}
}

func TestDecisionsSupersede(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := eventPlan(t)
	mustQuery(t, p, addDecision)
	path := filepath.Join(p.Dir, "decisions", "7.json")
	made := readFile(t, path)
	for _, q := range []string{
		"UPDATE decisions SET answer = 'b' WHERE id = 7",
		"UPDATE decisions SET scope = 'epic:E1' WHERE id = 7",
	} {
		if _, err := Query(ctx, p, q, Options{}); !errors.Is(err, ErrFixedField) || !strings.Contains(err.Error(), "supersedes = '7'") {
			t.Errorf("%s: err = %v, want ErrFixedField that names supersedes", q, err)
		}
	}
	// Two decisions may replace the same one, as two branches can: all three stay.
	for _, answer := range []string{"b", "c"} {
		mustQuery(t, p, "INSERT INTO decisions (topic, question, answer, decided_by, scope, supersedes) VALUES ('t', 'q', '"+answer+"', 'user', 'repo:github.com/team/app', 7)")
	}
	if n := one(t, p, "SELECT count(*) FROM decisions WHERE supersedes = 7 AND scope = 'repo:github.com/team/app' AND actor = 'ada'"); n != int64(2) {
		t.Errorf("%v decisions supersede 7, want 2", n)
	}
	if readFile(t, path) != made || one(t, p, "SELECT answer FROM decisions WHERE id = 7") != "a" {
		t.Error("the superseded decision changed")
	}
	insert := func(id, supersedes string) error {
		_, err := Query(ctx, p, "INSERT INTO decisions (id, topic, question, answer, decided_by, supersedes) VALUES ("+id+", 't', 'q', 'a', 'user', "+supersedes+")", Options{})
		return err
	}
	for _, tc := range [][3]string{{"20", "20", "an older decision"}, {"20", "21", "an older decision"}, {"20", "19", "FOREIGN KEY"}} {
		if err := insert(tc[0], tc[1]); err == nil || !strings.Contains(err.Error(), tc[2]) {
			t.Errorf("%s supersedes %s: err = %v, want %q", tc[0], tc[1], err, tc[2])
		}
	}
	sameAfterRebuild(t, p)
}

// TestCodeRepoDecisionsStayEditable: planning rewords decisions while it drafts a plan in a code repo.
func TestCodeRepoDecisionsStayEditable(t *testing.T) {
	t.Parallel()
	p := textPlan(t)
	mustQuery(t, p, addDecision)
	mustQuery(t, p, "INSERT INTO decisions (id, topic, question, answer, decided_by, supersedes) VALUES (8, 't', 'q', 'b', 'user', 7)")
	mustQuery(t, p, "UPDATE decisions SET answer = 'c' WHERE id = 8")

	// The decision it names is gone in a branch: the link reads empty and survives a rewrite.
	if err := os.Remove(filepath.Join(p.Dir, "decisions", "7.json")); err != nil {
		t.Fatal(err)
	}
	res := mustQuery(t, p, "SELECT supersedes FROM decisions WHERE id = 8")
	if res.Rows[0][0] != nil || len(res.SetAside) != 1 {
		t.Errorf("supersedes = %v, set aside = %v", res.Rows[0][0], res.SetAside)
	}
	mustQuery(t, p, "UPDATE decisions SET answer = 'd' WHERE id = 8")
	rec := jsonFile(t, filepath.Join(p.Dir, "decisions", "8.json"))
	if rec["supersedes"] != float64(7) || rec["answer"] != "d" {
		t.Errorf("record = %v, want the link kept", rec)
	}
	sameAfterRebuild(t, p)
}

// TestSupersedePastAFastClock: the newest decision was made by a clock an hour ahead.
func TestSupersedePastAFastClock(t *testing.T) {
	t.Parallel()
	p := textPlan(t)
	ahead := time.Now().Add(time.Hour).UnixMilli() << intRandBits
	mustQuery(t, p, strings.Replace(addDecision, "(7,", fmt.Sprintf("(%d,", ahead), 1))
	id := one(t, p, fmt.Sprintf("INSERT INTO decisions (topic, question, answer, decided_by, supersedes) VALUES ('t', 'q', 'b', 'user', %d) RETURNING id", ahead))
	if id.(int64) <= ahead {
		t.Errorf("id = %v, want more than %d", id, ahead)
	}
	g := &idGen{now: time.Now, random: randomUint64}
	g.after(1<<63 - 1)
	if g.lastInt != 0 {
		t.Error("an id from the far future moved the clock")
	}
}

// repoQuery is the query of the plan schema for the open, unblocked tickets of a repo, as documented.
func repoQuery(t *testing.T, repo string) string {
	t.Helper()
	_, doc, ok := strings.Cut(Schema(), "The open, unblocked tickets of one repo:\n")
	if !ok || !strings.Contains(doc, "'github.com/team/app'") {
		t.Fatalf("the schema does not document the query: %q", doc)
	}
	doc, _, _ = strings.Cut(doc, ";")
	return strings.ReplaceAll(strings.ReplaceAll(doc, "--", ""), "github.com/team/app", repo)
}

func TestTicketsOfARepo(t *testing.T) {
	const app, web = "github.com/team/app", "github.com/team/web"
	open := func(t *testing.T, p Plan, repo string) string {
		var ids []string
		for _, r := range mustQuery(t, p, repoQuery(t, repo)).Rows {
			ids = append(ids, r[0].(string))
		}
		return strings.Join(ids, " ")
	}
	for _, fieldEvents := range []bool{false, true} {
		p := textPlan(t)
		p.FieldEvents = fieldEvents
		mustQuery(t, p, "DELETE FROM ticket_sessions")
		mustQuery(t, p, "UPDATE tickets SET status = 'done'")
		mustQuery(t, p, addTicket("A1", "", ""))
		if got := open(t, p, app); got != "A1" {
			t.Errorf("in a plan without repos: %q, want A1", got)
		}
		mustQuery(t, p, addTicket("A2", ", repo", ", '"+app+"'"))
		mustQuery(t, p, addTicket("W1", ", repo", ", '"+web+"'"))
		mustQuery(t, p, "INSERT INTO blocks (blocker, blocked) VALUES ('A2', 'W1')")
		if a, w := open(t, p, app), open(t, p, web); a != "A1 A2" || w != "A1" {
			t.Errorf("app = %q, web = %q, want \"A1 A2\" and A1: W1 waits for a ticket of another repo", a, w)
		}
		mustQuery(t, p, "UPDATE tickets SET status = 'done' WHERE id = 'A2'")
		if a, w := open(t, p, app), open(t, p, web); a != "A1" || w != "A1 W1" {
			t.Errorf("app = %q, web = %q, want A1 and \"A1 W1\"", a, w)
		}
		sameAfterRebuild(t, p)
	}
}

// TestSQLitePlanTakesExtraFields covers a plan that is not JSON yet.
func TestSQLitePlanTakesExtraFields(t *testing.T) {
	t.Parallel()
	db := applied(t)
	seedPlan(t, db)
	ctx := context.Background()
	has := func() bool {
		cols, err := tableColumns(ctx, db, "tickets")
		if err != nil {
			t.Fatal(err)
		}
		return slices.Contains(cols, "repo")
	}
	run := func(q string) {
		t.Helper()
		if _, err := queryDB(ctx, db, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	run("SELECT repo FROM tickets")
	if has() {
		t.Error("a read added columns")
	}
	run("UPDATE tickets SET " + allTicketFields + " WHERE id = 'T1'")
	if !has() {
		t.Error("the write kept no columns")
	}
	run("UPDATE tickets SET repo = NULL, assignee = NULL, points = NULL, due_date = NULL, sprint = NULL")
	if has() {
		t.Error("columns stay without a value")
	}
}
