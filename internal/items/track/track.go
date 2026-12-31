// Package track is the Track progress catalog item: it saves where progress is tracked and installs what that mode
// needs. The mode is the `tracking` setting of internal/plansettings, saved there and nowhere else: `plans.tracking` of
// the user's config.json for the user scope, `tracking` of the committed .plans/settings.json for a project. So the
// entry of the item never holds it, and the Configuration screen and the item always show the same value.
//
// The kaneo mode installs what the kaneo item installed before it was retired (see internal/items/kaneo), with the block
// of that item in place of the one of this item. An installed kaneo item loads as an entry of this item with
// config.Entry.MigratedFrom set.
package track

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/gitroot"
	"github.com/elvisgastelum/agent-config/internal/hookcmd"
	"github.com/elvisgastelum/agent-config/internal/hooks/inboxhook"
	"github.com/elvisgastelum/agent-config/internal/items/kaneo"
	"github.com/elvisgastelum/agent-config/internal/items/loop"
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
	ID   = content.TrackItem
	Flag = "tracking"
)

// The commands that give a repository a plan repo, as the texts name them.
const (
	createCommand  = "agi run plan repo create <remote> --product <id>"
	connectCommand = planrepo.ConnectCommand + " <remote> --product <id>"
)

func init() {
	catalog.Register(Item())
	catalog.RegisterComposer(composer)
}

// composer adds the rules of a plan repo to the actions at the same scope, in the plan-repo mode only. With the
// mcp-server item there too, that one adds them.
var composer = catalog.Composer{
	Item:    ID,
	Targets: loop.PlanRepoTargets(),
	Section: func(ctx catalog.Context, e config.Entry, target string, runtime tiers.Runtime) (string, bool) {
		// Settings that this agi cannot read may name a plan repo, and the section says itself when it counts.
		var undecided *catalog.UndecidedError
		if t, err := tracking(ctx.Config, e); errors.As(err, &undecided) || err == nil && t != plansettings.TrackingPlanRepo {
			return "", false
		}
		if slices.ContainsFunc(ctx.Config.Catalog, func(x config.Entry) bool {
			return x.Item == mcp.ID && x.Project == e.Project && slices.Contains(x.Runtimes, runtime)
		}) {
			return "", false
		}
		return loop.PlanRepoSection(target, runtime)
	},
}

