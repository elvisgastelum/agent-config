// Package workflows holds the cards of the guide that teach a coding agent how to work with agi,
// and their index.
package workflows

import (
	"embed"

	"github.com/elvisgastelum/agent-config/internal/guide/card"
)

//go:embed *.md
var files embed.FS

// Entry is the line of one card in the index.
type Entry struct {
	Page    string // the page to read, the name of the card
	Item    string // the id of the catalog item the page needs
	Summary string // one line, the summary of the card
}

// Index returns one entry per card, in reading order. The slice is a fresh copy.
func Index() []Entry {
	return []Entry{
		{"idea-to-tickets", "planning", "Turn an idea into tickets that can be built"},
		{"delegation", "model-ladder", "Brief an agent so it can finish the task alone"},
		{"parallel-waves", "planning", "Cut work into waves that run in parallel"},
		{"saving-context", "model-ladder", "Keep the session small and the reasoning sharp"},
		{"team-tracking", "planning", "Show the team who does what and what is done"},
		{"requests-to-sprints", "prd", "Take a request to a PRD, a sprint and tickets"},
		{"design-first", "design-source-of-truth", "Build what the design shows and ask for the rest"},
	}
}

// Cards returns the cards, sorted by name.
func Cards() ([]card.Card, error) { return card.Load(files) }
