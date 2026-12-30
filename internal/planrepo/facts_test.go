package planrepo_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	. "github.com/elvisgastelum/agent-config/internal/planrepotest"
)

// TestReadRefs: agi reads the refs as git for-each-ref does, and leaves to git what is not plain.
func TestReadRefs(t *testing.T) {
	_, a, _ := Machines(t)
	same := func(step string) {
		t.Helper()
		want := map[string]string{}
		for _, line := range strings.Split(a.Git("for-each-ref", "--format=%(refname) %(objectname)"), "\n") {
			name, commit, _ := strings.Cut(line, " ")
			want[name] = commit
		}
		if got, ok := a.C.ReadRefs(); !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v %v, want %v", step, got, ok, want)
		}
	}
	a.Quiet(nil)
	same("loose")
	a.Git("tag", "-a", "-m", "x", "v1")
	a.Git("update-ref", "refs/agi/open/x", "HEAD")
	a.Git("pack-refs", "--all")
	same("packed")
	a.Git("commit", "-q", "--allow-empty", "-m", "x")
	same("loose over packed")
	a.Git("update-ref", "-d", "refs/agi/open/x")
	same("deleted")
	WriteText(t, a.Path(".git/refs/heads/main.lock"), "", 0o600)
	same("a lock file")
	if err := os.Remove(a.Path(".git/refs/heads/main.lock")); err != nil {
		t.Fatal(err)
	}

	odd := filepath.Join(a.C.Root, ".git", "refs", "remotes", "origin", "HEAD")
	a.Git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	if _, ok := a.C.ReadRefs(); !ok {
		t.Error("the default branch of the remote is in the way")
	}
	if err := os.Remove(odd); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"another ref": "ref: refs/heads/main\n", "cut off": "1234", "empty": ""} {
		file := a.Path(".git/refs/heads/odd")
		WriteText(t, file, text, 0o600)
		if got, ok := a.C.ReadRefs(); ok {
			t.Errorf("%s: %v", name, got)
		}
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
	}
	a.Quiet(nil)
}
