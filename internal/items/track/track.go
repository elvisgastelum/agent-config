// Package track is the Track progress catalog item: it saves where progress is tracked and installs what that mode
// needs. The mode is the `tracking` setting of internal/plansettings, saved there and nowhere else: `plans.tracking` of
// the user's config.json for the user scope, `tracking` of the committed .plans/settings.json for a project. So the
// entry of the item never holds it, and the Configuration screen and the item always show the same value.
//
// The kaneo mode saves the setting and has the block say that Kaneo is the tracker. The skill, the scribe and the MCP
// server for it come from the kaneo item, with a block of its own under its own markers.
package track

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/gitroot"
	"github.com/elvisgastelum/agent-config/internal/hookcmd"
	"github.com/elvisgastelum/agent-config/internal/hooks/inboxhook"
	"github.com/elvisgastelum/agent-config/internal/items/mcp"
	"github.com/elvisgastelum/agent-config/internal/jsonc"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/mcpserver"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/plansettings"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// ID is the catalog item's ID, Flag the install flag of its setting.
const (
	ID   = "track"
	Flag = "tracking"
)

// The commands that give a repository a plan repo, as the texts name them.
const (
	createCommand  = "agi run plan repo create <remote> --product <id>"
	connectCommand = planrepo.ConnectCommand + " <remote> --product <id>"
)

func init() { catalog.Register(Item()) }

// Item is the Track progress catalog item.
func Item() catalog.Item {
	var names []string
	hints := map[string]string{}
	for _, m := range plansettings.Modes() {
		names = append(names, m.Name)
		hints[m.Name] = m.Hint
	}
	return catalog.Item{
		ID:          ID,
		Title:       "Track progress",
		Description: "where the progress of plans is tracked: solo, shared in this repo, the plan repo of a team, or Kaneo; installs always-on rules, and for the plan repo the inbox hooks of Claude Code and the agi MCP server",
		WhenToUse:   "choose where progress is tracked: solo, repo, team plan repo or Kaneo",
		Settings: []catalog.Setting{{
			Key: "tracking", Flag: Flag, Message: "Track progress where?", Placeholder: "mode",
			Normalize: catalog.OneOf(names...), Choices: names, Hints: hints, Default: names[0],
			Load: load, Store: store,
		}},
		Discover: func(paths.Paths) map[string]string { return map[string]string{} },
		Check:    check,
		Next:     next,
		Ops:      ops,
	}
}

// saved is the tracking of a scope as it is saved, "" for none. A project that is about to get another one has that.
func saved(cfg config.Config, project string) (plansettings.Tracking, error) {
	if project == "" {
		if cfg.PlansErr != nil {
			return "", fmt.Errorf("the saved plans setting is not valid: %w", cfg.PlansErr)
		}
		return plansettings.Tracking(cfg.Plans.Tracking), nil
	}
	t, err := plansettings.TeamTracking(project)
	if err != nil {
		return "", err // also when it gets another one: agi does not write into a file that it cannot read
	}
	if to, ok := cfg.RepoTracking[project]; ok {
		t = to
	}
	return plansettings.Tracking(t), nil
}

func load(cfg config.Config, project string) string {
	t, err := saved(cfg, project)
	if m, ok := plansettings.ModeOf(t); ok && err == nil && t != "" {
		return m.Name
	}
	return ""
}

func store(cfg *config.Config, project, name string) {
	m, _ := plansettings.ModeNamed(name)
	if project == "" {
		cfg.Plans.Tracking = string(m.Tracking)
		return
	}
	next := maps.Clone(cfg.RepoTracking)
	if next == nil {
		next = map[string]string{}
	}
	next[project] = string(m.Tracking)
	cfg.RepoTracking = next
}

// check reports why the entry cannot be planned: agi cannot read a setting, such as one that a newer version saved.
func check(ctx catalog.Context, e config.Entry) error {
	if e.Project != "" {
		if _, err := os.Lstat(filepath.Join(e.Project, ".git")); err != nil {
			return fmt.Errorf("%s is not the top folder of a git checkout, where %s/%s belongs", e.Project, plansettings.Dir, plansettings.RepoFile)
		}
	}
	t, err := saved(ctx.Config, e.Project)
	if err != nil {
		return err
	}
	if t == plansettings.TrackingPlanRepo && e.Project == "" {
		return ctx.Config.InboxModeErr
	}
	return nil
}

