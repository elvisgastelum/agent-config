package catalog

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/tiers"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// order is the 0.26 CATALOG order plus the Go-only items (GoOnly): Items lists these first, in
// this order, and any other registered item after them in registration order.
var order = []string{"model-ladder", "commit", "continue", "brief", "planning", "prd", "sprint", "track", "mcp-server", "t3-code-integration", "design-source-of-truth", "statusline", "bypass-permissions", "fix-claude-code-permissions", "guide"}

// GoOnly lists the catalog items the TypeScript CLI never had, so goldens recorded from it lack
// them: parity checks skip these ids.
var GoOnly = []string{"prd", "sprint", "track", "mcp-server", "guide"}

var (
	registered []Item
	byID       = map[string]Item{}
)

// Register adds an item to the catalog. It is meant to be called from an item package's
// init, and panics on an empty ID, a nil Ops or a duplicate ID.
func Register(item Item) {
	if item.ID == "" {
		panic("catalog: item with empty ID")
	}
	if item.Ops == nil {
		panic("catalog: item " + item.ID + " has no Ops")
	}
	if item.Maturity != "" && rank(string(item.Maturity)) < 0 {
		panic("catalog: item " + item.ID + " has unknown maturity " + string(item.Maturity))
	}
	if _, dup := byID[item.ID]; dup {
		panic("catalog: duplicate item " + item.ID)
	}
	registered = append(registered, item)
	byID[item.ID] = item
}

// currentChannel is the channel of this binary; tests override it.
var currentChannel = version.CurrentChannel

// SetChannel overrides the channel Items filters by and returns a function that restores it.
// It is a seam for tests.
func SetChannel(channel string) (restore func()) {
	old := currentChannel
	currentChannel = func() string { return channel }
	return func() { currentChannel = old }
}

// Channel is the channel Items filters by: this binary's channel, or the test override.
func Channel() string { return currentChannel() }

// Visible reports whether an item of maturity m is shown on the channel: it is when the item
// is not more experimental than the channel.
func Visible(m Maturity, channel string) bool {
	return rank(string(m)) <= rank(channel)
}

// RegisterTemporary registers the item like Register and returns a function that removes it
// again. It is for tests that need an extra item without leaking it into other tests.
func RegisterTemporary(it Item) (remove func()) {
	Register(it)
	return func() {
		delete(byID, it.ID)
		registered = slices.DeleteFunc(registered, func(x Item) bool { return x.ID == it.ID })
	}
}

// Items returns the registered items visible on this binary's channel, in catalog order. The
// slice is a copy.
func Items() []Item {
	ch := currentChannel()
	var out []Item
	for _, it := range All() {
		if Visible(it.EffectiveMaturity(), ch) {
			out = append(out, it)
		}
	}
	if out == nil {
		out = []Item{}
	}
	return out
}

// All returns every registered item in catalog order, whatever its maturity. The slice is a
// copy.
func All() []Item {
	out := make([]Item, 0, len(registered))
	for _, id := range order {
		if it, ok := byID[id]; ok {
			out = append(out, it)
		}
	}
	for _, it := range registered {
		if !slices.Contains(order, it.ID) {
			out = append(out, it)
		}
	}
	return out
}

// Lookup returns the registered item with the id.
func Lookup(id string) (Item, bool) {
	it, ok := byID[id]
	return it, ok
}

// Renamed is the id a renamed item now has, from the rename table, for an id the catalog no
// longer has. It is false when the catalog does not have the new id either.
func Renamed(id string) (string, bool) {
	if _, ok := byID[id]; ok {
		return "", false
	}
	to, ok := config.RenamedItems[id]
	if _, known := byID[to]; !ok || !known {
		return "", false
	}
	return to, true
}

// becameMode is the retired items that are now a mode of the item they are renamed to, with the setting flags that choose
// that mode. Such an item may be installed in another mode, so the old id does not simply stand for the new one.
var becameMode = map[string]map[string]string{config.KaneoItem: {"tracking": "kaneo"}}

// ModeFlags is the setting flags and values that choose the mode a retired item became, nil for any other id.
func ModeFlags(id string) map[string]string {
	if _, ok := Renamed(id); !ok {
		return nil
	}
	return maps.Clone(becameMode[id])
}

// InMode reports whether the settings of the item at a scope are those of the mode that the retired item old became.
// known is false when one of them is not saved there, or cannot be read.
func InMode(cfg config.Config, item Item, project, old string) (in, known bool) {
	flags := ModeFlags(old)
	in, known = flags != nil, true
	for _, s := range item.Settings {
		want, ok := flags[s.Flag]
		if !ok || s.Load == nil {
			continue
		}
		value := s.Load(cfg, project)
		in, known = in && value == want, known && value != ""
	}
	return in, known
}

