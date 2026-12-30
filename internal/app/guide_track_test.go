package app_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/items/track"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

func trackOptions(mode string, runtimes ...string) app.InstallOptions {
	return app.InstallOptions{Runtimes: runtimes, Settings: map[string]string{track.Flag: mode}}
}

// trackEnv is a newEnv that ships the guide and whose project is a checkout.
func trackEnv(t *testing.T) *env {
	t.Helper()
	setDefault(t, shippedDefault)
	e := newEnv(t)
	if err := os.Mkdir(filepath.Join(e.proj, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	return e
}

func hasHooks(t *testing.T, e *env) bool {
	t.Helper()
	text, err := os.ReadFile(filepath.Join(e.home, ".claude", "settings.json"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.Contains(string(text), "inbox-")
}

// The guide comes with the user's Track progress item, and each is removed without the other.
func TestGuideBesideTrack(t *testing.T) {
	e := trackEnv(t)
	planInstall(t, e, track.ID, trackOptions("plan-repo", "claude", "codex"))
	wantGuide(t, e, tiers.Claude, tiers.Codex)
	if !hasHooks(t, e) {
		t.Fatal("no inbox hooks")
	}

	out, err := e.a.UninstallSelection(app.Selection{Key: "guide@user", Runtimes: []tiers.Runtime{tiers.Claude}, Remember: true}, false)
	if err != nil || len(out.RestoreErrors) > 0 {
		t.Fatal(err, out.RestoreErrors)
	}
	wantGuide(t, e, tiers.Codex)
	if !hasHooks(t, e) {
		t.Error("removing the guide removed the inbox hooks")
	}

	// Neither an update nor a save on the Configuration screen brings it back.
	planInstall(t, e, "", app.InstallOptions{Refresh: true})
	wantGuide(t, e, tiers.Codex)
	cfg, err := e.a.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.InboxMode = config.InboxOff
	res, installed, err := e.a.ApplySaved(cfg, track.ID, "")
	if err != nil || !installed || len(res.Errors) > 0 {
		t.Fatal(err, installed, res.Errors)
	}
	wantGuide(t, e, tiers.Codex)

	out, err = e.a.UninstallSelection(app.Selection{Key: "track@user", Remember: true}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Notes) != 1 || !strings.Contains(out.Notes[0], "agi uninstall guide") {
		t.Errorf("notes = %q, want the one that the guide stays", out.Notes)
	}
	wantGuide(t, e, tiers.Codex)
}

// Track progress in a project brings no guide, also not when it is updated.
func TestProjectTrackBringsNoGuide(t *testing.T) {
	e := trackEnv(t)
	o := trackOptions("shared", "claude")
	o.Project = &e.proj
	planInstall(t, e, track.ID, o)
	wantGuide(t, e)
	planInstall(t, e, "", app.InstallOptions{Refresh: true})
	wantGuide(t, e)
	cfg, err := e.a.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if _, installed, err := e.a.ApplySaved(cfg, track.ID, e.proj); err != nil || !installed {
		t.Fatal(err, installed)
	}
	wantGuide(t, e)
}

// An update that must leave the Track progress item alone still gives its runtimes the guide.
func TestGuideBesideBlockedTrack(t *testing.T) {
	e := trackEnv(t)
	setDefault(t, "")
	planInstall(t, e, track.ID, trackOptions("plan-repo", "claude"))
	path := e.a.Paths().ConfigPath()
	text := strings.Replace(read(t, path), "{", `{"inboxMode": "from-a-newer-agi",`, 1)
	put(t, path, text)

	setDefault(t, shippedDefault)
	plan, _ := planInstall(t, e, "", app.InstallOptions{Refresh: true})
	wantGuide(t, e, tiers.Claude)
	if !hasHooks(t, e) {
		t.Error("the update removed the inbox hooks")
	}
	if len(plan.Warnings) != 1 || !strings.Contains(plan.Warnings[0], "track (user) was left as it is") {
		t.Errorf("warnings = %q", plan.Warnings)
	}
}
