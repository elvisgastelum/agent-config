// Package config holds the user's saved choices so re-running (or installing from a
// script) reproduces them. It ports src/config.ts: loading reads what is recognized over
// the defaults and saving writes the same bytes as JSON.stringify(config, null, 2). Catalog
// items and keys this binary does not know are set apart and saved back as they were.
package config

import (
	"cmp"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/credentials"
	"github.com/elvisgastelum/agent-config/internal/products"
	"github.com/elvisgastelum/agent-config/internal/tiers"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// DefaultMinLines is the default line count above which reads go to the ladder.
const DefaultMinLines = 350

// LadderItem is the catalog item that says which runtimes get the ladder.
const LadderItem = "model-ladder"

// DesignRootKey is the config key naming the per-machine folder FigCraft
// `figcraft:<path>#<node>` links resolve against; it is the same key as the gueyp branch's
// products `design_root`.
const DesignRootKey = "design_root"

// TrackItem is the catalog item that says where progress is tracked, KaneoItem the item that became its kaneo mode, and
// trackingKaneo the saved tracking of that mode.
const (
	TrackItem     = "track"
	KaneoItem     = "kaneo"
	trackingKaneo = "kaneo"
)

// Components lists the ladder's installable components in display order.
var Components = []string{"agents", "skill", "instructions", "read-guard"}

// Retired names: a saved one is dropped on load, never kept as unknown.
const (
	RetiredComponent = "review-models" // a ladder part
	retiredTiersKey  = "reviewTiers"   // a root key
)

// Item is a catalog item the config may name.
type Item struct {
	ID       string
	UserOnly bool
}

// Items mirrors CATALOG ids/userOnly in src/catalog.ts until a catalog package owns them,
// plus the Go-only guide.
var Items = []Item{
	{ID: "model-ladder", UserOnly: true},
	{ID: "commit"},
	{ID: "continue"},
	{ID: "brief"},
	{ID: "planning"},
	{ID: TrackItem},
	{ID: "t3-code-integration"},
	{ID: "design-source-of-truth"},
	{ID: "statusline", UserOnly: true},
	{ID: "bypass-permissions", UserOnly: true},
	{ID: "fix-claude-code-permissions", UserOnly: true},
	{ID: GuideItem, UserOnly: true},
}

// RenamedItems maps catalog items saved under their old id to the new one. Only the saved
// entry is renamed: the manifest keeps the old item's records, which a full re-apply undoes
// as retired while it installs the new ones.
//
// The kaneo item became a mode of the track item, which may be saved beside it: see Entry.MigratedFrom.
var RenamedItems = map[string]string{"kick-off": "brief", "figma-source-of-truth": "design-source-of-truth", KaneoItem: TrackItem}

// Options is the catalog knowledge Parse checks saved entries against.
type Options struct {
	Items   []Item
	Renames map[string]string
}

// DefaultOptions returns the real item list and rename table.
func DefaultOptions() Options { return Options{Items: Items, Renames: RenamedItems} }

// Setting is one catalog setting.
type Setting struct{ Key, Value string }

// Settings is an ordered list of settings; order is what gets saved.
type Settings []Setting

// Get returns the value of key.
func (s Settings) Get(key string) (string, bool) {
	for _, e := range s {
		if e.Key == key {
			return e.Value, true
		}
	}
	return "", false
}

// Set replaces the value of key in place, or appends it.
func (s *Settings) Set(key, value string) {
	for i := range *s {
		if (*s)[i].Key == key {
			(*s)[i].Value = value
			return
		}
	}
	*s = append(*s, Setting{Key: key, Value: value})
}

// Entry is a catalog item to install, at user scope or in one project.
type Entry struct {
	Item string
	// Project is the absolute project directory; empty means user scope.
	Project  string
	Runtimes []tiers.Runtime
	Settings Settings
	// Automatic marks an entry agent-config added on its own; installing the item by name
	// clears it. Go-only.
	Automatic bool
	// MigratedFrom is KaneoItem for a track entry that was the kaneo item and whose mode nobody chose since, else "".
	// It installs the kaneo mode while its scope has no tracking, and is left alone while that is another one. Parse
	// settles it at user scope; for a project it stays, because agi does not write the project's settings unasked.
	MigratedFrom string
	// extra and settingsExtra are the saved members of the entry, and of its settings, that
	// are not read.
	extra, settingsExtra extras
	// unknownRuntimes is the saved runtime names this binary does not have, kept for saving.
	unknownRuntimes []string
}

// Config is the ladder's settings; which runtimes get it is its model-ladder catalog entry.
type Config struct {
	// Version is always 1.
	Version    int
	Components []string
	Tiers      map[tiers.Runtime]tiers.TierMap
	MinLines   int
	// Catalog lists the items to install.
	Catalog []Entry
	// Unknown is the saved catalog entries naming an item this binary does not have; they are
	// not in Catalog, so nothing plans or installs them, and saving writes them back unchanged
	// after the known entries.
	Unknown []UnknownEntry
	// Plans is the global layer of the plan settings.
	Plans PlanSettings
	// KaneoInstances names the Kaneo servers plan settings can point at.
	KaneoInstances []KaneoInstance
	// PlansErr is not saved: why the saved "plans" or "kaneoInstances" members could not be
	// read; nil when fine.
	PlansErr error
	// DesignRoot is the per-machine design root; empty means unset. It is Go-only:
	// TypeScript 0.26 drops it.
	DesignRoot string
	// Channel is the wanted release channel; zero means the user chose none. Go-only.
	Channel Channel
	// ChannelErr is not saved: why the saved "channel" member could not be read; nil when fine.
	ChannelErr error
	// channelRaw is the source text of a "channel" member that could not be read; it is written
	// back while Channel is zero.
	channelRaw string
	// GuideRemoved is the runtimes the user removed the guide from; nothing may add it back for
	// these. Go-only.
	GuideRemoved []tiers.Runtime
	// unknownGuideRemoved is the saved names in that list this binary does not have, kept for
	// saving.
	unknownGuideRemoved []string
	// InboxMode is when the hooks show a session its inbox; "" means the user chose none, see
	// InboxMode.OrDefault. Go-only.
	InboxMode InboxMode
	// InboxModeErr is not saved: why the saved "inboxMode" member could not be read; nil when fine. The
	// member is written back as it was while InboxMode is "".
	InboxModeErr error
	inboxModeRaw string
	// RepoTracking is not saved: the tracking that an install is about to write into the committed settings of a
	// project, by project directory. A plan reads it before that file has it.
	RepoTracking map[string]string
	// unknownComponents is the saved component names this binary does not have, kept for saving.
	unknownComponents []string
	// retiredComponent and retiredKeys are not saved: the file names the retired component or root
	// key, which saving drops.
	retiredComponent, retiredKeys bool
	// extra is the unknown members of the saved objects, keyed by the object's path ("" is
	// the root); nil when there is nothing. Copies share it, so it never changes after Parse.
	extra map[string]extras
}

// PlanSettings is one layer of the plan settings: the global layer lives under "plans" in
// config.json, the repo and personal layers in .plans/settings.json and .plans/settings.local.json
// (internal/plansettings resolves them). Empty strings mean unset.
type PlanSettings struct {
	Tracking      string // "local" | "git" | "plan-repo" | "kaneo"
	KaneoInstance string // JSON kaneo.instance: a name from Config.KaneoInstances
	KaneoURL      string // JSON kaneo.url: http(s) URL of a Kaneo instance
	KaneoProject  string // JSON kaneo.project
	MinAgiVersion string // JSON minAgiVersion: the oldest agi that may work in the repo; .plans/settings.json only
	// PlanRepoRemote and PlanRepoProduct are JSON planRepo.remote and planRepo.product: the git
	// remote of the team's plan repo and this repo's product in it. Both or neither are set, in
	// .plans/settings.json only.
	PlanRepoRemote, PlanRepoProduct string
	// Hosts is JSON hosts: the kind of git server behind a host; .plans/settings.json only; nil
	// when the key is absent.
	Hosts map[string]string
}

// MinAgiVersionKey is the settings key of PlanSettings.MinAgiVersion.
const MinAgiVersionKey = "minAgiVersion"

// PlanRepoKey is the settings key of PlanSettings.PlanRepoRemote and PlanRepoProduct.
const PlanRepoKey = "planRepo"

// HostsKey is the settings key of PlanSettings.Hosts.
const HostsKey = "hosts"

// IsZero reports whether no setting is set.
func (p PlanSettings) IsZero() bool { return reflect.DeepEqual(p, PlanSettings{}) }

// KaneoInstance names a Kaneo server. Tokens never live in config files.
type KaneoInstance struct {
	Name, URL string
	extra     extras
}

// Default returns the config used when nothing is saved.
func Default() Config {
	c := Config{
		Version:    1,
		Components: slices.Clone(Components),
		Tiers:      map[tiers.Runtime]tiers.TierMap{},
		MinLines:   DefaultMinLines,
		Catalog:    []Entry{},
	}
	for _, r := range tiers.Runtimes {
		c.Tiers[r] = tiers.DefaultTierMap(r)
	}
	return c
}

// Load reads the saved config at path over the defaults. Unknown items and keys are not read
// but are kept for saving.
func Load(path string) (Config, error) { return LoadWith(path, DefaultOptions()) }

// LoadWith is Load with explicit catalog options. An unreadable or invalid file yields the
// defaults; a file holding JSON null is an error, as the TypeScript loader throws on it.
func LoadWith(path string, opts Options) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Default(), nil
	}
	return Parse(data, opts)
}

