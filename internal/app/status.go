package app

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/ops"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// StatusEntry is one installed record and how it compares with what is on disk.
type StatusEntry struct {
	Record *manifest.Record
	State  ops.RecordState
}

// Status is every manifest record with its state. A record of a kind only a newer version
// supports is listed as ops.StateUnknown.
func (a *App) Status() ([]StatusEntry, error) {
	m, err := manifest.Load(a.Paths().StatePaths().Manifest)
	if err != nil {
		return nil, err
	}
	out := make([]StatusEntry, 0, len(m.Records))
	for _, r := range m.Records {
		state, err := a.Engine.RecordState(r)
		if errors.Is(err, ops.ErrUnsupportedKind) {
			state = ops.StateUnknown
		} else if err != nil {
			return nil, err
		}
		out = append(out, StatusEntry{Record: r, State: state})
	}
	return out, nil
}

// UnknownItem is an entry the saved configuration or the records name, of an item this version
// does not have.
type UnknownItem struct {
	// Key is the entry key, for Selection.
	Key, Item, Project string
	Runtimes           []tiers.Runtime
	// Files is how many records it has.
	Files int
}

// UnknownItems is every installed item this version does not have, by item then project.
func (a *App) UnknownItems() ([]UnknownItem, error) {
	cfg, err := a.LoadConfig()
	if err != nil {
		return nil, err
	}
	m, err := manifest.Load(a.Paths().StatePaths().Manifest)
	if err != nil {
		return nil, err
	}
	return UnknownItemsIn(cfg, m.Records), nil
}

// UnknownItemsIn is UnknownItems for a loaded configuration and manifest.
func UnknownItemsIn(cfg config.Config, records []*manifest.Record) []UnknownItem {
	var out []UnknownItem
	at := func(key string) *UnknownItem {
		i := slices.IndexFunc(out, func(u UnknownItem) bool { return u.Key == key })
		if i < 0 {
			item, project := catalog.ParseEntryKey(key)
			i = len(out)
			out = append(out, UnknownItem{Key: key, Item: item, Project: project})
		}
		return &out[i]
	}
	add := func(u *UnknownItem, runtimes ...tiers.Runtime) {
		for _, r := range runtimes {
			if !slices.Contains(u.Runtimes, r) {
				u.Runtimes = append(u.Runtimes, r)
			}
		}
	}
	for _, e := range cfg.Unknown {
		add(at(catalog.EntryKey(e.Item, e.Project)), e.Runtimes...)
	}
	for _, r := range records {
		key, ok := RecordKey(r)
		if !ok {
			continue
		}
		item, _ := catalog.ParseEntryKey(key)
		if _, known := catalog.Lookup(item); known {
			continue
		}
		u := at(key)
		add(u, r.Runtime)
		u.Files++
	}
	slices.SortFunc(out, func(x, y UnknownItem) int {
		return cmp.Or(cmp.Compare(x.Item, y.Item), cmp.Compare(x.Project, y.Project))
	})
	return out
}

// RecordKey is the key of the entry a record belongs to, under the item's current name; false
// for one that belongs to none, such as the hook shim's, whose item names no scope.
func RecordKey(r *manifest.Record) (string, bool) {
	if r.Item == nil || !strings.Contains(*r.Item, "@") {
		return "", false
	}
	return catalog.CurrentKey(*r.Item), true
}

// EntryLabel names an entry for people: its title and scope, or for an item this version does
// not have "<id> (user, not in this version)".
func EntryLabel(key string, tildify func(string) string) string {
	item, project := catalog.ParseEntryKey(key)
	known, ok := catalog.Lookup(item)
	title, scope := known.Title, "user"
	if project != "" {
		scope = "project " + tildify(project)
	}
	if !ok {
		title, scope = item, scope+", not in this version"
	}
	return fmt.Sprintf("%s (%s)", title, scope)
}

// UninstallCommand is the command that uninstalls the entry.
func UninstallCommand(item, project string) string {
	cmd := "agi uninstall " + item
	if project != "" {
		cmd += fmt.Sprintf(" --project %q", project)
	}
	return cmd
}
