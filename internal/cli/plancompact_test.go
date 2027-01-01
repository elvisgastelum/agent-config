package cli

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// TestPlanCompact: the command folds, deletes after the retention period, and its dry run changes nothing.
func TestPlanCompact(t *testing.T) {
	r, a, b, on := syncMachines(t)
	now := time.Now()
	planstore.SetClock(t, func() time.Time { return now })
	t1, _ := claimFixture(t)
	for _, status := range []string{"in_progress", "done", "todo"} {
		mustRun(t, "run", "query", "UPDATE tickets SET status = '"+status+"' WHERE id = '"+t1+"'")
	}
	const read = "SELECT id, title, status FROM tickets ORDER BY id"
	want, _ := mustRun(t, "run", "query", read)
	compact := func(text string, flags ...string) {
		t.Helper()
		if out, errs := mustRun(t, append([]string{"run", "plan", "compact"}, flags...)...); !strings.HasSuffix(out, text) || errs != "" {
			t.Errorf("%v: out = %q, err = %q, want %q", flags, out, errs, text)
		}
		if out, _ := mustRun(t, "run", "query", read); out != want {
			t.Errorf("the plan reads\n%s, want\n%s", out, want)
		}
	}
	before := treeState(t, a.Clone.Plans)
	compact("/demo\n  would fold 3 events into 1 snapshot; 1 still count\n  the files of 3 folded events stay; a compaction deletes each once it was folded 30 days ago\n", "--dry-run")
	if !reflect.DeepEqual(before, treeState(t, a.Clone.Plans)) {
		t.Error("the dry run changed a file")
	}
	compact("/demo\n  folded 3 events into 1 snapshot; 1 still count\n  the files of 3 folded events stay; a compaction deletes each once it was folded 30 days ago\n", "--plan", "demo")
	compact("/demo: nothing to compact\n  the files of 3 folded events stay; a compaction deletes each once it was folded 30 days ago\n")
	now = now.Add(31 * 24 * time.Hour)
	compact("/demo\n  would delete the files of 3 events, folded more than 30 days ago\n", "--dry-run")
	compact("/demo\n  deleted the files of 3 events, folded more than 30 days ago\n")
	compact("/demo: nothing to compact\n")
	if left, _ := filepath.Glob(filepath.Join(a.Clone.Plans, "*", "demo", "progress", "events", "*")); len(left) > 0 {
		t.Errorf("left: %v", left)
	}

	on(r.B, b)
	if out, _ := mustRun(t, "run", "query", read); out != want {
		t.Errorf("the other machine reads\n%s", out)
	}
	if code, _, errs := run("run", "plan", "compact", "demo"); code != ExitUsage {
		t.Errorf("a word: code=%d err=%q", code, errs)
	}
}

// TestPlanCompactOutsideAPlanRepo: a plan in .plans is refused, and nothing changes.
func TestPlanCompactOutsideAPlanRepo(t *testing.T) {
	inEmptyRepo(t)
	mustRun(t, "run", "plan", "new", "feat", "demo", "build it")
	before := treeState(t, ".")
	if code, out, errs := run("run", "plan", "compact"); code != ExitUsage || out != "" || !strings.Contains(errs, "only a plan of a plan repo can be compacted") {
		t.Errorf("code=%d out=%q err=%q", code, out, errs)
	}
	if !reflect.DeepEqual(before, treeState(t, ".")) {
		t.Error("the command changed a file")
	}
}
