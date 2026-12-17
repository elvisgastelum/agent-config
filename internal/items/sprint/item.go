package sprint

import (
	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/gueypaction"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// sprintOps plans the item's edits for one entry and runtime.
func sprintOps(ctx catalog.Context, entry config.Entry, runtime tiers.Runtime) []manifest.Op {
	text := catalog.Compose(ctx, Sprint, entry.Project, runtime, SprintMarkdown(runtime))
	return gueypaction.ActionOps(ctx.Paths, runtime, entry.Project, Sprint, text, Sprint)
}

// Item returns the sprint catalog item. It is not registered here: internal/items/all registers it.
func Item() catalog.Item {
	return catalog.Item{
		ID:          Sprint,
		Title:       "Run sprints with you",
		Description: "manual /sprint action that plans a sprint from the ready PRDs, reports its progress from the tracker and closes it with its velocity, then commits and pushes the PRD frontmatter and the sprint page",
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
