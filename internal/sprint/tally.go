package sprint

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Column is a board column as list_project_columns returns it.
type Column struct {
	Slug    string `json:"slug"`
	IsFinal bool   `json:"isFinal"`
}

type label struct {
	Name string `json:"name"`
}

type activity struct {
	Type      string `json:"type"`
	CreatedAt string `json:"createdAt"`
	EventData struct {
		OldStatus string `json:"oldStatus"`
		NewStatus string `json:"newStatus"`
	} `json:"eventData"`
}

// InputTask is a task of the tally input.
type InputTask struct {
	Number   int        `json:"number"`
	Title    string     `json:"title"`
	Status   string     `json:"status"`
	Labels   []label    `json:"labels"`
	Activity []activity `json:"activity"`
}

// TallyInput is the JSON document `run sprint tally` reads on stdin.
type TallyInput struct {
	Sprint  string      `json:"sprint"`
	Project string      `json:"project"`
	Until   string      `json:"until"`
	Columns []Column    `json:"columns"`
	Tasks   []InputTask `json:"tasks"`
}

// ParseTallyInput decodes the stdin document; Tally validates it. Exactly one JSON value must
// be on stdin and a "tasks" key must be present, though it may be an empty array.
func ParseTallyInput(r io.Reader) (*TallyInput, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("run sprint tally: stdin is not valid JSON: %v", err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	var in TallyInput
	if err := dec.Decode(&in); err != nil {
		return nil, fmt.Errorf("run sprint tally: stdin is not valid JSON: %v", err)
	}
	var extra json.RawMessage
	switch err := dec.Decode(&extra); {
	case err == io.EOF:
	case err == nil:
		return nil, fmt.Errorf("run sprint tally: stdin is not valid JSON: trailing data after the document")
	default:
		return nil, fmt.Errorf("run sprint tally: stdin is not valid JSON: %v", err)
	}
	var present struct {
		Tasks json.RawMessage `json:"tasks"`
	}
	if err := json.Unmarshal(data, &present); err != nil {
		return nil, fmt.Errorf("run sprint tally: stdin is not valid JSON: %v", err)
	}
	if len(present.Tasks) == 0 || string(present.Tasks) == "null" {
		return nil, fmt.Errorf(`run sprint tally: "tasks" is missing`)
	}
	return &in, nil
}

// Points is the sum of the points done and in progress.
type Points struct {
	Done       int `json:"done"`
	InProgress int `json:"in_progress"`
}

// TaskOut is a counted sprint task.
type TaskOut struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
	State  string `json:"state"`
	Points int    `json:"points"`
}

// Flag marks a task whose P label is missing or ambiguous.
type Flag struct {
	ID     string   `json:"id"`
	Flag   string   `json:"flag"`
	Labels []string `json:"labels"`
	Points int      `json:"points"`
}

