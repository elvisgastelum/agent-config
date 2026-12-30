package cli

import (
	"reflect"
	"strings"
	"testing"
)

// TestPlanRepoNeedsASubcommand: a call without a known subcommand changes nothing.
func TestPlanRepoNeedsASubcommand(t *testing.T) {
	home := contentEnv(t)
	saveInstalls(t, "", "planning")
	repo := t.TempDir()
	t.Chdir(repo)
	homeBefore, repoBefore := treeState(t, home), treeState(t, repo)
	for _, args := range [][]string{{"run", "plan", "repo"}, {"run", "plan", "repo", "bogus"}} {
		if code, out, errs := run(args...); code != ExitUsage || out != "" || !strings.Contains(errs, "needs create, connect or allow-secret") {
			t.Errorf("%q: code %d stdout %q stderr %q", args, code, out, errs)
		}
	}
	if !reflect.DeepEqual(homeBefore, treeState(t, home)) || !reflect.DeepEqual(repoBefore, treeState(t, repo)) {
		t.Error("a command changed a file")
	}
}
