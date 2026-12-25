package delegate

import (
	"path/filepath"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/gitsafe/planttest"
	"github.com/elvisgastelum/agent-config/internal/paths"
)

// TestChangesPlanted: listing the changes for the next rung runs no program of a repository under
// .plans/.
func TestChangesPlanted(t *testing.T) {
	for _, kind := range planttest.Kinds {
		repo := t.TempDir()
		planttest.Git(t, repo, "init", "-q")
		planted := filepath.Join(repo, ".plans", "x")
		marker := planttest.Plant(t, planted, kind)
		if got := (Runner{Paths: paths.FromOS()}).workingTreeChanges(planted); got != "" {
			t.Errorf("%s: changes %q, want none", kind, got)
		}
		if planttest.Ran(marker) {
			t.Errorf("%s: the planted program ran", kind)
		}
	}
}
