package app

import (
	"errors"
	"fmt"
	"reflect"
	"slices"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/hookcmd"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/ops"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// RestoreShared puts back catalog files the remaining runtimes still use after some runtimes
// were uninstalled: a project's AGENTS.md block is shared by OpenCode, Codex and Pi but
// recorded under one of them. results is what the uninstall did.
func (a *App) RestoreShared(cfg config.Config, results []ops.UndoResult) ([]ops.OpError, error) {
	var removed []string
	for _, r := range undone(results) {
		removed = append(removed, r.Path)
	}
	keys := make([]string, 0, len(cfg.Catalog))
	for _, e := range cfg.Catalog {
		keys = append(keys, catalog.EntryKey(e.Item, e.Project))
	}
	plan, err := a.BuildPlan(cfg, keys)
	if err != nil {
		return nil, err
	}
	// A block stripped from a file that stays (a project's own AGENTS.md) plans as an update.
	var back []ops.Planned
	for _, p := range plan.Ops {
		if (p.Action == ops.ActionCreate || p.Action == ops.ActionUpdate) && slices.Contains(removed, p.Op.Path) {
			back = append(back, p)
		}
	}
	// Another item's value in such a file may be one the user changed.
	if back, err = a.keepEdits(back, results, func(*manifest.Record, manifest.Op) bool { return false }); err != nil {
		return nil, err
	}
	res, err := a.Engine.ApplyPlan(back)
	if err != nil {
		return nil, err
	}
	return res.Errors, nil
}

// Selection limits an uninstall to one catalog entry and/or some runtimes.
type Selection struct {
	// Key is the entry key such as "kaneo@user", catalog.EntryKey(item, project); "" means every
	// entry. It may name an item this version does not have (config.Unknown).
	Key string
	// Runtimes limits the uninstall to these runtimes; empty means all.
	Runtimes []tiers.Runtime
	// Remember says the user removed this item by name: the configuration remembers a removal of
	// the guide, so nothing adds it back.
	Remember bool
	// Everything says the selection is part of removing everything agent-config installed:
	// remembered removals are forgotten.
	Everything bool
	// Followed says more selections of the same uninstall come after this one: only the last run
	// can tell that nothing but the default item stays installed.
	Followed bool
}

// Matches reports whether the selection covers a record. Records under an old name of a renamed
// item belong to the item's current entry.
func (s Selection) Matches(r *manifest.Record) bool {
	if len(s.Runtimes) > 0 && !slices.Contains(s.Runtimes, r.Runtime) {
		return false
	}
	return s.Key == "" || (r.Item != nil && (*r.Item == s.Key || catalog.CurrentKey(*r.Item) == s.Key))
}

// KeptFiles is the selection that, with force, removes the files an uninstall of the entry kept
// because the user changed them; false when there are none. Nothing records that an uninstall
// ran, so these are the entry's records once every one left is changed. The model ladder is
// forgotten for the runtimes it was uninstalled from even when it kept files there: while it is
// still saved for others, they are the changed records of the forgotten ones. The guide is
// forgotten the same way.
func (a *App) KeptFiles(cfg config.Config, records []*manifest.Record, key string) (Selection, bool) {
	sel := Selection{Key: key}
	mine := slices.DeleteFunc(slices.Clone(records), func(r *manifest.Record) bool { return !sel.Matches(r) })
	if a.allChanged(mine) {
		return sel, true
	}
	i := slices.IndexFunc(cfg.Catalog, func(e config.Entry) bool { return catalog.EntryKey(e.Item, e.Project) == key })
	if i < 0 {
		return Selection{}, false
	}
	left := slices.DeleteFunc(mine, func(r *manifest.Record) bool { return slices.Contains(cfg.Catalog[i].Runtimes, r.Runtime) })
	if !a.allChanged(left) {
		return Selection{}, false
	}
	for _, r := range left {
		if !slices.Contains(sel.Runtimes, r.Runtime) {
			sel.Runtimes = append(sel.Runtimes, r.Runtime)
		}
	}
	return sel, true
}

// allChanged reports whether some records were changed by the user and the rest are gone.
func (a *App) allChanged(records []*manifest.Record) bool {
	changed := false
	for _, r := range records {
		state, err := a.Engine.RecordState(r)
		if err != nil || (state != ops.StateDrifted && state != ops.StateMissing) {
			return false
		}
		changed = changed || state == ops.StateDrifted
	}
	return changed
}

// UninstallOutcome is what UninstallSelection did.
type UninstallOutcome struct {
	Results []ops.UndoResult
	// RestoreErrors are shared files the remaining runtimes need that could not be put back.
	RestoreErrors []ops.OpError
	// Notes is what else the user should know: that only the default item, added automatically,
	// stays installed, and where the copy of an edited file went that writing the items of a
	// removed composer again replaced.
	Notes []string
}

// Kept is the results whose files were kept because the user changed them.
func (o UninstallOutcome) Kept() []ops.UndoResult {
	var out []ops.UndoResult
	for _, r := range o.Results {
		if r.Outcome == ops.UndoKeptModified {
			out = append(out, r)
		}
	}
	return out
}

// undone is the records of the results that did not keep their change.
func undone(results []ops.UndoResult) []*manifest.Record {
	var out []*manifest.Record
	for _, r := range results {
		if r.Outcome != ops.UndoKeptModified {
			out = append(out, r.Record)
		}
	}
	return out
}

// keepEdits leaves out of plan, made after an uninstall with results, what would only undo a change
// of the user: a file, value or hook they edited or deleted. An edited file, or a hook, is written
// again just when changed says the uninstall changes what the item writes there; the engine then
// saves a copy of the file and says where. A single value has no copy, so theirs always stays.
func (a *App) keepEdits(plan []ops.Planned, results []ops.UndoResult, changed func(*manifest.Record, manifest.Op) bool) ([]ops.Planned, error) {
	m, err := manifest.Load(a.Paths().StatePaths().Manifest)
	if err != nil {
		return nil, err
	}
	recorded := map[string]*manifest.Record{}
	for _, r := range m.Records {
		recorded[manifest.RecordKey(r)] = r
	}
	// What this uninstall undid is not gone by the user's hand, even when its record stays.
	for _, r := range undone(results) {
		delete(recorded, manifest.RecordKey(r))
	}
	var out []ops.Planned
	for _, p := range plan {
		r := recorded[manifest.OpKey(p.Op)]
		// The hook shim is agent-config's own: the hooks that stay need it.
		if r != nil && p.Op.Item != hookcmd.ShimItem && (p.Action == ops.ActionUpdate || p.Action == ops.ActionCreate) {
			state, err := a.Engine.RecordState(r)
			if err != nil {
				return nil, err
			}
			var theirs bool
			switch {
			case r.Kind == manifest.KindJSONHook: // Its state does not show an edit, but the plan does.
				theirs = !changed(r, p.Op)
			case r.Kind == manifest.KindFile && state == ops.StateDrifted:
				theirs = !changed(r, p.Op)
			default:
				theirs = state != ops.StateOK
			}
			if theirs {
				continue
			}
		}
		out = append(out, p)
	}
	return out, nil
}

// changedWithout tells, once the composer that sel names is gone, whether an op is another one than
// with it. cfg is the configuration before the uninstall.
func (a *App) changedWithout(cfg config.Config, sel Selection) func(*manifest.Record, manifest.Op) bool {
	item, _ := catalog.ParseEntryKey(sel.Key)
	if !catalog.IsComposer(item) {
		return func(*manifest.Record, manifest.Op) bool { return false }
	}
	with := map[string]manifest.Op{}
	for _, op := range catalog.Ops(a.Context(cfg), nil) {
		with[manifest.OpKey(op)] = op
	}
	var saved []tiers.Runtime
	for _, e := range cfg.Catalog {
		if catalog.EntryKey(e.Item, e.Project) == sel.Key {
			saved = append(saved, e.Runtimes...)
		}
	}
	return func(r *manifest.Record, op manifest.Op) bool {
		if !reflect.DeepEqual(with[manifest.OpKey(op)], op) {
			return true
		}
		// An earlier run forgot the composer here and then stopped: only the record still shows its lines.
		return !slices.Contains(saved, op.Runtime) && r.Kind == manifest.KindFile && (r.Sha == nil || *r.Sha != ops.Sha256(op.Content))
	}
}

// stoppedPartway is the outcome of an uninstall that failed with err after results. The records
// of what was undone are gone, so a rerun would not know which files the remaining runtimes
// share: those are put back now. cfg is not saved, so the entry is still there for the rerun.
func (a *App) stoppedPartway(cfg config.Config, sel Selection, results []ops.UndoResult, err error) (UninstallOutcome, error) {
	out := UninstallOutcome{Results: results}
	if len(sel.Runtimes) == 0 || len(results) == 0 {
		return out, err
	}
	catalog.ForgetCatalog(&cfg, func(e config.Entry) bool {
		return sel.Key == "" || catalog.EntryKey(e.Item, e.Project) == sel.Key
	}, sel.Runtimes)
	errs, restoreErr := a.RestoreShared(cfg, results)
	out.RestoreErrors = errs
	return out, errors.Join(err, restoreErr)
}

// passed is the records that sel covers and an entry that stays needs too, with the op of that entry: two items can
// install the same server or hook, and the runtimes of a project share its settings file. Files that runtimes share are
// not in it: RestoreShared writes them again. For an entry of a project that cannot be planned now (catalog.Blocked)
// agi cannot tell what its other runtimes share, so an uninstall for only some of them is an error.
func (a *App) passed(cfg config.Config, sel Selection, records []*manifest.Record) (map[*manifest.Record]manifest.Op, error) {
	out := map[*manifest.Record]manifest.Op{}
	if sel.Key == "" && len(sel.Runtimes) == 0 {
		return out, nil // nothing stays
	}
	blocked := catalog.Blocked(a.Context(cfg))
	for _, e := range cfg.Catalog {
		key := catalog.EntryKey(e.Item, e.Project)
		if blocked[key] == nil || e.Project == "" || sel.Key != "" && sel.Key != key {
			continue
		}
		left := slices.DeleteFunc(slices.Clone(e.Runtimes), func(r tiers.Runtime) bool {
			return len(sel.Runtimes) == 0 || slices.Contains(sel.Runtimes, r)
		})
		if len(left) > 0 && len(left) < len(e.Runtimes) {
			return nil, fmt.Errorf("cannot uninstall %s in %s for only some of its runtimes, since they share files: %w", e.Item, e.Project, blocked[key])
		}
	}
	catalog.ForgetCatalog(&cfg, func(e config.Entry) bool {
		return sel.Key == "" || catalog.EntryKey(e.Item, e.Project) == sel.Key
	}, sel.Runtimes)
	needed := a.needed(cfg)
	for _, r := range records {
		op, ok := needed[manifest.RecordKey(r)]
		if !ok || !sel.Matches(r) || sel.Key == "" && slices.Contains(sel.Runtimes, op.Runtime) {
			continue // the ladder is still in cfg for the runtimes that go
		}
		if r.Item != nil && catalog.CurrentKey(*r.Item) == op.Item && op.Kind != manifest.KindJSONSet {
			continue
		}
		out[r] = op
	}
	return out, nil
}

// Removals is the records that an uninstall of sel undoes, for a preview.
func (a *App) Removals(sel Selection, records []*manifest.Record) ([]*manifest.Record, error) {
	cfg, err := a.LoadConfig()
	if err != nil {
		return nil, err
	}
	stays, err := a.passed(cfg, sel, records)
	if err != nil {
		return nil, err
	}
	var out []*manifest.Record
	for _, r := range records {
		if _, ok := stays[r]; !ok && sel.Matches(r) {
			out = append(out, r)
		}
	}
	return out, nil
}

// passOn gives the passed records to the entries that stay, so the uninstall leaves them in place.
func (a *App) passOn(cfg config.Config, sel Selection) error {
	file := a.Paths().StatePaths().Manifest
	m, err := manifest.Load(file)
	if err != nil {
		return err
	}
	list, err := a.passed(cfg, sel, m.Records)
	if err != nil || len(list) == 0 {
		return err
	}
	for r, op := range list {
		r.Item, r.Runtime = &op.Item, op.Runtime
	}
	return manifest.Save(file, m)
}

// UninstallSelection undoes what agent-config installed, limited to sel, then updates the saved
// configuration so install does not bring it back. An entry whose files were kept because the
// user changed them stays saved, so a later forced run can remove them; the model ladder and the
// user's guide are forgotten all the same.
//
// An error comes with the outcome so far: the results are what was already undone.
//
// This is the one uninstall call for the CLI and the TUI. Files kept because the user edited them
// are in UninstallOutcome.Kept; the same call with force removes them. For an unknown item
// limited to some runtimes, a file its other runtimes share cannot be put back, because only the
// catalog can render it.
func (a *App) UninstallSelection(sel Selection, force bool) (UninstallOutcome, error) {
	// Checked and loaded first: a configuration that cannot be read stops this before anything is
	// removed, instead of being saved over with the defaults.
	if err := config.CheckFile(a.Paths().ConfigPath()); err != nil {
		return UninstallOutcome{}, err
	}
	cfg, err := a.LoadConfig()
	if err != nil {
		return UninstallOutcome{}, err
	}
	// The configuration as loaded: forgetting entries replaces its lists, never changes them.
	loaded := cfg
	// Read before anything is removed or passed on, while the records still name the runtimes.
	var remembered []tiers.Runtime
	if sel.Remember && !sel.Everything && isGuide(catalog.ParseEntryKey(sel.Key)) {
		if remembered, err = a.guideRuntimes(cfg, sel); err != nil {
			return UninstallOutcome{}, err
		}
	}
	if err := a.passOn(cfg, sel); err != nil {
		return UninstallOutcome{}, err
	}
	changed := a.changedWithout(cfg, sel)
	results, err := a.Engine.Uninstall(sel.Matches, force)
	if err != nil {
		return a.stoppedPartway(cfg, sel, results, err)
	}
	// The shim goes once no remaining hook needs it.
	pruned, err := hookcmd.PruneShim(a.Engine, force)
	results = append(results, pruned...)
	if err != nil {
		return a.stoppedPartway(cfg, sel, results, err)
	}
	kept := map[string]bool{}
	for _, r := range results {
		if r.Outcome == ops.UndoKeptModified && r.Record.Item != nil {
			kept[catalog.CurrentKey(*r.Record.Item)] = true
		}
	}
	// The ladder forgets its runtimes even when it kept edited files: its kept files stay in the
	// manifest for a forced run, and RestoreShared must not put the removed ones back. The user's
	// guide is forgotten the same way.
	catalog.ForgetCatalog(&cfg, func(e config.Entry) bool {
		key := catalog.EntryKey(e.Item, e.Project)
		always := e.Item == config.LadderItem || isGuide(e.Item, e.Project)
		return (sel.Key == "" || key == sel.Key) && (always || !kept[key])
	}, sel.Runtimes)
	if sel.Everything || (sel.Key == "" && len(sel.Runtimes) == 0) {
		cfg.ResetGuideRemoval()
	} else {
		cfg.RemoveGuide(remembered)
	}
	if err := a.SaveConfig(cfg); err != nil {
		return a.stoppedPartway(cfg, sel, results, err)
	}
	out := UninstallOutcome{Results: results}
	if !sel.Everything && !sel.Followed {
		if note := onlyDefaultLeft(loaded, cfg); note != "" {
			out.Notes = append(out.Notes, note)
		}
	}
	// Only a partial uninstall can leave other runtimes needing a file it removed.
	if len(sel.Runtimes) > 0 {
		errs, err := a.RestoreShared(cfg, results)
		if err != nil {
			return out, err
		}
		out.RestoreErrors = errs
	}
	// Without the T3 or Figma item (or one of its runtimes), the actions at its scope drop its lines.
	if sel.Key != "" {
		item, _ := catalog.ParseEntryKey(sel.Key)
		if catalog.IsComposer(item) {
			var composed []string
			for _, k := range catalog.WithComposed(cfg, []string{sel.Key}) {
				if k != sel.Key {
					composed = append(composed, k)
				}
			}
			if len(composed) > 0 {
				plan, err := a.BuildPlan(cfg, composed)
				if err != nil {
					return out, err
				}
				todo, err := a.keepEdits(plan.Ops, results, changed)
				if err != nil {
					return out, err
				}
				res, err := a.Engine.ApplyPlan(todo)
				out.Notes = append(out.Notes, res.Notes...)
				out.RestoreErrors = append(out.RestoreErrors, res.Errors...)
				if err != nil {
					return out, err
				}
			}
		}
	}
	return out, nil
}

// guideRuntimes is the runtimes a removal of the guide by name is remembered for: those of sel,
// else those the guide is saved or recorded for, else all of them.
func (a *App) guideRuntimes(cfg config.Config, sel Selection) ([]tiers.Runtime, error) {
	if len(sel.Runtimes) > 0 {
		return sel.Runtimes, nil
	}
	m, err := manifest.Load(a.Paths().StatePaths().Manifest)
	if err != nil {
		return nil, err
	}
	var out []tiers.Runtime
	add := func(runtimes ...tiers.Runtime) {
		for _, r := range runtimes {
			if tiers.IsRuntime(string(r)) {
				out = append(out, r)
			}
		}
	}
	entries := slices.Clone(cfg.Catalog)
	for _, u := range cfg.Unknown {
		entries = append(entries, u.Entry)
	}
	for _, e := range entries {
		if catalog.EntryKey(e.Item, e.Project) == sel.Key {
			add(e.Runtimes...)
		}
	}
	for _, r := range m.Records {
		if sel.Matches(r) {
			add(r.Runtime)
		}
	}
	if len(out) == 0 {
		return tiers.Runtimes, nil
	}
	return out, nil
}

// ForgetGuideRemoval forgets the remembered removals of the guide, for a full uninstall with
// nothing installed. It writes nothing when there are none.
func (a *App) ForgetGuideRemoval() error {
	if err := config.CheckFile(a.Paths().ConfigPath()); err != nil {
		return err
	}
	cfg, err := a.LoadConfig()
	if err != nil || !cfg.HasGuideRemoval() {
		return err
	}
	cfg.ResetGuideRemoval()
	return a.SaveConfig(cfg)
}
