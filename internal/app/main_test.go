package app_test

import (
	"os"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/app"
)

// shippedDefault is the default item this build ships: package variables are
// initialised before TestMain runs and clears it.
var shippedDefault = app.DefaultItem

// TestMain keeps these tests independent of the default item this build ships.
func TestMain(m *testing.M) {
	app.DefaultItem = ""
	os.Exit(m.Run())
}
