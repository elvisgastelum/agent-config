// Package tuicatalog is the Catalog and Re-apply flows of the agi app: pick a catalog item,
// answer where, for which agents and its settings, then confirm and apply the plan, or
// uninstall an installed item. Every answer goes through internal/app, so the refusals read
// like the CLI's.
package tuicatalog

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/tiers"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
)

func init() {
	tuiapp.RegisterFlow("catalog", CatalogFlow)
	tuiapp.RegisterFlow("install", ReapplyFlow)
}

// LadderFlow, when set (by the model ladder TUI), opens for the model-ladder item instead of
// the built-in runtimes-only ladder step.
var LadderFlow func(env *tuiapp.Env) tuiapp.Flow

func newSession(env *tuiapp.Env, title string) *session {
	w := &wizard{}
	return &session{env: env, look: look{env: env}, w: w, title: title}
}

// ReapplyFlow writes the saved catalog items again, like a bare `agent-config install`.
func ReapplyFlow(env *tuiapp.Env) tuiapp.Flow {
	s := newSession(env, "Re-apply installed items")
	cfg, err := env.App.LoadConfig()
	if err != nil {
		return s.w.start(s.fail(err))
	}
	plan, err := env.App.PlanInstall(&cfg, "", app.InstallOptions{})
	if err != nil {
		return s.w.start(s.fail(err))
	}
	return s.w.start(s.confirmApply(plan, cfg, plan.Warnings))
}

// CatalogFlow installs, updates or uninstalls one catalog item.
func CatalogFlow(env *tuiapp.Env) tuiapp.Flow {
	s := newSession(env, "Catalog")
	cfg, err := env.App.LoadConfig()
	if err != nil {
		return s.w.start(s.fail(err))
	}
	m, err := manifest.Load(env.App.Paths().StatePaths().Manifest)
	if err != nil {
		return s.w.start(s.fail(err))
	}
	return s.w.start(s.pickItem(cfg, m.Records))
}

// pickItem lists the catalog items, then the installed ones this channel hides, then the
// installed ones this version does not have. The last two can only be removed.
func (s *session) pickItem(cfg config.Config, records []*manifest.Record) outcome {
	var opts []option
	// open[i] is what choosing opts[i] does.
	var open []func() outcome
	add := func(o option, f func() outcome) {
		opts, open = append(opts, o), append(open, f)
	}
	visible := map[string]bool{}
	for _, it := range catalog.Items() {
		visible[it.ID] = true
		scopes := s.scopesOf(cfg, records, it)
		hint := it.Description
		if len(scopes) > 0 {
			hint = scopesHint(scopes)
		}
		add(option{value: it.ID, label: it.Title, hint: hint}, func() outcome {
			s.title = it.Title
			if len(scopes) == 0 {
				return s.itemSteps(it)
			}
			return s.pickAction(it.Title, &it, scopes)
		})
	}
	for _, it := range catalog.All() {
		if visible[it.ID] {
			continue
		}
		scopes := s.scopesOf(cfg, records, it)
		if len(scopes) == 0 {
			continue
		}
		label := it.Title + " (" + string(it.EffectiveMaturity()) + ")"
		add(option{value: it.ID, label: label, hint: scopesHint(scopes)}, func() outcome {
			s.title = it.Title
			return s.pickAction(label, nil, scopes)
		})
	}
	for _, u := range app.UnknownItemsIn(cfg, records) {
		label := app.EntryLabel(u.Key, s.env.App.Tildify)
		add(option{value: u.Key, label: label}, func() outcome {
			s.title = u.Item
			sc := s.newScope(cfg, records, config.Entry{Item: u.Item, Project: u.Project, Runtimes: u.Runtimes})
			return s.pickAction(label, nil, []scope{sc})
		})
	}
	p := newSelect(s.look, "Which catalog item?", opts, "")
	return push(p, func() outcome { return open[p.index()]() })
}

// scope is one place an item is installed at.
type scope struct {
	entry config.Entry
	// saved is whether the saved configuration names it; otherwise only records do.
	saved bool
	// kept, when set, removes the changed files an uninstall kept.
	kept *app.Selection
}

func (s *session) newScope(cfg config.Config, records []*manifest.Record, e config.Entry) scope {
	sc := scope{entry: e}
	if sel, ok := s.env.App.KeptFiles(cfg, records, catalog.EntryKey(e.Item, e.Project)); ok {
		sc.kept = &sel
	}
	return sc
}

