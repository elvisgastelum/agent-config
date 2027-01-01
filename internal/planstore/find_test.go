package planstore_test

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepotest"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// filesIn is what the files under the folders hold.
func filesIn(t *testing.T, dirs ...string) map[string]string {
	t.Helper()
	files := map[string]string{}
	for _, dir := range dirs {
		if err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				files[path] = planrepotest.ReadText(t, path)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	return files
}

// TestFindRecord: an id leads to its record in every plan of the checkout and of the plan repo, and nothing is written.
func TestFindRecord(t *testing.T) {
	ctx := context.Background()
	r := planrepotest.New(t)
	code := r.A.Connect(r)
	s := openStore(t, code, code.Dir)
	alone := s
	alone.Repo = nil

	const ticketOf = "INSERT INTO tickets (epic_id, title, outcome, done_when, size, touches, tracker_id) VALUES ('%', 'Index the documents', 'o', 'd', 'P1', 'x', 'FEX-2') RETURNING id"
	add := func(p planstore.Plan, sql string) string { return run(t, p, sql).Rows[0][0].(string) }
	shared, local, old := newPlan(t, s, "rag"), newPlan(t, alone, "team-sync"), newPlan(t, alone, "old")
	epic := add(shared, addEpic)
	ticket := add(shared, strings.Replace(ticketOf, "%", epic, 1))
	run(t, shared, "UPDATE tickets SET status = 'in_progress' WHERE id = '"+ticket+"'") // an event has it, not the record
	decision := add(local, "INSERT INTO decisions (topic, question, answer, decided_by) VALUES ('store', 'Which store?', 'SQLite', 'user') RETURNING id")
	fact := add(local, "INSERT INTO facts (topic, fact, source) VALUES ('store', 'It is a file', 'docs') RETURNING id")
	finding := add(local, "INSERT INTO findings (kind, lens, detail, why) VALUES ('risk', 'scope', 'Too big', 'w') RETURNING id")
	run(t, local, "UPDATE plan SET state = 'archived'")
	planrepotest.OldIDs(t, old)
	run(t, old, "INSERT INTO epics (id, title, goal, done_when, position) VALUES ('S01', 'Old', 'g', 'd', 1)")
	run(t, old, strings.Replace(strings.Replace(ticketOf, "(epic_id", "(id, epic_id", 1), "'%'", "'T1', 'S01'", 1))
	run(t, old, "INSERT INTO facts (id, topic, fact, source) VALUES (7, 'a', 'Seven', 'docs')")

	inRepo := planstore.Found{Plan: shared.ID, State: "active", Repo: s.Repo.Key}
	inLocal := planstore.Found{Plan: local.ID, State: "archived"}
	inOld := planstore.Found{Plan: old.ID, State: "active"}
	want := func(f planstore.Found, id, kind, title, status, epic, epicTitle, dir string) planstore.Found {
		f.ID, f.Kind, f.Title, f.Status, f.Epic, f.EpicTitle, f.File = id, kind, title, status, epic, epicTitle, filepath.Join(dir, kind+"s", id+".json")
		return f
	}
	rel := func(p planstore.Plan) string { return filepath.Join(".plans", filepath.FromSlash(p.ID)) }
	first := want(inRepo, ticket, "ticket", "Index the documents", "in_progress", epic, "One", shared.Dir)
	before := filesIn(t, code.Dir, code.DataDir)
	for typed, found := range map[string][]planstore.Found{
		ticket:                  {first},
		strings.ToLower(ticket): {first},
		epic:                    {want(inRepo, epic, "epic", "One", "", "", "", shared.Dir)},
		decision:                {want(inLocal, decision, "decision", "Which store? SQLite", "", "", "", rel(local))},
		fact:                    {want(inLocal, fact, "fact", "It is a file", "", "", "", rel(local))},
		finding:                 {want(inLocal, finding, "finding", "Too big", "open", "", "", rel(local))},
		"s01":                   {want(inOld, "S01", "epic", "Old", "", "", "", rel(old))},
		"7":                     {want(inOld, "7", "fact", "Seven", "", "", "", rel(old))},
		"fex-2":                 {want(inOld, "T1", "ticket", "Index the documents", "todo", "S01", "Old", rel(old)), first},
	} {
		got, broken, err := s.FindRecord(ctx, typed)
		if err != nil || len(broken) > 0 || !slices.Equal(got, found) {
			t.Errorf("%s: %+v, %v, %v\nwant %+v", typed, got, broken, err, found)
		}
	}

	none := func(typed, want string) {
		t.Helper()
		var lookup *planstore.LookupError
		if got, _, err := s.FindRecord(ctx, typed); len(got) > 0 || !errors.As(err, &lookup) || err.Error() != want {
			t.Errorf("%s: %+v, %v\nwant %s", typed, got, err, want)
		}
	}
	looked := "; agi looked in .plans and in the plan repo " + s.Repo.Key
	none("Index", "no plan has the record Index"+looked)
	none("rag-00000", "no plan has the record rag-00000"+looked+". The ids of plan "+shared.ID+" start with RAG")
	if after := filesIn(t, code.Dir, code.DataDir); !maps.Equal(before, after) {
		t.Error("the search changed a file")
	}

	// Two machines made one id, in two kinds: both are found.
	twice := func(id string) string { return filepath.Join(local.Dir, "facts", id+".json") }
	planrepotest.WriteText(t, twice(decision), strings.Replace(planrepotest.ReadText(t, twice(fact)), fact, decision, 1), 0o644)
	if got, _, err := s.FindRecord(ctx, decision); err != nil || len(got) != 2 || got[0].Kind != "decision" || got[1].Kind != "fact" {
		t.Errorf("one id in two kinds: %+v, %v", got, err)
	}

	// The plan is on another branch: its engine stays.
	if err := os.Remove(filepath.Join(local.Dir, planstore.PlanJSON)); err != nil {
		t.Fatal(err)
	}
	none(decision, "no plan has the record "+decision+looked+". The ids of plan "+local.ID+" start with TES, and this checkout does not have that plan: it is on another branch, or deleted")

	// A plan that agi cannot read does not hide the others.
	planrepotest.WriteText(t, filepath.Join(old.Dir, "tickets", "T1.json"), "{", 0o644)
	if got, broken, err := s.FindRecord(ctx, ticket); err != nil || !slices.Equal(got, []planstore.Found{first}) || len(broken) > 0 {
		t.Errorf("beside a broken plan: %+v, %v, %v", got, broken, err)
	}
	if _, broken, err := s.FindRecord(ctx, "S01"); err == nil || len(broken) != 1 || !strings.Contains(broken[0].Error(), "plan "+old.ID+": ") {
		t.Errorf("in a broken plan: %v, %v", broken, err)
	}
}
