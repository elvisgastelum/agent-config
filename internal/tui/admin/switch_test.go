package admin_test

import (
	"os"
	"slices"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/tui/admin"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
	"github.com/elvisgastelum/agent-config/internal/tui/apptest"
)

// The app still delivers queued messages after Close: they must start nothing and report nothing twice.
func TestSwitchAfterClose(t *testing.T) {
	for _, started := range []bool{false, true} {
		name := "after the check"
		if started {
			name = "while switching"
		}
		t.Run(name, func(t *testing.T) {
			inst, url := release(t, "0.30.0")
			useOptions(t, inst.Options(url, "0.30.0"))
			before, err := os.ReadFile(inst.Receipt)
			if err != nil {
				t.Fatal(err)
			}
			_, a := apptest.NewApp(t)
			env := &tuiapp.Env{App: a}
			f := admin.SwitchFlow(env, config.Channel{Name: "development"}, nil)
			// The second command of the batch waits for the check.
			checked := f.Init()().(tea.BatchMsg)[1]()
			if !started {
				f.(tuiapp.Closer).Close()
				if _, cmd := f.Update(checked); cmd != nil {
					t.Error("a check that came after Close started something")
				}
				if after, err := os.ReadFile(inst.Receipt); err != nil || string(after) != string(before) {
					t.Errorf("receipt changed: %s, %v", after, err)
				}
				if _, err := os.Stat(a.Paths().ConfigPath()); !os.IsNotExist(err) {
					t.Errorf("the choice was saved: %v", err)
				}
				return
			}
			_, next := f.Update(checked)
			f.(tuiapp.Closer).Close()
			reported := env.Results()
			if len(reported) == 0 {
				t.Error("the outcome was not reported")
			}
			f.Update(next())
			if again := env.Results(); !slices.Equal(again, reported) {
				t.Errorf("reported again: %q", again)
			}
		})
	}
}
