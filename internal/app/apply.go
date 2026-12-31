package app

import (
	"cmp"
	"errors"
	"os"
	"slices"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/hookcmd"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/ops"
)

// ApplyResult is what Apply did. The created, updated, unchanged, skipped and removed counts
// are Count(ops.ActionCreate), Count(ops.ActionUpdate), Count(ops.ActionUnchanged),
// Count(ops.ActionSkip) and Count(ops.ActionRemove).
type ApplyResult struct {
	Plan Plan
	// Applied is false when the plan had nothing to change.
	Applied bool
	// Notes are things the user should know, such as where an edited file was backed up.
	Notes  []string
	Errors []ops.OpError
}

// Changes is the plan's ops that create, update or remove something.
func (r ApplyResult) Changes() []ops.Planned { return r.Plan.Changes() }

// Count is the number of plan ops with the action.
func (r ApplyResult) Count(action ops.Action) int {
	n := 0
	for _, o := range r.Plan.Ops {
		if o.Action == action {
			n++
		}
	}
	return n
}

// Warnings is the plan's warnings.
func (r ApplyResult) Warnings() []string { return r.Plan.Warnings }

// ApplySaved saves cfg and brings what the saved entry of item at a scope installed up to date with it. installed is false
// when cfg has no such entry, or one that waits for a choice of the user (catalog.UndecidedError); then it only saves cfg.
// With an error nothing was saved.
func (a *App) ApplySaved(cfg config.Config, item, project string) (res ApplyResult, installed bool, err error) {
	i := slices.IndexFunc(cfg.Catalog, func(e config.Entry) bool { return e.Item == item && e.Project == project })
	if i < 0 {
		return ApplyResult{}, false, a.SaveConfig(cfg)
	}
	if it, ok := catalog.Lookup(item); ok && it.Check != nil {
		if err := it.Check(a.Context(cfg), cfg.Catalog[i]); err != nil {
			var undecided *catalog.UndecidedError
			if errors.As(err, &undecided) {
				return ApplyResult{}, false, a.SaveConfig(cfg)
			}
			return ApplyResult{}, true, err
		}
	}
	plan, err := a.BuildPlan(cfg, []string{catalog.EntryKey(item, project)})
	if err != nil {
		return ApplyResult{}, true, err
	}
	res, err = a.Apply(cfg, plan)
	return res, true, err
}

// NextSteps is what the user still has to do after an install of the item at a scope, one line each.
func (a *App) NextSteps(cfg config.Config, item, project string) []string {
	if to, ok := catalog.Renamed(item); ok {
		item = to
	}
	it, ok := catalog.Lookup(item)
	i := slices.IndexFunc(cfg.Catalog, func(e config.Entry) bool { return e.Item == item && e.Project == project })
	if !ok || it.Next == nil || i < 0 {
		return nil
	}
	dir := cmp.Or(project, a.Cwd)
	if dir == "" {
		dir, _ = os.Getwd()
	}
	return it.Next(a.Context(cfg), cfg.Catalog[i], dir)
}

// Apply applies a confirmed plan and saves cfg. With nothing to change it only brings the
// installed records the plan confirms up to date (TypeScript leaves them) and saves cfg. A failed
// apply returns the error and does not save cfg. The dry run and the confirmation stay in the CLI.
//
// A failed op of the default item that agent-config added itself (see automaticDefault) does
// not count: it becomes a note, and it is left out of the result's errors and plan. An entry
// the user installed by name fails like any other. A hook shim that only that item needs
// counts as part of it: see applyPlan.
func (a *App) Apply(cfg config.Config, plan Plan) (ApplyResult, error) {
	return a.apply(cfg, plan, a.SaveConfig)
}

// ApplyUnsaved is Apply without saving cfg, for a configuration file that cannot be written and
// that already holds everything in cfg.
func (a *App) ApplyUnsaved(cfg config.Config, plan Plan) (ApplyResult, error) {
	return a.apply(cfg, plan, func(config.Config) error { return nil })
}

