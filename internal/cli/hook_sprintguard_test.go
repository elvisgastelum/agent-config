package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planrepotest"
)

func loadSprintGuardCases(t *testing.T) ([]json.RawMessage, int) {
	t.Helper()
	return loadGuardCases(t, "sprint-guard", 131)
}

// TestHookReplaysSprintGuard replays testdata/hooks/sprint-guard.json through `agi run hook sprint-guard`
// in process: one sandbox like that of the prd guard, with sprint pages and links in the clone,
// holds every case. The cases only judge calls, so none changes the sandbox.
func TestHookReplaysSprintGuard(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the sprint-guard fixtures use POSIX paths and commands")
	}
	raws, _ := loadSprintGuardCases(t)
	sandbox, prds := prdSandbox(t)
	sprints := filepath.Join(filepath.Dir(filepath.Dir(prds)), planrepo.SprintsDir)
	for _, name := range []string{"sprint-2026-07.md", "roadmap.md"} {
		planrepotest.WriteText(t, filepath.Join(sprints, name), "x\n", 0o644)
	}
	target := filepath.Join(sandbox, "other", "target.md")
	planrepotest.WriteText(t, target, "x\n", 0o644)
	for link, to := range map[string]string{"sprint-1.md": target, "sprint-3.md": filepath.Join(sandbox, "other", "none.md")} {
		if err := os.Symlink(to, filepath.Join(sprints, link)); err != nil {
			t.Fatal(err)
		}
	}
	replayGuardCases(t, "sprint-guard", raws, map[string]string{"{sandbox}": sandbox, "{prds}": prds, "{sprints}": sprints})
}
