// Package catalog is the core of the installable catalog: the item contract, where each
// runtime reads skills, agents and instructions, the agent renderer, the registry of items
// and composers, and the data behind `catalog --json`. It ports the core of src/catalog.ts;
// the items themselves register from their own packages.
package catalog

import (
	"strings"
	"unicode"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// Context is what an item's Ops and a composer's Section render from.
type Context struct {
	Config config.Config
	Paths  paths.Paths
}

// Setting is one setting of a catalog item.
type Setting struct {
	Key string
	// Flag is the CLI flag that sets it, without dashes.
	Flag        string
	Message     string
	Placeholder string
	// Normalize returns the value to store, or false when the input is not valid.
	Normalize func(raw string) (string, bool)
	// Warning is a caution about a valid value, such as a URL without TLS; nil or "" means none.
	Warning func(value string) string
	// Choices are the only values it takes: the TUI offers them as a select and the CLI
	// refuses any other. Nil means any value Normalize accepts.
	Choices []string
	// Default is the value used when neither a flag, a saved entry nor this machine gives
	// one; nothing is asked. "" means none.
	Default string
	// Hints say in a few words what each of the Choices means; the TUI shows them beside it.
	Hints map[string]string
	// OnlyWith is the setting of the same item, listed before this one, and the value it must have for this one to apply;
	// nil means it always does. One that does not apply is not asked for, and a value saved before stays.
	OnlyWith *config.Setting
	// Load and Store are for a setting that is saved elsewhere than in the entry, so that it is saved once: Load is the
	// saved value at a scope ("" for none), and Store puts a new one into cfg. Both or neither are set.
	Load  func(cfg config.Config, project string) string
	Store func(cfg *config.Config, project, value string)
}

// Applies reports whether the setting counts beside the settings chosen before it.
func (s Setting) Applies(chosen config.Settings) bool {
	if s.OnlyWith == nil {
		return true
	}
	value, _ := chosen.Get(s.OnlyWith.Key)
	return value == s.OnlyWith.Value
}

// UndecidedError is an Item.Check error about an entry that waits for a choice of the user. What it installed stays, and
// the rest of the configuration can be saved.
type UndecidedError struct{ Msg string }

func (e *UndecidedError) Error() string { return e.Msg }

// OneOf is a Setting's Normalize for a fixed list of values: trimmed, lower-cased, one of choices.
func OneOf(choices ...string) func(string) (string, bool) {
	return func(raw string) (string, bool) {
		value := strings.ToLower(jsTrim(raw))
		for _, c := range choices {
			if c == value {
				return value, true
			}
		}
		return "", false
	}
}

// SettingExample is what a setting's error and prompt show as an example: its choices, or
// its placeholder.
func SettingExample(s Setting) string {
	if s.Choices != nil {
		return "one of " + strings.Join(s.Choices, ", ")
	}
	return "a value like " + s.Placeholder
}

// Maturity is how settled an item is: stable < development < experimental. An item is
// listed on a channel when its maturity is no less settled than the channel.
type Maturity string

// The maturities, matching the release channels.
const (
	MaturityStable       Maturity = "stable"
	MaturityDevelopment  Maturity = "development"
	MaturityExperimental Maturity = "experimental"
)

// rank orders the maturities and channels; -1 for an unknown name.
func rank(name string) int {
	switch name {
	case string(MaturityStable):
		return 0
	case string(MaturityDevelopment):
		return 1
	case string(MaturityExperimental):
		return 2
	}
	return -1
}

// Item is one installable catalog item.
type Item struct {
	ID, Title, Description string
	// WhenToUse says when to use the item, on one line of at most 70 bytes.
	WhenToUse string
	// Maturity is the least mature channel the item is listed on; the zero value means
	// stable. Lookup finds an item of any maturity.
	Maturity Maturity
	Settings []Setting
	// UserOnly installs into each runtime's home config only; --project is refused.
	UserOnly bool
	// Runtimes are the only runtimes it supports; nil means all of them.
	Runtimes []tiers.Runtime
	// Discover returns setting values already configured on this machine, offered as
	// defaults; nil means nothing.
	Discover func(p paths.Paths) map[string]string
	// Check reports why the entry cannot be planned, such as a setting that a newer version saved. An install then fails
	// with it, and a re-apply leaves alone what the entry installed. nil means it always can.
	Check func(ctx Context, entry config.Entry) error
	// Next is what the user still has to do after an install of the entry, in the folder dir; nil means nothing.
	Next func(ctx Context, entry config.Entry, dir string) []string
	// Ops plans the item's edits for one entry and runtime. For an entry that Check refuses it is what the entry may need
	// of what other items install too.
	Ops func(ctx Context, entry config.Entry, runtime tiers.Runtime) []manifest.Op
}

// EffectiveMaturity is the item's maturity, with the zero value read as stable.
func (i Item) EffectiveMaturity() Maturity {
	if i.Maturity == "" {
		return MaturityStable
	}
	return i.Maturity
}

// Supports reports whether the item supports the runtime.
func (i Item) Supports(r tiers.Runtime) bool {
	if i.Runtimes == nil {
		return true
	}
	for _, x := range i.Runtimes {
		if x == r {
			return true
		}
	}
	return false
}

// EntryKey identifies an entry in the config and its ops in the manifest: "kaneo@user" or
// "kaneo@/repo". An empty project is user scope.
func EntryKey(item, project string) string {
	if project == "" {
		project = "user"
	}
	return item + "@" + project
}

// ParseEntryKey is the inverse of EntryKey: the item and project a key names, with project
// "" for user scope.
//
// It keeps the TypeScript quirk for a key with no "@": the scope is the whole key and the
// item is key.slice(0, -1), the key without its last character.
func ParseEntryKey(key string) (item, project string) {
	at := strings.Index(key, "@")
	scope := key
	if at >= 0 {
		scope = key[at+1:]
		item = key[:at]
	} else if key != "" {
		rs := []rune(key)
		item = string(rs[:len(rs)-1])
	}
	if scope == "user" {
		return item, ""
	}
	return item, scope
}

// ScopeLabel names a scope for messages: "project /repo" or "user".
func ScopeLabel(project string) string {
	if project != "" {
		return "project " + project
	}
	return "user"
}

// isJSSpace reports whether r is white space or a line terminator to JavaScript. It is
// unicode.IsSpace plus U+FEFF, minus U+0085, which JavaScript does not trim.
func isJSSpace(r rune) bool {
	if r == 0x85 {
		return false
	}
	return unicode.IsSpace(r) || r == 0xFEFF
}

// jsTrim is String.prototype.trim.
func jsTrim(s string) string { return strings.TrimFunc(s, isJSSpace) }

// jsTrimEnd is String.prototype.trimEnd.
func jsTrimEnd(s string) string { return strings.TrimRightFunc(s, isJSSpace) }
