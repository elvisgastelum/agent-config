package configscreen

import (
	"fmt"
	"slices"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/items/track"
	"github.com/elvisgastelum/agent-config/internal/plansettings"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
)

// inboxHints say in a few words what each inbox mode means.
var inboxHints = map[config.InboxMode]string{
	config.InboxDeltas:       "at the start of a session and with each prompt",
	config.InboxSessionStart: "at the start of a session",
	config.InboxCheckpoints:  "after a claim, a commit or a new pull request, and when the agent stops",
	config.InboxOff:          "never",
}

// global is the Global tab: it saves the plan tracking and the inbox mode in the configuration file, and brings the
// Track progress item up to date when it is installed. It keeps the whole loaded config and edits it in place, so
// every other field is written back as loaded.
type global struct {
	env    *tuiapp.Env
	cfg    config.Config
	rows   []string // the tracking modes; the inbox modes follow them
	cursor int
	// err is why the saved configuration cannot be edited; no row can be saved then.
	err error
	// status is the line under the rows: what was saved, or why saving failed.
	status string
}

func newGlobal(env *tuiapp.Env) *global {
	g := &global{env: env, rows: modeNames()}
	g.reload()
	g.cursor = max(0, slices.Index(g.rows, modeName(g.cfg.Plans.Tracking)))
	return g
}

// reload reads the saved configuration. A file the loader would take for the defaults (not JSON,
// not an object) or whose plans member did not parse is never saved over. It returns the error
// that stops the tab, if any.
func (g *global) reload() error {
	g.err = config.CheckFile(g.env.App.Paths().ConfigPath())
	if g.err != nil {
		return g.err
	}
	cfg, err := g.env.App.LoadConfig()
	g.cfg = cfg
	g.err = err
	if err == nil && cfg.PlansErr != nil {
		g.err = fmt.Errorf("the saved plans setting is not valid: %w", cfg.PlansErr)
	}
	return g.err
}

func (g *global) title() string { return "Global" }

func (g *global) update(k tea.KeyMsg) tea.Cmd {
	if g.err != nil {
		return nil
	}
	switch k.String() {
	case "up", "k":
		g.cursor = (g.cursor + g.count() - 1) % g.count()
	case "down", "j":
		g.cursor = (g.cursor + 1) % g.count()
	case "enter":
		if i := g.cursor - len(g.rows); i >= 0 {
			return g.saveInbox(config.InboxModes[i])
		}
		return g.saveTracking(g.rows[g.cursor])
	}
	return nil
}

// count is how many rows the cursor moves over: the inbox modes have none while the saved one is unknown.
func (g *global) count() int {
	if g.cfg.InboxModeErr != nil {
		return len(g.rows)
	}
	return len(g.rows) + len(config.InboxModes)
}

func (g *global) saveTracking(name string) tea.Cmd {
	m, _ := plansettings.ModeNamed(name)
	saved, more := g.save(name, func(cfg *config.Config) {
		cfg.Plans.Tracking = string(m.Tracking)
		track.Decide(cfg, "")
	})
	if dir := g.env.Project; saved && m.Tracking == plansettings.TrackingPlanRepo && dir != "" {
		steps := track.ConnectSteps(g.env.App.Paths(), dir)
		if steps != nil && !canConnect(g.env.App, dir) {
			more = append(more, installFirst...)
		}
		for _, step := range steps {
			more = append(more, "Next: "+step)
		}
	}
	if saved && m.Tracking == plansettings.TrackingKaneo {
		more = append(more, nextKaneo(g.env.App, g.cfg, "")...)
	}
	return page(g.env, g.status, more)
}

func (g *global) saveInbox(m config.InboxMode) tea.Cmd {
	_, more := g.save(string(m), func(cfg *config.Config) {
		if cfg.InboxModeErr == nil { // one that this version does not know stays
			cfg.InboxMode = m
		}
	})
	return page(g.env, g.status, more)
}

// save changes a copy of the config as it is on disk now, saves it, brings the installed Track progress item up to date
// and reads the file back. It reloads first, so a change another process made meanwhile is kept, and a file that
// became unusable is never written over. more is what the user has to read about it.
func (g *global) save(name string, set func(*config.Config)) (saved bool, more []string) {
	if g.reload() != nil {
		return false, nil
	}
	next := g.cfg
	set(&next)
	res, installed, err := g.env.App.ApplySaved(next, track.ID, "")
	if err != nil {
		g.status = "Could not save: " + err.Error()
		return false, nil
	}
	path := g.env.App.Tildify(g.env.App.Paths().ConfigPath())
	if err := g.reload(); err != nil {
		g.cfg = next
		g.status = fmt.Sprintf("Saved %s to %s, but could not read it back: %v", name, path, err)
		return false, nil
	}
	g.status = fmt.Sprintf("Saved %s to %s", name, path)
	line, more := applied(res, installed)
	if line != "" {
		g.status += "\n" + line
	}
	return true, more
}

func (g *global) view(l look) []string {
	if g.err != nil {
		lines := []string{
			"Could not use the saved configuration: " + g.err.Error(),
			"Configuration file: " + g.env.App.Tildify(g.env.App.Paths().ConfigPath()),
			l.dim("Fix the file and open this screen again; nothing is saved over it."),
		}
		if g.status != "" {
			lines = append(lines, g.status)
		}
		return lines
	}
	row := func(i int, label, hint string, current bool) string {
		if current {
			label += " (current)"
		}
		marker, text := "  ", label
		if i == g.cursor {
			marker, text = l.cursor()+" ", l.current(label)
		}
		return marker + text + "  " + l.dim(hint)
	}
	lines := []string{l.bold("Track progress") + l.dim(" (every repository, unless it sets its own)")}
	saved := modeName(g.cfg.Plans.Tracking)
	for i, name := range g.rows {
		lines = append(lines, row(i, name, modeHint(name), name == saved))
	}
	lines = append(lines, undecided(g.cfg, "")...)
	lines = append(lines, "", l.bold("Updates of your team in Claude Code")+l.dim(" (with a plan repo)"))
	if err := g.cfg.InboxModeErr; err != nil {
		lines = append(lines, "Could not use the saved mode, and nothing is saved over it: "+err.Error())
	} else {
		for i, m := range config.InboxModes {
			lines = append(lines, row(len(g.rows)+i, string(m), inboxHints[m], m == g.cfg.InboxMode.OrDefault()))
		}
	}
	lines = append(lines, "")
	if g.status != "" {
		lines = append(lines, g.status)
	}
	return lines
}
