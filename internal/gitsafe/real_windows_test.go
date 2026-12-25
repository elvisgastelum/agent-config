package gitsafe

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/gitsafe/planttest"
)

// TestJunctions: a project below a junction still gets its folder, and a junction does not lead git
// into .plans.
func TestJunctions(t *testing.T) {
	root := project(t)
	links := t.TempDir()
	for name, target := range map[string]string{"proj": root, "planted": filepath.Join(root, ".plans", "x")} {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", filepath.Join(links, name), target).CombinedOutput(); err != nil {
			t.Skipf("mklink /J failed: %v %s", err, out)
		}
	}
	marker := planttest.Plant(t, filepath.Join(root, ".plans", "x"), ".git folder")
	for dir, want := range map[string]string{
		`proj`: root, `proj\src`: filepath.Join(root, "src"), `proj\.plans\x`: root, `planted`: root, `planted\.plans\y`: root,
	} {
		got, err := Folder(filepath.Join(links, dir))
		if err != nil {
			t.Errorf("Folder(%s): %v", dir, err)
			continue
		}
		if !sameFolder(t, got, want) || OutsidePlans(got) != got {
			t.Errorf("Folder(%s) = %q, want %q", dir, got, want)
		}
		run(t, filepath.Join(links, dir), "status", "--porcelain")
	}
	if planttest.Ran(marker) {
		t.Error("the planted program ran")
	}

	// A drive that cannot name the real path: a plain folder passes, a junction does not.
	realPath = func(string) (string, error) { return "", errors.New("no real path") }
	t.Cleanup(func() { realPath = Real })
	if got, err := Folder(filepath.Join(root, ".plans", "x")); err != nil || got != root {
		t.Errorf("Folder of a plain folder = %q, %v, want %q", got, err, root)
	}
	for _, dir := range []string{`planted`, `planted\.plans\y`, `proj\src`} {
		if got, err := Folder(filepath.Join(links, dir)); err == nil {
			t.Errorf("Folder(%s) = %q, want an error", dir, got)
		}
	}
}

func sameFolder(t *testing.T, a, b string) bool {
	t.Helper()
	x, err := os.Stat(a)
	if err != nil {
		t.Fatal(err)
	}
	y, err := os.Stat(b)
	if err != nil {
		t.Fatal(err)
	}
	return os.SameFile(x, y)
}
