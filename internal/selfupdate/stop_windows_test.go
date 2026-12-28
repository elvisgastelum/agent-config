package selfupdate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/paths"
)

// A cancelled command takes the processes it started with it, so its folder can be removed.
func TestCancelStopsTheProcessTree(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "work")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		for ctx.Err() == nil {
			if _, err := os.Stat(filepath.Join(dir, "started")); err == nil {
				time.Sleep(500 * time.Millisecond) // ping starts right after the file
				cancel()
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	c := command{bin: "cmd.exe", dir: dir, env: paths.FromOS().Environ(), timeout: time.Minute}
	if _, err := c.run(ctx, "/c", "type nul > started & cmd.exe /c ping -n 60 127.0.0.1 > nul"); !errors.Is(err, context.Canceled) {
		t.Fatalf("run = %v", err)
	}
	var err error
	for range 20 {
		if err = os.RemoveAll(dir); err == nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Errorf("a process still uses the folder: %v", err)
}
