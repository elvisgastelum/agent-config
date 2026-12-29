package app

import (
	"slices"

	"github.com/elvisgastelum/agent-config/internal/config"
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

// Apply applies a confirmed plan and saves cfg. With nothing to change it only brings the
// installed records the plan confirms up to date (TypeScript leaves them) and saves cfg. A failed
// apply returns the error and does not save cfg. The dry run and the confirmation stay in the CLI.
//
// A failed op of the default item that agent-config added itself (see automaticDefault) does
// not count: it becomes a note, and it is left out of the result's errors and plan. An entry
// the user installed by name fails like any other.
func (a *App) Apply(cfg config.Config, plan Plan) (ApplyResult, error) {
	if len(plan.Changes()) == 0 {
		if err := a.Engine.ConfirmPlan(plan.Ops); err != nil {
			return ApplyResult{}, err
		}
		if err := a.SaveConfig(cfg); err != nil {
			return ApplyResult{}, err
		}
		return ApplyResult{Plan: plan, Notes: slices.Clone(plan.Notes)}, nil
	}
	res, err := a.Engine.ApplyPlan(plan.Ops)
	if err != nil {
		return ApplyResult{}, err
	}
	if err := a.SaveConfig(cfg); err != nil {
		return ApplyResult{}, err
	}
	notes := append(slices.Clone(res.Notes), plan.Notes...)
	var errs, optional []ops.OpError
	dropped := map[string]bool{}
	for _, e := range res.Errors {
		if automaticDefault(cfg, e.Op.Item) {
			optional = append(optional, e)
			dropped[manifest.OpKey(e.Op)] = true
		} else {
			errs = append(errs, e)
		}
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
