package prd

import (
	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/gueypaction"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// prdOps plans the item's edits for one entry and runtime.
func prdOps(ctx catalog.Context, entry config.Entry, runtime tiers.Runtime) []manifest.Op {
	text := catalog.Compose(ctx, PRD, entry.Project, runtime, PRDMarkdown(runtime))
	return gueypaction.ActionOps(ctx.Paths, runtime, entry.Project, PRD, text, PRD)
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
