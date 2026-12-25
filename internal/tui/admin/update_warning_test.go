package admin_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/startup"
	"github.com/elvisgastelum/agent-config/internal/tui/admin"
	"github.com/elvisgastelum/agent-config/internal/tui/apptest"
)

func TestUpdateShowsReapplyWarning(t *testing.T) {
	inst, url := release(t, "0.31.0")
	opts := inst.Options(url, "0.30.0")
	useOptions(t, opts)

	seedItems(t, *opts.Env)

	// A directory at the marker path makes writing the marker fail.
	if err := os.MkdirAll(filepath.Dir(startup.MarkerPath(*opts.Env)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(startup.MarkerPath(*opts.Env), 0o755); err != nil {
		t.Fatal(err)
	}

	stubReapply(t, "true")

	h := apptest.Start(t, apptest.Options{})
	before := h.State()
	openUpdate(h)
	h.WaitFor("Update agent-config now?")
	admin.Settle()
	h.Press("y")
	h.WaitFor("warning: could not record the re-apply", "Try to re-apply")
	admin.Settle()
	h.Press("n")
	out := h.AfterQuit()
	for _, want := range []string{
		"warning: could not record the re-apply of the installed items",
		"run `agent-config install` to re-apply them",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("after quit lacks %q:\n%s", want, out)
		}
	}
	h.AssertUnchanged(before)
}
