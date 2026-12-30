package all_test

import (
	"slices"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/hookcmd"
	"github.com/elvisgastelum/agent-config/internal/hookentry"
	"github.com/elvisgastelum/agent-config/internal/hookrun"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// Doctor names the item that installs a hook, so hookcmd.HookItem agrees with what the items install.
func TestHookItems(t *testing.T) {
	t.Cleanup(catalog.SetChannel("experimental"))
	home := t.TempDir()
	p := paths.New(map[string]string{"HOME": home}, paths.Posix(), func() string { return home })
	var seen []string
	for _, it := range catalog.Items() {
		for _, project := range []string{"", t.TempDir()} {
			if project != "" && it.UserOnly || !it.Supports(tiers.Claude) {
				continue
			}
			entry := config.Entry{Item: it.ID, Project: project, Runtimes: []tiers.Runtime{tiers.Claude}}
			for _, op := range it.Ops(catalog.Context{Paths: p, Config: config.Default()}, entry, tiers.Claude) {
				if op.Kind != manifest.KindJSONHook {
					continue
				}
				name := hookentry.Name(op.Args)
				if name == "" || hookcmd.HookItem(name) != it.ID {
					t.Errorf("%s installs %q, whose item is %q", it.ID, op.Args, hookcmd.HookItem(name))
				}
				if !slices.Contains(seen, name) {
					seen = append(seen, name)
				}
			}
		}
	}
	slices.Sort(seen)
	// The Track progress item will install the inbox hooks; until then nothing does.
	want := slices.DeleteFunc(slices.Clone(hookrun.Known), func(name string) bool { return slices.Contains(hookrun.Inbox, name) })
	if !slices.Equal(seen, want) {
		t.Errorf("the items install %q, want %q", seen, want)
	}
}
