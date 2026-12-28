package configscreen

import (
	"errors"
	"fmt"
	"os"
	"path"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/gitroot"
	"github.com/elvisgastelum/agent-config/internal/plansettings"
	"github.com/elvisgastelum/agent-config/internal/planstore"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
)

// inheritRow is the row that clears the layer's own tracking, so the layer below decides.
const inheritRow = "inherit"

// inheritHint says what choosing inherit does.
const inheritHint = "use the layer below"

// layer is one section of the Repository tab: a layer file and what was read from it.
type layer struct {
	scope plansettings.Scope
	title string
	// file is the dim path shown under the heading, relative to the checkout.
	file string
	ps   config.PlanSettings
	// path is the layer file; err is why it cannot be used, and then no row of it can be saved.
	path string
	err  error
}

// repository is the Repository tab: it saves the plan tracking of the team layer (committed) and
// of the personal layer (this machine) of the repository --project selects. Only tracking is
// changed; the Kaneo fields of a layer are written back as read.
type repository struct {
	env  *tuiapp.Env
	info gitroot.Info
	// disabled is the line shown instead of the sections when there is no repository to edit.
	disabled string
	layers   [2]*layer
	rows     []string
	// cursor indexes the rows of both sections: section cursor/len(rows), row cursor%len(rows).
	cursor int
	// status is the line under the sections: what was saved, or why saving failed.
	status string
}

func newRepository(env *tuiapp.Env) *repository {
	r := &repository{env: env, rows: append([]string{inheritRow}, plansettings.PresetNames()...)}
	r.layers = [2]*layer{
		{scope: plansettings.ScopeTeam, title: "Team (committed)", file: path.Join(plansettings.Dir, plansettings.RepoFile)},
		{scope: plansettings.ScopePersonal, title: "Personal (this machine)", file: path.Join(plansettings.Dir, plansettings.PersonalFile)},
	}
	r.reload()
	if r.disabled != "" {
		return r
	}
	for s, l := range r.layers {
		if l.err != nil {
			continue
		}
		r.cursor = s*len(r.rows) + r.startRow(l)
		break
	}
	return r
}

// resolve finds the repository of the project, or says why the tab is disabled.
func (r *repository) resolve() (gitroot.Info, string) {
	dir := r.env.Project
	if dir == "" {
		err := &planstore.NotInRepoError{Dir: "the project directory", Err: gitroot.ErrNotInRepo}
		return gitroot.Info{}, err.Error()
	}
	info, err := gitroot.Resolve(dir)
	switch {
	case err == nil:
		return info, ""
	case errors.Is(err, gitroot.ErrNotInRepo), errors.Is(err, gitroot.ErrNoWorkTree):
		return gitroot.Info{}, (&planstore.NotInRepoError{Dir: r.env.App.Tildify(dir), Err: err}).Error()
	}
	return gitroot.Info{}, fmt.Sprintf("Could not read the repository at %s: %v", r.env.App.Tildify(dir), err)
}

// reload resolves the repository and reads both layers again.
func (r *repository) reload() {
	info, disabled := r.resolve()
	r.info, r.disabled = info, disabled
	if disabled != "" {
		return
	}
	for _, l := range r.layers {
		r.read(l)
	}
}

// read fills the layer from its file.
func (r *repository) read(l *layer) {
	l.ps, l.err = readLayer(r.info, l.scope)
	l.path, _ = plansettings.PathFor(r.info, l.scope)
}

// readLayer reads one layer file. A file that does not exist is the zero PlanSettings; a file
// that cannot be read or parsed is an error that names it.
func readLayer(info gitroot.Info, scope plansettings.Scope) (config.PlanSettings, error) {
	p, err := plansettings.PathFor(info, scope)
	if err != nil {
		return config.PlanSettings{}, err
	}
	data, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return config.PlanSettings{}, nil
	}
	if err != nil {
		return config.PlanSettings{}, err
	}
	ps, err := plansettings.ParseLayer(scope, data)
	if err != nil {
		return config.PlanSettings{}, fmt.Errorf("%s: %w", p, err)
	}
	return ps, nil
}

func (r *repository) title() string { return "Repository" }

// saved is the row the layer's own tracking matches. An empty tracking is inherit; it is checked
// first because plansettings.Preset reports solo for an empty value.
func saved(l *layer) string {
	if l.ps.Tracking == "" {
		return inheritRow
	}
	return plansettings.Preset(plansettings.Settings{Tracking: plansettings.Tracking(l.ps.Tracking)})
}

