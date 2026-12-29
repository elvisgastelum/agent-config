package tuicatalog_test

import (
	"os"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/app"
)

// TestMain keeps these tests independent of the default item this build ships.
func TestMain(m *testing.M) {
	app.DefaultItem = ""
	os.Exit(m.Run())
}
