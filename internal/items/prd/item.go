package prd

import (
	"path/filepath"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/gueypaction"
	"github.com/elvisgastelum/agent-config/internal/hookcmd"
	"github.com/elvisgastelum/agent-config/internal/items/planning"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// prdGuardOps is Claude only: the guard that keeps a /prd run to the PRD files of a product's
// prd_path (and their commit and push). The hook runs `agi hook prd-guard`, so no script file is
// installed. Other runtimes keep the text rule in the action.
func prdGuardOps(p paths.Paths, project string) []manifest.Op {
	if !hookcmd.Implemented(PRDGuardName) {
		return nil
	}
	dir, scope := p.ClaudeDir(), hookcmd.ScopeUser
	if project != "" {
		dir, scope = filepath.Join(project, ".claude"), hookcmd.ScopeProject
	}
	op := hookcmd.Hook{
		Runtime: tiers.Claude, Component: "catalog", Settings: filepath.Join(dir, "settings.json"),
		Event: "PreToolUse", Matcher: planning.PlanningGuardMatcher, Name: PRDGuardName, Scope: scope,
	}.Op(p)
	op.Label = "PreToolUse hook (" + planning.PlanningGuardMatcher + ") prd guard"
	return []manifest.Op{op}
}

// prdOps plans the item's edits for one entry and runtime.
func prdOps(ctx catalog.Context, entry config.Entry, runtime tiers.Runtime) []manifest.Op {
	text := catalog.Compose(ctx, PRD, entry.Project, runtime, PRDMarkdown(runtime))
	ops := gueypaction.ActionOps(ctx.Paths, runtime, entry.Project, PRD, text, PRD)
	if runtime == tiers.Claude {
		ops = append(ops, prdGuardOps(ctx.Paths, entry.Project)...)
	}
	return ops
}

// Item returns the prd catalog item. It is not registered here: internal/items/all registers it.
func Item() catalog.Item {
	return catalog.Item{
		ID:          PRD,
		Title:       "Write PRDs with you",
		Description: "manual /prd action that interviews you about what a partner asked for and writes the PRD file into the product's checkout, then commits and pushes it",
		Discover:    func(paths.Paths) map[string]string { return map[string]string{} },
		Ops:         prdOps,
	}
}

// Composer adds the PRD input section to the planning action: installing or removing prd at a
// scope re-renders planning there and adds or drops that section (the same-scope rule of
// catalog.Compose). It is not registered here: internal/items/all registers it.
var Composer = catalog.Composer{
	Item:    PRD,
	Targets: []string{planning.Planning},
	Section: func(_ catalog.Context, _ config.Entry, _ string, runtime tiers.Runtime) (string, bool) {
		return PlanningSection(runtime), true
	},
}
