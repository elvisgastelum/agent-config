package sprint

import (
	"path/filepath"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/gueypaction"
	"github.com/elvisgastelum/agent-config/internal/hookcmd"
	"github.com/elvisgastelum/agent-config/internal/items/planning"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// sprintGuardOps is Claude only: the guard that keeps a /sprint run to the sprint page and roadmap
// in company.path and the PRD frontmatter in prd_path (and their commit and push). The hook runs
// `agi run hook sprint-guard`, so no script file is installed. Other runtimes keep the text rule in
// the action.
func sprintGuardOps(p paths.Paths, project string) []manifest.Op {
	if !hookcmd.Implemented(SprintGuardName) {
		return nil
	}
	dir, scope := p.ClaudeDir(), hookcmd.ScopeUser
	if project != "" {
		dir, scope = filepath.Join(project, ".claude"), hookcmd.ScopeProject
	}
	op := hookcmd.Hook{
		Runtime: tiers.Claude, Component: "catalog", Settings: filepath.Join(dir, "settings.json"),
		Event: "PreToolUse", Matcher: planning.PlanningGuardMatcher, Name: SprintGuardName, Scope: scope,
	}.Op(p)
	op.Label = "PreToolUse hook (" + planning.PlanningGuardMatcher + ") sprint guard"
	return []manifest.Op{op}
}

// sprintOps plans the item's edits for one entry and runtime.
func sprintOps(ctx catalog.Context, entry config.Entry, runtime tiers.Runtime) []manifest.Op {
	text := catalog.Compose(ctx, Sprint, entry.Project, runtime, SprintMarkdown(runtime))
	ops := gueypaction.ActionOps(ctx.Paths, runtime, entry.Project, Sprint, text, Sprint)
	if runtime == tiers.Claude {
		ops = append(ops, sprintGuardOps(ctx.Paths, entry.Project)...)
	}
	return ops
}

// Item returns the sprint catalog item. It is not registered here: internal/items/all registers it.
func Item() catalog.Item {
	return catalog.Item{
		ID:          Sprint,
		Title:       "Run sprints with you",
		Description: "manual /sprint action that plans a sprint from the ready PRDs, reports its progress from the tracker and closes it with its velocity, then commits and pushes the PRD frontmatter and the sprint page",
		WhenToUse:   "plan, report or close a sprint from the ready PRDs",
		Discover:    func(paths.Paths) map[string]string { return map[string]string{} },
		Ops:         sprintOps,
	}
}

// Composer adds the Kaneo section to the sprint action: installing or removing kaneo at a
// scope re-renders sprint there and adds or drops that section (the same-scope rule of
// catalog.Compose). It is not registered here: internal/items/all registers it.
var Composer = catalog.Composer{
	Item:    content.KaneoItem,
	Targets: []string{Sprint},
	Section: func(_ catalog.Context, _ config.Entry, _ string, runtime tiers.Runtime) (string, bool) {
		return KaneoSection(runtime), true
	},
}
