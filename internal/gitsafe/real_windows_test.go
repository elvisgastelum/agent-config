package gitsafe

import (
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