// CheckFile reports why the file at path would be loaded as the defaults although it exists, so
// a screen that saves can refuse to overwrite it. A file that does not exist is fine.
func CheckFile(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("%s cannot be read: %w", filepath.Base(path), err)
	}
	raw, err := decodeDocument(data)
	if err != nil {
		return fmt.Errorf("%s is not valid JSON", filepath.Base(path))
	}
	if raw.kind != kindObject {
		return fmt.Errorf("%s is not a JSON object", filepath.Base(path))
	}
	return nil
}

// Parse applies saved JSON bytes over the defaults. Unknown items go to Config.Unknown and
// unknown keys are kept for saving; invalid values of known keys are dropped.
func Parse(data []byte, opts Options) (Config, error) {
	config := Default()
	raw, err := decodeDocument(data)
	if err != nil {
		return config, nil
	}
	if raw.kind == kindNull {
		return Config{}, errors.New("config: cannot read properties of null")
	}
	if raw.kind != kindObject {
		return config, nil
	}
	config.extra = documentExtras(raw)

	if v, ok := raw.get("components"); ok && v.kind == kindArray {
		config.Components = []string{}
		for _, c := range v.arr {
			if c.isString() && slices.Contains(Components, c.str) {
				config.Components = append(config.Components, c.str)
			} else if c.isString() && c.str == RetiredComponent {
				config.retiredComponent = true
			} else if c.isString() {
				config.unknownComponents = append(config.unknownComponents, c.str)
			}
		}
	}
	_, config.retiredKeys = raw.get(retiredTiersKey)

	if savedTiers, ok := raw.get("tiers"); ok {
		for _, runtime := range tiers.Runtimes {
			byTier, ok := savedTiers.get(string(runtime))
			if !ok {
				continue
			}
			for _, tier := range tiers.Tiers {
				saved, ok := byTier.get(string(tier))
				if !ok || saved.kind != kindObject {
					continue
				}
				tm := config.Tiers[runtime][tier]
				if m, ok := saved.get("model"); ok && m.isString() {
					tm.Model = m.str
				}
				if e, ok := saved.get("effort"); ok && e.isString() && slices.Contains(tiers.Efforts, tiers.Effort(e.str)) {
					tm.Effort = tiers.Effort(e.str)
				}
				config.Tiers[runtime][tier] = tm
			}
		}
	}

	// A minLines above 2^53 or not finite keeps the default: a deliberate limit of the port.
	if v, ok := raw.get("minLines"); ok && v.kind == kindNumber && v.num > 0 {
		if n, ok := floorMinLines(v.num); ok {
			config.MinLines = n
		}
	}

	if v, ok := raw.get("catalog"); ok && v.kind == kindArray {
		old := []bool{} // old[i]: Catalog[i] was saved only under a renamed item's old id
		for _, e := range v.arr {
			if unknown, ok := parseUnknownEntry(e, opts); ok {
				config.Unknown = append(config.Unknown, unknown)
			} else if entry, ok := parseEntry(e, opts); ok {
				config.Catalog, old = addEntry(config.Catalog, old, entry, savedUnderOldName(e, opts))
			}
		}
	}

	if v, ok := raw.get(DesignRootKey); ok && v.isString() && strings.TrimSpace(v.str) != "" {
		config.DesignRoot = v.str
	}

	if v, ok := raw.get(ChannelKey); ok {
		if config.Channel, config.ChannelErr = parseChannel(v); config.ChannelErr != nil {
			config.channelRaw = v.raw
		}
	}

	if v, ok := raw.get(GuideRemovedKey); ok {
		config.GuideRemoved, config.unknownGuideRemoved = guideRemovedOf(v)
	}

	if v, ok := raw.get(InboxModeKey); ok {
		if config.InboxMode, config.InboxModeErr = parseInboxMode(v); config.InboxModeErr != nil {
			config.inboxModeRaw = v.raw
		}
	}

	// Before 0.5.0 the ladder's runtimes were saved on their own; they become its catalog entry.
	legacy := []tiers.Runtime{}
	if v, ok := raw.get("runtimes"); ok && v.kind == kindArray {
		legacy = runtimesOf(v)
	}
	if len(legacy) > 0 && !slices.ContainsFunc(config.Catalog, func(e Entry) bool { return e.Item == LadderItem }) {
		config.Catalog = slices.Insert(config.Catalog, 0, Entry{Item: LadderItem, Runtimes: legacy, Settings: Settings{}})
	}

	// Plans never fail the load: keep what is typed right and report the first problem.
	if v, ok := raw.get("plans"); ok {
		config.Plans, config.PlansErr = parsePlans(v, "plans")
	}
	if v, ok := raw.get("kaneoInstances"); ok {
		var err error
		config.KaneoInstances, err = parseInstances(v)
		if config.PlansErr == nil {
			config.PlansErr = err
		}
	}
	config.SettleKaneo()
	return config, nil
}

