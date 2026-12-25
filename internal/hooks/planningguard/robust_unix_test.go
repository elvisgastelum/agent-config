//go:build !windows

package planningguard

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestTranscriptPaths(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(writeTranscript(t, dir, planningLine), link); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for path, want := range map[any]bool{
			nil: false, 1.5: false, "": false, dir: false, fifo: false,
			filepath.Join(dir, "missing"): false, link: true,
		} {
			if got := transcriptActive(path); got != want {
				t.Errorf("transcriptActive(%v) = %v, want %v", path, got, want)
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("transcript read blocked")
	}
}

// TestLinksInPaths: the kernel follows a link before the .. behind it, and cp writes through a link
// of the same name in the destination folder.
func TestLinksInPaths(t *testing.T) {
	root, other := gitRepo(t), gitRepo(t)
	for _, dir := range []string{root + "/.plans/a/b", root + "/.plans/s", root + "/src", other + "/sub"} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for link, to := range map[string]string{
		"/.plans/out": other + "/sub", "/.plans/in": "a/b", "/.plans/a/f": root + "/src/f", "/up": other + "/sub", "/src/plans": root + "/.plans/a",
	} {
		if err := os.Symlink(to, root+link); err != nil {
			t.Fatal(err)
		}
	}
	for command, want := range map[string]string{
		`touch .plans/out/../f`:                              ShellWriteDetail,
		`touch .plans/in/../g`:                               ShellWriteDetail,
		`cd .plans/out && touch ../f`:                        ShellWriteDetail,
		`cd .plans/out/.. && touch f`:                        ShellWriteDetail,
		`git -C up/.. status`:                                GitPlansDetail,
		`git -C src/plans status`:                            GitPlansDetail,
		`cd up && git -C .. status`:                          GitPlansDetail,
		`echo x > .plans/a/f`:                                ShellWriteDetail,
		`cp .plans/f .plans/a`:                               ShellWriteDetail,
		`cp .plans/x/f .plans/g .plans/a/`:                   ShellWriteDetail,
		`cp -r .plans/s/. .plans/a`:                          CopyLinkDetail,
		`cp -a .plans/a .plans/new`:                          CopyLinkDetail,
		`cp -R .plans/s .plans/new && echo x > .plans/new/f`: "",
		`touch .plans/a/../g`:                                "",
		`touch .plans/in/g`:                                  "",
		`cd .plans/a && touch ../g b/../h`:                   "",
		`cd src && git -C .. status`:                         "",
	} {
		if got := ShellWriteRule(New(testHost(root, nil)), bashInput(root, command)); got != want {
			t.Errorf("%q: got %q, want %q", command, got, want)
		}
	}
}
