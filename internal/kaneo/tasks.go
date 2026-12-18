package kaneo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
)

// tasksRoute is the route prefix that lists the tasks of one project. The route and the response
// fields were read from Kaneo's source and are unconfirmed against a live instance.
const tasksRoute = "/tasks/"

// ErrUnexpectedResponse is wrapped by the error returned when a task response has a shape the
// client does not know. The error names the method, path and instance, never the body.
var ErrUnexpectedResponse = errors.New("kaneo: unexpected response")

// Task is one Kaneo task.
type Task struct {
	// ID is the Kaneo task ID.
	ID string
	// Number is the per-project task number. It is only meaningful when HasNumber is true;
	// HasNumber is false when Kaneo sent no number (absent or null).
	Number    int
	HasNumber bool
	// Identifier is the project slug and number, such as "RIG-173". It is empty when the
	// response carried no slug or the task has no number.
	Identifier string
	Title      string
	// Status is the normalized status (see NormalizeStatus).
	Status string
	// Column is the raw column or status slug as Kaneo returned it.
	Column       string
	AssigneeID   string
	AssigneeName string
}

type rawTask struct {
	ID           string `json:"id"`
	Number       *int   `json:"number"`
	Title        string `json:"title"`
	Status       string `json:"status"`
	AssigneeID   string `json:"assigneeId"`
	AssigneeName string `json:"assigneeName"`
}

type rawColumn struct {
	Slug  string            `json:"slug"`
	Name  string            `json:"name"`
	Tasks []json.RawMessage `json:"tasks"`
}

type rawProject struct {
	Slug          string             `json:"slug"`
	Columns       *[]rawColumn       `json:"columns"`
	PlannedTasks  *[]json.RawMessage `json:"plannedTasks"`
	ArchivedTasks *[]json.RawMessage `json:"archivedTasks"`
}

type rawEnvelope struct {
	rawProject
	Data json.RawMessage `json:"data"`
}

// ListTasks returns the tasks of a project: the tasks of each column in order, then the planned
// tasks, then the archived tasks. A task whose fields have the wrong type (such as a string
// number) is dropped; it does not fail the list. A task list that is not an array fails with
// ErrUnexpectedResponse.
func (c *Client) ListTasks(ctx context.Context, projectID string) ([]Task, error) {
	if strings.TrimSpace(projectID) == "" {
		return nil, fmt.Errorf("kaneo: list tasks on instance %s: project ID must not be empty", c.label())
	}
	path := tasksRoute + url.PathEscape(projectID)
	var raw json.RawMessage
	unexpected := fmt.Errorf("%w of GET %s on instance %s", ErrUnexpectedResponse, path, c.label())
	if err := c.Get(ctx, path, &raw); err != nil {
		// A body that is not valid JSON fails Do's decode; report it without the decoder's text.
		var syntax *json.SyntaxError
		if errors.As(err, &syntax) || errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, unexpected
		}
		return nil, err
	}
	data := bytes.TrimSpace(raw)
	if len(data) == 0 {
		return nil, unexpected
	}
	switch data[0] {
	case '[':
		var flat []json.RawMessage
		if err := json.Unmarshal(data, &flat); err != nil {
			return nil, unexpected
		}
		return convertTasks("", nil, flat), nil
	case '{':
		var env rawEnvelope
		if err := json.Unmarshal(data, &env); err != nil {
			return nil, unexpected
		}
		project := env.rawProject
		if d := bytes.TrimSpace(env.Data); len(d) > 0 && !bytes.Equal(d, []byte("null")) {
			if d[0] == '[' {
				var flat []json.RawMessage
				if err := json.Unmarshal(d, &flat); err != nil {
					return nil, unexpected
				}
				return convertTasks(env.Slug, nil, flat), nil
			}
			project = rawProject{}
			if err := json.Unmarshal(d, &project); err != nil {
				return nil, unexpected
			}
			if project.Slug == "" {
				project.Slug = env.Slug
			}
		}
		if project.Columns == nil && project.PlannedTasks == nil && project.ArchivedTasks == nil {
			return nil, unexpected
		}
		var out []Task
		if project.Columns != nil {
			for _, col := range *project.Columns {
				fallback := col.Slug
				if fallback == "" {
					fallback = col.Name
				}
				out = append(out, convertTasks(project.Slug, &fallback, col.Tasks)...)
			}
		}
		if project.PlannedTasks != nil {
			out = append(out, convertTasks(project.Slug, nil, *project.PlannedTasks)...)
		}
		if project.ArchivedTasks != nil {
			out = append(out, convertTasks(project.Slug, nil, *project.ArchivedTasks)...)
		}
		return out, nil
	}
	return nil, unexpected
}

// convertTasks maps raw tasks to Tasks. A task without a status takes fallback when it is set.
// A task that does not decode is dropped.
func convertTasks(slug string, fallback *string, in []json.RawMessage) []Task {
	out := make([]Task, 0, len(in))
	for _, item := range in {
		var r rawTask
		if bytes.Equal(bytes.TrimSpace(item), []byte("null")) || json.Unmarshal(item, &r) != nil {
			continue
		}
		col := r.Status
		if col == "" && fallback != nil {
			col = *fallback
		}
		t := Task{
			ID:           r.ID,
			Title:        r.Title,
			Status:       NormalizeStatus(col),
			Column:       col,
			AssigneeID:   r.AssigneeID,
			AssigneeName: r.AssigneeName,
		}
		if r.Number != nil {
			t.Number = *r.Number
			t.HasNumber = true
			t.Identifier = Identifier(slug, *r.Number)
		}
		out = append(out, t)
	}
	return out
}

// Identifier returns the task identifier such as "RIG-173". It is empty when slug is empty or
// number is not positive.
func Identifier(slug string, number int) string {
	if slug == "" || number <= 0 {
		return ""
	}
	return slug + "-" + strconv.Itoa(number)
}

// NormalizeStatus maps a Kaneo column slug or name to "todo", "in_progress" or "done". Any other
// value is returned unchanged.
func NormalizeStatus(s string) string {
	key := strings.ToLower(strings.TrimSpace(s))
	key = strings.NewReplacer(" ", "-", "_", "-").Replace(key)
	switch key {
	case "to-do", "todo":
		return "todo"
	case "in-progress", "in-review":
		return "in_progress"
	case "done":
		return "done"
	}
	return s
}
