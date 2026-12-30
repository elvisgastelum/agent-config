package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestInstallTrack: --tracking belongs to the track item, takes the modes only, and an install names what is left to do.
func TestInstallTrack(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git not installed")
	}
	home := sandbox(t)
	t.Setenv("PATH", filepath.Dir(git)) // agi asks git which repository it is in
	repo := t.TempDir()
	if out, err := exec.Command(git, "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	t.Chdir(repo)
	config := filepath.Join(home, ".config", "agent-config", "config.json")

	for _, c := range []struct{ args, want string }{
		{"install track --tracking hub --runtime claude --yes", "solo, shared, plan-repo, kaneo"},
		{"install commit --tracking solo --runtime claude --yes", "tracking"},
		{"install --tracking solo --yes", "tracking"},
	} {
		if _, errs := runWant(t, ExitUsage, strings.Fields(c.args)...); !strings.Contains(errs, c.want) {
			t.Errorf("%s: %q does not say %q", c.args, errs, c.want)
		}
		if exists(config) {
			t.Fatalf("%s saved a config", c.args)
		}
	}

	const connect, create = "next: ", "agi run plan repo create <remote>"
	install := []string{"install", "track", "--tracking", "plan-repo", "--runtime", "claude", "--yes"}
	if out, errs := runWant(t, ExitOK, append(install, "--dry-run")...); strings.Contains(errs, connect) || exists(config) {
		t.Errorf("a dry run named next steps or saved: %q %q", out, errs)
	}
	out, errs := runWant(t, ExitOK, install...)
	if !strings.Contains(errs, connect) || !strings.Contains(errs, create) || strings.Contains(out, create) {
		t.Errorf("the next steps belong on stderr: %q %q", out, errs)
	}
	if text := readFile(t, config); !strings.Contains(text, `"tracking": "plan-repo"`) {
		t.Errorf("config %s", text)
	}
	// Without the flag the saved mode stays.
	runWant(t, ExitOK, "install", "track", "--runtime", "claude", "--yes")
	if text := readFile(t, config); strings.Count(text, `"tracking"`) != 1 || !strings.Contains(text, `"tracking": "plan-repo"`) {
		t.Errorf("config after a second install %s", text)
	}
}

// The kaneo item is a mode of the track item now: its old name still installs and removes that mode, and no other one.
func TestOldKaneoName(t *testing.T) {
	home := sandbox(t)
	const url = " --url https://k.example.com --runtime claude --yes"
	_, errs := runWant(t, ExitOK, strings.Fields("install kaneo"+url)...)
	if want := "agent-config: note: kaneo is now a mode of the item track: agi install track --tracking kaneo\n"; errs != want {
		t.Errorf("stderr = %q", errs)
	}
	cat := savedCatalog(t, home)
	if len(cat) != 1 || cat[0]["item"] != "track" || !strings.Contains(readFile(t, filepath.Join(home, ".config/agent-config/config.json")), `"tracking": "kaneo"`) {
		t.Errorf("catalog = %v", cat)
	}
	for _, c := range [][2]string{
		{"install kaneo --tracking shared" + url, "agi install track --tracking shared"},
		{"install track --tracking shared" + url, "--url does not apply to track here: it needs --tracking kaneo"},
	} {
		if _, errs := runWant(t, ExitUsage, strings.Fields(c[0])...); !strings.Contains(errs, c[1]) {
			t.Errorf("%s: %q", c[0], errs)
		}
	}
	runWant(t, ExitOK, strings.Fields("install track --tracking solo --yes")...)
	_, errs = runWant(t, ExitUsage, "uninstall", "kaneo", "--yes")
	if !strings.Contains(errs, "agi uninstall track") || !strings.Contains(errs, "agi install track --tracking <mode>") {
		t.Errorf("uninstall kaneo in another mode: %q", errs)
	}
	runWant(t, ExitOK, strings.Fields("install track --tracking kaneo --yes")...)
	runWant(t, ExitOK, "uninstall", "kaneo", "--yes")
	if cat := savedCatalog(t, home); len(cat) != 0 || exists(filepath.Join(home, ".claude.json")) {
		t.Errorf("left %v", cat)
	}
}

// The old name in a project saves no tracking there: the project keeps what its team committed.
func TestOldKaneoNameInAProject(t *testing.T) {
	sandbox(t)
	repo := t.TempDir()
	if err := os.Mkdir(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, errs := runWant(t, ExitOK, "install", "kaneo", "--project", repo, "--runtime", "claude", "--url", "https://k.example.com", "--yes")
	if want := "note: kaneo is now a mode of the item track: agi install track --tracking kaneo --project " + strconv.Quote(repo); !strings.Contains(errs, want) {
		t.Errorf("stderr = %q", errs)
	}
	if exists(filepath.Join(repo, ".plans")) || !exists(filepath.Join(repo, ".mcp.json")) {
		t.Error("want the MCP server and no .plans folder")
	}
	if out, _ := runWant(t, ExitOK, "install", "--dry-run", "--json"); parsePlan(t, out).Applied {
		t.Error("a re-apply would change something")
	}
}

// Outside the top folder of a checkout the old name still works, and its note names no command that agi would refuse there.
func TestOldKaneoNameInAPlainFolder(t *testing.T) {
	sandbox(t)
	_, errs := runWant(t, ExitOK, "install", "kaneo", "--project", t.TempDir(), "--runtime", "claude", "--url", "https://k.example.com", "--yes")
	if want := "agent-config: note: kaneo is now a mode of the item track\n"; errs != want {
		t.Errorf("stderr = %q, want %q", errs, want)
	}
}