// DroppedRetired reports whether the file has retired names, which saving removes from it.
func (c Config) DroppedRetired() bool { return c.retiredComponent || c.retiredKeys }

// ListedRetiredComponent reports whether the file lists RetiredComponent.
func (c Config) ListedRetiredComponent() bool { return c.retiredComponent }

// SettleKaneo makes Kaneo the tracking of the user when the kaneo item was installed for them and they saved none. Another
// saved tracking stays, and so does MigratedFrom.
func (c *Config) SettleKaneo() {
	for i := range c.Catalog {
		e := &c.Catalog[i]
		if e.MigratedFrom == "" || e.Project != "" || c.PlansErr != nil {
			continue
		}
		if c.Plans.Tracking == "" {
			c.Plans.Tracking = trackingKaneo
		}
		if c.Plans.Tracking == trackingKaneo {
			e.MigratedFrom = ""
		}
	}
}

// ParsePlanSettings decodes a standalone plan settings layer file. Its errors never name the
// file: callers prefix it.
func ParsePlanSettings(data []byte) (PlanSettings, error) {
	raw, err := decodeDocument(data)
	if err != nil {
		return PlanSettings{}, fmt.Errorf("invalid JSON: %v", err)
	}
	if raw.kind != kindObject {
		return PlanSettings{}, errors.New("must be a JSON object")
	}
	return parsePlans(raw, "")
}

