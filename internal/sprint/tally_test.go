package sprint

import (
	"encoding/json"
	"strings"
	"testing"
)

const baseColumns = `[{"slug":"to-do","isFinal":false},{"slug":"in-progress","isFinal":false},{"slug":"done","isFinal":true},{"slug":"cancelled","isFinal":true}]`

func tally(t *testing.T, doc string) (*Result, error) {
	t.Helper()
	in, err := ParseTallyInput(strings.NewReader(doc))
	if err != nil {
		return nil, err
	}
	return Tally(in)
}

func task(number int, title, status string, labels ...string) string {
	var ls []string
	for _, l := range labels {
		ls = append(ls, `{"name":"`+l+`"}`)
	}
	return `{"number":` + itoa(number) + `,"title":"` + title + `","status":"` + status + `","labels":[` + strings.Join(ls, ",") + `]}`
}

func doc(extra string, tasks ...string) string {
	return `{"sprint":"sprint-2026-01","project":"ACG"` + extra + `,"columns":` + baseColumns + `,"tasks":[` + strings.Join(tasks, ",") + `]}`
}

func TestTallyCounting(t *testing.T) {
	r, err := tally(t, doc("",
		task(9, "other sprint", "done", "sprint-2026-02", "P8"),
		task(7, "later", "to-do", "sprint-2026-01", "P2"),
		task(3, "done one", "done", "sprint-2026-01", "P3"),
		task(5, "wip", "in-progress", "sprint-2026-01", "P5"),
		task(6, "cancelled", "cancelled", "sprint-2026-01", "P13"),
		task(1, "Epic: big", "in-progress", "sprint-2026-01", "P21"),
		task(2, "plain", "done", "sprint-2026-01", "EPIC"),
		task(4, "two", "done", "sprint-2026-01", "P3", "P2", "P3"),
		task(8, "none", "in-progress", "sprint-2026-01"),
	))
	if err != nil {
		t.Fatal(err)
	}
	if r.Points.Done != 6 || r.Points.InProgress != 5 {
		t.Errorf("points = %+v", r.Points)
	}
	var ids []string
	states := map[string]string{}
	for _, tk := range r.Tasks {
		ids = append(ids, tk.ID)
		states[tk.ID] = tk.State
	}
	if got := strings.Join(ids, ","); got != "ACG-3,ACG-4,ACG-5,ACG-6,ACG-7,ACG-8" {
		t.Errorf("ids = %s", got)
	}
	for id, want := range map[string]string{"ACG-3": "done", "ACG-4": "done", "ACG-5": "in_progress", "ACG-6": "other", "ACG-7": "to_do", "ACG-8": "in_progress"} {
		if states[id] != want {
			t.Errorf("%s state = %s, want %s", id, states[id], want)
		}
	}
	if len(r.Excluded) != 2 || r.Excluded[0] != (Excluded{ID: "ACG-1", Reason: "epic"}) || r.Excluded[1].ID != "ACG-2" {
		t.Errorf("excluded = %+v", r.Excluded)
	}
	if len(r.Flags) != 2 {
		t.Fatalf("flags = %+v", r.Flags)
	}
	if f := r.Flags[0]; f.ID != "ACG-4" || f.Flag != "two_p" || f.Points != 3 || strings.Join(f.Labels, ",") != "P2,P3" {
		t.Errorf("two_p = %+v", f)
	}
	if f := r.Flags[1]; f.ID != "ACG-8" || f.Flag != "no_p" || f.Points != 0 || f.Labels == nil || len(f.Labels) != 0 {
		t.Errorf("no_p = %+v", f)
	}
}

func TestTallyWithoutProjectUsesHash(t *testing.T) {
	d := strings.Replace(doc("", task(3, "x", "done", "sprint-2026-01", "P1")), `"project":"ACG",`, "", 1)
	r, err := tally(t, d)
	if err != nil {
		t.Fatal(err)
	}
	if r.Tasks[0].ID != "#3" {
		t.Errorf("id = %s", r.Tasks[0].ID)
	}
}

func TestTallyUntilReplay(t *testing.T) {
	ev := func(at, from, to string) string {
		return `{"type":"status_changed","createdAt":"` + at + `","eventData":{"oldStatus":"` + from + `","newStatus":"` + to + `"}}`
	}
	withActivity := func(number int, status string, events ...string) string {
		s := task(number, "t", status, "sprint-2026-01", "P3")
		return strings.TrimSuffix(s, "}") + `,"activity":[` + strings.Join(append(events, `{"type":"comment","createdAt":"2026-01-01T00:00:00Z"}`), ",") + `]}`
	}
	d := doc(`,"until":"2026-01-14T23:59:59Z"`,
		// latest event at or before until: in-progress at the 10th, done on the 20th -> in-progress
		withActivity(1, "done", ev("2026-01-08T10:00:00Z", "to-do", "in-progress"), ev("2026-01-20T10:00:00Z", "in-progress", "done")),
		// all events later: oldStatus of the earliest -> to-do
		withActivity(2, "done", ev("2026-01-20T10:00:00Z", "in-progress", "done"), ev("2026-01-18T10:00:00Z", "to-do", "in-progress")),
		// no status events: current status
		withActivity(3, "in-progress"),
		// event exactly at until counts
		withActivity(4, "to-do", ev("2026-01-14T23:59:59Z", "to-do", "done")),
	)
	r, err := tally(t, d)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, tk := range r.Tasks {
		got[tk.ID] = tk.Status
	}
	want := map[string]string{"ACG-1": "in-progress", "ACG-2": "to-do", "ACG-3": "in-progress", "ACG-4": "done"}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("%s status = %s, want %s", id, got[id], w)
		}
	}
	if r.Points.Done != 3 || r.Points.InProgress != 6 {
		t.Errorf("points = %+v", r.Points)
	}
}

