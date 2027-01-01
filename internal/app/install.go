package app

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/gitroot"
	"github.com/elvisgastelum/agent-config/internal/items/design"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// UsageError is a request the caller got wrong: an unknown item, a flag that does not apply,
// a malformed value. The CLI ends with its usage exit code; the TUI shows the message.
type UsageError struct{ Msg string }

func (e *UsageError) Error() string { return e.Msg }

func usageErrorf(format string, args ...any) error {
	return &UsageError{Msg: fmt.Sprintf(format, args...)}
}

// LadderFlags are the flags that configure the model ladder, so they only apply to
// `install model-ladder` or a bare install.
var LadderFlags = []string{"component", "model", "effort", "min-lines"}

// RemovedReviewFlag set the models of other review agents; it is still parsed, to be refused.
const RemovedReviewFlag = "review"

// SettingFlags set an item's settings, so they only apply to install.
func SettingFlags() []string { return append([]string{"url", "tracking"}, design.Flags()...) }

// CatalogOnlyFlags are the flags that need an item.
func CatalogOnlyFlags() []string { return append([]string{"project"}, SettingFlags()...) }

// CheckCatalogFlags refuses the item flags without an item, the setting flags on uninstall and
// the ladder flags on any other item. given is the flag names passed, in the order the caller
// reports them; the first offending one is named.
func CheckCatalogFlags(given []string, itemID string, uninstall bool) error {
	if slices.Contains(given, RemovedReviewFlag) {
		return usageErrorf("--%s was removed: agi no longer sets the models of other review agents", RemovedReviewFlag)
	}
	if g, ok := firstIn(given, CatalogOnlyFlags()); ok {
		setting := slices.Contains(SettingFlags(), g)
		if itemID == "" || (setting && uninstall) {
			where := "install or uninstall"
			if setting {
				where = "install (or apply)"
			}
			return usageErrorf("--%s only applies to %s <item>", g, where)
		}
	}
	if g, ok := firstIn(given, LadderFlags); ok && itemID != "" && (itemID != config.LadderItem || uninstall) {
		return usageErrorf("--%s configures the model ladder; run `agent-config install %s`", g, config.LadderItem)
	}
	return nil
}

func firstIn(given, set []string) (string, bool) {
	for _, g := range given {
		if slices.Contains(set, g) {
			return g, true
		}
	}
	return "", false
}

// LadderOptions are the model ladder changes to apply, as the raw flag values so that every
// refusal reads like the TypeScript CLI's. Empty fields change nothing.
type LadderOptions struct {
	// Components replaces the installed ladder parts when not empty.
	Components []string
	// Models are "<runtime>:<tier>=<id>" assignments.
	Models []string
	// Efforts are "<runtime>:<tier>=low|medium|high" assignments.
	Efforts []string
	// MinLines is the read guard threshold, a positive whole number; nil leaves it alone.
	MinLines *string
}

// IsZero reports whether o changes nothing.
func (o LadderOptions) IsZero() bool {
	return len(o.Components) == 0 && len(o.Models) == 0 && len(o.Efforts) == 0 &&
		o.MinLines == nil
}

// ApplyLadder applies the ladder options (parts, models, read guard) to cfg,
// checking them in that order. On a refusal cfg may hold the changes made before it.
func ApplyLadder(cfg *config.Config, o LadderOptions) error {
	if len(o.Components) > 0 {
		for _, c := range o.Components {
			if !slices.Contains(config.Components, c) {
				return usageErrorf("unknown component %q", c)
			}
		}
		cfg.Components = slices.Clone(o.Components)
	}
	for _, raw := range o.Models {
		left, tier, value, err := parseAssign(raw, "--model")
		if err != nil {
			return err
		}
		if !tiers.IsRuntime(left) || !tiers.IsTier(tier) {
			return usageErrorf("--model expects <runtime>:<tier>=<id>, got %q", raw)
		}
		SetTier(cfg, tiers.Runtime(left), tiers.Tier(tier), func(m *tiers.TierModel) { m.Model = strings.TrimSpace(value) })
	}
	for _, raw := range o.Efforts {
		left, tier, value, err := parseAssign(raw, "--effort")
		if err != nil {
			return err
		}
		if !tiers.IsRuntime(left) || !tiers.IsTier(tier) || !slices.Contains(tiers.Efforts, tiers.Effort(value)) {
			return usageErrorf("--effort expects <runtime>:<tier>=low|medium|high, got %q", raw)
		}
		SetTier(cfg, tiers.Runtime(left), tiers.Tier(tier), func(m *tiers.TierModel) { m.Effort = tiers.Effort(value) })
	}
	if o.MinLines != nil {
		n, ok := PositiveInt(*o.MinLines)
		if !ok {
			return usageErrorf("--min-lines expects a positive whole number")
		}
		cfg.MinLines = n
	}
	return nil
}

