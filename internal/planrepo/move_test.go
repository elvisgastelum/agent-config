package planrepo_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

// TestCheckMoveLimits: a move cannot make the plan repo larger than what agi takes in, also not with several folders.
func TestCheckMoveLimits(t *testing.T) {
	c := &planrepo.Clone{Root: t.TempDir()}
	if err := os.WriteFile(filepath.Join(c.Root, "plan-repo.json"), []byte("1234"), 0o644); err != nil {
		t.Fatal(err)
	}
	folders := []planrepo.Moved{ // of three bytes and two names each, after the first one also makes plans/11-2026
		{Dir: "plans/11-2026/a", Files: map[string][]byte{"plan.json": []byte("{ }")}},
		{Dir: "plans/11-2026/b", Files: map[string][]byte{"plan.json": []byte("{ }")}},
	}
	// The clone has its root and one file, of four bytes.
	for _, l := range []struct {
		names int
		size  int64
		ok    int
	}{{8, 10, 2}, {7, 10, 1}, {8, 9, 1}, {5, 10, 0}, {8, 6, 0}} {
		planrepo.SetTreeLimits(t, l.names, l.size)
		why, err := c.CheckMove(folders)
		if err != nil {
			t.Fatal(err)
		}
		ok := 0
		for _, err := range why {
			if err == nil {
				ok++
			} else if !strings.Contains(err.Error(), "too large") {
				t.Error(err)
			}
		}
		if ok != l.ok {
			t.Errorf("%+v: %d folders fit", l, ok)
		}
	}
}
