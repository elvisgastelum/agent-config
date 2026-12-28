package cli

import (
	"reflect"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/commands"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// TestTableMatchesRegistry: the start-up marks the guards read from the command table are what the
// commands register.
func TestTableMatchesRegistry(t *testing.T) {
	for _, c := range commands.All() {
		if r := registry[c.Name]; c.NoReapply != r.skipReapply || c.OwnArgs != r.ownArgs {
			t.Errorf("%s: the table says NoReapply %v, OwnArgs %v; it registers %v, %v", c.Name, c.NoReapply, c.OwnArgs, r.skipReapply, r.ownArgs)
		}
	}
}

// TestCatalogChangesNoFile: agi catalog only reads, also right after an upgrade, when the other
// commands re-apply the saved items.
func TestCatalogChangesNoFile(t *testing.T) {
	home, _ := seedGoInstall(t)
	before := treeState(t, home)
	for _, args := range [][]string{{"catalog", "--json"}, {"catalog"}} {
		if out, errs := runWant(t, 0, args...); !strings.Contains(out, "model-ladder") || errs != "" {
			t.Errorf("%q: stdout %q, stderr %q", args, out, errs)
		}
		if after := treeState(t, home); !reflect.DeepEqual(before, after) {
			t.Errorf("%q changed the home folder", args)
		}
	}
}

// TestCatalogListsHiddenInstalledItems: the text lists an installed item that the channel hides,
// and not one that is not installed.
func TestCatalogListsHiddenInstalledItems(t *testing.T) {
	sandbox(t)
	for _, id := range []string{"zz-hidden", "zz-absent"} {
		t.Cleanup(catalog.RegisterTemporary(catalog.Item{
			ID: id, Title: "Zz", Description: "zz text", Maturity: catalog.MaturityExperimental,
			Ops: func(catalog.Context, config.Entry, tiers.Runtime) []manifest.Op { return nil },
		}))
	}
	restore := catalog.SetChannel("experimental")
	runWant(t, 0, "install", "zz-hidden", "--runtime", "claude", "--yes")
	const note = "hidden on the"
	if out, _ := runWant(t, 0, "catalog"); strings.Contains(out, note) || !strings.Contains(out, "install: agent-config install zz-hidden") {
		t.Errorf("experimental: %s", out)
	}
	restore()
	t.Cleanup(catalog.SetChannel("stable"))
	out, _ := runWant(t, 0, "catalog")
	i := strings.Index(out, "\n\nzz-hidden ")
	if i < 0 || strings.Contains(out, "zz-absent") {
		t.Fatalf("stable: %s", out)
	}
	for _, want := range []string{" Zz (experimental, hidden on the stable channel)\n", " zz text\n", " installed: user (claude)\n", " uninstall: agi uninstall zz-hidden\n"} {
		if !strings.Contains(out[i:], want) {
			t.Errorf("the hidden item lacks %q:\n%s", want, out[i:])
		}
	}
}