// SetTier edits one runtime's tier in cfg, creating the maps it needs.
func SetTier(cfg *config.Config, rt tiers.Runtime, tier tiers.Tier, set func(*tiers.TierModel)) {
	if cfg.Tiers == nil {
		cfg.Tiers = map[tiers.Runtime]tiers.TierMap{}
	}
	if cfg.Tiers[rt] == nil {
		cfg.Tiers[rt] = tiers.TierMap{}
	}
	m := cfg.Tiers[rt][tier]
	set(&m)
	cfg.Tiers[rt][tier] = m
}

// ResetLadder puts the ladder settings of cfg back to their defaults and keeps the catalog.
//
// The ladder settings are the top-level config fields only the model-ladder item reads:
// components, tiers (models and efforts per runtime) and minLines. They become what config.Default holds. cfg.Catalog is kept as is, including a model-ladder entry with its
// runtimes, and so is the manifest: ResetLadder neither uninstalls nor forgets anything.
// Applying the configuration afterwards rewrites the installed ladder files from the defaults.
func ResetLadder(cfg *config.Config) {
	d := config.Default()
	cfg.Components = d.Components
	cfg.Tiers = d.Tiers
	cfg.MinLines = d.MinLines
}

var assignRe = regexp.MustCompile(`^([a-z-]+)(?::([a-z]+))?=(.*)$`)

// parseAssign splits <name>[:<tier>]=<value>.
func parseAssign(raw, flag string) (left, tier, value string, err error) {
	m := assignRe.FindStringSubmatch(raw)
	if m == nil {
		return "", "", "", usageErrorf("%s expects <name>[:<tier>]=<value>, got %q", flag, raw)
	}
	return m[1], m[2], m[3], nil
}

var numberRe = regexp.MustCompile(`^[+-]?(\d+\.?\d*|\.\d+)([eE][+-]?\d+)?$`)

// radixRe is a JavaScript 0x, 0o or 0b integer literal, which Number() reads without a sign.
var radixRe = regexp.MustCompile(`^0([xX][0-9a-fA-F]+|[oO][0-7]+|[bB][01]+)$`)

// jsSpace is what JavaScript's String.prototype.trim strips.
const jsSpace = " \t\n\v\f\r\u00a0\u1680\u2000\u2001\u2002\u2003\u2004\u2005\u2006\u2007\u2008\u2009\u200a\u2028\u2029\u202f\u205f\u3000\ufeff"

// PositiveInt reads a positive whole number like JavaScript's Number() and Number.isInteger.
func PositiveInt(raw string) (int, bool) {
	s := strings.Trim(raw, jsSpace)
	var f float64
	if radixRe.MatchString(s) {
		base := map[byte]int{'x': 16, 'o': 8, 'b': 2}[s[1]|0x20]
		u, err := strconv.ParseUint(s[2:], base, 64)
		if err != nil {
			return 0, false
		}
		f = float64(u)
	} else {
		if !numberRe.MatchString(s) {
			return 0, false
		}
		var err error
		f, err = strconv.ParseFloat(s, 64)
		if err != nil {
			return 0, false
		}
	}
	if f != math.Trunc(f) || f <= 0 || f > 1<<53 {
		return 0, false
	}
	return int(f), true
}