func (a *App) apply(cfg config.Config, plan Plan, save func(config.Config) error) (ApplyResult, error) {
	if len(plan.Changes()) == 0 {
		if err := a.Engine.ConfirmPlan(plan.Ops); err != nil {
			return ApplyResult{}, err
		}
		if err := save(cfg); err != nil {
			return ApplyResult{}, err
		}
		return ApplyResult{Plan: plan, Notes: slices.Clone(plan.Notes)}, nil
	}
	res, kept, optional, err := a.applyPlan(cfg, plan.Ops)
	if err != nil {
		return ApplyResult{}, err
	}
	if err := save(cfg); err != nil {
		return ApplyResult{}, err
	}
	notes := append(slices.Clone(res.Notes), plan.Notes...)
	plan.Ops = kept
	var errs []ops.OpError
	for _, e := range res.Errors {
		if automaticDefault(cfg, e.Op.Item) {
			optional = append(optional, e)
		} else {
			errs = append(errs, e)
		}
	}
	dropped := map[string]bool{}
	for _, e := range optional {
		dropped[manifest.OpKey(e.Op)] = true
	}
	if len(optional) > 0 {
		notes = append(notes, a.defaultFailedNote(optional))
		var kept []ops.Planned
		for _, o := range plan.Ops {
			if !dropped[manifest.OpKey(o.Op)] {
				kept = append(kept, o)
			}
		}
		plan.Ops = kept
	}
	return ApplyResult{Plan: plan, Applied: true, Notes: notes, Errors: errs}, nil
}

// applyPlan applies planned. A hook shim that only the automatic default needs is applied
// first: when it cannot be written, the default's hook ops are left out, so no hook points at
// a missing shim and no old one is lost. It returns the ops that stay in the plan and the
// shim's failures, which are the default's.
func (a *App) applyPlan(cfg config.Config, planned []ops.Planned) (ops.ApplyResult, []ops.Planned, []ops.OpError, error) {
	at := slices.IndexFunc(planned, func(p ops.Planned) bool {
		return p.Op.Item == hookcmd.ShimItem && p.Action != ops.ActionSkip && p.Action != ops.ActionRemove
	})
	needed := true
	if at >= 0 {
		var err error
		if needed, err = a.othersNeedShim(cfg, planned); err != nil {
			return ops.ApplyResult{}, nil, nil, err
		}
	}
	if needed {
		res, err := a.Engine.ApplyPlan(planned)
		return res, planned, nil, err
	}
	first, err := a.Engine.ApplyPlan(planned[at : at+1])
	if err != nil {
		return ops.ApplyResult{}, nil, nil, err
	}
	kept, rest := planned, slices.Delete(slices.Clone(planned), at, at+1)
	if len(first.Errors) > 0 {
		paths := a.Paths()
		leftOut := func(p ops.Planned) bool {
			// An old shim stays too: the hooks left in place may still run it.
			if p.Action == ops.ActionRemove && p.Op.Item == hookcmd.ShimItem {
				return true
			}
			if !automaticDefault(cfg, p.Op.Item) {
				return false
			}
			switch p.Action {
			case ops.ActionCreate, ops.ActionUpdate, ops.ActionUnchanged:
				return p.Op.Kind == manifest.KindJSONHook || hookcmd.NeedsShim(paths, []manifest.Op{p.Op}, nil)
			case ops.ActionRemove:
				return p.Op.Kind == manifest.KindJSONHook ||
					(p.Record != nil && hookcmd.NeedsShim(paths, nil, []*manifest.Record{p.Record}))
			}
			return false
		}
		kept = slices.DeleteFunc(slices.Clone(planned), leftOut)
		rest = slices.DeleteFunc(rest, leftOut)
	}
	res, err := a.Engine.ApplyPlan(rest)
	res.Notes = append(first.Notes, res.Notes...)
	return res, kept, first.Errors, err
}

// othersNeedShim reports whether a hook other than the automatic default's needs the shim
// once planned is applied, by the rule of hookcmd.ReconcilePlan.
func (a *App) othersNeedShim(cfg config.Config, planned []ops.Planned) (bool, error) {
	m, err := manifest.Load(a.Paths().StatePaths().Manifest)
	if err != nil {
		return false, err
	}
	removed := map[string]bool{}
	superseded := map[string]bool{}
	var others []manifest.Op
	for _, p := range planned {
		switch p.Action {
		case ops.ActionRemove:
			if p.Record != nil {
				removed[manifest.RecordKey(p.Record)] = true
			}
		case ops.ActionCreate, ops.ActionUpdate, ops.ActionUnchanged:
			if !automaticDefault(cfg, p.Op.Item) {
				superseded[manifest.OpKey(p.Op)] = true
				others = append(others, p.Op)
			}
		}
	}
	var records []*manifest.Record
	for _, r := range m.Records {
		key := manifest.RecordKey(r)
		if !removed[key] && !superseded[key] && (r.Item == nil || !automaticDefault(cfg, *r.Item)) {
			records = append(records, r)
		}
	}
	return hookcmd.NeedsShim(a.Paths(), others, records), nil
}