func joinPath(prefix, key string) string {
	if prefix == "" {
		return key
	}
	return prefix + "." + key
}

// tokenKeyErr reports the first key of an object that looks like a token.
func tokenKeyErr(v value, prefix string) error {
	for _, k := range v.keys {
		if strings.Contains(strings.ToLower(k), "token") {
			return fmt.Errorf("%s: token fields are not allowed in settings files; keep Kaneo tokens out of them", joinPath(prefix, k))
		}
	}
	return nil
}

// checkURL is the rule for every saved Kaneo URL. kaneoInstances URLs additionally go
// through credentials.CheckScheme.
func checkURL(s, path string) error {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%s: must be an http or https URL", path)
	}
	return nil
}

// parsePlans validates one plan settings object. It returns the string fields it recognized
// even when a value is invalid, together with the first error found.
func parsePlans(v value, prefix string) (PlanSettings, error) {
	var ps PlanSettings
	if v.kind != kindObject {
		if prefix == "" {
			return ps, errors.New("must be a JSON object")
		}
		return ps, fmt.Errorf("%s: must be an object", prefix)
	}
	var first error
	fail := func(err error) {
		if first == nil {
			first = err
		}
	}
	fail(tokenKeyErr(v, prefix))
	for _, k := range v.keys {
		path := joinPath(prefix, k)
		m := v.obj[k]
		switch k {
		case "tracking":
			if !m.isString() {
				fail(fmt.Errorf("%s: must be a string", path))
				continue
			}
			ps.Tracking = m.str
			switch m.str {
			case "":
				fail(fmt.Errorf("%s: must not be empty", path))
			case "local", "git", "plan-repo", "kaneo":
			default:
				fail(fmt.Errorf("%s: unknown value %q (want local, git, plan-repo or kaneo)", path, m.str))
			}
		case "kaneo":
			if m.kind != kindObject {
				fail(fmt.Errorf("%s: must be an object", path))
				continue
			}
			fail(tokenKeyErr(m, path))
			for _, kk := range m.keys {
				kpath := path + "." + kk
				kv := m.obj[kk]
				if kk != "instance" && kk != "url" && kk != "project" {
					if !strings.Contains(strings.ToLower(kk), "token") {
						fail(fmt.Errorf("%s: unknown field", kpath))
					}
					continue
				}
				if !kv.isString() {
					fail(fmt.Errorf("%s: must be a string", kpath))
					continue
				}
				switch kk {
				case "instance":
					ps.KaneoInstance = kv.str
				case "url":
					ps.KaneoURL = kv.str
				case "project":
					ps.KaneoProject = kv.str
				}
				if kv.str == "" {
					fail(fmt.Errorf("%s: must not be empty", kpath))
				} else if kk == "url" {
					if err := checkURL(kv.str, kpath); err != nil {
						fail(err)
					}
				}
			}
			if ps.KaneoInstance != "" && ps.KaneoURL != "" {
				fail(fmt.Errorf("%s: set instance or url, not both", path))
			}
		case MinAgiVersionKey:
			// The global config has no minimum: there the key is unknown, and kept when saving.
			if prefix != "" {
				fail(fmt.Errorf("%s: unknown field", path))
				continue
			}
			if !m.isString() {
				fail(fmt.Errorf("%s: must be a string", path))
				continue
			}
			if err := version.CheckMinimum(m.str); err != nil {
				fail(fmt.Errorf("%s: %w", path, err))
				continue
			}
			ps.MinAgiVersion = m.str
		case PlanRepoKey:
			// As for the minimum: the global config has no plan repo.
			if prefix != "" {
				fail(fmt.Errorf("%s: unknown field", path))
				continue
			}
			var err error
			ps.PlanRepoRemote, ps.PlanRepoProduct, err = parsePlanRepo(m, path)
			fail(err)
		case HostsKey:
			// As for the minimum: the global config has no hosts.
			if prefix != "" {
				fail(fmt.Errorf("%s: unknown field", path))
				continue
			}
			var err error
			ps.Hosts, err = parseHosts(m, path)
			fail(err)
		default:
			if !strings.Contains(strings.ToLower(k), "token") {
				fail(fmt.Errorf("%s: unknown field", path))
			}
		}
	}
	return ps, first
}