// CatalogTarget is the item and scope a command names; project is the --project value, nil for
// user scope. Uninstall also accepts a project directory that is gone, when agent-config still
// knows an entry or installed files for it. It accepts an item this version does not have on the
// same terms (the returned item then has only its ID), and names the scopes that have it when
// the given one does not.
func (a *App) CatalogTarget(id string, project *string, forUninstall bool) (catalog.Item, string, error) {
	if forUninstall && catalog.ModeFlags(id) != nil {
		return a.modeTarget(id, project)
	}
	// An old id of a renamed item names the item under its new id.
	if to, ok := catalog.Renamed(id); ok {
		id = to
	}
	item, ok := catalog.Lookup(id)
	if !ok {
		// An id the config renames on load is not an unknown item, though old records name it.
		_, renamed := catalog.ConfigOptions().Renames[id]
		if forUninstall && !renamed {
			if scope, known, err := a.unknownTarget(id, project); known || err != nil {
				return catalog.Item{ID: id}, scope, err
			}
		}
		var ids []string
		for _, i := range catalog.Items() {
			ids = append(ids, i.ID)
		}
		return item, "", usageErrorf("unknown catalog item %q; available: %s", id, strings.Join(ids, ", "))
	}
	if m := item.EffectiveMaturity(); !forUninstall && !catalog.Visible(m, catalog.Channel()) {
		return item, "", usageErrorf("item %q is %s, but this agent-config is on the %s channel; to install it, switch channel with: agent-config self-update --channel %s", id, m, catalog.Channel(), m)
	}
	if project == nil {
		return item, "", nil
	}
	if item.UserOnly {
		return item, "", usageErrorf("%s installs at user scope only; drop --project", item.ID)
	}
	dir, err := filepath.Abs(*project)
	if err != nil {
		return item, "", err
	}
	if st, err := os.Stat(dir); err == nil && st.IsDir() {
		return item, dir, nil
	}
	known, err := a.knowsEntry(catalog.EntryKey(item.ID, dir))
	if err != nil {
		return item, "", err
	}
	if forUninstall && known {
		return item, dir, nil
	}
	return item, "", usageErrorf("--project %s is not a directory", dir)
}

// modeTarget is the uninstall target of a retired item that became a mode of another one: that item, when what it
// installed at the scope is the mode, or what the retired item left there. Otherwise the old id must not remove it.
func (a *App) modeTarget(old string, project *string) (catalog.Item, string, error) {
	to, _ := catalog.Renamed(old)
	item, scope, err := a.CatalogTarget(to, project, true)
	if err != nil {
		return item, scope, err
	}
	cfg, err := a.LoadConfig()
	if err != nil {
		return item, "", err
	}
	m, err := manifest.Load(a.Paths().StatePaths().Manifest)
	if err != nil {
		return item, "", err
	}
	key := catalog.EntryKey(to, scope)
	recorded := func(key string) bool {
		return slices.ContainsFunc(m.Records, func(r *manifest.Record) bool { return r.Item != nil && *r.Item == key })
	}
	saved := slices.ContainsFunc(cfg.Catalog, func(e config.Entry) bool { return catalog.EntryKey(e.Item, e.Project) == key })
	in, known := catalog.InMode(cfg, item, scope, old)
	switch theirs := recorded(key); {
	case saved && in, recorded(catalog.EntryKey(old, scope)) && !theirs, !saved && !theirs:
		return item, scope, nil
	case !known:
		return item, "", usageErrorf("%q is now a mode of the item %s, and agi finds no mode that it can read for %s. To remove all of %s there: %s",
			old, to, catalog.ScopeLabel(scope), to, UninstallCommand(to, scope))
	}
	return item, "", usageErrorf("%q is now a mode of the item %s, which is installed for %s in another mode. To remove all of it: %s. To choose its mode: %s",
		old, to, catalog.ScopeLabel(scope), UninstallCommand(to, scope), modeCommand(old, to, scope, "<mode>"))
}

// modeCommand is the command that installs the item to in the mode that the retired item old became, or in another one.
func modeCommand(old, to, project, other string) string {
	cmd := "agi install " + to
	for flag, value := range catalog.ModeFlags(old) {
		cmd += " --" + flag + " " + cmp.Or(other, value)
	}
	if project != "" {
		cmd += fmt.Sprintf(" --project %q", project)
	}
	return cmd
}

