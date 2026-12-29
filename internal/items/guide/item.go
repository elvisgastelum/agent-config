// Package guide is the guide catalog item: the skill `agi`, whose text is the page of
// `agi guide`, and a short always-on block that points to it. The block renders from
// content/guide.
package guide

import (
	"path/filepath"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/content"
	guidetext "github.com/elvisgastelum/agent-config/internal/guide"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// ID is the catalog item's ID, and Skill the name of the skill it installs.
const (
	ID    = config.GuideItem
	Skill = "agi"
)

// SkillMarkdown returns the skill: the text of `agi guide`.
func SkillMarkdown() string { return guidetext.Text() }

// InstructionsBlock returns the always-on block that points to `agi guide`.
func InstructionsBlock() string {
	return content.MustRender("guide/block.md.tmpl", nil)
}

// Item returns the guide catalog item. It is not registered here or in internal/items/all
// yet.
func Item() catalog.Item {
	return catalog.Item{
		ID:          ID,
		Title:       "Guide to agi",
		Description: "skill `agi` that teaches agents the agi commands, items and workflows, and a short always-on block that points to `agi guide`",
		WhenToUse:   "before an agi command that no loaded skill gives",
		UserOnly:    true,
		Discover:    func(paths.Paths) map[string]string { return map[string]string{} },
		Ops: func(ctx catalog.Context, entry config.Entry, runtime tiers.Runtime) []manifest.Op {
			where := catalog.LayoutFor(ctx.Paths, runtime, entry.Project)
			return []manifest.Op{
				{
					Kind: manifest.KindFile, Runtime: runtime, Component: "catalog",
					Path:    filepath.Join(where.Skills, Skill, "SKILL.md"),
					Content: SkillMarkdown(),
					Label:   "guide skill " + Skill,
				},
				{
					Kind: manifest.KindBlock, Runtime: runtime, Component: "catalog",
					Path:    where.Instructions,
					Content: InstructionsBlock(),
					Markers: manifest.Markers{catalog.BlockMarkers(ID, false)},
					Label:   "guide instructions block",
				},
			}
		},
	}
}

// Outputs lists every text the guide item renders from content/guide. The skill text is not
// here: it comes from internal/guide.
func Outputs() []content.Output {
	return []content.Output{{Kind: content.KindBlock, Name: ID, Template: "guide/block.md.tmpl"}}
}