// parsePlanRepo validates the "planRepo" object at path. It returns no value when one is invalid.
func parsePlanRepo(v value, path string) (remote, product string, err error) {
	if v.kind != kindObject {
		return "", "", fmt.Errorf("%s: must be an object", path)
	}
	for _, k := range v.keys {
		if k != "remote" && k != "product" {
			return "", "", fmt.Errorf("%s: %q: unknown field", path, k)
		}
		if !v.obj[k].isString() {
			return "", "", fmt.Errorf("%s.%s: must be a string", path, k)
		}
	}
	remote, product = v.obj["remote"].str, v.obj["product"].str
	if remote == "" || product == "" {
		return "", "", fmt.Errorf("%s: needs remote and product", path)
	}
	if err := products.ValidatePlanRemote(remote); err != nil {
		return "", "", fmt.Errorf("%s.remote: %w", path, err)
	}
	if err := products.ValidateFolderID(path+".product:", product); err != nil {
		return "", "", err
	}
	return remote, product, nil
}

// parseHosts validates the "hosts" object at path. It returns nil only when it is invalid.
func parseHosts(v value, path string) (map[string]string, error) {
	if v.kind != kindObject {
		return nil, fmt.Errorf("%s: must be an object", path)
	}
	hosts := make(map[string]string, len(v.keys))
	for _, host := range v.keys {
		if err := products.ValidateHost(host); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		m := v.obj[host]
		if !m.isString() {
			return nil, fmt.Errorf("%s.%s: must be a string", path, host)
		}
		if err := products.ValidateHostKind(m.str); err != nil {
			return nil, fmt.Errorf("%s.%s: %w", path, host, err)
		}
		hosts[host] = m.str
	}
	return hosts, nil
}

