package app

import (
	"errors"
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
// recorded under one of them. removed is the paths the uninstall removed.
func (a *App) RestoreShared(cfg config.Config, removed []string) ([]ops.OpError, error) {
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
// still saved for others, they are the changed records of the forgotten ones.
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

// removedPaths is the paths of the results that did not keep their file.
func removedPaths(results []ops.UndoResult) []string {
	var out []string
	for _, r := range results {
		if r.Outcome != ops.UndoKeptModified {
			out = append(out, r.Record.Path)
		}
	}
	return out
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
	errs, restoreErr := a.RestoreShared(cfg, removedPaths(results))
	out.RestoreErrors = errs
	return out, errors.Join(err, restoreErr)
}

// UninstallSelection undoes what agent-config installed, limited to sel, then updates the saved
// configuration so install does not bring it back. An entry whose files were kept because the
// user changed them stays saved, so a later forced run can remove them.
//
// An error comes with the outcome so far: the results are what was already undone.
//
// This is the one uninstall call for the CLI and the TUI. Files kept because the user edited them
// are in UninstallOutcome.Kept; the same call with force removes them. For an unknown item
// limited to some runtimes, a file its other runtimes share cannot be put back, because only the
// catalog can render it.
func (a *App) UninstallSelection(sel Selection, force bool) (UninstallOutcome, error) {
	// Loaded first, so a configuration that cannot be read stops this before anything is removed.
	cfg, err := a.LoadConfig()
	if err != nil {
		return UninstallOutcome{}, err
	}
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
	// manifest for a forced run, and RestoreShared must not put the removed ones back.
	catalog.ForgetCatalog(&cfg, func(e config.Entry) bool {
		key := catalog.EntryKey(e.Item, e.Project)
		return (sel.Key == "" || key == sel.Key) && (e.Item == config.LadderItem || !kept[key])
	}, sel.Runtimes)
	if err := a.SaveConfig(cfg); err != nil {
		return a.stoppedPartway(cfg, sel, results, err)
	}
	out := UninstallOutcome{Results: results}
	// Only a partial uninstall can leave other runtimes needing a file it removed.
	if len(sel.Runtimes) > 0 {
		errs, err := a.RestoreShared(cfg, removedPaths(results))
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
				res, err := a.Engine.ApplyPlan(plan.Ops)
				if err != nil {
					return out, err
				}
				out.RestoreErrors = append(out.RestoreErrors, res.Errors...)
			}
		}
	}
	return out, nil
}
