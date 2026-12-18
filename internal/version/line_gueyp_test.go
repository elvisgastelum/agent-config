package version

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// This file exists only on the gueyp branch, next to line_gueyp.go.

func TestGueypCodeIsGueypLine(t *testing.T) {
	if Line != LineGueyp {
		t.Fatalf("Line = %q, want %q", Line, LineGueyp)
	}
	if got := ReleaseLine(); got != LineGueyp {
		t.Fatalf("ReleaseLine() = %q, want %q", got, LineGueyp)
	}
}

// TestStampedLineCannotLeaveGueyp builds a program with -ldflags stamping
// Line, as goreleaser and make do, and checks that it still reports the gueyp
// line whatever the stamp says.
func TestStampedLineCannotLeaveGueyp(t *testing.T) {
	if testing.Short() {
		t.Skip("builds a binary")
	}
	bin := filepath.Join(t.TempDir(), "printline")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	for _, stamp := range []string{"", LineMain, "next", LineGueyp} {
		args := []string{"build", "-o", bin}
		if stamp != "" {
			args = append(args, "-ldflags", "-X github.com/elvisgastelum/agent-config/internal/version.Line="+stamp)
		}
		args = append(args, "./testdata/printline")
		if out, err := exec.Command("go", args...).CombinedOutput(); err != nil {
			t.Fatalf("go build (Line=%q): %v\n%s", stamp, err, out)
		}
		out, err := exec.Command(bin).Output()
		if err != nil {
			t.Fatalf("printline (Line=%q): %v", stamp, err)
		}
		if got := strings.TrimSpace(string(out)); got != LineGueyp {
			t.Errorf("stamped Line=%q: release line = %q, want %q", stamp, got, LineGueyp)
		}
	}
}