// Item is the Track progress catalog item.
func Item() catalog.Item {
	var names []string
	hints := map[string]string{}
	for _, m := range plansettings.Modes() {
		names = append(names, m.Name)
		hints[m.Name] = m.Hint
	}
	url := kaneo.URLSetting()
	url.OnlyWith = &config.Setting{Key: "tracking", Value: "kaneo"}
	return catalog.Item{
		ID:          ID,
		Title:       "Track progress",
		Description: "where the progress of plans is tracked: solo, shared in this repo, the plan repo of a team, or Kaneo; installs always-on rules, for the plan repo also the inbox hooks of Claude Code and the agi MCP server, and for Kaneo the kaneo-work-tracking skill, the kaneo MCP server and a cheap kaneo-scribe agent that saves tickets",
		WhenToUse:   "choose where progress is tracked: solo, repo, team plan repo or Kaneo",
		Settings: []catalog.Setting{{
			Key: "tracking", Flag: Flag, Message: "Track progress where?", Placeholder: "mode",
			Normalize: catalog.OneOf(names...), Choices: names, Hints: hints, Default: names[0],
			Load: load, Store: store,
		}, url},
		Discover: kaneo.Discover,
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

// tracking is what the entry installs for: the tracking of its scope, and Kaneo for a migrated kaneo entry whose project
// has none. A migrated entry beside another tracking gets a *catalog.UndecidedError with that tracking.
func tracking(cfg config.Config, e config.Entry) (plansettings.Tracking, error) {
	t, err := saved(cfg, e.Project)
	if err != nil || e.MigratedFrom == "" || t == plansettings.TrackingKaneo {
		return t, err
	}
	if t == "" {
		return plansettings.TrackingKaneo, nil
	}
	mode, _ := plansettings.ModeOf(t)
	at := ""
	if e.Project != "" {
		at = " --project " + hookcmd.ShellWord(e.Project)
	}
	if e.Project != "" && !gitroot.IsTop(e.Project) { // where no mode can be installed (see check)
		return t, &catalog.UndecidedError{Msg: fmt.Sprintf("the %s item is now the mode kaneo of %s, but the saved %s here is %s, and %s is not the top folder of a git checkout, so no mode can be chosen for it. To remove the Kaneo skill, agent, rules and MCP server: `agi uninstall %s%s`",
			e.MigratedFrom, ID, Flag, mode.Name, e.Project, ID, at)}
	}
	install := "`agi install " + ID + " --" + Flag + " "
	return t, &catalog.UndecidedError{Msg: fmt.Sprintf("the %s item is now the mode kaneo of %s, but the saved %s here is %s. Choose one: %skaneo%s` keeps Kaneo and makes it the tracker, %s%s%s` removes the Kaneo skill, agent, rules and MCP server",
		e.MigratedFrom, ID, Flag, mode.Name, install, at, install, mode.Name, at)}
}

// Undecided is what the user has to choose for the entry at a scope, "" for nothing.
func Undecided(cfg config.Config, project string) string {
	var undecided *catalog.UndecidedError
	if _, err := tracking(cfg, entryAt(cfg, project)); errors.As(err, &undecided) {
		return undecided.Msg
	}
	return ""
}

// Decide says that the user chose the tracking of a scope, so its entry goes by that alone.
func Decide(cfg *config.Config, project string) {
	cfg.Catalog = slices.Clone(cfg.Catalog)
	for i := range cfg.Catalog {
		if e := &cfg.Catalog[i]; e.Item == ID && e.Project == project {
			e.MigratedFrom = ""
		}
	}
}

// entryAt is the saved entry of the item at a scope, or one that installs nothing.
func entryAt(cfg config.Config, project string) config.Entry {
	for _, e := range cfg.Catalog {
		if e.Item == ID && e.Project == project {
			return e
		}
	}
	return config.Entry{Item: ID, Project: project}
}

func load(cfg config.Config, project string) string {
	t, err := tracking(cfg, entryAt(cfg, project))
	var undecided *catalog.UndecidedError
	if errors.As(err, &undecided) {
		err = nil // the saved one, which the user may keep or change
	}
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
	if e.Project != "" && e.MigratedFrom == "" { // the kaneo item could be in any folder, and nothing is written to .plans
		if !gitroot.IsTop(e.Project) {
			return fmt.Errorf("%s is not the top folder of a git checkout, where %s/%s belongs", e.Project, plansettings.Dir, plansettings.RepoFile)
		}
	}
	t, err := tracking(ctx.Config, e)
	if err != nil {
		return err
	}
	if t == plansettings.TrackingPlanRepo && e.Project == "" {
		return ctx.Config.InboxModeErr
	}
	return nil
}

func ops(ctx catalog.Context, e config.Entry, runtime tiers.Runtime) []manifest.Op {
	t, err := tracking(ctx.Config, e)
	mode, ok := plansettings.ModeOf(t)
	if err != nil || !ok {
		return []manifest.Op{mcp.ServerOp(ctx.Paths, runtime, e.Project)} // it may be in the plan repo mode (see check)
	}
	if e.Project != "" && t == "" {
		return nil // a project without a tracking of its own goes by the user's
	}
	var list []manifest.Op
	if t == plansettings.TrackingKaneo {
		list = kaneo.Ops(ctx, e, runtime)
	} else {
		list = append(list, manifest.Op{
			Kind: manifest.KindBlock, Runtime: runtime, Component: "catalog",
			Path:    catalog.LayoutFor(ctx.Paths, runtime, e.Project).Instructions,
			Content: InstructionsBlock(mode, e.Project != ""),
			Markers: manifest.Markers{catalog.BlockMarkers(ID, false)},
			Label:   "track progress instructions block",
		})
	}
	// Without a tracking of its own, a migrated project goes by its entry: agi writes that file only when asked to.
	if own, _ := saved(ctx.Config, e.Project); e.Project != "" && own != "" {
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

// InstructionsBlock is the always-on block of every mode but kaneo, which has its own. It names no runtime,
// so those that share a file share the block.
func InstructionsBlock(mode plansettings.Mode, project bool) string {
	return content.MustRender("track/block.md.tmpl", blockData{
		Mode: mode.Name, Server: mcpserver.Name, Create: createCommand, Connect: connectCommand, Project: project,
	})
}

// Outputs lists every text the item renders from content/track; the kaneo mode has those of content/kaneo.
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
	t, err := tracking(ctx.Config, e)
	if err != nil {
		return nil
	}
	at := ""
	if e.Project != "" {
		at = " --project " + hookcmd.ShellWord(e.Project)
	}
	var out []string
	if t == plansettings.TrackingPlanRepo {
		out = ConnectSteps(ctx.Paths, dir)
		forUser := ctx.Config.Plans.Tracking == string(t) && slices.ContainsFunc(ctx.Config.Catalog, func(x config.Entry) bool { return x.Item == ID && x.Project == "" })
		if e.Project != "" && slices.Contains(e.Runtimes, tiers.Claude) && !forUser {
			out = append(out, "the hooks that show Claude Code the updates of your team belong to your user, not to a repository. To get them: agi install "+ID+" --"+Flag+" plan-repo")
		}
	}
	if url, _ := e.Settings.Get("url"); t == plansettings.TrackingKaneo && url == "" {
		out = append(out, "name your Kaneo server, so that its MCP server is installed too: agi install "+ID+" --"+Flag+" kaneo --url <url>"+at)
	}
	return out
}
