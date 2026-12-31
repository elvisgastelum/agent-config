// Package cards holds the concept cards of the guide: one short page each on scopes, plans,
// the plan repo, updates, guards and troubleshooting.
package cards

import (
	"embed"

	"github.com/elvisgastelum/agent-config/internal/guide/card"
)

// Limit is the most bytes a concept card may have.
const Limit = 2048

//go:embed *.md
var files embed.FS

// Load returns the concept cards, sorted by name.
func Load() ([]card.Card, error) { return card.Load(files) }
