package progress

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

// Mode is where a plan's progress is read from.
type Mode string

const (
	// ModeKaneo reads each ticket's status and owner from its Kaneo task.
	ModeKaneo Mode = "kaneo"
	// ModeGit reads them from origin's branches and pull requests.
	ModeGit Mode = "git"
	// ModeLocal shows what the local plan store holds.
	ModeLocal Mode = "local"
)

// The statuses a Row can show. Kaneo and the plan store may add their own raw column names.
const (
	StatusTodo       = "todo"
	StatusInProgress = "in_progress"
	StatusDone       = "done"
	// StatusUnknown is a Kaneo-tracked ticket whose task was not found.
	StatusUnknown = "unknown"
	// StatusNotTracked is a ticket without a tracker id in Kaneo mode.
	StatusNotTracked = "not tracked"
)

// PickMode picks the source of progress. A plan whose tracker is "kaneo" reads Kaneo; any
// other plan reads git when the settings track in git; everything else is local.
func PickMode(planTracker, settingsTracking string) Mode {
	if planTracker == "kaneo" {
		return ModeKaneo
	}
	if settingsTracking == "git" {
		return ModeGit
	}
	return ModeLocal
}

// StoreTicket is a ticket row as the plan store has it.
type StoreTicket struct {
	ID, Title, Status, TrackerID string
}

// Row is one line of the progress table. Owner.Source is the SOURCE column.
type Row struct {
	ID, TrackerID, Title, Status string
	Owner                        TicketOwner
}

// ErrSourceUnreachable means the progress source (git, its provider or Kaneo) could not be read.
// The error message says what to do about it.
var ErrSourceUnreachable = errors.New("progress: source unreachable")

// FromLocal shows the store statuses as they are, with no owner.
func FromLocal(tickets []StoreTicket) []Row {
	rows := make([]Row, 0, len(tickets))
	for _, t := range tickets {
		rows = append(rows, Row{ID: t.ID, TrackerID: t.TrackerID, Title: t.Title, Status: t.Status, Owner: LocalOwner()})
	}
	return rows
}

// FromGit derives each ticket's status from the remote, in input order: any merged pull
// request is done; otherwise any open pull request or any branch is in_progress; otherwise
// todo (a closed, unmerged pull request with no branch is todo). The owner is the pull
// request author (GitOwner).
func FromGit(planID string, tickets []StoreTicket, remote Remote) []Row {
	in := make([]Ticket, 0, len(tickets))
	for _, t := range tickets {
		in = append(in, Ticket{ID: t.ID, TrackerID: t.TrackerID})
	}
	matches := MatchTickets(planID, in, remote)
	rows := make([]Row, 0, len(tickets))
	for i, t := range tickets {
		m := matches[i]
		status := StatusTodo
		if len(m.Branches) > 0 {
			status = StatusInProgress
		}
		for _, p := range m.PRs {
			if strings.EqualFold(strings.TrimSpace(p.State), "OPEN") {
				status = StatusInProgress
			}
		}
		for _, p := range m.PRs {
			if strings.EqualFold(strings.TrimSpace(p.State), "MERGED") {
				status = StatusDone
				break
			}
		}
		rows = append(rows, Row{ID: t.ID, TrackerID: t.TrackerID, Title: t.Title, Status: status, Owner: GitOwner(m.PRs)})
	}
	return rows
}

// ReadGit reads origin's branches and pull requests for the checkout in dir and runs FromGit. hosts
// chooses the provider, see provider.PullRequests. prsMissing is not empty when the rows come from
// the branches alone: it says why, and the caller must show it. A failure wraps
// ErrSourceUnreachable.
func ReadGit(ctx context.Context, r Runner, dir string, hosts map[string]planrepo.Provider, planID string, tickets []StoreTicket) (rows []Row, prsMissing string, err error) {
	remote, err := Read(ctx, r, dir, hosts)
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, "", fmt.Errorf("%w: git mode needs git on PATH: %v", ErrSourceUnreachable, err)
		}
		return nil, "", fmt.Errorf("%w: git mode reads origin's branches and pull requests: %v; check that the checkout has an origin remote you can reach and that the tool of its git server is signed in (for GitHub: gh auth login)", ErrSourceUnreachable, err)
	}
	return FromGit(planID, tickets, remote), remote.PRsMissing, nil
}
