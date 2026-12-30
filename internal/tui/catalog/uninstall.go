package tuicatalog

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/ops"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
)

// The uninstall steps need only s.title and entry keys, so they also work for an item this
// version does not have.

// pickScope asks which of the scopes next is for; a single one skips the question.
func (s *session) pickScope(message string, scopes []scope, next func(scope) outcome) outcome {
	if len(scopes) == 1 {
		return next(scopes[0])
	}
	opts := make([]option, len(scopes))
	for i, sc := range scopes {
		project := sc.entry.Project
		opts[i] = option{value: catalog.EntryKey(sc.entry.Item, project), label: s.scopeLabel(project)}
		if folderGone(project) {
			opts[i].hint = "folder is gone"
		}
	}
	p := newSelect(s.look, message, opts, "")
	return push(p, func() outcome { return next(scopes[p.index()]) })
}

// scopeLabel is catalog.ScopeLabel with the project path shortened.
func (s *session) scopeLabel(project string) string {
	if project != "" {
		project = s.env.App.Tildify(project)
	}
	return catalog.ScopeLabel(project)
}

func folderGone(project string) bool {
	if project == "" {
		return false
	}
	st, err := os.Stat(project)
	return err != nil || !st.IsDir()
}

// confirmUninstall shows what the entry's records say will go, and asks.
func (s *session) confirmUninstall(key string) outcome {
	cfg, err := s.env.App.LoadConfig()
	if err != nil {
		return s.fail(err)
	}
	// Not App.Status: another item's record could make it fail.
	m, err := manifest.Load(s.env.App.Paths().StatePaths().Manifest)
	if err != nil {
		return s.fail(err)
	}
	item, project := catalog.ParseEntryKey(key)
	gone := folderGone(project)
	scope := "Scope: " + s.scopeLabel(project)
	if gone {
		scope += " (folder is gone)"
	}
	head := []string{"Uninstall " + s.title, scope}
	if catalog.IsComposer(item) && !gone {
		var titles []string
		for _, k := range catalog.WithComposed(cfg, []string{key}) {
			if k == key {
				continue
			}
			id, _ := catalog.ParseEntryKey(k)
			if it, ok := catalog.Lookup(id); ok {
				id = it.Title
			}
			titles = append(titles, id)
		}
		if len(titles) > 0 {
			head = append(head, "Also updates: "+strings.Join(titles, ", "))
		}
	}
	records, err := s.removals(m.Records, app.Selection{Key: key})
	if err != nil {
		return s.fail(err)
	}
	question := fmt.Sprintf("Undo %d change(s)?", len(records))
	if len(records) == 0 {
		head = append(head, "None of its files are recorded as installed.")
		question = "Forget it?"
	}
	body := func(room int) []string { return fit(s.wrap(head), records, room) }
	c := newConfirm(s.look, question, body, s.room)
	return ask(c, func() outcome {
		if !c.yes {
			return s.result(nil, "Nothing changed.")
		}
		return s.uninstall(key)
	}, nil)
}

// removals is a line for each record that an uninstall of the selection undoes.
func (s *session) removals(records []*manifest.Record, sel app.Selection) ([]string, error) {
	list, err := s.env.App.Removals(sel, records)
	var lines []string
	for _, r := range list {
		lines = append(lines, fmt.Sprintf("  remove  %s  %s", r.Label, s.env.App.Tildify(r.Path)))
	}
	return lines, err
}

// confirmKept shows the changed files an earlier uninstall kept, and asks to remove them.
func (s *session) confirmKept(sel app.Selection) outcome {
	m, err := manifest.Load(s.env.App.Paths().StatePaths().Manifest)
	if err != nil {
		return s.fail(err)
	}
	_, project := catalog.ParseEntryKey(sel.Key)
	head := []string{"Remove kept files of " + s.title, "Scope: " + s.scopeLabel(project)}
	files, err := s.removals(m.Records, sel)
	if err != nil {
		return s.fail(err)
	}
	body := func(room int) []string { return fit(s.wrap(head), files, room) }
	c := newConfirm(s.look, fmt.Sprintf("Remove %d kept change(s), your edits included?", len(files)), body, s.room)
	return ask(c, func() outcome {
		if !c.yes {
			return s.result(nil, "Nothing changed.")
		}
		return s.removeKept(sel, nil)
	}, nil)
}

// wrap is lines wrapped to the screen width; an unknown width or accessible mode leaves them.
func (s *session) wrap(lines []string) []string {
	var out []string
	for _, l := range lines {
		if s.w.width > 0 && !s.env.Accessible {
			l = ansi.Wrap(l, s.w.width, "")
		}
		out = append(out, strings.Split(l, "\n")...)
	}
	return out
}

// say adds more to lines and reports it for after quit.
func (s *session) say(lines []string, more ...string) []string {
	s.env.Report(more...)
	return append(lines, more...)
}

