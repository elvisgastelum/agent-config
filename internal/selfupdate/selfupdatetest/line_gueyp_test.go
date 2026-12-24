package selfupdatetest

import (
	"os"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/version"
)

// This file exists only on the gueyp branch. The gueyp branch's code builds
// the gueyp line (internal/version/line_gueyp.go), but this package's tests
// serve and sign main-line releases, so they run on the main line. Tests that
// need another line set it explicitly.
func TestMain(m *testing.M) {
	version.Line = version.LineMain
	os.Exit(m.Run())
}