func TestTallyErrors(t *testing.T) {
	cases := []struct{ name, doc, want string }{
		{"unknown status", doc("", task(3, "x", "weird", "sprint-2026-01", "P1")), `run sprint tally: task ACG-3: status "weird" is not a column`},
		{"missing sprint", `{"columns":` + baseColumns + `,"tasks":[]}`, "run sprint tally: "},
		{"empty sprint", `{"sprint":"","columns":` + baseColumns + `,"tasks":[]}`, "run sprint tally: "},
		{"no columns", `{"sprint":"s","columns":[],"tasks":[]}`, "run sprint tally: "},
		{"bad until", doc(`,"until":"yesterday"`), "run sprint tally: "},
		{"invalid json", `{nope`, "run sprint tally: stdin is not valid JSON: "},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r, err := tally(t, tc.doc)
			if err == nil || r != nil || !strings.HasPrefix(err.Error(), tc.want) {
				t.Errorf("r=%v err=%v, want prefix %q", r, err, tc.want)
			}
		})
	}
	if _, err := tally(t, `{"columns":[]}`); err == nil || !strings.Contains(err.Error(), "sprint") {
		t.Errorf("missing sprint err = %v", err)
	}
}

func TestTallyTrailingData(t *testing.T) {
	_, err := ParseTallyInput(strings.NewReader(doc("") + " junk"))
	if err == nil || !strings.HasPrefix(err.Error(), "run sprint tally: stdin is not valid JSON: ") {
		t.Errorf("err = %v", err)
	}
	if _, err := ParseTallyInput(strings.NewReader(doc("") + "\n  ")); err != nil {
		t.Errorf("trailing whitespace err = %v", err)
	}
}

func TestTallyHugePointLabel(t *testing.T) {
	_, err := tally(t, doc("", task(3, "x", "done", "sprint-2026-01", "P99999999999999999999")))
	want := `run sprint tally: task ACG-3: label "P99999999999999999999" is not a valid point count`
	if err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
}

func TestTallyTasksMissing(t *testing.T) {
	missing := `{"sprint":"sprint-2026-01","columns":` + baseColumns + `}`
	null := `{"sprint":"sprint-2026-01","columns":` + baseColumns + `,"tasks":null}`
	for _, d := range []string{missing, null} {
		if _, err := tally(t, d); err == nil || err.Error() != `run sprint tally: "tasks" is missing` {
			t.Errorf("%s: err = %v", d, err)
		}
	}
	r, err := tally(t, doc(""))
	if err != nil || len(r.Tasks) != 0 {
		t.Errorf("empty tasks: r=%+v err=%v", r, err)
	}
}

func TestTallyEmptyListsMarshalAsArrays(t *testing.T) {
	r, err := tally(t, doc(""))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(r)
	for _, k := range []string{`"tasks":[]`, `"flags":[]`, `"excluded":[]`} {
		if !strings.Contains(string(b), k) {
			t.Errorf("%s missing in %s", k, b)
		}
	}
}

func TestTallyText(t *testing.T) {
	r, err := tally(t, doc("",
		task(3, "Add the thing", "done", "sprint-2026-01", "P3"),
		task(5, "Wire", "in-progress", "sprint-2026-01", "P5"),
		task(7, "Later", "to-do", "sprint-2026-01", "P2"),
		task(9, "Two", "to-do", "sprint-2026-01", "P2", "P3"),
		task(10, "None", "to-do", "sprint-2026-01"),
		task(1, "Epic: x", "to-do", "sprint-2026-01"),
	))
	if err != nil {
		t.Fatal(err)
	}
	want := `sprint-2026-01: 3 points done, 5 points in progress
done         ACG-3    3  Add the thing
in progress  ACG-5    5  Wire
to do        ACG-7    2  Later
to do        ACG-9    3  Two
to do        ACG-10   0  None
flag: ACG-9 has two P labels (P2, P3); counted at 3
flag: ACG-10 has no P label; counted at 0
excluded: ACG-1 is an epic
`
	if got := r.Text(); got != want {
		t.Errorf("text:\n%s\nwant:\n%s", got, want)
	}
}
