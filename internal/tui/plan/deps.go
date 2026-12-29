// Package plan is the agi run plan TUI: the hub (every plan with its storage badge, state and
// progress), a plan's progress page and actions, and the import and export pickers.
package plan

import (
	"context"

	"github.com/elvisgastelum/agent-config/internal/gitroot"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// Deps is what the flows read and change. Default wires it to planstore; tests may swap any
// function.
type Deps struct {
	Ctx  context.Context
	Info gitroot.Info // Root: the checkout the JSON plans live in; MainCheckout: where engines live

	Summaries func(ctx context.Context, info gitroot.Info) ([]planstore.Summary, error)
	LoadView  func(ctx context.Context, info gitroot.Info, p planstore.Plan) (planstore.View, error)
	Import    func(ctx context.Context, root string, p planstore.Plan) (planstore.ImportReport, error)
	Export    func(ctx context.Context, p planstore.Plan, out string) (planstore.ExportReport, error)
	EditPlan  func(ctx context.Context, p planstore.Plan, e planstore.PlanEdit) error
	SetState  func(ctx context.Context, p planstore.Plan, state string) error
	SetStatus func(ctx context.Context, p planstore.Plan, ticket, status string) error
	Delete    func(ctx context.Context, root string, p planstore.Plan, typed string) (planstore.DeleteReport, error)

	// AutoImport makes the hub import every SQLite-only plan into Info.Root as a JSON plan when
	// it loads; a plan whose import fails stays listed for the import picker.
	AutoImport bool
}

// Default returns Deps backed by planstore for the checkout info.
func Default(ctx context.Context, info gitroot.Info) Deps {
	return ForStore(ctx, planstore.Store{Info: info})
}

// ForStore returns Deps backed by planstore for the plans of s, which may be in a plan repo.
func ForStore(ctx context.Context, s planstore.Store) Deps {
	return Deps{
		Ctx: ctx, Info: s.Info,
		Summaries: func(ctx context.Context, _ gitroot.Info) ([]planstore.Summary, error) { return s.Summaries(ctx) },
		LoadView:  planstore.LoadView,
		Import:    planstore.ImportPlan,
		Export:    planstore.ExportPlan,
		EditPlan:  planstore.EditPlan,
		SetState:  planstore.SetPlanState,
		SetStatus: planstore.SetTicketStatus,
		Delete:    planstore.DeletePlan,

		AutoImport: true,
	}
}