// CurrentKey is the entry key under the item's current id, as loading the configuration does:
// records keep the id they were installed under. A key of a renamed item's old id becomes the
// new id's key at the same scope; any other key comes back unchanged.
func CurrentKey(key string) string {
	item, scope, ok := strings.Cut(key, "@")
	if to, renamed := Renamed(item); ok && renamed {
		return to + "@" + scope
	}
	return key
}

// ConfigOptions is the catalog knowledge for config.LoadWith and config.Parse, so that
// normalisation sets unknown items apart in Config.Unknown, drops the project entries of
// userOnly items, and applies the renames, all from the registry.
func ConfigOptions() config.Options {
	var items []config.Item
	for _, it := range All() {
		items = append(items, config.Item{ID: it.ID, UserOnly: it.UserOnly})
	}
	return config.Options{Items: items, Renames: config.RenamedItems}
}

// LadderRuntimes is the runtimes the model ladder is installed for; nil when it is not installed.
func LadderRuntimes(cfg config.Config) []tiers.Runtime {
	for _, e := range cfg.Catalog {
		if e.Item == config.LadderItem {
			return e.Runtimes
		}
	}
	return nil
}

// MissingProjects is the project entries whose repository directory no longer exists; they
// are skipped, not recreated.
func MissingProjects(cfg config.Config) []config.Entry {
	var out []config.Entry
	for _, e := range cfg.Catalog {
		if projectIsMissing(e) {
			out = append(out, e)
		}
	}
	return out
}

func projectIsMissing(e config.Entry) bool {
	if e.Project == "" {
		return false
	}
	_, err := os.Stat(e.Project)
	return err != nil
}

// MissingProjectWarnings is one line per skipped project entry, telling how to forget it.
func MissingProjectWarnings(cfg config.Config) []string {
	var out []string
	for _, e := range MissingProjects(cfg) {
		out = append(out, fmt.Sprintf("%s: project directory %s is gone; skipped. Run `agent-config uninstall %s --project %s` to forget it.", e.Item, e.Project, e.Item, e.Project))
	}
	return out
}

// Blocked is why saved entries cannot be planned now (see Item.Check), by entry key. The entries of MissingProjects
// are not in it.
func Blocked(ctx Context) map[string]error {
	out := map[string]error{}
	for _, e := range ctx.Config.Catalog {
		if projectIsMissing(e) {
			continue
		}
		if item, ok := Lookup(e.Item); ok && item.Check != nil {
			if err := item.Check(ctx, e); err != nil {
				out[EntryKey(e.Item, e.Project)] = err
			}
		}
	}
	return out
}

// Ops is the ops for the saved catalog entries: only those whose key is in keys when keys is
// non-nil (an empty non-nil keys plans nothing). At project scope several runtimes share
// AGENTS.md; that block is planned once, for the first runtime. The ladder is planned first.
// Ops are tagged with their entry key and returned in first-seen order.
func Ops(ctx Context, keys []string) []manifest.Op {
	return planned(ctx, keys, Blocked(ctx))
}

// Needed is what the saved entries need installed: Ops, and what the entries that cannot be planned now may need too.
// It says what to keep, not what to write.
func Needed(ctx Context) []manifest.Op { return planned(ctx, nil, nil) }

func planned(ctx Context, keys []string, blocked map[string]error) []manifest.Op {
	missing := map[string]bool{}
	for _, e := range MissingProjects(ctx.Config) {
		missing[EntryKey(e.Item, e.Project)] = true
	}
	for key := range blocked {
		missing[key] = true
	}
	var entries []config.Entry
	for _, e := range ctx.Config.Catalog {
		if e.Item == config.LadderItem {
			entries = append(entries, e)
		}
	}
	for _, e := range ctx.Config.Catalog {
		if e.Item != config.LadderItem {
			entries = append(entries, e)
		}
	}
	var out []manifest.Op
	seen := map[string]bool{}
	for _, entry := range entries {
		key := EntryKey(entry.Item, entry.Project)
		item, ok := Lookup(entry.Item)
		if !ok || (keys != nil && !slices.Contains(keys, key)) || missing[key] {
			continue
		}
		for _, runtime := range entry.Runtimes {
			for _, op := range item.Ops(ctx, entry, runtime) {
				op.Item = key
				k := manifest.OpKey(op)
				if !seen[k] {
					seen[k] = true
					out = append(out, op)
				}
			}
		}
	}
	return out
}