// scopesOf is where the item is installed: its saved entries, then the scopes only records
// name, as the model ladder's do once it is uninstalled and its changed files are kept.
func (s *session) scopesOf(cfg config.Config, records []*manifest.Record, it catalog.Item) []scope {
	var out []scope
	seen := map[string]bool{}
	for _, e := range cfg.Catalog {
		if e.Item == it.ID {
			seen[catalog.EntryKey(e.Item, e.Project)] = true
			sc := s.newScope(cfg, records, e)
			sc.saved = true
			out = append(out, sc)
		}
	}
	for _, r := range records {
		key, ok := app.RecordKey(r)
		if !ok || seen[key] {
			continue
		}
		if item, project := catalog.ParseEntryKey(key); item == it.ID {
			seen[key] = true
			out = append(out, s.newScope(cfg, records, config.Entry{Item: item, Project: project}))
		}
	}
	return out
}

// scopesHint says where an item is installed and where only its changed files are left.
func scopesHint(scopes []scope) string {
	var installed, kept, parts []string
	for _, sc := range scopes {
		if label := catalog.ScopeLabel(sc.entry.Project); !sc.saved && sc.kept != nil {
			kept = append(kept, label)
		} else {
			installed = append(installed, label)
		}
	}
	if len(installed) > 0 {
		parts = append(parts, "installed: "+strings.Join(installed, ", "))
	}
	if len(kept) > 0 {
		parts = append(parts, "files kept: "+strings.Join(kept, ", "))
	}
	return strings.Join(parts, "; ")
}

// pickAction asks what to do with an item that is already installed. it is nil for one this
// version does not have or this channel hides, which can only be removed.
func (s *session) pickAction(message string, it *catalog.Item, scopes []scope) outcome {
	var opts []option
	if it != nil {
		hint := "user or project scope"
		switch {
		case it.ID == config.LadderItem:
			hint = "agents, parts, models"
		case it.UserOnly:
			hint = "user scope"
		}
		opts = append(opts, option{value: "install", label: "Install or update", hint: hint})
	}
	opts = append(opts, option{value: "uninstall", label: "Uninstall", hint: "remove and restore"})
	kept := slices.DeleteFunc(slices.Clone(scopes), func(sc scope) bool { return sc.kept == nil })
	if len(kept) > 0 {
		opts = append(opts, option{value: "kept", label: "Remove kept files", hint: "files you changed"})
	}
	p := newSelect(s.look, message, opts, "")
	return push(p, func() outcome {
		switch p.value() {
		case "uninstall":
			return s.pickScope("Uninstall from where?", scopes, func(sc scope) outcome {
				return s.confirmUninstall(catalog.EntryKey(sc.entry.Item, sc.entry.Project))
			})
		case "kept":
			return s.pickScope("Remove kept files from where?", kept, func(sc scope) outcome {
				return s.confirmKept(*sc.kept)
			})
		}
		return s.itemSteps(*it)
	})
}

// itemSteps starts the questions for installing it.
func (s *session) itemSteps(it catalog.Item) outcome {
	if it.ID == config.LadderItem {
		if LadderFlow != nil {
			return done(LadderFlow(s.env))
		}
		return s.ladderAgents(it)
	}
	if it.UserOnly {
		return s.runtimes(it, "")
	}
	p := newSelect(s.look, "Install where?", []option{
		{value: "user", label: "User", hint: "every project, in your home config"},
		{value: "project", label: "Project", hint: "one repository, committed with it"},
	}, "user")
	return push(p, func() outcome {
		if p.value() == "user" {
			return s.runtimes(it, "")
		}
		return s.projectDir(it)
	})
}

// ladderAgents is the built-in model ladder step: only which agents.
func (s *session) ladderAgents(it catalog.Item) outcome {
	cfg, err := s.env.App.LoadConfig()
	if err != nil {
		return s.fail(err)
	}
	def := catalog.DefaultsFor(it, "", s.env.App.Context(cfg), s.env.App.DetectedRuntimes)
	p := newMulti(s.look, "Configure which agents?", s.runtimeOptions(tiers.Runtimes), runtimeNames(def.Runtimes), true)
	return push(p, func() outcome { return s.plan(it, "", p.values(), nil) })
}

// cwd is the directory a relative project is read against.
func (s *session) cwd() string {
	if s.env.App.Cwd != "" {
		return s.env.App.Cwd
	}
	d, _ := os.Getwd()
	return d
}

// resolveDir is the absolute directory typed, which must exist.
func (s *session) resolveDir(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	dir := s.cwd()
	if raw != "" {
		dir = raw
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(s.cwd(), dir)
		}
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", false
	}
	st, err := os.Stat(dir)
	return dir, err == nil && st.IsDir()
}

func (s *session) projectDir(it catalog.Item) outcome {
	validate := func(v string) string {
		if _, ok := s.resolveDir(v); !ok {
			return "Enter an existing directory"
		}
		return ""
	}
	p := newText(s.look, "Project directory", "", s.cwd(), validate)
	return push(p, func() outcome {
		dir, _ := s.resolveDir(p.value())
		return s.runtimes(it, dir)
	})
}

