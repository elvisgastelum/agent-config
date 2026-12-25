package kaneo_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/kaneo"
)

func tasksClient(t *testing.T, h http.HandlerFunc, tok string, opts kaneo.Options) (*kaneo.Client, *recorder) {
	t.Helper()
	store, p := newEnv(t)
	s := newServer(t, h)
	if err := store.Set(s.srv.URL, tok); err != nil {
		t.Fatal(err)
	}
	c, err := kaneo.New(p, kaneo.Instance{Name: "work", URL: s.srv.URL}, opts)
	if err != nil {
		t.Fatal(err)
	}
	return c, s
}

func jsonBody(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, body)
	}
}

func TestNormalizeStatus(t *testing.T) {
	for in, want := range map[string]string{
		"to-do":       "todo",
		"todo":        "todo",
		"To Do":       "todo",
		"in-progress": "in_progress",
		"In Review":   "in_progress",
		"in-review":   "in_progress",
		"done":        "done",
		"Done":        "done",
		"planned":     "planned",
		"Backlog QA":  "Backlog QA",
		"":            "",
	} {
		if got := kaneo.NormalizeStatus(in); got != want {
			t.Errorf("NormalizeStatus(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIdentifier(t *testing.T) {
	if got := kaneo.Identifier("RIG", 173); got != "RIG-173" {
		t.Errorf("got %q", got)
	}
	for _, tc := range []struct {
		slug string
		n    int
	}{{"", 173}, {"RIG", 0}, {"RIG", -1}} {
		if got := kaneo.Identifier(tc.slug, tc.n); got != "" {
			t.Errorf("Identifier(%q, %d) = %q, want empty", tc.slug, tc.n, got)
		}
	}
}

const projectJSON = `{
  "id": "proj1",
  "slug": "RIG",
  "ignored": {"x": 1},
  "columns": [
    {"id": "c1", "slug": "to-do", "name": "To Do", "isFinal": false, "tasks": [
      {"id": "t1", "number": 1, "title": "First", "status": "to-do", "assigneeId": "u1", "assigneeName": "Ann", "priority": "high"},
      {"id": "t2", "number": 2, "title": "No status", "assigneeId": null, "assigneeName": null}
    ]},
    {"id": "c2", "slug": "in-progress", "name": "In Progress", "isFinal": false, "tasks": [
      {"id": "t3", "number": 3, "title": "Second", "status": "in-progress", "assigneeId": "u2", "assigneeName": "Bob"}
    ]},
    {"id": "c3", "slug": "", "name": "Done", "isFinal": true, "tasks": [
      {"id": "t4", "number": 4, "title": "Named column", "status": ""}
    ]}
  ],
  "plannedTasks": [
    {"id": "t5", "number": null, "title": "Planned", "status": "planned", "assigneeId": null, "assigneeName": null}
  ],
  "archivedTasks": [
    {"id": "t6", "number": 6, "title": "Archived", "status": "done"}
  ]
}`

func wantProjectTasks() []kaneo.Task {
	return []kaneo.Task{
		{ID: "t1", Number: 1, HasNumber: true, Identifier: "RIG-1", Title: "First", Status: "todo", Column: "to-do", AssigneeID: "u1", AssigneeName: "Ann"},
		{ID: "t2", Number: 2, HasNumber: true, Identifier: "RIG-2", Title: "No status", Status: "todo", Column: "to-do"},
		{ID: "t3", Number: 3, HasNumber: true, Identifier: "RIG-3", Title: "Second", Status: "in_progress", Column: "in-progress", AssigneeID: "u2", AssigneeName: "Bob"},
		{ID: "t4", Number: 4, HasNumber: true, Identifier: "RIG-4", Title: "Named column", Status: "done", Column: "Done"},
		{ID: "t5", Title: "Planned", Status: "planned", Column: "planned"},
		{ID: "t6", Number: 6, HasNumber: true, Identifier: "RIG-6", Title: "Archived", Status: "done", Column: "done"},
	}
}

func TestListTasksProjectShape(t *testing.T) {
	c, s := tasksClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/tasks/proj1" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") == "" {
			t.Error("no Authorization header")
		}
		jsonBody(projectJSON)(w, r)
	}, "tok-tasks-SECRET", kaneo.Options{})
	got, err := c.ListTasks(context.Background(), "proj1")
	if err != nil {
		t.Fatal(err)
	}
	want := wantProjectTasks()
	if len(got) != len(want) {
		t.Fatalf("got %d tasks: %+v", len(got), got)
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Errorf("task %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if n := len(s.seen()); n != 1 {
		t.Errorf("server saw %d requests", n)
	}
}

func TestListTasksWrappedShape(t *testing.T) {
	c, _ := tasksClient(t, jsonBody(`{"data":`+projectJSON+`,"pagination":{"page":1}}`), "tok-wrap", kaneo.Options{})
	got, err := c.ListTasks(context.Background(), "proj1")
	if err != nil {
		t.Fatal(err)
	}
	if want := wantProjectTasks(); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestListTasksWrappedFlatList(t *testing.T) {
	c, _ := tasksClient(t, jsonBody(`{"data":[{"id":"a","number":7,"title":"Flat","status":"done"}],"pagination":{"page":1}}`), "tok-wflat", kaneo.Options{})
	got, err := c.ListTasks(context.Background(), "proj1")
	if err != nil {
		t.Fatal(err)
	}
	want := []kaneo.Task{{ID: "a", Number: 7, HasNumber: true, Title: "Flat", Status: "done", Column: "done"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	c, _ = tasksClient(t, jsonBody(`{"data":[],"pagination":{}}`), "tok-wempty", kaneo.Options{})
	got, err = c.ListTasks(context.Background(), "proj1")
	if err != nil || got == nil || len(got) != 0 {
		t.Errorf("empty: got %+v, err %v", got, err)
	}
}

func TestListTasksDropsBadTask(t *testing.T) {
	c, _ := tasksClient(t, jsonBody(`[{"id":"a","number":1,"title":"Good"},{"id":"b","number":"5","title":"Bad number"},{"id":"c","title":7},{"id":"d","number":2,"title":"Also good"}]`), "tok-bad", kaneo.Options{})
	got, err := c.ListTasks(context.Background(), "proj1")
	if err != nil {
		t.Fatal(err)
	}
	want := []kaneo.Task{
		{ID: "a", Number: 1, HasNumber: true, Title: "Good"},
		{ID: "d", Number: 2, HasNumber: true, Title: "Also good"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestListTasksFlatShape(t *testing.T) {
	c, _ := tasksClient(t, jsonBody(`[{"id":"a","number":7,"title":"Flat","status":"Done","assigneeName":"Cy"},{"id":"b","title":"Bare"}]`), "tok-flat", kaneo.Options{})
	got, err := c.ListTasks(context.Background(), "proj1")
	if err != nil {
		t.Fatal(err)
	}
	want := []kaneo.Task{
		{ID: "a", Number: 7, HasNumber: true, Title: "Flat", Status: "done", Column: "Done", AssigneeName: "Cy"},
		{ID: "b", Title: "Bare"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestListTasksEscapesProjectID(t *testing.T) {
	c, _ := tasksClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != "/tasks/a%20b" {
			t.Errorf("escaped path = %q", r.URL.EscapedPath())
		}
		jsonBody(`[]`)(w, r)
	}, "tok-esc", kaneo.Options{})
	if _, err := c.ListTasks(context.Background(), "a b"); err != nil {
		t.Fatal(err)
	}
}

func TestListTasksEmptyProjectID(t *testing.T) {
	c, s := tasksClient(t, jsonBody(`[]`), "tok-empty", kaneo.Options{})
	for _, id := range []string{"", "   "} {
		if _, err := c.ListTasks(context.Background(), id); err == nil {
			t.Errorf("%q: expected an error", id)
		}
	}
	if n := len(s.seen()); n != 0 {
		t.Errorf("server saw %d requests", n)
	}
}

func TestListTasksStatusErrors(t *testing.T) {
	status := 500
	c, _ := tasksClient(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", status)
	}, "tok-status", kaneo.Options{})
	_, err := c.ListTasks(context.Background(), "proj1")
	var ke *kaneo.Error
	if !errors.As(err, &ke) || ke.StatusCode != 500 {
		t.Fatalf("500: %v", err)
	}
	status = 401
	_, err = c.ListTasks(context.Background(), "proj1")
	if !errors.Is(err, kaneo.ErrUnauthorized) {
		t.Fatalf("401: %v", err)
	}
}

func TestListTasksUnexpectedShape(t *testing.T) {
	for _, body := range []string{`"oops"`, `42`, `{"other":1}`, `{"data":null}`, `{"columns":"x"}`, `{"columns":[{"tasks":"x"}]}`, `null`} {
		c, _ := tasksClient(t, jsonBody(body), "tok-unexp", kaneo.Options{})
		_, err := c.ListTasks(context.Background(), "proj1")
		if !errors.Is(err, kaneo.ErrUnexpectedResponse) {
			t.Errorf("%s: err = %v", body, err)
		}
	}
}

func TestListTasksInvalidJSON(t *testing.T) {
	const body = `{"data":`
	c, _ := tasksClient(t, jsonBody(body), "tok-invalid", kaneo.Options{})
	_, err := c.ListTasks(context.Background(), "proj1")
	if !errors.Is(err, kaneo.ErrUnexpectedResponse) {
		t.Fatalf("err = %v", err)
	}
	if strings.Contains(err.Error(), "data") {
		t.Errorf("error echoes body: %v", err)
	}
}

func TestListTasksEnvelopeSlugFallback(t *testing.T) {
	c, _ := tasksClient(t, jsonBody(`{"slug":"RIG","data":{"columns":[{"slug":"todo","tasks":[{"id":"a","number":5,"title":"t"}]}]}}`), "tok-slug", kaneo.Options{})
	got, err := c.ListTasks(context.Background(), "proj1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Identifier != "RIG-5" {
		t.Errorf("got %+v", got)
	}
}

func TestListTasksNoLeak(t *testing.T) {
	tok := leakNewTok(t, "tasks")
	const bodySecret = "BODYSECRET-do-not-echo"
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	mode := "ok"
	c, _ := tasksClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch mode {
		case "ok":
			jsonBody(projectJSON)(w, r)
		case "500":
			http.Error(w, bodySecret, http.StatusInternalServerError)
		case "401":
			http.Error(w, bodySecret, http.StatusUnauthorized)
		default:
			jsonBody(`"`+bodySecret+`"`)(w, r)
		}
	}, tok.val, kaneo.Options{Logger: logger})
	for _, m := range []string{"ok", "500", "401", "shape"} {
		mode = m
		_, err := c.ListTasks(context.Background(), "proj1")
		if (m == "ok") != (err == nil) {
			t.Errorf("%s: err = %v", m, err)
		}
		leakErr(t, "tasks "+m, err, tok)
		if err != nil {
			for _, verb := range []string{"%v", "%+v"} {
				if strings.Contains(fmt.Sprintf(verb, err), bodySecret) {
					t.Errorf("%s: server body in error (%s)", m, verb)
				}
			}
		}
	}
	if logBuf.Len() == 0 {
		t.Error("the logger wrote no records")
	}
	leakScan(t, "slog debug buffer", logBuf.String(), tok)
	if strings.Contains(logBuf.String(), bodySecret) {
		t.Error("server body in log")
	}
}
