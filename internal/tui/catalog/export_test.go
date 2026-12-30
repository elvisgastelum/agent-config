package tuicatalog

import (
	"os/exec"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/elvisgastelum/agent-config/internal/app"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
)

const ArmDelay = armDelay

// The catalog screen lists registered items only, so these run a session's uninstall steps on a
// key it cannot open.

func SessionUninstall(env *tuiapp.Env, key string) {
	(&session{env: env, w: &wizard{}, title: key}).uninstall(key)
}

func SessionRemoveKept(env *tuiapp.Env, sel app.Selection) {
	(&session{env: env, w: &wizard{}, title: sel.Key}).removeKept(sel, nil)
}

// SetRunChildren replaces the seam that runs the commands of a connect flow, and returns how to undo it.
func SetRunChildren(f func(tag string, list ...*exec.Cmd) tea.Cmd) (restore func()) {
	old := runChildren
	runChildren = f
	return func() { runChildren = old }
}
