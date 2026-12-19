package progress

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/kaneo"
)

// TaskLister lists a Kaneo project's tasks. *kaneo.Client satisfies it.
type TaskLister interface {
	ListTasks(ctx context.Context, projectID string) ([]kaneo.Task, error)
}

// FromKaneo joins tickets to Kaneo tasks by tracker id: the id matches a task's identifier
// (such as RIG-12) case-insensitively, or a raw task id exactly. When no task matches that
// way, a task with no identifier but a number matches a key whose suffix after the last "-"
// is that number (ListTasks is per project, so numbers are unique). A match keeps the store
// title (the task title when the store has none) and takes the task's status and assignee. A
// ticket without a tracker id is "not tracked"; one whose task is missing is "unknown".
func FromKaneo(tickets []StoreTicket, tasks []kaneo.Task) []Row {
	rows := make([]Row, 0, len(tickets))
	for _, t := range tickets {
		row := Row{ID: t.ID, TrackerID: t.TrackerID, Title: t.Title}
		key := strings.TrimSpace(t.TrackerID)
		if key == "" {
			row.Status, row.Owner = StatusNotTracked, LocalOwner()
			rows = append(rows, row)
			continue
		}
		var found *kaneo.Task
		for i := range tasks {
			if tasks[i].ID == key || (tasks[i].Identifier != "" && strings.EqualFold(tasks[i].Identifier, key)) {
				found = &tasks[i]
				break
			}
		}
		if found == nil {
			if i := strings.LastIndex(key, "-"); i >= 0 {
				if n, err := strconv.Atoi(key[i+1:]); err == nil && n > 0 {
					for j := range tasks {
						if tasks[j].Identifier == "" && tasks[j].HasNumber && tasks[j].Number == n {
							found = &tasks[j]
							break
						}
					}
				}
			}
		}
		if found == nil {
			row.Status, row.Owner = StatusUnknown, TicketOwner{Source: SourceKaneo}
			rows = append(rows, row)
			continue
		}
		if strings.TrimSpace(row.Title) == "" {
			row.Title = found.Title
		}
		row.Status, row.Owner = found.Status, KaneoOwner(found.AssigneeName)
		rows = append(rows, row)
	}
	return rows
}

// ReadKaneo lists the project's tasks and runs FromKaneo. A failure wraps
// ErrSourceUnreachable and says what to do; it never carries a token.
func ReadKaneo(ctx context.Context, l TaskLister, projectID string, tickets []StoreTicket) ([]Row, error) {
	if strings.TrimSpace(projectID) == "" {
		return nil, fmt.Errorf("%w: kaneo mode needs the Kaneo project ID; set kaneo.project in .plans/settings.json or the global plans settings", ErrSourceUnreachable)
	}
	tasks, err := l.ListTasks(ctx, projectID)
	if err != nil {
		switch {
		case errors.Is(err, kaneo.ErrNoToken):
			return nil, fmt.Errorf("%w: no Kaneo token is saved for this instance; add it in agi's Configuration screen, Kaneo tab", ErrSourceUnreachable)
		case errors.Is(err, kaneo.ErrUnauthorized):
			return nil, fmt.Errorf("%w: the saved Kaneo token was rejected; save a new one in the Configuration screen, Kaneo tab", ErrSourceUnreachable)
		}
		return nil, fmt.Errorf("%w: could not read Kaneo tasks: %v", ErrSourceUnreachable, err)
	}
	return FromKaneo(tickets, tasks), nil
}
