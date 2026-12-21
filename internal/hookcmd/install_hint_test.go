package hookcmd

import (
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/version"
)

// The POSIX not-found line, the shim and the doctor warning name the install.sh of the
// binary's release line.
func TestInstallHintPerLine(t *testing.T) {
	setGoos(t, "linux")
	old := version.Line
	t.Cleanup(func() { version.Line = old })
	for line, cmd := range map[string]string{
		version.LineMain:  "curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.sh | sh",
		version.LineGueyp: "curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/gueyp/install.sh | sh -s -- --channel experimental",
	} {
		version.Line = line
		want := "agi: not found; install it with: " + cmd + " (" + InstallURL + ")"
		if got := NotFoundLine(); got != want {
			t.Errorf("%s: NotFoundLine() = %q, want %q", line, got, want)
		}
		if !strings.Contains(ShimScript("/s/agi", nil), shQuote(want)) {
			t.Errorf("%s: shim does not print %q", line, want)
		}
		dir := t.TempDir()
		writeSettings(t, dir, agiHooks)
		w, err := CheckProjectHooks(dir, missing)
		if err != nil || w == nil {
			t.Fatalf("%s: got %v, %v", line, w, err)
		}
		if !strings.Contains(w.Message, "Install it with: "+cmd+" (") {
			t.Errorf("%s: doctor warning = %q", line, w.Message)
		}
	}
}
