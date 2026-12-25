package cli

import (
	"testing"

	"github.com/elvisgastelum/agent-config/internal/tui/apptest"
)

// TestMenuConfigurationOpensItsFlow drives the real main menu. This package imports
// configscreen through the blank import in tui.go, which registers the "configuration" flow,
// so the entry must open the Configuration screen rather than the "Not available yet" view.
func TestMenuConfigurationOpensItsFlow(t *testing.T) {
	h := apptest.Start(t, apptest.Options{Accessible: true})
	// Catalog, Status, Doctor, then Configuration (Re-apply is hidden without a saved catalog).
	h.Press("down", "down", "down", "enter")
	h.WaitFor("[Global]")
	h.Press("esc")
	h.WaitFor("What do you want to do?")
	h.Press("ctrl+c")
	h.Finish()
}