// isCurrentRow reports whether the row is marked "(current)". The Kaneo presets apply the same
// tracking, so both are current when it is kaneo.
func isCurrentRow(l *layer, name string) bool {
	s := saved(l)
	return name == s || (s == "team-with-kaneo" && name == "solo-with-kaneo")
}

// startRow is the row of the layer the cursor starts on: the current one, team-with-kaneo for
// both Kaneo rows, else the first.
func (r *repository) startRow(l *layer) int {
	for i, name := range r.rows {
		if isCurrentRow(l, name) {
			if name == "solo-with-kaneo" {
				return i + 1
			}
			return i
		}
	}
	return 0
}

// usable reports whether the cursor can stand on a row of the section.
func (r *repository) usable(section int) bool { return r.layers[section].err == nil }

// step moves the cursor one row up or down over the rows of the usable sections, wrapping.
func (r *repository) step(by int) {
	n := len(r.rows) * len(r.layers)
	for i := 0; i < n; i++ {
		r.cursor = ((r.cursor+by)%n + n) % n
		if r.usable(r.cursor / len(r.rows)) {
			return
		}
	}
}

func (r *repository) update(k tea.KeyMsg) tea.Cmd {
	if r.disabled != "" {
		return nil
	}
	switch k.String() {
	case "up", "k":
		r.step(-1)
	case "down", "j":
		r.step(1)
	case "enter":
		section := r.cursor / len(r.rows)
		if r.usable(section) {
			r.save(r.layers[section], r.rows[r.cursor%len(r.rows)])
		}
	}
	return nil
}

// save writes the row's tracking into the layer file as it is on disk now and reads it back. It
// resolves the repository and reads the layer first, so a change made meanwhile is kept and a
// file that became unusable is never written over.
func (r *repository) save(l *layer, name string) {
	info, disabled := r.resolve()
	if disabled != "" {
		r.status = "Could not save: " + disabled
		return
	}
	ps, err := readLayer(info, l.scope)
	if err != nil {
		r.status = "Could not save: " + err.Error()
		return
	}
	if name == inheritRow {
		ps.Tracking = ""
	} else {
		s := plansettings.Settings{Tracking: plansettings.Tracking(ps.Tracking)}
		if err := plansettings.ApplyPreset(&s, name); err != nil {
			r.status = "Could not save: " + err.Error()
			return
		}
		ps.Tracking = string(s.Tracking)
	}
	p, err := plansettings.SaveTo(info, l.scope, ps)
	if err != nil {
		r.status = "Could not save: " + err.Error()
		return
	}
	r.reload()
	r.status = fmt.Sprintf("Saved %s to %s", name, r.env.App.Tildify(p))
}

func (r *repository) view(l look) []string {
	if r.disabled != "" {
		return []string{r.disabled}
	}
	lines := []string{
		l.dim(fmt.Sprintf("Repository settings apply to the repository at %s (the same scope --project selects).", r.env.App.Tildify(r.info.Root))),
	}
	for s, ly := range r.layers {
		where := ly.file
		if ly.scope == plansettings.ScopePersonal && r.info.Root != r.info.MainCheckout {
			where += " in the main checkout " + r.env.App.Tildify(r.info.MainCheckout)
		}
		lines = append(lines, "", l.bold(ly.title)+"  "+l.dim(where))
		if ly.err != nil {
			lines = append(lines, fmt.Sprintf("Could not use %s: %v", r.env.App.Tildify(ly.path), ly.err))
			continue
		}
		for i, name := range r.rows {
			hint := presetHints[name]
			switch {
			case name == inheritRow:
				hint = inheritHint
			case name == "solo-with-kaneo" && saved(ly) == "team-with-kaneo":
				hint = sameKaneoHint
			}
			label := name
			if isCurrentRow(ly, name) {
				label += " (current)"
			}
			marker, text := "  ", label
			if s*len(r.rows)+i == r.cursor {
				marker, text = l.cursor()+" ", l.current(label)
			}
			lines = append(lines, marker+text+"  "+l.dim(hint))
		}
	}
	lines = append(lines, "")
	if r.status != "" {
		lines = append(lines, r.status)
	}
	return lines
}
