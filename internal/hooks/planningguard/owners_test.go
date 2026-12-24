package planningguard

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/paths"
)

const (
	prdRemote   = "https://github.com/acme/prd.git"
	otherRemote = "https://github.com/acme/other.git"
)

// gitIn runs git in dir with the arguments, GIT_* removed from its environment as the guard
// removes them, and fails the test on error.
func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = slices.DeleteFunc(paths.FromOS().Environ(), func(kv string) bool { return strings.HasPrefix(kv, "GIT_") })
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

// mkdirAll makes dir and its parents and returns it.
func mkdirAll(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestHasGitComponent(t *testing.T) {
	for rel, want := range map[string]bool{
		".git":             true,
		".git/hooks/x":     true,
		"a/.git/config":    true,
		"a/.GIT/config":    true,
		"a/.Git":           true,
		"a/b/c":            false,
		"":                 false,
		".":                false,
		".gitignore":       false,
		"a/x.git/config":   false,
		"a/.git-old/hooks": false,
		"git":              false,
	} {
		if got := HasGitComponent(rel); got != want {
			t.Errorf("HasGitComponent(%q) = %v, want %v", rel, got, want)
		}
	}
}

func TestHasOrigin(t *testing.T) {
	noOrigin := gitRepo(t)
	withOrigin := gitRepo(t)
	gitIn(t, withOrigin, "remote", "add", "origin", prdRemote)
	emptyURL := gitRepo(t)
	gitIn(t, emptyURL, "config", "remote.origin.url", "")
	notRepo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, dir string
		want      bool
	}{
		{"origin set", withOrigin, true},
		{"no origin", noOrigin, false},
		{"empty origin url", emptyURL, false},
		{"not a repository", notRepo, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := New(testHost(c.dir, nil)).HasOrigin(c.dir); got != c.want {
				t.Errorf("HasOrigin = %v, want %v", got, c.want)
			}
		})
	}
}

