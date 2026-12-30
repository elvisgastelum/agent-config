package cli

import (
	"reflect"
	"strings"
	"testing"
)

// TestTrackingCommandsAreUnavailable: a tracking command that no ticket filled yet says so, exits 1
// and changes nothing, whatever words it gets. Remove a command here when its ticket fills it.
func TestTrackingCommandsAreUnavailable(t *testing.T) {
	home := contentEnv(t)
	saveInstalls(t, "", "planning")
	repo := t.TempDir()
	t.Chdir(repo)
	homeBefore, repoBefore := treeState(t, home), treeState(t, repo)
	for _, path := range []string{
		"run claim", "run inbox", "run mcp", "run plan compact", "run plan move", "run plan repo create", "run plan repo connect",
	} {
		want := "error: `agi " + path + "` is not available yet; it changed nothing\n"
		for _, words := range [][]string{nil, {"x", "y"}} {
			args := append(strings.Fields(path), words...)
			var out, errb strings.Builder
			code := executeWith(args, unread{t}, &out, &errb)
			if code != ExitFailure || out.Len() != 0 || errb.String() != want {
				t.Errorf("%q: code %d stdout %q stderr %q, want stderr %q", args, code, out.String(), errb.String(), want)
			}
		}
	}
	for _, args := range [][]string{{"run", "plan", "repo"}, {"run", "plan", "repo", "bogus"}} {
		if code, out, errs := run(args...); code != ExitUsage || out != "" || !strings.Contains(errs, "needs create, connect or allow-secret") {
			t.Errorf("%q: code %d stdout %q stderr %q", args, code, out, errs)
		}
	}
	if !reflect.DeepEqual(homeBefore, treeState(t, home)) || !reflect.DeepEqual(repoBefore, treeState(t, repo)) {
		t.Error("a command changed a file")
	}
}

// TestUnavailableCommandsAreNotShown: no list or help text names a command that is not there yet.
func TestUnavailableCommandsAreNotShown(t *testing.T) {
	contentEnv(t)
	saveInstalls(t, "", "planning")
	for _, args := range [][]string{{"--help"}, {"run"}, {"run", "--help"}, {"run", "plan", "--help"}} {
		code, out, errs := run(args...)
		if code != ExitOK || errs != "" {
			t.Errorf("%q: code %d stderr %q", args, code, errs)
		}
		for _, name := range []string{"claim", "inbox", "mcp", "plan compact", "plan move", "plan repo"} {
			if strings.Contains(out, "run "+name) || strings.Contains(out, "\n  "+name+" ") {
				t.Errorf("%q names %s:\n%s", args, name, out)
			}
		}
	}
}
