package tuicatalog

import (
	"os/exec"

	tea "github.com/charmbracelet/bubbletea"
)

const ArmDelay = armDelay

// SetRunChildren replaces the seam that runs the commands of a connect flow, and returns how to undo it.
func SetRunChildren(f func(tag string, list ...*exec.Cmd) tea.Cmd) (restore func()) {
	old := runChildren
	runChildren = f
	return func() { runChildren = old }
}
