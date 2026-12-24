package admin_test

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/selfupdate"
	"github.com/elvisgastelum/agent-config/internal/selfupdate/selfupdatetest"
	"github.com/elvisgastelum/agent-config/internal/tui/admin"
	"github.com/elvisgastelum/agent-config/internal/tui/apptest"
)

const restoreLabel = "Restore the previous version"

// updated is an install updated from v0.30.0 to v0.31.0 in the home of the app, which has a restore
// point. It returns the harness options.
func updated(t *testing.T, inst *selfupdatetest.Install) apptest.Options {
	t.Helper()
	return apptest.Options{Setup: func(tb testing.TB, a *app.App) {
		var url string
		*inst, url = release(t, "0.31.0")
		if err := os.WriteFile(inst.Exe, []byte("#!/bin/sh\necho 0.30.0\n"), 0o755); err != nil {
			tb.Fatal(err)
		}
		o := inst.Options(url, "0.30.0")
		env := a.Paths()
		o.Env = &env
		if res := selfupdate.Run(context.Background(), selfupdate.CheckForUpdate(context.Background(), o), o); !res.Updated {
			tb.Fatalf("update = %+v", res)
		}
		o.Current, o.BaseURL = "0.31.0", "http://127.0.0.1:1"
		useOptions(t, o)
	}}
}

func version(t *testing.T, exe string) string {
	t.Helper()
	out, err := exec.Command(exe).Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func TestRestoreFlow(t *testing.T) {
	var inst selfupdatetest.Install
	useOptions(t, selfupdate.Options{}) // skips on Windows
	h := apptest.Start(t, updated(t, &inst))
	h.WaitFor(menu, restoreLabel)
	h.Press("end", "up", "up", "enter")
	h.WaitFor("restore v0.30.0", "Restore the previous version now?")
	admin.Settle()
	h.Press("y")
	out := h.AfterQuit()
	for _, want := range []string{"Restored v0.30.0 (stable)", "Start agent-config again to use the restored version."} {
		if !strings.Contains(out, want) {
			t.Errorf("after quit lacks %q:\n%s", want, out)
		}
	}
	if got := version(t, inst.Exe); got != "0.30.0" {
		t.Errorf("installed v%s", got)
	}
}

func TestRestoreFlowDeclined(t *testing.T) {
	var inst selfupdatetest.Install
	useOptions(t, selfupdate.Options{})
	h := apptest.Start(t, updated(t, &inst))
	before := h.State()
	h.WaitFor(menu, restoreLabel)
	h.Press("end", "up", "up", "enter")
	h.WaitFor("Restore the previous version now?")
	admin.Settle()
	h.Press("n")
	h.WaitFor(menu)
	h.Press("ctrl+c")
	h.Finish()
	if got := version(t, inst.Exe); got != "0.31.0" {
		t.Errorf("installed v%s", got)
	}
	h.AssertUnchanged(before)
}

// Without a restore point the menu has no such entry.
func TestRestoreEntryHidden(t *testing.T) {
	h := apptest.Start(t, apptest.Options{})
	h.WaitFor(menu)
	if strings.Contains(h.Model.View(), restoreLabel) {
		t.Errorf("the entry shows:\n%s", h.Model.View())
	}
	h.Press("ctrl+c")
	h.Finish()
}