// parseInstances validates "kaneoInstances", keeping every instance whose name and url are
// strings, and returns the first error found.
func parseInstances(v value) ([]KaneoInstance, error) {
	if v.kind != kindArray {
		return nil, errors.New("kaneoInstances: must be an array")
	}
	var first error
	fail := func(err error) {
		if first == nil {
			first = err
		}
	}
	var list []KaneoInstance
	seen := map[string]bool{}
	for i, item := range v.arr {
		path := fmt.Sprintf("kaneoInstances[%d]", i)
		if item.kind != kindObject {
			fail(fmt.Errorf("%s: must be an object", path))
			continue
		}
		fail(tokenKeyErr(item, path))
		var inst KaneoInstance
		typed := 0
		urlOK := false
		for _, k := range item.keys {
			kpath := path + "." + k
			m := item.obj[k]
			if k != "name" && k != "url" {
				if !strings.Contains(strings.ToLower(k), "token") {
					fail(fmt.Errorf("%s: unknown field", kpath))
				}
				continue
			}
			if !m.isString() {
				fail(fmt.Errorf("%s: must be a string", kpath))
				continue
			}
			typed++
			if k == "name" {
				inst.Name = m.str
			} else {
				inst.URL = m.str
			}
			if m.str == "" {
				fail(fmt.Errorf("%s: must not be empty", kpath))
			} else if k == "url" {
				if err := checkURL(m.str, kpath); err != nil {
					fail(err)
				} else {
					urlOK = true
				}
			} else if seen[m.str] {
				fail(fmt.Errorf("%s: duplicate name %q", kpath, m.str))
			} else {
				seen[m.str] = true
			}
		}
		if urlOK {
			if err := credentials.CheckScheme(inst.URL); err != nil {
				if inst.Name != "" {
					fail(fmt.Errorf("%s.url: Kaneo instance %q: %v", path, inst.Name, err))
				} else {
					fail(fmt.Errorf("%s.url: %v", path, err))
				}
			}
		}
		if typed == 2 {
			inst.extra = extrasOf(item, func(k string) bool { return k == "name" || k == "url" || isTokenKey(k) })
			list = append(list, inst)
		} else if first == nil {
			fail(fmt.Errorf("%s: needs name and url", path))
		}
	}
	return list, first
}

// runtimesOf keeps the array elements that are runtime names, in order.
func runtimesOf(v value) []tiers.Runtime {
	rts := []tiers.Runtime{}
	for _, r := range v.arr {
		if r.isString() && tiers.IsRuntime(r.str) {
			rts = append(rts, tiers.Runtime(r.str))
		}
	}
	return rts
}

// unknownRuntimesOf keeps the array elements that are strings but not runtime names, in order.
func unknownRuntimesOf(v value) []string {
	var names []string
	for _, r := range v.arr {
		if r.isString() && !tiers.IsRuntime(r.str) {
			names = append(names, r.str)
		}
	}
	return names
}

// savedItem is the catalog item a saved entry names, after renames; known is false when
// opts has no such item.
func savedItem(id string, opts Options) (Item, bool) {
	if renamed, ok := opts.Renames[id]; ok {
		id = renamed
	}
	idx := slices.IndexFunc(opts.Items, func(i Item) bool { return i.ID == id })
	if idx < 0 {
		return Item{}, false
	}
	return opts.Items[idx], true
}

// migratedFromKey is the member of a saved entry that holds Entry.MigratedFrom.
const migratedFromKey = "migratedFrom"

// parseEntry returns a saved catalog entry, or false when it names an unknown item or is
// malformed.
func parseEntry(raw value, opts Options) (Entry, bool) {
	itemVal, ok := raw.get("item")
	if !ok || !itemVal.isString() {
		return Entry{}, false
	}
	item, known := savedItem(itemVal.str, opts)
	if !known {
		return Entry{}, false
	}
	entry := Entry{Item: item.ID, Runtimes: []tiers.Runtime{}, Settings: Settings{}}
	if p, ok := raw.get("project"); ok {
		if !p.isString() || !filepath.IsAbs(p.str) || item.UserOnly {
			return Entry{}, false
		}
		entry.Project = p.str
	}
	if r, ok := raw.get("runtimes"); ok && r.kind == kindArray {
		entry.Runtimes = runtimesOf(r)
		entry.unknownRuntimes = unknownRuntimesOf(r)
	}
	if s, ok := raw.get("settings"); ok {
		entry.Settings = settingsOf(s)
		entry.settingsExtra = extrasOf(s, func(k string) bool { return k == "__proto__" || s.obj[k].isString() })
	}
	// Only a boolean "automatic" is read; anything else is kept as saved.
	automatic, ok := raw.get("automatic")
	isBool := ok && automatic.kind == kindBool
	entry.Automatic = isBool && automatic.raw == "true"
	from, _ := raw.get(migratedFromKey)
	if item.ID == TrackItem && (itemVal.str == KaneoItem || from.isString() && from.str == KaneoItem) {
		entry.MigratedFrom = KaneoItem
	}
	entry.extra = extrasOf(raw, func(k string) bool {
		return k == "item" || k == "project" || k == "runtimes" || k == "settings" || k == "automatic" && isBool || k == migratedFromKey && entry.MigratedFrom != ""
	})
	return entry, true
}

// savedUnderOldName reports whether the saved entry names its item by a renamed id.
func savedUnderOldName(raw value, opts Options) bool {
	item, _ := raw.get("item")
	_, renamed := opts.Renames[item.str]
	return renamed
}