func ops(ctx catalog.Context, e config.Entry, runtime tiers.Runtime) []manifest.Op {
	t, err := saved(ctx.Config, e.Project)
	mode, ok := plansettings.ModeOf(t)
	if err != nil || !ok {
		return []manifest.Op{mcp.ServerOp(ctx.Paths, runtime, e.Project)} // it may be in the plan repo mode (see check)
	}
	if e.Project != "" && t == "" {
		return nil // a project without a tracking of its own goes by the user's
	}
	list := []manifest.Op{{
		Kind: manifest.KindBlock, Runtime: runtime, Component: "catalog",
		Path:    catalog.LayoutFor(ctx.Paths, runtime, e.Project).Instructions,
		Content: InstructionsBlock(mode, e.Project != ""),
		Markers: manifest.Markers{catalog.BlockMarkers(ID, false)},
		Label:   "track progress instructions block",
	}}
	if e.Project != "" {
		list = append(list, manifest.Op{
			Kind: manifest.KindJSONSet, Runtime: runtime, Component: "catalog",
			Path:    filepath.Join(e.Project, plansettings.Dir, plansettings.RepoFile),
			Pointer: []string{"tracking"}, Value: jsonc.NewString(string(t)),
			Label: "tracking setting (" + mode.Name + ")",
		})
	}
	if t != plansettings.TrackingPlanRepo {
		return list
	}
	list = append(list, mcp.ServerOp(ctx.Paths, runtime, e.Project))
	if runtime == tiers.Claude && e.Project == "" {
		list = append(list, inboxhook.Ops(ctx.Paths, ctx.Config.InboxMode, "catalog", "")...)
	}
	return list
}

type blockData struct {
	Mode, Server, Create, Connect string
	Project                       bool
}

// InstructionsBlock is the always-on block. It names no runtime, so those that share a file share the block.
func InstructionsBlock(mode plansettings.Mode, project bool) string {
	return content.MustRender("track/block.md.tmpl", blockData{
		Mode: mode.Name, Server: mcpserver.Name, Create: createCommand, Connect: connectCommand, Project: project,
	})
}

// Outputs lists every text the item renders from content/track.
func Outputs() []content.Output {
	return []content.Output{{Kind: content.KindBlock, Name: ID, Template: "track/block.md.tmpl"}}
}

// Unconnected returns the top folder of the repository of dir when it names no plan repo in its committed settings,
// and "" when it does, when agi cannot tell, or outside a repository.
func Unconnected(dir string) string {
	info, err := gitroot.Resolve(dir)
	if err != nil {
		return ""
	}
	if have, err := plansettings.CheckConnect(info, plansettings.PlanRepo{}); err != nil || have.Remote != "" {
		return ""
	}
	return info.Root
}

// ConnectSteps is what the user has to do before the repository of dir can use the plan repo of a team, one line each;
// none when it can, and outside a repository.
func ConnectSteps(p paths.Paths, dir string) []string {
	if root := Unconnected(dir); root != "" {
		return []string{
			fmt.Sprintf("%s has no plan repo yet, so its plans stay in %s. Connect it to the one of your team: %s", root, plansettings.Dir, connectCommand),
			"or make one first, once per team, in an empty git repository: " + createCommand,
		}
	}
	info, err := gitroot.Resolve(dir)
	if err != nil {
		return nil
	}
	clone, err := planrepo.Find(p.DataDir(), info.Root)
	if err != nil || clone == nil {
		return nil
	}
	var none *planrepo.NoCloneError
	if errors.As(clone.Check(), &none) {
		return []string{"make agi's clone of the plan repo on this machine: " + planrepo.ConnectCommand}
	}
	return nil
}

func next(ctx catalog.Context, e config.Entry, dir string) []string {
	t, err := saved(ctx.Config, e.Project)
	if err != nil {
		return nil
	}
	has := func(item, project string) bool {
		return slices.ContainsFunc(ctx.Config.Catalog, func(x config.Entry) bool { return x.Item == item && x.Project == project })
	}
	var out []string
	if t == plansettings.TrackingPlanRepo {
		out = ConnectSteps(ctx.Paths, dir)
		if e.Project != "" && slices.Contains(e.Runtimes, tiers.Claude) && !(has(ID, "") && ctx.Config.Plans.Tracking == string(t)) {
			out = append(out, "the hooks that show Claude Code the updates of your team belong to your user, not to a repository. To get them: agi install "+ID+" --"+Flag+" plan-repo")
		}
	}
	kaneo, at := has(content.KaneoItem, e.Project), ""
	if e.Project != "" {
		at = " --project " + hookcmd.ShellWord(e.Project)
	}
	switch {
	case t == plansettings.TrackingKaneo && !kaneo && !has(content.KaneoItem, ""):
		out = append(out, "install the skill, the agent and the MCP server for Kaneo: agi install "+content.KaneoItem+" --url <url>"+at)
	case t != plansettings.TrackingKaneo && kaneo:
		out = append(out, "the "+content.KaneoItem+" item is still installed and tells agents that Kaneo is the tracker. To remove it: agi uninstall "+content.KaneoItem+at)
	}
	return out
}