func (s *session) runtimeOptions(rts []tiers.Runtime) []option {
	found := map[tiers.Runtime]bool{}
	for _, d := range s.env.App.Detect() {
		found[d.Runtime] = d.Bin || d.Dir
	}
	opts := make([]option, len(rts))
	for i, rt := range rts {
		hint := "not found"
		if found[rt] {
			hint = "detected"
		}
		opts[i] = option{value: string(rt), label: tiers.RuntimeLabels[rt], hint: hint}
	}
	return opts
}

func runtimeNames(rts []tiers.Runtime) []string {
	out := make([]string, len(rts))
	for i, rt := range rts {
		out[i] = string(rt)
	}
	return out
}

func (s *session) runtimes(it catalog.Item, project string) outcome {
	var supported []tiers.Runtime
	for _, rt := range tiers.Runtimes {
		if it.Supports(rt) {
			supported = append(supported, rt)
		}
	}
	if len(supported) == 1 {
		return s.settings(it, project, runtimeNames(supported), 0, nil)
	}
	cfg, err := s.env.App.LoadConfig()
	if err != nil {
		return s.fail(err)
	}
	def := catalog.DefaultsFor(it, project, s.env.App.Context(cfg), s.env.App.DetectedRuntimes)
	p := newMulti(s.look, "For which agents?", s.runtimeOptions(supported), runtimeNames(def.Runtimes), true)
	return push(p, func() outcome { return s.settings(it, project, p.values(), 0, nil) })
}

// settings asks the item's settings from index i on, then plans.
func (s *session) settings(it catalog.Item, project string, rts []string, i int, vals map[string]string) outcome {
	if i >= len(it.Settings) {
		return s.plan(it, project, rts, vals)
	}
	cfg, err := s.env.App.LoadConfig()
	if err != nil {
		return s.fail(err)
	}
	set := it.Settings[i]
	var chosen config.Settings
	for _, s := range it.Settings[:i] {
		if v, ok := vals[s.Flag]; ok {
			chosen.Set(s.Key, v)
		}
	}
	if !set.Applies(chosen) {
		return s.settings(it, project, rts, i+1, vals)
	}
	known := catalog.DefaultsFor(it, project, s.env.App.Context(cfg), s.env.App.DetectedRuntimes).Settings[set.Key]
	message := set.Message
	if known.Source == "discovered" {
		message += " (from your existing config)"
		if project != "" {
			message = set.Message + " (from your user config; written into the repository)"
		}
	}
	initial := known.Value
	if initial == "" {
		initial = set.Default
	}
	step := func(v string) outcome {
		next := map[string]string{}
		for k, x := range vals {
			next[k] = x
		}
		next[set.Flag] = v
		return s.settings(it, project, rts, i+1, next)
	}
	if set.Choices != nil {
		opts := make([]option, len(set.Choices))
		for j, c := range set.Choices {
			opts[j] = option{value: c, label: c, hint: set.Hints[c]}
		}
		if initial == "" {
			initial = set.Choices[0]
		}
		p := newSelect(s.look, message, opts, initial)
		return push(p, func() outcome { return step(p.value()) })
	}
	validate := func(raw string) string {
		if v, ok := set.Normalize(raw); !ok || v == "" {
			return "Enter " + catalog.SettingExample(set)
		}
		return ""
	}
	p := newText(s.look, message, set.Placeholder, initial, validate)
	return push(p, func() outcome { return step(p.value()) })
}

// plan builds the plan the CLI would for these answers, then confirms it.
func (s *session) plan(it catalog.Item, project string, rts []string, settings map[string]string) outcome {
	cfg, err := s.env.App.LoadConfig()
	if err != nil {
		return s.fail(err)
	}
	// The answer that keeps a migrated entry in its mode is no new choice. Sent as one, it would be written into the
	// repository, and refused in a folder that is not the top of a checkout.
	for _, e := range cfg.Catalog {
		if e.Item != it.ID || e.Project != project || e.MigratedFrom == "" {
			continue
		}
		if in, _ := catalog.InMode(cfg, it, project, e.MigratedFrom); in {
			settings = maps.Clone(settings)
			for flag, mode := range catalog.ModeFlags(e.MigratedFrom) {
				if settings[flag] == mode {
					delete(settings, flag)
				}
			}
		}
	}
	var warns []string
	o := app.InstallOptions{Runtimes: rts, Settings: settings, Warn: func(w string) {
		w = strings.TrimSuffix(strings.TrimPrefix(w, "agent-config: "), "\n")
		warns = append(warns, w)
	}}
	if project != "" {
		o.Project = &project
	}
	plan, err := s.env.App.PlanInstall(&cfg, it.ID, o)
	if err != nil {
		return s.fail(err)
	}
	s.item, s.project = it.ID, project
	return s.confirmApply(plan, cfg, warns)
}