// addEntry appends e, or merges it with the entry of its item and scope saved under the other
// name: loaded side by side, the first would win, even when it is the outdated one.
func addEntry(catalog []Entry, old []bool, e Entry, isOld bool) ([]Entry, []bool) {
	for i, have := range catalog {
		if old[i] == isOld || have.Item != e.Item || have.Project != e.Project {
			continue
		}
		current, outdated := have, e
		if old[i] {
			current, outdated = e, have
		}
		settings := slices.Clone(current.Settings)
		for _, s := range outdated.Settings {
			if _, ok := settings.Get(s.Key); !ok {
				settings = append(settings, s)
			}
		}
		runtimes := slices.Clone(current.Runtimes)
		for _, r := range outdated.Runtimes {
			if !slices.Contains(runtimes, r) {
				runtimes = append(runtimes, r)
			}
		}
		current.Settings, current.Runtimes = orderKeys(settings), runtimes
		current.Automatic = current.Automatic && outdated.Automatic
		unknown := slices.Clone(current.unknownRuntimes)
		for _, r := range outdated.unknownRuntimes {
			if !slices.Contains(unknown, r) {
				unknown = append(unknown, r)
			}
		}
		current.unknownRuntimes = unknown
		current.MigratedFrom = cmp.Or(current.MigratedFrom, outdated.MigratedFrom)
		current.extra = current.extra.with(outdated.extra)
		current.settingsExtra = current.settingsExtra.with(outdated.settingsExtra)
		catalog[i], old[i] = current, false
		return catalog, old
	}
	return append(catalog, e), append(old, isOld)
}

// settingsOf mirrors Object.entries(settings ?? {}) filtered to string values.
func settingsOf(v value) Settings {
	var entries Settings
	switch v.kind {
	case kindObject:
		for _, k := range v.keys {
			// TS assigns settings[k] on a plain {}, so a "__proto__" key sets the prototype and is dropped.
			if k == "__proto__" {
				continue
			}
			if m := v.obj[k]; m.isString() {
				entries = append(entries, Setting{Key: k, Value: m.str})
			}
		}
	case kindArray:
		for i, m := range v.arr {
			if m.isString() {
				entries = append(entries, Setting{Key: strconv.Itoa(i), Value: m.str})
			}
		}
	case kindString:
		// A string yields one entry per UTF-16 code unit. Only the BMP is ported: a string
		// holding a non-BMP rune (a surrogate pair in JS) yields no settings, a deliberate limit.
		i := 0
		for _, r := range v.str {
			if r > 0xFFFF {
				return Settings{}
			}
			entries = append(entries, Setting{Key: strconv.Itoa(i), Value: string(r)})
			i++
		}
	}
	return orderKeys(entries)
}

// orderKeys orders keys as a JS object enumerates them: array-index keys first in ascending
// numeric order, then the rest in insertion order.
func orderKeys(entries Settings) Settings {
	ordered := Settings{}
	var indexed Settings
	var rest Settings
	for _, e := range entries {
		if _, ok := arrayIndex(e.Key); ok {
			indexed = append(indexed, e)
		} else {
			rest = append(rest, e)
		}
	}
	sort.SliceStable(indexed, func(i, j int) bool {
		a, _ := arrayIndex(indexed[i].Key)
		b, _ := arrayIndex(indexed[j].Key)
		return a < b
	})
	ordered = append(ordered, indexed...)
	return append(ordered, rest...)
}