// unknownTarget is the uninstall scope of an item this version does not have. known is false,
// with no error, when nothing saved names the item at any scope.
func (a *App) unknownTarget(id string, project *string) (scope string, known bool, err error) {
	if project != nil {
		if scope, err = filepath.Abs(*project); err != nil {
			return "", false, err
		}
	}
	keys, err := a.knownKeys()
	if err != nil {
		return "", false, err
	}
	if slices.Contains(keys, catalog.EntryKey(id, scope)) {
		return scope, true, nil
	}
	var scopes []string
	for _, k := range keys {
		if item, p := catalog.ParseEntryKey(k); item == id {
			scopes = append(scopes, p)
		}
	}
	if len(scopes) == 0 {
		return "", false, nil
	}
	slices.Sort(scopes)
	scopes = slices.Compact(scopes)
	for i, p := range scopes {
		if p == "" {
			scopes[i] = "user scope"
		} else {
			scopes[i] = "--project " + p
		}
	}
	at := "at user scope"
	if project != nil {
		at = "for --project " + scope
	}
	return "", false, usageErrorf("%q is not installed %s; it is installed at: %s", id, at, strings.Join(scopes, ", "))
}

// knowsEntry reports whether the saved configuration or the manifest has the entry.
func (a *App) knowsEntry(key string) (bool, error) {
	keys, err := a.knownKeys()
	return slices.Contains(keys, key), err
}

// knownKeys is the entry keys the saved configuration and the manifest name, repeats included.
func (a *App) knownKeys() ([]string, error) {
	cfg, err := a.LoadConfig()
	if err != nil {
		return nil, err
	}
	var keys []string
	for _, e := range cfg.Catalog {
		keys = append(keys, catalog.EntryKey(e.Item, e.Project))
	}
	for _, u := range cfg.Unknown {
		keys = append(keys, catalog.EntryKey(u.Item, u.Project))
	}
	m, err := manifest.Load(a.Paths().StatePaths().Manifest)
	if err != nil {
		return nil, err
	}
	for _, rec := range m.Records {
		// The hook shim's records name no scope: it is not an item.
		if rec.Item != nil && strings.Contains(*rec.Item, "@") {
			keys = append(keys, *rec.Item)
			if key := catalog.CurrentKey(*rec.Item); key != *rec.Item {
				keys = append(keys, key)
			}
		}
	}
	return keys, nil
}

// InstallOptions is what an install asks for besides the item: the CLI flags as plain values.
type InstallOptions struct {
	// Project is the project directory; nil installs at user scope.
	Project *string
	// Runtimes are the runtimes to install for; empty uses the saved or detected ones.
	Runtimes []string
	// Settings are the setting values given, by setting flag name (see SettingFlags).
	Settings map[string]string
	// Ladder is applied when the item is the model ladder.
	Ladder LadderOptions
	// Prompt asks for a setting that has no value; nil refuses instead of asking.
	Prompt func(catalog.Setting) (string, error)
	// Warn shows a warning line, ending in a newline, as soon as it comes up; nil drops it.
	Warn func(string)
	// Refresh is the re-apply that self-update runs: it adds DefaultItem only beside something
	// saved at user scope.
	Refresh bool
}

func (o InstallOptions) warn(s string) {
	if o.Warn != nil {
		o.Warn(s)
	}
}

