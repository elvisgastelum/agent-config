package progress

import (
	"strings"
)

// Source says where a ticket's owner came from.
//
// Owner rules:
//   - kaneo: the owner is the Kaneo task's assignee name.
//   - git: the owner is the author login of the picked pull request. The pick is OPEN
//     first, then MERGED, then any other state; within the same rank the highest number
//     wins, whatever the input order.
//   - local: a ticket that exists only in the local plan store has no owner, always.
//   - an empty owner is shown as NoOwner ("-").
type Source string

const (
	// SourceKaneo marks an owner taken from the Kaneo task's assignee name.
	SourceKaneo Source = "kaneo"
	// SourceGit marks an owner taken from the author of a pull request.
	SourceGit Source = "git"
	// SourceLocal marks a ticket that only exists in the local plan store.
	SourceLocal Source = "local"
)

// NoOwner is what Display shows for a ticket without an owner.
const NoOwner = "-"

// TicketOwner is who owns a ticket. Owner is optional: empty means no owner. Source says
// where it came from. The plan store has no owner column; the progress command (RIG-150)
// picks the source per ticket and builds one of these.
type TicketOwner struct {
	Owner  string
	Source Source
}

// Display returns the owner trimmed of whitespace, or NoOwner when it is empty.
func (o TicketOwner) Display() string {
	if s := strings.TrimSpace(o.Owner); s != "" {
		return s
	}
	return NoOwner
}

// KaneoOwner is the owner of a ticket tracked in Kaneo: the task's assignee name, trimmed.
// The caller passes kaneo.Task.AssigneeName. An empty name means no owner.
func KaneoOwner(assigneeName string) TicketOwner {
	return TicketOwner{Owner: strings.TrimSpace(assigneeName), Source: SourceKaneo}
}

// GitOwner is the owner of a ticket seen through git: the author login of the pull request
// OwnerPR picks (OPEN, then MERGED, then other; highest number within a rank). The owner is
// empty when there is no pull request or its author is empty. The caller passes Match.PRs.
func GitOwner(prs []PR) TicketOwner {
	o := TicketOwner{Source: SourceGit}
	if pr, ok := OwnerPR(prs); ok {
		o.Owner = strings.TrimSpace(pr.Author)
	}
	return o
}

// OwnerPR picks the pull request that decides a ticket's git owner, independent of input
// order. It ranks by state (case-insensitive): OPEN first, then MERGED, then anything else;
// within a rank the highest Number wins. It reports false when prs is empty. It does not
// modify prs.
func OwnerPR(prs []PR) (PR, bool) {
	var best PR
	bestRank := -1
	for _, p := range prs {
		r := stateRank(p.State)
		if bestRank < 0 || r < bestRank || (r == bestRank && p.Number > best.Number) {
			best, bestRank = p, r
		}
	}
	return best, bestRank >= 0
}

// stateRank orders pull request states for OwnerPR; lower wins.
func stateRank(state string) int {
	switch strings.ToUpper(strings.TrimSpace(state)) {
	case "OPEN":
		return 0
	case "MERGED":
		return 1
	}
	return 2
}

// LocalOwner is the owner of a ticket that only exists in the local plan store: always
// empty, so it shows as NoOwner.
func LocalOwner() TicketOwner {
	return TicketOwner{Source: SourceLocal}
}