// arrayIndex reports whether key is a canonical array index: a decimal integer from 0 to
// 2^32-2 without leading zeros.
func arrayIndex(key string) (uint64, bool) {
	if key == "" || (len(key) > 1 && key[0] == '0') {
		return 0, false
	}
	for i := 0; i < len(key); i++ {
		if key[i] < '0' || key[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseUint(key, 10, 64)
	if err != nil || n > 1<<32-2 {
		return 0, false
	}
	return n, true
}

// Marshal renders the config exactly as JSON.stringify(config, null, 2) plus a newline.
func (c Config) Marshal() []byte {
	comps := []out{}
	for _, comp := range c.Components {
		comps = append(comps, outString(comp))
	}
	for _, comp := range c.unknownComponents {
		comps = append(comps, outString(comp))
	}
	tierMembers := []member{}
	for _, r := range tiers.Runtimes {
		perTier := []member{}
		for _, t := range tiers.Tiers {
			tm := c.Tiers[r][t]
			fields := []member{
				{"model", outString(tm.Model)},
				{"effort", outString(string(tm.Effort))},
			}
			fields = c.extra[joinPath("tiers", string(r)+"."+string(t))].appendTo(fields)
			perTier = append(perTier, member{string(t), outObject(fields)})
		}
		perTier = c.extra[joinPath("tiers", string(r))].appendTo(perTier)
		tierMembers = append(tierMembers, member{string(r), outObject(perTier)})
	}
	tierMembers = c.extra["tiers"].appendTo(tierMembers)
	catalog := []out{}
	for _, e := range c.Catalog {
		m := []member{{"item", outString(e.Item)}}
		if e.Project != "" {
			m = append(m, member{"project", outString(e.Project)})
		}
		rts := []out{}
		for _, r := range e.Runtimes {
			rts = append(rts, outString(string(r)))
		}
		for _, r := range e.unknownRuntimes {
			rts = append(rts, outString(r))
		}
		settings := []member{}
		for _, s := range e.Settings {
			settings = append(settings, member{s.Key, outString(s.Value)})
		}
		settings = e.settingsExtra.appendTo(settings)
		m = append(m, member{"runtimes", outArray(rts)}, member{"settings", outObject(settings)})
		if e.Automatic {
			m = append(m, member{"automatic", outRaw("true")})
		}
		if e.MigratedFrom != "" {
			m = append(m, member{migratedFromKey, outString(e.MigratedFrom)})
		}
		catalog = append(catalog, outObject(e.extra.appendTo(m)))
	}
	for _, u := range c.Unknown {
		catalog = append(catalog, outRaw(u.raw))
	}
	docMembers := []member{
		{"version", outInt(c.Version)},
		{"components", outArray(comps)},
		{"tiers", outObject(tierMembers)},
		{"minLines", outInt(c.MinLines)},
		{"catalog", outArray(catalog)},
	}
	if !c.Plans.IsZero() || c.extra["plans"] != "" || c.extra["plans.kaneo"] != "" {
		plans := []member{}
		if c.Plans.Tracking != "" {
			plans = append(plans, member{"tracking", outString(c.Plans.Tracking)})
		}
		kaneo := []member{}
		if c.Plans.KaneoInstance != "" {
			kaneo = append(kaneo, member{"instance", outString(c.Plans.KaneoInstance)})
		}
		if c.Plans.KaneoURL != "" {
			kaneo = append(kaneo, member{"url", outString(c.Plans.KaneoURL)})
		}
		if c.Plans.KaneoProject != "" {
			kaneo = append(kaneo, member{"project", outString(c.Plans.KaneoProject)})
		}
		kaneo = c.extra["plans.kaneo"].appendTo(kaneo)
		if len(kaneo) > 0 {
			plans = append(plans, member{"kaneo", outObject(kaneo)})
		}
		docMembers = append(docMembers, member{"plans", outObject(c.extra["plans"].appendTo(plans))})
	}
	if len(c.KaneoInstances) > 0 {
		insts := []out{}
		for _, in := range c.KaneoInstances {
			insts = append(insts, outObject(in.extra.appendTo([]member{{"name", outString(in.Name)}, {"url", outString(in.URL)}})))
		}
		docMembers = append(docMembers, member{"kaneoInstances", outArray(insts)})
	}
	if c.DesignRoot != "" {
		docMembers = append(docMembers, member{DesignRootKey, outString(c.DesignRoot)})
	}
	if !c.Channel.IsZero() {
		docMembers = append(docMembers, member{ChannelKey, c.Channel.out()})
	} else if c.channelRaw != "" {
		docMembers = append(docMembers, member{ChannelKey, outRaw(c.channelRaw)})
	}
	if c.HasGuideRemoval() {
		docMembers = append(docMembers, member{GuideRemovedKey, guideRemovedOut(c.GuideRemoved, c.unknownGuideRemoved)})
	}
	if c.InboxMode != "" {
		docMembers = append(docMembers, member{InboxModeKey, outString(string(c.InboxMode))})
	} else if c.inboxModeRaw != "" {
		docMembers = append(docMembers, member{InboxModeKey, outRaw(c.inboxModeRaw)})
	}
	doc := outObject(c.extra[""].appendTo(docMembers))
	var b strings.Builder
	doc.render(&b, 0)
	b.WriteByte('\n')
	return []byte(b.String())
}

// Save writes the config to path, creating its directory. It overwrites in place, as the
// TypeScript writeFileSync does, rather than replacing the file atomically.
func Save(path string, c Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		return err
	}
	return os.WriteFile(path, c.Marshal(), 0o666)
}