// uninstall undoes the entry without force and offers to remove the files it kept.
func (s *session) uninstall(key string) outcome {
	// The run saves the config: a broken file would be replaced by the defaults.
	if err := config.CheckFile(s.env.App.Paths().ConfigPath()); err != nil {
		return s.fail(err)
	}
	out, err := s.env.App.UninstallSelection(app.Selection{Key: key, Remember: true}, false)
	if err != nil {
		lines := s.say(nil, "error: "+err.Error())
		if len(out.Results) > 0 || len(out.Notes) > 0 {
			lines = s.say(lines, s.undone(out)...)
		}
		return s.ended(s.say(lines, s.unfinished(app.Selection{Key: key})))
	}
	lines := s.say(nil, s.undone(out)...)
	if len(out.Kept()) > 0 {
		return s.offerKept(key, lines)
	}
	return s.ended(lines)
}

// unfinished says how to go on after an error. While the entry is saved or has records, it can be
// uninstalled again from here; with nothing left, only the items that carry its lines may be out
// of date.
func (s *session) unfinished(sel app.Selection) string {
	key := sel.Key
	cfg, err := s.env.App.LoadConfig()
	left := err != nil // unknown: ask to uninstall again
	for _, e := range cfg.Catalog {
		left = left || catalog.EntryKey(e.Item, e.Project) == key
	}
	for _, e := range cfg.Unknown {
		left = left || catalog.EntryKey(e.Item, e.Project) == key
	}
	m, err := manifest.Load(s.env.App.Paths().StatePaths().Manifest)
	if left || err != nil || slices.ContainsFunc(m.Records, app.Selection{Key: key}.Matches) {
		if len(sel.Runtimes) > 0 {
			// Uninstalling would remove it from the agents it is still installed for too.
			if err == nil && !slices.ContainsFunc(m.Records, sel.Matches) {
				return "The kept files are gone, but files other agents share may be out of date. Fix the error and choose Re-apply installed items."
			}
			return "Some kept files may already be gone. Fix the error and choose Remove kept files again."
		}
		return "The uninstall did not finish; some files may already be gone. Fix the error and uninstall it again."
	}
	return "It is uninstalled, but the items that use it may be out of date. Fix the error and choose Re-apply installed items."
}

// undone is what the first run did: the count, the kept files, then the notes.
func (s *session) undone(out app.UninstallOutcome) []string {
	lines := []string{fmt.Sprintf("Undid %d change(s).", len(out.Results)-len(out.Kept()))}
	for _, r := range out.Kept() {
		lines = append(lines, fmt.Sprintf("Kept %s: %s", s.env.App.Tildify(r.Record.Path), r.Note))
	}
	return append(lines, s.notes(out)...)
}

// notes is what else a run has to tell: how files that did not stay went, where copies of edited
// files are, and the shared files it could not put back.
func (s *session) notes(out app.UninstallOutcome) []string {
	var lines []string
	for _, r := range out.Results {
		if r.Outcome != ops.UndoKeptModified && r.Note != "" {
			lines = append(lines, fmt.Sprintf("%s: %s", s.env.App.Tildify(r.Record.Path), r.Note))
		}
	}
	lines = append(lines, out.Notes...)
	for _, e := range out.RestoreErrors {
		lines = append(lines, fmt.Sprintf("Could not restore %s (%s): %s", e.Op.Label, s.env.App.Tildify(e.Op.Path), e.Err))
	}
	return lines
}

// offerKept asks whether the changed files go too; No and Esc keep them. The uninstall already
// ran, so Esc cannot go back. lines are what the run before it reported.
func (s *session) offerKept(key string, lines []string) outcome {
	keep := func() outcome { return s.ended(lines) }
	body := func(room int) []string { return fit(nil, s.wrap(lines), room) }
	c := newConfirm(s.look, "Remove the files you changed too?", body, s.room)
	return ask(c, func() outcome {
		if !c.yes {
			return keep()
		}
		return s.removeKept(app.Selection{Key: key}, lines)
	}, keep)
}

// removeKept uninstalls the selection with force. lines are what the run before it reported,
// none when it was an earlier one.
func (s *session) removeKept(sel app.Selection, lines []string) outcome {
	if err := config.CheckFile(s.env.App.Paths().ConfigPath()); err != nil {
		return s.ended(s.say(lines, "error: "+err.Error()))
	}
	sel.Remember = true
	out, err := s.env.App.UninstallSelection(sel, true)
	total := "Removed %d more."
	if len(lines) == 0 {
		total = "Removed %d kept change(s)."
	}
	if err != nil {
		lines = s.say(lines, "error: "+err.Error())
	}
	if err == nil || len(out.Results) > 0 || len(out.Notes) > 0 {
		lines = s.say(lines, fmt.Sprintf(total, len(out.Results)-len(out.Kept())))
		lines = s.say(lines, s.notes(out)...)
	}
	if err != nil {
		lines = s.say(lines, s.unfinished(sel))
	}
	return s.ended(lines)
}

// ended shows the result view; its lines are already reported.
func (s *session) ended(lines []string) outcome {
	return done(tuiapp.TextFlow{Title: s.title, Lines: lines})
}