// SaveEntry resolves the entry `install <id>` names, applies the ladder options to cfg when it
// is the model ladder, and saves the entry in cfg (not on disk).
//
// The id of a retired item that became a mode of another one installs what it always did, in an entry of that item with
// MigratedFrom set. So it refuses a scope with another mode, and writes no setting into a project.
func (a *App) SaveEntry(cfg *config.Config, id string, o InstallOptions) (config.Entry, error) {
	// Before the runtimes are resolved, so that it reads the same on a machine without one.
	if slices.Contains(o.Ladder.Components, config.RetiredComponent) {
		return config.Entry{}, usageErrorf("component %q was removed: agi no longer sets the models of other review agents", config.RetiredComponent)
	}
	item, project, err := a.CatalogTarget(id, o.Project, false)
	if err != nil {
		return config.Entry{}, err
	}
	from := ""
	if flags := catalog.ModeFlags(id); flags != nil {
		from = id
		for flag, value := range flags {
			if given, ok := o.Settings[flag]; ok && given != value {
				return config.Entry{}, usageErrorf("%q is the mode %s of the item %s; for another one run `agi install %s --%s %s`", id, value, item.ID, item.ID, flag, given)
			}
		}
	}
	for _, f := range SettingFlags() {
		if _, ok := o.Settings[f]; !ok {
			continue
		}
		if !slices.ContainsFunc(item.Settings, func(s catalog.Setting) bool { return s.Flag == f }) {
			return config.Entry{}, usageErrorf("--%s does not apply to %s", f, item.ID)
		}
	}
	entry, err := a.entryFor(item, project, from, *cfg, o)
	if err != nil {
		return config.Entry{}, err
	}
	if from != "" {
		note := fmt.Sprintf("agent-config: note: %s is now a mode of the item %s", from, item.ID)
		if project == "" || gitroot.IsTop(project) { // the item by its own name wants the top folder of a checkout
			note += ": " + modeCommand(from, item.ID, project, "")
		}
		o.warn(note + "\n")
	}
	if item.ID == config.LadderItem {
		if err := ApplyLadder(cfg, o.Ladder); err != nil {
			return config.Entry{}, err
		}
	}
	// Without a choice of its mode, a migrated entry stays one: nothing is saved for its scope that the user did not ask for.
	chosen := slices.ContainsFunc(item.Settings, func(s catalog.Setting) bool {
		_, given := o.Settings[s.Flag]
		return given && s.Store != nil
	})
	if saved := a.savedEntry(*cfg, item.ID, project); saved != nil && !chosen {
		entry.MigratedFrom = saved.MigratedFrom
		if in, _ := catalog.InMode(*cfg, item, project, from); in {
			from = "" // it is in the mode already
		}
	}
	if from != "" && !chosen {
		entry.MigratedFrom = from
	}
	var own config.Settings
	for _, s := range entry.Settings {
		i := slices.IndexFunc(item.Settings, func(d catalog.Setting) bool { return d.Key == s.Key })
		if i >= 0 && item.Settings[i].Store != nil {
			if entry.MigratedFrom != "" {
				continue
			}
			item.Settings[i].Store(cfg, project, s.Value)
		} else {
			own = append(own, s)
		}
	}
	entry.Settings = own
	if item.Check != nil {
		if err := item.Check(a.Context(*cfg), entry); err != nil {
			return config.Entry{}, err
		}
	}
	saveNamed(cfg, entry)
	cfg.SettleKaneo()
	return entry, nil
}

// saveNamed saves an entry the user named: installing the guide forgets that they removed it.
func saveNamed(cfg *config.Config, entry config.Entry) {
	catalog.UpsertEntry(cfg, entry)
	if isGuide(entry.Item, entry.Project) {
		cfg.KeepGuide(entry.Runtimes)
	}
}

// savedEntry is the entry of an item that cfg has at a scope, nil for none.
func (a *App) savedEntry(cfg config.Config, item, project string) *config.Entry {
	for i, e := range cfg.Catalog {
		if e.Item == item && e.Project == project {
			return &cfg.Catalog[i]
		}
	}
	return nil
}

