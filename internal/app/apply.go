package app

import (
	"cmp"
	"errors"
	"os"
	"slices"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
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
func (a *App) Apply(cfg config.Config, plan Plan) (ApplyResult, error) {
	if len(plan.Changes()) == 0 {
		if err := a.Engine.ConfirmPlan(plan.Ops); err != nil {
			return ApplyResult{}, err
		}
		if err := a.SaveConfig(cfg); err != nil {
			return ApplyResult{}, err
		}
		return ApplyResult{Plan: plan}, nil
	}
	res, err := a.Engine.ApplyPlan(plan.Ops)
	if err != nil {
		return ApplyResult{}, err
	}
	if err := a.SaveConfig(cfg); err != nil {
		return ApplyResult{}, err
	}
	return ApplyResult{Plan: plan, Applied: true, Notes: res.Notes, Errors: res.Errors}, nil
}
