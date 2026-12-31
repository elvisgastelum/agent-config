package app

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/ops"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// AddDefaultItem adds DefaultItem to cfg as an automatic entry at user scope, or extends that
// automatic entry, for the runtimes of everything saved at user scope, leaving out those the
// user removed the guide from. An item the user installed by name is left as it is. detect is
// for a bare install, which has no runtimes to follow when nothing is saved at user scope: the
// detected ones are used. key is the entry's key when it was added or extended, "" otherwise,
// and note says what was added, only when the entry is new. When the configuration cannot be saved,
// nothing is added and note says so: agi would forget that it added the item and that the user
// removed it.
func (a *App) AddDefaultItem(cfg *config.Config, detect bool) (key, note string) {
	if DefaultItem == "" {
		return "", ""
	}
	item, ok := catalog.Lookup(DefaultItem)
	if !ok || !catalog.Visible(item.EffectiveMaturity(), catalog.Channel()) {
		return "", ""
	}
	var saved *config.Entry
	var wanted []tiers.Runtime
	atUser := false
	for _, e := range cfg.Catalog {
		if e.Project != "" {
			continue
		}
		atUser = true
		wanted = append(wanted, e.Runtimes...)
		if e.Item == item.ID {
			saved = &e
		}
	}
	if saved != nil && !saved.Automatic {
		return "", ""
	}
	for _, u := range cfg.Unknown {
		if u.Project == "" {
			atUser = true
			wanted = append(wanted, u.Runtimes...)
		}
	}
	if !atUser && detect {
		wanted = a.DetectedRuntimes()
	}
	entry := config.Entry{Item: item.ID, Settings: config.Settings{}}
	if saved != nil {
		entry = *saved
	}
	var runtimes []tiers.Runtime
	added := false
	for _, r := range tiers.Runtimes {
		have := slices.Contains(entry.Runtimes, r)
		add := !have && slices.Contains(wanted, r) && item.Supports(r) && !slices.Contains(cfg.GuideRemoved, r)
		if have || add {
			runtimes = append(runtimes, r)
		}
		added = added || add
	}
	if !added {
		return "", ""
	}
	if a.CanSaveConfig() != nil {
		return "", fmt.Sprintf("%s was not added: %s cannot be written. Make it writable, then run `agi install` to add it.", item.ID, a.Tildify(a.Paths().ConfigPath()))
	}
	entry.Runtimes, entry.Automatic = runtimes, true
	catalog.UpsertEntry(cfg, entry)
	if saved == nil {
		note = fmt.Sprintf("%s was added too: agent-config installs it with everything at user scope. To remove it, run `agi uninstall %s`.", item.ID, item.ID)
	}
	return catalog.EntryKey(item.ID, ""), note
}

// CanSaveConfig reports why the configuration file cannot be written. It leaves the file as it is; a
// file that does not exist is fine.
func (a *App) CanSaveConfig() error {
	f, err := os.OpenFile(a.Paths().ConfigPath(), os.O_WRONLY, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return f.Close()
}

// automaticDefault reports whether itemKey is the default item's entry and agent-config added
// it, not the user.
func automaticDefault(cfg config.Config, itemKey string) bool {
	return DefaultItem != "" && itemKey == catalog.EntryKey(DefaultItem, "") &&
		slices.ContainsFunc(cfg.Catalog, func(e config.Entry) bool {
			return e.Item == DefaultItem && e.Project == "" && e.Automatic
		})
}

// defaultFailedNote is the one-line note for the default item's ops that failed, "" for none.
func (a *App) defaultFailedNote(failed []ops.OpError) string {
	if len(failed) == 0 {
		return ""
	}
	var parts []string
	for _, e := range failed {
		if part := a.Tildify(e.Op.Path) + ": " + oneLine(e.Err); !slices.Contains(parts, part) {
			parts = append(parts, part)
		}
	}
	return fmt.Sprintf("%s is not fully installed: %s. To retry, run `agi install %s`.", DefaultItem, strings.Join(parts, "; "), DefaultItem)
}

// oneLine joins the lines of an error message with "; ".
func oneLine(msg string) string {
	return strings.ReplaceAll(strings.TrimRight(strings.ReplaceAll(msg, "\r\n", "\n"), "\n"), "\n", "; ")
}

// isGuide reports whether the entry is the user's guide, whose removal by name is remembered.
// The build's default item counts as one too.
func isGuide(item, project string) bool {
	return project == "" && (item == config.GuideItem || (DefaultItem != "" && item == DefaultItem))
}

// onlyDefaultLeft is the note for an uninstall that leaves nothing but the automatic default
// entry, "" otherwise.
func onlyDefaultLeft(before, after config.Config) string {
	if DefaultItem == "" {
		return ""
	}
	isDefault := func(e config.Entry) bool { return e.Item == DefaultItem && e.Project == "" }
	others := func(cfg config.Config) int {
		n := 0
		for _, e := range cfg.Catalog {
			if !isDefault(e) {
				n++
			}
		}
		for _, u := range cfg.Unknown {
			if !isDefault(u.Entry) {
				n++
			}
		}
		return n
	}
	stays := slices.ContainsFunc(after.Catalog, func(e config.Entry) bool { return isDefault(e) && e.Automatic })
	if !stays || others(before) == 0 || others(after) > 0 {
		return ""
	}
	return fmt.Sprintf("%s stays installed. To remove it too, run `agi uninstall %s`.", DefaultItem, DefaultItem)
}