// entryFor is the catalog entry to install: options first, then what was saved, detected, or
// asked. from is the retired item that the user named, whose mode it then is, else "".
func (a *App) entryFor(item catalog.Item, project, from string, cfg config.Config, o InstallOptions) (config.Entry, error) {
	defaults := catalog.DefaultsFor(item, project, a.Context(cfg), a.DetectedRuntimes)
	for _, rt := range o.Runtimes {
		if !tiers.IsRuntime(rt) {
			return config.Entry{}, usageErrorf("unknown runtime %q", rt)
		}
		if item.Runtimes != nil && !item.Supports(tiers.Runtime(rt)) {
			names := make([]string, len(item.Runtimes))
			for i, x := range item.Runtimes {
				names[i] = string(x)
			}
			return config.Entry{}, usageErrorf("%s supports only %s", item.ID, strings.Join(names, ", "))
		}
	}
	runtimes := defaults.Runtimes
	if len(o.Runtimes) > 0 {
		runtimes = make([]tiers.Runtime, len(o.Runtimes))
		for i, x := range o.Runtimes {
			runtimes[i] = tiers.Runtime(x)
		}
	}
	if len(runtimes) == 0 {
		return config.Entry{}, usageErrorf("no runtime detected; pass --runtime")
	}
	var settings config.Settings
	for _, s := range item.Settings {
		known, haveKnown := defaults.Settings[s.Key]
		given, isGiven := o.Settings[s.Flag]
		if mode, ok := catalog.ModeFlags(from)[s.Flag]; ok {
			given, isGiven = mode, true
		}
		if !s.Applies(settings) {
			if isGiven {
				return config.Entry{}, usageErrorf("--%s does not apply to %s here: it needs --%s %s", s.Flag, item.ID, s.OnlyWith.Key, s.OnlyWith.Value)
			}
			if haveKnown && known.Source == "saved" {
				settings.Set(s.Key, known.Value)
			}
			continue
		}
		var value string
		switch {
		case isGiven:
			normalized, ok := s.Normalize(given)
			if !ok || normalized == "" {
				return config.Entry{}, usageErrorf("--%s expects %s", s.Flag, catalog.SettingExample(s))
			}
			value = normalized
		case haveKnown && known.Value != "":
			value = known.Value
			// A value found in the user's own config is about to be written into the repository.
			if known.Source == "discovered" && project != "" {
				o.warn(fmt.Sprintf("agent-config: using %s %s from your user config; it is written into %s. Pass --%s to choose another.\n",
					strings.ToLower(s.Message), value, project, s.Flag))
			}
		case s.Default != "":
			value = s.Default
		default:
			if o.Prompt == nil {
				return config.Entry{}, usageErrorf("%s needs --%s <%s>", cmp.Or(from, item.ID), s.Flag, s.Placeholder)
			}
			answer, err := o.Prompt(s)
			if err != nil {
				return config.Entry{}, err
			}
			value = answer
		}
		if s.Warning != nil {
			if w := s.Warning(value); w != "" {
				o.warn(fmt.Sprintf("agent-config: warning: %s\n", w))
			}
		}
		settings.Set(s.Key, value)
	}
	return config.Entry{Item: item.ID, Project: project, Runtimes: runtimes, Settings: settings}, nil
}

// PlanInstall updates cfg for an install and plans it. With an item it saves that item's entry
// in cfg and plans only it. Bare, it configures the model ladder first when o asks for ladder or
// runtime changes, then plans every saved entry; it refuses an empty catalog. A user-scope
// install also adds DefaultItem (see AddDefaultItem); a bare one that is not a Refresh adds it
// for the detected runtimes when nothing is saved at user scope. With DefaultItem set, a
// configuration file that cannot be read is refused. cfg is not saved: Apply saves it with the plan.
func (a *App) PlanInstall(cfg *config.Config, itemID string, o InstallOptions) (Plan, error) {
	// A file that cannot be read loads as the defaults: saving over it, also for a project, would
	// drop the user's catalog and the remembered removal of the default item.
	if DefaultItem != "" {
		if err := config.CheckFile(a.Paths().ConfigPath()); err != nil {
			return Plan{}, err
		}
	}
	if itemID != "" {
		entry, err := a.SaveEntry(cfg, itemID, o)
		if err != nil {
			return Plan{}, err
		}
		keys := []string{catalog.EntryKey(entry.Item, entry.Project)}
		var note string
		if entry.Project == "" {
			var key string
			if key, note = a.AddDefaultItem(cfg, false); key != "" {
				keys = append(keys, key)
			}
		}
		return a.planNoting(*cfg, keys, note)
	}
	// A bare install with ladder options still configures the ladder, and then re-applies
	// everything saved, like any bare install.
	if !o.Ladder.IsZero() || len(o.Runtimes) > 0 {
		if _, err := a.SaveEntry(cfg, config.LadderItem, o); err != nil {
			return Plan{}, err
		}
	}
	var note string
	if o.Project == nil {
		_, note = a.AddDefaultItem(cfg, !o.Refresh)
	}
	if len(cfg.Catalog) == 0 {
		// The default item would have been the first one: note says why it is not there.
		if note != "" {
			return Plan{}, errors.New(note)
		}
		return Plan{}, usageErrorf("nothing to install yet; add a catalog item, e.g. `agent-config install %s` (see `agent-config catalog`)", config.LadderItem)
	}
	return a.planNoting(*cfg, nil, note)
}

// planNoting is BuildPlan with note, when there is one, in the plan's notes.
func (a *App) planNoting(cfg config.Config, only []string, note string) (Plan, error) {
	plan, err := a.BuildPlan(cfg, only)
	if err == nil && note != "" {
		plan.Notes = append(plan.Notes, note)
	}
	return plan, err
}
