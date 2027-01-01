package app

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/hookcmd"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/ops"
	"github.com/elvisgastelum/agent-config/internal/tiers"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// Plan is what applying the configuration would do.
type Plan struct {
	Ops []ops.Planned
	// Warnings are lines to show with the plan: the skipped project entries of a full plan.
	// A partial plan has none, as the TypeScript CLI prints them only before a bare install.
	Warnings []string
	// Notes is what to tell the user once the plan is applied.
	Notes []string
	// Undecided is those of the Warnings that ask the user for a choice (catalog.UndecidedError).
	Undecided []string
}

// Changes is the planned ops that create, update or remove something.
func (p Plan) Changes() []ops.Planned {
	var out []ops.Planned
	for _, o := range p.Ops {
		switch o.Action {
		case ops.ActionCreate, ops.ActionUpdate, ops.ActionRemove:
			out = append(out, o)
		}
	}
	return out
}

// BuildPlan plans every saved catalog entry, or with only just those (keys such as
// "kaneo@user"), leaving the other entries alone. Planning a composer also plans the items
// it composes into. Installed parts the configuration no longer produces plan as removals,
// except those of a saved entry whose item this version does not have, and those of a runtime
// this version does not have. What the retired ladder component installed is always a removal in a
// full plan and in one that plans the ladder, whatever the components and runtimes are. An op of
// the default item that agent-config added itself and that cannot be planned is planned as a skip
// with the reason, and told in the notes.
func (a *App) BuildPlan(cfg config.Config, only []string) (Plan, error) {
	if only != nil {
		only = catalog.WithComposed(cfg, only)
	}
	m, err := manifest.Load(a.Paths().StatePaths().Manifest)
	if err != nil {
		return Plan{}, err
	}
	records := map[string]*manifest.Record{}
	for _, r := range m.Records {
		records[manifest.RecordKey(r)] = r
	}
	opsList := catalog.Ops(a.Context(cfg), only)
	wanted := map[string]bool{}
	for _, op := range opsList {
		wanted[manifest.OpKey(op)] = true
	}
	// Entries whose project directory is gone are neither applied nor cleaned up from here.
	missingEntries := catalog.MissingProjects(cfg)
	missing := map[string]bool{}
	for _, e := range missingEntries {
		missing[catalog.EntryKey(e.Item, e.Project)] = true
	}
	// So are entries that this version cannot plan now.
	blocked := catalog.Blocked(a.Context(cfg))
	for k := range blocked {
		missing[k] = true
	}
	// What an entry that is not planned here needs too stays installed, as that entry's.
	others := sync.OnceValue(func() map[string]manifest.Op { return a.needed(cfg) })
	keys := only
	if keys == nil {
		keys = make([]string, 0, len(cfg.Catalog))
		for _, e := range cfg.Catalog {
			keys = append(keys, catalog.EntryKey(e.Item, e.Project))
		}
	}
	planned := map[string]bool{}
	for _, k := range keys {
		if !missing[k] {
			planned[k] = true
		}
	}
	// A saved entry of an item this version does not have keeps what it installed.
	unknown := map[string]bool{}
	for _, e := range cfg.Unknown {
		unknown[catalog.EntryKey(e.Item, e.Project)] = true
	}
	ladder := catalog.LadderRuntimes(cfg)
	// A full re-apply also undoes what an item this version does not have installed when no
	// saved entry names it; an item a newer agent-config installed is kept; a project whose
	// directory is gone is left alone. A renamed item is retired whatever version recorded it:
	// no version installs the old id. One that became a mode of another item is not: planning the
	// entry of that item in another mode takes its files out, and without such an entry they stay.
	retired := func(key string, ver *string) bool {
		item, project := catalog.ParseEntryKey(key)
		if catalog.ModeFlags(item) != nil {
			return false
		}
		if _, ok := catalog.Lookup(item); ok {
			return false
		}
		if _, renamed := catalog.Renamed(item); !renamed && ver != nil && version.IsNewer(*ver, a.Version()) {
			return false
		}
		if project == "" {
			return true
		}
		_, err := os.Stat(project)
		return err == nil
	}
	var out []ops.Planned
	for _, r := range m.Records {
		if r.Item == nil {
			continue
		}
		item := *r.Item
		// The hook shim is not a catalog entry: ReconcilePlan owns its whole lifecycle,
		// including a shim at an old path that a remaining hook still runs.
		if item == hookcmd.ShimItem || unknown[item] {
			continue
		}
		// A runtime this version does not have: its files belong to the version that has it.
		if r.Runtime != "" && !tiers.IsRuntime(string(r.Runtime)) {
			continue
		}
		// The records an item left under its old id belong to the renamed item's entry: planning
		// that entry, an install or uninstall of it included, retires them.
		moved := item != catalog.CurrentKey(item) && planned[catalog.CurrentKey(item)]
		// No version installs the retired component any more.
		dropped := item == manifest.LadderItem && r.Component == config.RetiredComponent
		if (!planned[item] && !moved && (only != nil || (!dropped && !retired(item, r.Version)))) || wanted[manifest.RecordKey(r)] {
			continue
		}
		if item == manifest.LadderItem && !dropped &&
			(!slices.Contains(ladder, r.Runtime) || !slices.Contains(cfg.Components, r.Component)) {
			continue
		}
		if op, ok := others()[manifest.RecordKey(r)]; ok {
			opsList = append(opsList, op)
			continue
		}
		out = append(out, ops.PlanRemoval(r))
	}
	var failed []ops.OpError
	for _, op := range opsList {
		p, err := a.Engine.PlanOp(op, records[manifest.OpKey(op)])
		if err != nil {
			if automaticDefault(cfg, op.Item) {
				failed = append(failed, ops.OpError{Op: op, Err: err.Error()})
				out = append(out, ops.Planned{Op: op, Action: ops.ActionSkip, Reason: "cannot be written: " + oneLine(err.Error())})
				continue
			}
			return Plan{}, err
		}
		out = append(out, p)
	}
	out, err = hookcmd.ReconcilePlan(a.Engine, out, m.Records)
	// On Windows the shim is a launcher .exe shipped in the release zip, never written by an
	// op, so ReconcilePlan reports ErrWindowsShim alongside the plan to keep.
	if err != nil && !errors.Is(err, hookcmd.ErrWindowsShim) {
		return Plan{}, err
	}
	warnings, undecided := a.warnings(cfg, only, blocked)
	plan := Plan{Ops: out, Warnings: warnings, Undecided: undecided}
	if note := a.defaultFailedNote(failed); note != "" {
		plan.Notes = []string{note}
	}
	return plan, nil
}

// needed is what the saved entries of cfg need installed, by record key.
func (a *App) needed(cfg config.Config) map[string]manifest.Op {
	out := map[string]manifest.Op{}
	for _, op := range catalog.Needed(a.Context(cfg)) {
		out[manifest.OpKey(op)] = op
	}
	return out
}

// warnings is the lines about entries that are left alone, for a full plan only, and those of them that ask for a choice.
func (a *App) warnings(cfg config.Config, only []string, blocked map[string]error) (all, undecided []string) {
	if only != nil {
		return nil, nil
	}
	all = catalog.MissingProjectWarnings(cfg)
	for _, e := range cfg.Catalog {
		err := blocked[catalog.EntryKey(e.Item, e.Project)]
		if err == nil {
			continue
		}
		all = append(all, fmt.Sprintf("%s (%s) was left as it is: %v", e.Item, catalog.ScopeLabel(e.Project), err))
		var choose *catalog.UndecidedError
		if errors.As(err, &choose) {
			undecided = append(undecided, all[len(all)-1])
		}
	}
	return all, undecided
}
