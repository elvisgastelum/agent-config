package selfupdate

import (
	"context"
	"errors"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/selfupdate/sourcetest"
)

func TestRunCancelled(t *testing.T) {
	skipWindows(t)
	url := newWorld(t, spec("0.31.0"), nil)
	for _, tc := range []struct {
		step    Step
		updated bool
	}{
		{StepSmokeTest, false},
		// The swap has started, so it runs to its end.
		{StepSwap, true},
	} {
		t.Run(string(tc.step), func(t *testing.T) {
			in := newInstall(t, "0.30.0", ChannelStable)
			o := in.options(url)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			o.Progress = func(p Progress) {
				if p.Step == tc.step {
					cancel()
				}
			}
			receipt := readFile(t, in.receipt)
			res := Run(ctx, CheckForUpdate(ctx, o), o)
			if ctx.Err() == nil {
				t.Fatalf("step %s never came: %+v", tc.step, res)
			}
			if tc.updated {
				if res.Err != nil || !res.Updated {
					t.Fatalf("run = %+v", res)
				}
				if r, err := ReadReceipt(in.receipt); err != nil || r.Version != "0.31.0" {
					t.Errorf("receipt = %+v, %v", r, err)
				}
				return
			}
			if !errors.Is(res.Err, context.Canceled) || res.Updated {
				t.Fatalf("run = %+v", res)
			}
			if got := readFile(t, in.exe); got != oldBinary {
				t.Errorf("executable = %q", got)
			}
			if got := readFile(t, in.receipt); got != receipt {
				t.Errorf("receipt changed: %s", got)
			}
			assertNoTempDir(t, in.dir)
		})
	}
}

// cancelOnceExists cancels ctx when the file at path appears.
func cancelOnceExists(ctx context.Context, cancel func(), path string) {
	for ctx.Err() == nil {
		if _, err := os.Stat(path); err == nil {
			cancel()
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// A cancelled build leaves nothing behind, also not the work folder go had made.
func TestRunCancelledInBuild(t *testing.T) {
	skipWindows(t)
	repo := sourcetest.New(t)
	in, o := branchInstall(t)
	realGo, building := sourcetest.GoBinary(t), filepath.Join(t.TempDir(), "building")
	goBin := filepath.Join(t.TempDir(), "go")
	script := "#!/bin/sh\nif [ \"$1\" = env ]; then exec '" + realGo + "' \"$@\"; fi\n" +
		"mkdir \"$GOTMPDIR/go-build1\" || exit 1\n: > '" + building + "'\nexec sleep 60\n"
	if err := os.WriteFile(goBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	o.lookPath = func(name string) (string, error) {
		if name == "go" {
			return goBin, nil
		}
		return exec.LookPath(name)
	}
	o.Branch, o.Checkout = sourcetest.Branch, repo.Dir
	before := installSnapshot(t, in)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go cancelOnceExists(ctx, cancel, building)
	if res := Run(ctx, CheckForUpdate(ctx, o), o); !errors.Is(res.Err, context.Canceled) || res.Updated {
		t.Errorf("run = %+v", res)
	}
	if after := installSnapshot(t, in); !maps.Equal(after, before) {
		t.Errorf("files = %v, want %v", after, before)
	}
	assertNoTempDir(t, in.dir)
}

// A download that hangs when it is run is stopped, and the error still says that it was cancelled.
func TestRunCancelledInSmokeTest(t *testing.T) {
	skipWindows(t)
	ran := filepath.Join(t.TempDir(), "ran")
	s := spec("0.31.0")
	s.script = "#!/bin/sh\n: > '" + ran + "'\nexec sleep 60\n"
	in := newInstall(t, "0.30.0", ChannelStable)
	o := in.options(newWorld(t, s, nil))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go cancelOnceExists(ctx, cancel, ran)
	if res := Run(ctx, CheckForUpdate(ctx, o), o); !errors.Is(res.Err, context.Canceled) || res.Updated {
		t.Errorf("run = %+v", res)
	}
}

func TestRunCancelledReceiptOnly(t *testing.T) {
	skipWindows(t)
	in := newInstall(t, "0.31.0", ChannelStable)
	o := in.options(newWorld(t, spec("0.31.0"), nil))
	o.Current, o.Channel = "0.31.0", ChannelDevelopment
	c := CheckForUpdate(context.Background(), o)
	if !c.NeedsRun() || c.Available {
		t.Fatalf("check = %+v", c)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	receipt := readFile(t, in.receipt)
	if res := Run(ctx, c, o); !errors.Is(res.Err, context.Canceled) {
		t.Errorf("run = %+v", res)
	}
	if got := readFile(t, in.receipt); got != receipt {
		t.Errorf("receipt changed: %s", got)
	}
}