// Excluded is a sprint task left out of the count.
type Excluded struct {
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

// Result is the output of Tally.
type Result struct {
	Sprint   string     `json:"sprint"`
	Points   Points     `json:"points"`
	Tasks    []TaskOut  `json:"tasks"`
	Flags    []Flag     `json:"flags"`
	Excluded []Excluded `json:"excluded"`
}

var pLabel = regexp.MustCompile(`^P(\d+)$`)

// Tally adds up the points of the sprint (docs/sprint.md, Rules).
func Tally(in *TallyInput) (*Result, error) {
	if in.Sprint == "" {
		return nil, fmt.Errorf(`run sprint tally: "sprint" is missing or empty`)
	}
	if len(in.Columns) == 0 {
		return nil, fmt.Errorf(`run sprint tally: "columns" is empty`)
	}
	var until time.Time
	if in.Until != "" {
		var err error
		if until, err = time.Parse(time.RFC3339, in.Until); err != nil {
			return nil, fmt.Errorf("run sprint tally: until %q is not an RFC 3339 time", in.Until)
		}
	}
	tasks := append([]InputTask(nil), in.Tasks...)
	sort.SliceStable(tasks, func(i, j int) bool { return tasks[i].Number < tasks[j].Number })

	res := &Result{Sprint: in.Sprint, Tasks: []TaskOut{}, Flags: []Flag{}, Excluded: []Excluded{}}
	for _, t := range tasks {
		if !hasLabel(t, func(n string) bool { return n == in.Sprint }) {
			continue
		}
		id := "#" + strconv.Itoa(t.Number)
		if in.Project != "" {
			id = in.Project + "-" + strconv.Itoa(t.Number)
		}
		if hasLabel(t, func(n string) bool { return strings.EqualFold(n, "epic") }) ||
			strings.HasPrefix(strings.ToLower(t.Title), "epic:") {
			res.Excluded = append(res.Excluded, Excluded{ID: id, Reason: "epic"})
			continue
		}
		pts, flag, err := points(id, t)
		if err != nil {
			return nil, err
		}
		if flag != nil {
			res.Flags = append(res.Flags, *flag)
		}
		status, err := statusAt(id, t, until, in.Until != "")
		if err != nil {
			return nil, err
		}
		state, err := stateOf(id, status, in.Columns)
		if err != nil {
			return nil, err
		}
		switch state {
		case "done":
			res.Points.Done += pts
		case "in_progress":
			res.Points.InProgress += pts
		}
		res.Tasks = append(res.Tasks, TaskOut{ID: id, Title: t.Title, Status: status, State: state, Points: pts})
	}
	return res, nil
}

func hasLabel(t InputTask, match func(string) bool) bool {
	for _, l := range t.Labels {
		if match(l.Name) {
			return true
		}
	}
	return false
}

// points reads the P labels of t; the flag is nil when there is exactly one distinct label.
func points(id string, t InputTask) (int, *Flag, error) {
	seen := map[string]int{}
	for _, l := range t.Labels {
		if m := pLabel.FindStringSubmatch(l.Name); m != nil {
			n, err := strconv.Atoi(m[1])
			if err != nil {
				return 0, nil, fmt.Errorf(`run sprint tally: task %s: label "%s" is not a valid point count`, id, l.Name)
			}
			seen[l.Name] = n
		}
	}
	names := make([]string, 0, len(seen))
	for n := range seen {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		if seen[names[i]] != seen[names[j]] {
			return seen[names[i]] < seen[names[j]]
		}
		return names[i] < names[j]
	})
	switch len(names) {
	case 0:
		return 0, &Flag{ID: id, Flag: "no_p", Labels: []string{}, Points: 0}, nil
	case 1:
		return seen[names[0]], nil, nil
	}
	max := seen[names[len(names)-1]]
	return max, &Flag{ID: id, Flag: "two_p", Labels: names, Points: max}, nil
}

// statusAt is the status of t: the current one, or the one replayed at until.
func statusAt(id string, t InputTask, until time.Time, hasUntil bool) (string, error) {
	if !hasUntil {
		return t.Status, nil
	}
	type event struct {
		at       time.Time
		from, to string
	}
	var events []event
	for _, a := range t.Activity {
		if a.Type != "status_changed" {
			continue
		}
		at, err := time.Parse(time.RFC3339, a.CreatedAt)
		if err != nil {
			return "", fmt.Errorf("run sprint tally: task %s: activity createdAt %q is not an RFC 3339 time", id, a.CreatedAt)
		}
		events = append(events, event{at, a.EventData.OldStatus, a.EventData.NewStatus})
	}
	if len(events) == 0 {
		return t.Status, nil
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].at.Before(events[j].at) })
	status, found := "", false
	for _, e := range events {
		if e.at.After(until) {
			break
		}
		status, found = e.to, true
	}
	if !found {
		return events[0].from, nil
	}
	return status, nil
}

func stateOf(id, status string, cols []Column) (string, error) {
	for i, c := range cols {
		if c.Slug != status {
			continue
		}
		switch {
		case c.IsFinal && c.Slug == "done":
			return "done", nil
		case c.IsFinal:
			return "other", nil
		case i == 0:
			return "to_do", nil
		}
		return "in_progress", nil
	}
	return "", fmt.Errorf("run sprint tally: task %s: status %q is not a column", id, status)
}

// Text renders the result as the text output of `run sprint tally`.
func (r *Result) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %d points done, %d points in progress\n", r.Sprint, r.Points.Done, r.Points.InProgress)
	idW, ptW := 0, 2
	for _, t := range r.Tasks {
		idW = max(idW, len(t.ID))
		ptW = max(ptW, len(strconv.Itoa(t.Points)))
	}
	for _, t := range r.Tasks {
		fmt.Fprintf(&b, "%-11s  %-*s  %*d  %s\n", strings.ReplaceAll(t.State, "_", " "), idW, t.ID, ptW, t.Points, t.Title)
	}
	for _, f := range r.Flags {
		if f.Flag == "no_p" {
			fmt.Fprintf(&b, "flag: %s has no P label; counted at %d\n", f.ID, f.Points)
		} else {
			fmt.Fprintf(&b, "flag: %s has two P labels (%s); counted at %d\n", f.ID, strings.Join(f.Labels, ", "), f.Points)
		}
	}
	for _, e := range r.Excluded {
		fmt.Fprintf(&b, "excluded: %s is an %s\n", e.ID, e.Reason)
	}
	return b.String()
}
