package progress

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/kaneo"
)

func TestPickMode(t *testing.T) {
	for _, c := range []struct {
		tracker, tracking string
		want              Mode
	}{
		{"kaneo", "", ModeKaneo},
		{"kaneo", "git", ModeKaneo},
		{"store", "git", ModeGit},
		{"store", "kaneo", ModeLocal},
		{"store", "local", ModeLocal},
		{"", "", ModeLocal},
	} {
		if got := PickMode(c.tracker, c.tracking); got != c.want {
			t.Errorf("PickMode(%q, %q) = %q, want %q", c.tracker, c.tracking, got, c.want)
		}
	}
}

func TestFromLocal(t *testing.T) {
	got := FromLocal([]StoreTicket{{ID: "T1", Title: "a", Status: "in_progress", TrackerID: "X"}, {ID: "T2", Title: "b", Status: "todo"}})
	want := []Row{
		{ID: "T1", TrackerID: "X", Title: "a", Status: "in_progress", Owner: LocalOwner()},
		{ID: "T2", Title: "b", Status: "todo", Owner: LocalOwner()},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestFromGit(t *testing.T) {
	const plan = "12-2026/demo"
	body := "Plan: T9 — x (.plans/12-2026/demo/plan.sqlite)"
	tracked := StoreTicket{ID: "T1", TrackerID: "RIG-1"}
	for _, c := range []struct {
		name   string
		ticket StoreTicket
		remote Remote
		status string
		owner  string
	}{
		{"nothing", tracked, Remote{}, StatusTodo, NoOwner},
		{"branch only", tracked, Remote{Branches: []Branch{{Name: "RIG-1/x"}}}, StatusInProgress, NoOwner},
		{"open pr", tracked, Remote{PRs: []PR{{State: "OPEN", HeadRefName: "RIG-1/x", Author: "alice"}}}, StatusInProgress, "alice"},
		{"merged", tracked, Remote{
			Branches: []Branch{{Name: "RIG-1/x"}},
			PRs:      []PR{{Number: 1, State: "MERGED", HeadRefName: "RIG-1/x", Author: "bob"}, {Number: 2, State: "OPEN", HeadRefName: "RIG-1/y", Author: "carol"}},
		}, StatusDone, "carol"},
		{"closed only", tracked, Remote{PRs: []PR{{State: "CLOSED", HeadRefName: "RIG-1/x", Author: "dan"}}}, StatusTodo, "dan"},
		{"closed with branch", tracked, Remote{
			Branches: []Branch{{Name: "RIG-1/x"}},
			PRs:      []PR{{State: "CLOSED", HeadRefName: "RIG-1/x"}},
		}, StatusInProgress, NoOwner},
		{"untracked by plan line", StoreTicket{ID: "T9"}, Remote{PRs: []PR{{State: "MERGED", Body: body, Author: "eve"}}}, StatusDone, "eve"},
		{"untracked other plan", StoreTicket{ID: "T9"}, Remote{PRs: []PR{{State: "MERGED", Body: "Plan: T9 — x (.plans/12-2026/other/plan.sqlite)", Author: "eve"}}}, StatusTodo, NoOwner},
	} {
		t.Run(c.name, func(t *testing.T) {
			rows := FromGit(plan, []StoreTicket{c.ticket}, c.remote)
			if len(rows) != 1 || rows[0].Status != c.status || rows[0].Owner.Display() != c.owner || rows[0].Owner.Source != SourceGit {
				t.Errorf("rows = %+v, want status %q owner %q", rows, c.status, c.owner)
			}
		})
	}
	rows := FromGit(plan, []StoreTicket{{ID: "B"}, {ID: "A"}}, Remote{})
	if rows[0].ID != "B" || rows[1].ID != "A" {
		t.Errorf("order changed: %+v", rows)
	}
}

func TestFromKaneo(t *testing.T) {
	tasks := []kaneo.Task{
		{ID: "id-1", Identifier: "RIG-12", Title: "kaneo title", Status: "in_progress", AssigneeName: " Ann "},
		{ID: "id-2", Identifier: "RIG-13", Status: "done"},
	}
	got := FromKaneo([]StoreTicket{
		{ID: "T1", Title: "store title", TrackerID: " rig-12 "},
		{ID: "T2", TrackerID: "id-2"},
		{ID: "T3", Title: "c"},
		{ID: "T4", Title: "d", TrackerID: "RIG-99"},
		{ID: "T5", TrackerID: "RIG-12"},
	}, tasks)
	want := []Row{
		{ID: "T1", TrackerID: " rig-12 ", Title: "store title", Status: "in_progress", Owner: TicketOwner{Owner: "Ann", Source: SourceKaneo}},
		{ID: "T2", TrackerID: "id-2", Status: "done", Owner: TicketOwner{Source: SourceKaneo}},
		{ID: "T3", Title: "c", Status: StatusNotTracked, Owner: LocalOwner()},
		{ID: "T4", TrackerID: "RIG-99", Title: "d", Status: StatusUnknown, Owner: TicketOwner{Source: SourceKaneo}},
		{ID: "T5", TrackerID: "RIG-12", Title: "kaneo title", Status: "in_progress", Owner: TicketOwner{Owner: "Ann", Source: SourceKaneo}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	if got[3].Owner.Display() != NoOwner {
		t.Errorf("unknown owner shows %q", got[3].Owner.Display())
	}
}

func TestFromKaneoNumberFallback(t *testing.T) {
	tasks := []kaneo.Task{{ID: "id-9", Number: 12, HasNumber: true, Title: "numbered", Status: "done", AssigneeName: "Bo"}}
	got := FromKaneo([]StoreTicket{
		{ID: "T1", TrackerID: "RIG-12"},
		{ID: "T2", TrackerID: "RIG-x"},
	}, tasks)
	want := []Row{
		{ID: "T1", TrackerID: "RIG-12", Title: "numbered", Status: "done", Owner: TicketOwner{Owner: "Bo", Source: SourceKaneo}},
		{ID: "T2", TrackerID: "RIG-x", Status: StatusUnknown, Owner: TicketOwner{Source: SourceKaneo}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	// An identifier match wins over a number match, even when the numbered task comes first.
	mixed := []kaneo.Task{
		{ID: "b", HasNumber: true, Number: 12, Status: "todo", AssigneeName: "Bob"},
		{ID: "a", Identifier: "RIG-12", Status: "done", AssigneeName: "Ann"},
	}
	got = FromKaneo([]StoreTicket{{ID: "T1", TrackerID: "RIG-12"}}, mixed)
	want = []Row{
		{ID: "T1", TrackerID: "RIG-12", Status: "done", Owner: TicketOwner{Owner: "Ann", Source: SourceKaneo}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("mixed: got %+v\nwant %+v", got, want)
	}
}

type errRunner struct{ err error }

func (e errRunner) Run(context.Context, string, string, ...string) ([]byte, error) { return nil, e.err }

func TestReadGitUnreachable(t *testing.T) {
	_, _, err := ReadGit(context.Background(), errRunner{errors.New("boom")}, t.TempDir(), nil, "12-2026/demo", nil)
	if !errors.Is(err, ErrSourceUnreachable) || !strings.Contains(err.Error(), "gh auth login") || !strings.Contains(err.Error(), "boom") {
		t.Errorf("err = %v", err)
	}
	_, _, err = ReadGit(context.Background(), errRunner{fmt.Errorf("git: %w", exec.ErrNotFound)}, t.TempDir(), nil, "p", nil)
	if !errors.Is(err, ErrSourceUnreachable) || !strings.Contains(err.Error(), "on PATH") {
		t.Errorf("not found err = %v", err)
	}
}

type fakeLister struct {
	tasks []kaneo.Task
	err   error
	asked string
}

func (f *fakeLister) ListTasks(_ context.Context, id string) ([]kaneo.Task, error) {
	f.asked = id
	return f.tasks, f.err
}

func TestReadKaneo(t *testing.T) {
	tickets := []StoreTicket{{ID: "T1", TrackerID: "RIG-1"}}
	ok := &fakeLister{tasks: []kaneo.Task{{Identifier: "RIG-1", Status: "done", AssigneeName: "Ann"}}}
	rows, err := ReadKaneo(context.Background(), ok, "p1", tickets)
	if err != nil || ok.asked != "p1" || len(rows) != 1 || rows[0].Status != "done" || rows[0].Owner.Owner != "Ann" {
		t.Fatalf("rows=%+v err=%v asked=%q", rows, err, ok.asked)
	}
	for _, c := range []struct {
		name    string
		project string
		err     error
		want    string
	}{
		{"no project", "", nil, "kaneo.project"},
		{"no token", "p1", fmt.Errorf("x: %w", kaneo.ErrNoToken), "Configuration screen, Kaneo tab"},
		{"unauthorized", "p1", fmt.Errorf("x: %w", kaneo.ErrUnauthorized), "token was rejected"},
		{"other", "p1", errors.New("down"), "could not read Kaneo tasks: down"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := ReadKaneo(context.Background(), &fakeLister{err: c.err}, c.project, tickets)
			if !errors.Is(err, ErrSourceUnreachable) || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want %q", err, c.want)
			}
		})
	}
}
