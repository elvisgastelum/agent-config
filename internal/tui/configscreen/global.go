package configscreen

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/plansettings"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
)

// presetHints say in a few words what each preset's tracking means.
var presetHints = map[string]string{
	"solo":            "plans stay on this machine",
	"team":            "plans are shared through git",
	"solo-with-kaneo": "tracked in Kaneo",
	"team-with-kaneo": "tracked in Kaneo",
}

// sameKaneoHint stands on solo-with-kaneo while the saved tracking is kaneo: the two Kaneo
// presets save the same setting.
const sameKaneoHint = "same saved setting as team-with-kaneo"

// global is the Global tab: it saves the plan tracking preset in the configuration file. It
// keeps the whole loaded config and edits it in place, so every other field is written back as
// loaded (plansettings.Settings has no KaneoInstance).
type global struct {
	env    *tuiapp.Env
	cfg    config.Config
	rows   []string
	cursor int
	// err is why the saved configuration cannot be edited; no row can be saved then.
	err error
	// status is the line under the rows: what was saved, or why saving failed.
	status string
}

func newGlobal(env *tuiapp.Env) *global {
	g := &global{env: env, rows: plansettings.PresetNames()}
	g.reload()
	for i, name := range g.rows {
		if g.err == nil && g.isCurrent(name) {
			g.cursor = i
			if name == "solo-with-kaneo" {
				g.cursor = i + 1 // both Kaneo rows are current; team-with-kaneo is the preset
			}
			break
		}
	}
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

// saved is the preset the saved tracking matches.
func (g *global) saved() string {
	return plansettings.Preset(plansettings.Settings{Tracking: plansettings.Tracking(g.cfg.Plans.Tracking)})
}

// isCurrent reports whether the row is marked "(current)". The Kaneo presets apply the same
// tracking, so both are current when it is kaneo.
func (g *global) isCurrent(name string) bool {
	saved := g.saved()
	return name == saved || (saved == "team-with-kaneo" && name == "solo-with-kaneo")
}

func (g *global) update(k tea.KeyMsg) tea.Cmd {
	if g.err != nil {
		return nil
	}
	switch k.String() {
	case "up", "k":
		g.cursor = (g.cursor + len(g.rows) - 1) % len(g.rows)
	case "down", "j":
		g.cursor = (g.cursor + 1) % len(g.rows)
	case "enter":
		g.save(g.rows[g.cursor])
	}
	return nil
}

// save writes the preset's tracking into a copy of the config as it is on disk now and reads the
// file back. It reloads first, so a change another process made meanwhile is kept, and a file
// that became unusable is never written over.
func (g *global) save(name string) {
	if g.reload() != nil {
		return
	}
	next := g.cfg
	s := plansettings.Settings{Tracking: plansettings.Tracking(next.Plans.Tracking)}
	if err := plansettings.ApplyPreset(&s, name); err != nil {
		g.status = "Could not save: " + err.Error()
		return
	}
	next.Plans.Tracking = string(s.Tracking)
	if err := g.env.App.SaveConfig(next); err != nil {
		g.status = "Could not save: " + err.Error()
		return
	}
	path := g.env.App.Tildify(g.env.App.Paths().ConfigPath())
	if err := g.reload(); err != nil {
		g.cfg = next
		g.status = fmt.Sprintf("Saved %s to %s, but could not read it back: %v", name, path, err)
		return
	}
	g.status = fmt.Sprintf("Saved %s to %s", name, path)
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
	lines := []string{l.bold("Plan tracking") + l.dim(" (every repository, unless it sets its own)")}
	for i, name := range g.rows {
		hint := presetHints[name]
		if name == "solo-with-kaneo" && g.saved() == "team-with-kaneo" {
			hint = sameKaneoHint
		}
		label := name
		if g.isCurrent(name) {
			label += " (current)"
		}
		marker, text := "  ", label
		if i == g.cursor {
			marker, text = l.cursor()+" ", l.current(label)
		}
		lines = append(lines, marker+text+"  "+l.dim(hint))
	}
	lines = append(lines, "")
	if g.status != "" {
		lines = append(lines, g.status)
	}
	return lines
}