// SettingDefault is a setting's default and where it came from.
type SettingDefault struct {
	Value string
	// Source is "saved" or "discovered".
	Source string
}

// EntryDefaults are the defaults for installing an item at a scope.
type EntryDefaults struct {
	// Saved is the entry already saved at the scope, if any.
	Saved    *config.Entry
	Runtimes []tiers.Runtime
	Settings map[string]SettingDefault
}

// DefaultsFor is the defaults for installing an item at a scope, shared by the CLI and the
// TUI: runtimes come from the saved entry, else the ladder's runtimes, else detected();
// settings from the saved entry, else what this machine already has configured.
func DefaultsFor(item Item, project string, ctx Context, detected func() []tiers.Runtime) EntryDefaults {
	want := EntryKey(item.ID, project)
	var saved *config.Entry
	for i := range ctx.Config.Catalog {
		e := ctx.Config.Catalog[i]
		if EntryKey(e.Item, e.Project) == want {
			saved = &e
			break
		}
	}
	runtimes := []tiers.Runtime{}
	if len(item.Runtimes) == 1 {
		runtimes = append(runtimes, item.Runtimes...)
	} else {
		var base []tiers.Runtime
		if saved != nil && len(saved.Runtimes) > 0 {
			base = saved.Runtimes
		} else if ladder := LadderRuntimes(ctx.Config); len(ladder) > 0 {
			base = ladder
		} else {
			base = detected()
		}
		for _, r := range base {
			if item.Supports(r) {
				runtimes = append(runtimes, r)
			}
		}
	}
	var discovered map[string]string
	if item.Discover != nil {
		discovered = item.Discover(ctx.Paths)
	}
	settings := map[string]SettingDefault{}
	for _, s := range item.Settings {
		var own string
		if saved != nil {
			own, _ = saved.Settings.Get(s.Key)
		}
		if s.Load != nil {
			own = s.Load(ctx.Config, project)
		}
		if own != "" {
			settings[s.Key] = SettingDefault{Value: own, Source: "saved"}
		} else if discovered[s.Key] != "" {
			settings[s.Key] = SettingDefault{Value: discovered[s.Key], Source: "discovered"}
		}
	}
	return EntryDefaults{Saved: saved, Runtimes: runtimes, Settings: settings}
}

// UpsertEntry adds the entry, replacing any with the same item and scope. The replaced
// entry's unknown keys and the settings its item does not declare carry over.
func UpsertEntry(cfg *config.Config, e config.Entry) {
	key := EntryKey(e.Item, e.Project)
	out := make([]config.Entry, 0, len(cfg.Catalog)+1)
	for _, x := range cfg.Catalog {
		if EntryKey(x.Item, x.Project) != key {
			out = append(out, x)
		} else {
			e = keepUndeclaredSettings(e.KeepUnknownKeys(x), x)
		}
	}
	cfg.Catalog = append(out, e)
}

// keepUndeclaredSettings returns e with old's settings that e's item does not declare.
func keepUndeclaredSettings(e, old config.Entry) config.Entry {
	item, ok := Lookup(e.Item)
	if !ok {
		return e
	}
	// Cloned so appending does not write into the caller's slice.
	e.Settings = slices.Clone(e.Settings)
	for _, s := range old.Settings {
		declared := slices.ContainsFunc(item.Settings, func(d Setting) bool { return d.Key == s.Key })
		if _, set := e.Settings.Get(s.Key); !declared && !set {
			e.Settings = append(e.Settings, s)
		}
	}
	return e
}

// ForgetCatalog drops uninstalled runtimes from the entries match selects, and drops entries
// left with none; an entry left with only runtime names this version does not have stays, with
// those. An empty runtimes drops every matching entry. Entries of unknown items are
// forgotten the same way.
func ForgetCatalog(cfg *config.Config, match func(config.Entry) bool, runtimes []tiers.Runtime) {
	out := make([]config.Entry, 0, len(cfg.Catalog))
	for _, e := range cfg.Catalog {
		if !match(e) {
			out = append(out, e)
			continue
		}
		left := []tiers.Runtime{}
		if len(runtimes) > 0 {
			for _, r := range e.Runtimes {
				if !slices.Contains(runtimes, r) {
					left = append(left, r)
				}
			}
		}
		if len(left) > 0 || (len(runtimes) > 0 && e.HasUnknownRuntimes()) {
			e.Runtimes = left
			out = append(out, e)
		}
	}
	cfg.Catalog = out
	cfg.ForgetUnknown(match, runtimes)
}
