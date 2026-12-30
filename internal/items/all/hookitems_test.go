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
			var ops []manifest.Op
			// The inbox hooks come with the plan repo mode of Track progress, and differ by the inbox mode.
			for _, mode := range config.InboxModes {
				cfg := config.Default()
				cfg.Plans.Tracking, cfg.InboxMode = "plan-repo", mode
				ops = append(ops, it.Ops(catalog.Context{Paths: p, Config: cfg}, entry, tiers.Claude)...)
			}
			for _, op := range ops {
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
	if want := slices.Sorted(slices.Values(hookrun.Known)); !slices.Equal(seen, want) {
		t.Errorf("the items install %q, want %q", seen, want)
	}
}
