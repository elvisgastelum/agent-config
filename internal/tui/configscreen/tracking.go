package configscreen

import (
	"fmt"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/commands"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/items/track"
	"github.com/elvisgastelum/agent-config/internal/plansettings"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
)

// installFirst is the step before the commands that create or connect a plan repo, while they are not installed.
var installFirst = []string{
	"Next: install Track progress. It has the commands to connect a plan repo:",
	"  agi install " + track.ID + " --" + track.Flag + " plan-repo",
}

// canConnect reports whether an item with these commands is installed for the repository of dir.
func canConnect(a *app.App, dir string) bool {
	_, c, _, _ := commands.Find([]string{"run", "plan", "repo", "connect"})
	in, err := a.Installs(dir, nil).Find(c.Owners)
	return in.Scope != "" || err != nil // the command itself goes on too when it cannot tell
}

// modeHint is what a tracking mode means, in a few words.
func modeHint(name string) string {
	m, _ := plansettings.ModeNamed(name)
	return m.Hint
}

// modeNames are the names of the tracking modes in display order.
func modeNames() []string {
	var out []string
	for _, m := range plansettings.Modes() {
		out = append(out, m.Name)
	}
	return out
}

// modeName is the name of the mode that saves tracking.
func modeName(tracking string) string {
	m, _ := plansettings.ModeOf(plansettings.Tracking(tracking))
	return m.Name
}

// applied says what bringing the installed Track progress item up to date did: a line for the tab, "" for nothing, and
// what the user has to read.
func applied(res app.ApplyResult, installed bool) (line string, more []string) {
	n := len(res.Changes())
	if !installed || n == 0 {
		return "", nil
	}
	for _, e := range res.Errors {
		more = append(more, "A step of the Track progress item failed: "+e.Err)
	}
	if more != nil {
		return "", more
	}
	return fmt.Sprintf("Track progress: updated %d part(s). Restart running agent sessions.", n), res.Notes
}

// page shows lines that the user has to read on a page of its own, which wraps and scrolls; a tab cuts them at the
// width. It is nil without more.
func page(env *tuiapp.Env, status string, more []string) tea.Cmd {
	if len(more) == 0 {
		return nil
	}
	lines := append(strings.Split(status, "\n"), more...)
	env.Report(lines...)
	return func() tea.Msg { return openMsg{flow: tuiapp.TextFlow{Title: "Configuration", Lines: lines}} }
}

// nextKaneo is the steps that the kaneo mode of the installed item still needs, such as the URL of the server.
func nextKaneo(a *app.App, cfg config.Config, project string) []string {
	mode := cfg.Plans.Tracking
	if project != "" {
		mode, _ = plansettings.TeamTracking(project)
	}
	if mode != string(plansettings.TrackingKaneo) {
		return nil
	}
	var out []string
	for _, step := range a.NextSteps(cfg, track.ID, project) {
		out = append(out, "Next: "+step)
	}
	return out
}

// undecided is the lines about a kaneo item of before that waits for a choice of the mode at a scope; none without one.
func undecided(cfg config.Config, project string) []string {
	if track.Undecided(cfg, project) == "" {
		return nil
	}
	return []string{
		"The kaneo item of before is still installed here, beside another mode.",
		"Choose kaneo to keep it, or any other mode to remove its files.",
	}
}

// trackProject is the project of the Track progress entry that is saved for the checkout at root.
func trackProject(cfg config.Config, root string) string {
	real := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return filepath.Clean(p)
	}
	for _, e := range cfg.Catalog {
		if e.Item == track.ID && e.Project != "" && real(e.Project) == real(root) {
			return e.Project
		}
	}
	return ""
}