func TestOwnersOf(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	outer := mkdirAll(t, filepath.Join(base, "outer"))
	inner := mkdirAll(t, filepath.Join(outer, "inner"))
	repo := mkdirAll(t, filepath.Join(inner, "repo"))
	gitIn(t, repo, "-c", "init.templateDir=", "init", "-q")
	sub := mkdirAll(t, filepath.Join(repo, "sub"))
	unrelated := mkdirAll(t, filepath.Join(base, "unrelated"))

	o := func(id, dir string) Owner { return Owner{ID: id, Dir: dir} }
	outerO, innerO, twinO, repoO := o("outer", outer), o("inner", inner), o("twin", inner), o("repo", repo)
	subO, unrelatedO := o("sub", sub), o("unrelated", unrelated)

	for _, c := range []struct {
		name   string
		list   []Owner
		folder string
		want   []Owner
	}{
		{"deepest folder wins", []Owner{outerO, innerO}, repo, []Owner{innerO}},
		{"deepest wins in any order", []Owner{innerO, outerO}, repo, []Owner{innerO}},
		{"ties keep all owners in order", []Owner{twinO, outerO, innerO}, repo, []Owner{twinO, innerO}},
		{"owner at the repository root is deepest", []Owner{outerO, twinO, repoO}, repo, []Owner{repoO}},
		{"folder below the root resolves to the root", []Owner{outerO, innerO}, sub, []Owner{innerO}},
		{"folder inside the repository does not own it", []Owner{subO}, sub, nil},
		{"unrelated folder does not own it", []Owner{unrelatedO}, repo, nil},
		{"unrelated owners are skipped", []Owner{unrelatedO, outerO}, repo, []Owner{outerO}},
		{"no owners", nil, repo, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := New(testHost(c.folder, nil)).OwnersOf(c.list, c.folder); !reflect.DeepEqual(got, c.want) {
				t.Errorf("OwnersOf = %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestPushDenial(t *testing.T) {
	noOrigin := gitRepo(t)

	single := gitRepo(t)
	gitIn(t, single, "remote", "add", "origin", prdRemote)

	// pushurl replaces url for pushes: url names the owner, the push URLs do not all.
	pushURLs := gitRepo(t)
	gitIn(t, pushURLs, "remote", "add", "origin", prdRemote)
	gitIn(t, pushURLs, "config", "--add", "remote.origin.pushurl", prdRemote)
	gitIn(t, pushURLs, "config", "--add", "remote.origin.pushurl", otherRemote)

	// Two push URLs that both name the owner, one in scp form.
	bothMatch := gitRepo(t)
	gitIn(t, bothMatch, "remote", "add", "origin", otherRemote)
	gitIn(t, bothMatch, "config", "--add", "remote.origin.pushurl", prdRemote)
	gitIn(t, bothMatch, "config", "--add", "remote.origin.pushurl", "git@github.com:acme/prd.git")

	// insteadOf rewrites a short url to the owner's remote.
	insteadOf := gitRepo(t)
	gitIn(t, insteadOf, "remote", "add", "origin", "acme:prd.git")
	gitIn(t, insteadOf, "config", "url.https://github.com/acme/.insteadOf", "acme:")

	// pushInsteadOf rewrites the push URL away from the owner's remote.
	pushInsteadOf := gitRepo(t)
	gitIn(t, pushInsteadOf, "remote", "add", "origin", prdRemote)
	gitIn(t, pushInsteadOf, "config", "url.https://github.com/acme/other.git.pushInsteadOf", prdRemote)

	notRepo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	prd := Owner{ID: "prd", Remote: prdRemote}
	prd2 := Owner{ID: "prd2", Remote: "git@github.com:acme/prd.git"}
	other := Owner{ID: "other", Remote: otherRemote}
	unset := Owner{ID: "unset"}

	unsetDetail := func(o Owner) string { return "unset " + o.ID }
	unsetEmpty := func(Owner) string { return "" }
	mismatch := func(o Owner, origin string) string { return "mismatch " + o.ID + " <" + origin + ">" }

	for _, c := range []struct {
		name   string
		folder string
		owners []Owner
		unset  func(Owner) string
		want   string
	}{
		{"allows when origin names the owner", single, []Owner{prd}, unsetDetail, ""},
		{"allows when every URL matches every owner", bothMatch, []Owner{prd, prd2}, unsetDetail, ""},
		{"allows an insteadOf rewrite to the owner", insteadOf, []Owner{prd}, unsetDetail, ""},
		{"denies without an origin", noOrigin, []Owner{prd}, unsetDetail, "mismatch prd <>"},
		{"denies when git fails", notRepo, []Owner{prd}, unsetDetail, "mismatch prd <>"},
		{"denies when one of several push URLs does not match", pushURLs, []Owner{prd}, unsetDetail, "mismatch prd <" + otherRemote + ">"},
		{"denies a pushInsteadOf rewrite away from the owner", pushInsteadOf, []Owner{prd}, unsetDetail, "mismatch prd <" + otherRemote + ">"},
		{"denies when origin names another remote", single, []Owner{other}, unsetDetail, "mismatch other <" + prdRemote + ">"},
		{"denies the first owner that does not match", single, []Owner{prd, other, unset}, unsetDetail, "mismatch other <" + prdRemote + ">"},
		{"denies an unset remote with the unset detail", single, []Owner{prd, unset}, unsetDetail, "unset unset"},
		{"unset detail wins over a missing origin", noOrigin, []Owner{unset}, unsetDetail, "unset unset"},
		{"an unset remote with an empty detail is checked like any owner", single, []Owner{unset}, unsetEmpty, "mismatch unset <" + prdRemote + ">"},
		{"an unset remote with an empty detail and no origin", noOrigin, []Owner{unset}, unsetEmpty, "mismatch unset <>"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := New(testHost(c.folder, nil)).PushDenial(c.owners, c.folder, c.unset, mismatch); got != c.want {
				t.Errorf("PushDenial = %q, want %q", got, c.want)
			}
		})
	}
}
