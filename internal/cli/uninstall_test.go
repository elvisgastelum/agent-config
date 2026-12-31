package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestUninstallExitsThreeOnEditedFile(t *testing.T) {
	home := sandbox(t)
	runWant(t, 0, "install", "--runtime", "claude", "--yes")
	agent := filepath.Join(home, ".claude/agents/ladder-read-fast.md")
	writeFile(t, agent, "edited\n")
	out, _ := runWant(t, 3, "uninstall", "--yes")
	if !strings.Contains(out, "kept-modified ladder-read-fast (claude-haiku-5-5)  "+filepath.FromSlash("~/.claude/agents/ladder-read-fast.md")+"  (changed since install") {
		t.Errorf("stdout = %s", out)
	}
	if !strings.Contains(out, "removed       env AGENT_CONFIG_MIN_LINES=350  "+filepath.FromSlash("~/.claude/settings.json")+"\n") {
		t.Errorf("stdout lacks removal lines: %s", out)
	}
	if readFile(t, agent) != "edited\n" {
		t.Error("edited file was not kept")
	}
	runWant(t, 0, "uninstall", "--yes", "--force")
	if exists(agent) {
		t.Error("--force left the file")
	}
}

func TestUninstallRefusesWithoutYes(t *testing.T) {
	home := sandbox(t)
	runWant(t, 0, "install", "--runtime", "claude", "--yes")
	_, errs := runWant(t, 2, "uninstall")
	if errs != "error: refusing to uninstall without --yes outside a terminal.\n" {
		t.Errorf("stderr = %q", errs)
	}
	if !exists(filepath.Join(home, ".claude/agents/ladder-read-fast.md")) {
		t.Error("refused uninstall removed files")
	}
}

func TestUninstallNothing(t *testing.T) {
	sandbox(t)
	out, _ := runWant(t, 0, "uninstall", "--yes")
	if out != "Nothing to uninstall.\n" {
		t.Errorf("stdout = %q", out)
	}
	out, _ = runWant(t, 0, "uninstall", "--yes", "--json")
	if out != "{\n  \"results\": []\n}\n" {
		t.Errorf("stdout = %q", out)
	}
}

func TestUninstallDryRunKeepsSavedEntry(t *testing.T) {
	home := sandbox(t)
	runWant(t, 0, "install", "kaneo", "--runtime", "claude", "--url", "https://k.example.com", "--yes")
	out, _ := runWant(t, 0, "uninstall", "kaneo", "--dry-run")
	if !strings.HasPrefix(out, "remove  kaneo skill kaneo-work-tracking  "+filepath.FromSlash("~/.claude/skills/")) {
		t.Errorf("stdout = %s", out)
	}
	if !exists(filepath.Join(home, ".claude/skills/kaneo-work-tracking/SKILL.md")) || len(savedCatalog(t, home)) != 1 {
		t.Error("dry run changed state")
	}
	out, _ = runWant(t, 0, "uninstall", "kaneo", "--dry-run", "--json")
	if !strings.HasPrefix(out, "{\n  \"entries\": [\n    {\n      \"kind\": ") {
		t.Errorf("stdout = %.120s", out)
	}
}

func TestUninstallForgetsEntryWithNothingInstalled(t *testing.T) {
	home := sandbox(t)
	runWant(t, 0, "install", "kaneo", "--runtime", "claude", "--url", "https://k.example.com", "--yes")
	if err := os.Remove(filepath.Join(home, ".local/state/agent-config/manifest.json")); err != nil {
		t.Fatal(err)
	}
	out, _ := runWant(t, 0, "uninstall", "kaneo", "--dry-run")
	if out != "Nothing to uninstall.\n" || len(savedCatalog(t, home)) != 1 {
		t.Errorf("dry run: stdout = %q, catalog = %v", out, savedCatalog(t, home))
	}
	out, _ = runWant(t, 0, "uninstall", "kaneo", "--yes")
	if out != "Nothing to uninstall.\n" || len(savedCatalog(t, home)) != 0 {
		t.Errorf("stdout = %q, catalog = %v", out, savedCatalog(t, home))
	}
}

func TestUninstallUsageErrors(t *testing.T) {
	sandbox(t)
	_, errs := runWant(t, 2, "uninstall", "--runtime", "vim")
	if !strings.HasPrefix(errs, "error: unknown runtime \"vim\"\n") {
		t.Errorf("stderr = %q", errs)
	}
	_, errs = runWant(t, 2, "uninstall", "--url", "https://k.example.com")
	if !strings.HasPrefix(errs, "error: --url only applies to install (or apply) <item>\n") {
		t.Errorf("stderr = %q", errs)
	}
	_, errs = runWant(t, 2, "uninstall", "kaneo", "--url", "https://k.example.com")
	if !strings.HasPrefix(errs, "error: --url only applies to install (or apply) <item>\n") {
		t.Errorf("stderr = %q", errs)
	}
	_, errs = runWant(t, 2, "uninstall", "kaneo", "--model", "claude:fast=x")
	if !strings.Contains(errs, "--model configures the model ladder") {
		t.Errorf("stderr = %q", errs)
	}
	_, errs = runWant(t, 2, "uninstall", "--project", t.TempDir())
	if !strings.HasPrefix(errs, "error: --project only applies to install or uninstall <item>\n") {
		t.Errorf("stderr = %q", errs)
	}
}

func TestPartialUninstallKeepsEditedLadderFile(t *testing.T) {
	home := sandbox(t)
	runWant(t, 0, "install", "--runtime", "claude", "--runtime", "codex", "--yes")
	edited := filepath.Join(home, ".codex/agents/ladder-read-fast.toml")
	writeFile(t, edited, "edited\n")
	runWant(t, 3, "uninstall", "--runtime", "codex", "--yes")
	if readFile(t, edited) != "edited\n" || exists(filepath.Join(home, ".codex/agents/ladder-read-balanced.toml")) {
		t.Error("edited file not kept or others not removed")
	}
	if !exists(filepath.Join(home, ".claude/agents/ladder-read-balanced.md")) {
		t.Error("claude agents removed")
	}
	cat := savedCatalog(t, home)
	if len(cat) != 1 || cat[0]["item"] != "model-ladder" {
		t.Errorf("catalog = %v", cat)
	}
	runWant(t, 0, "uninstall", "--runtime", "codex", "--yes", "--force")
	if exists(edited) {
		t.Error("--force left the file")
	}
}

func TestUninstallGoneProjectIsForgotten(t *testing.T) {
	home := sandbox(t)
	repo := filepath.Join(t.TempDir(), "repo")
	writeFile(t, filepath.Join(repo, "README.md"), "x\n")
	runWant(t, 0, "install", "kaneo", "--project", repo, "--runtime", "claude", "--url", "https://k.example.com", "--yes")
	if err := removeAll(repo); err != nil {
		t.Fatal(err)
	}
	_, errs := runWant(t, 2, "install", "kaneo", "--project", repo, "--runtime", "claude", "--yes")
	if !strings.Contains(errs, "is not a directory") {
		t.Errorf("stderr = %q", errs)
	}
	out, errs := runWant(t, 0, "install", "--dry-run")
	_ = out
	if !strings.Contains(errs, "project directory "+repo+" is gone; skipped.") {
		t.Errorf("stderr = %q", errs)
	}
	runWant(t, 0, "uninstall", "kaneo", "--project", repo, "--yes")
	if len(savedCatalog(t, home)) != 0 {
		t.Errorf("catalog = %v", savedCatalog(t, home))
	}
}

func TestUninstallItemUnknownToThisVersion(t *testing.T) {
	home := sandbox(t)
	runWant(t, 0, "install", "kaneo", "--runtime", "claude", "--url", "https://k.example.com", "--yes")
	runWant(t, 0, "install", "brief", "--runtime", "claude", "--yes")
	// Rename kaneo, as if a later version had installed an item this one does not have.
	manifestFile := filepath.Join(home, ".local/state/agent-config/manifest.json")
	writeFile(t, manifestFile, strings.ReplaceAll(readFile(t, manifestFile), `"track@user"`, `"fake-gone@user"`))
	configFile := filepath.Join(home, ".config/agent-config/config.json")
	writeFile(t, configFile, strings.Replace(readFile(t, configFile), `"track"`, `"fake-gone"`, 1))
	skill := filepath.Join(home, ".claude/skills/kaneo-work-tracking/SKILL.md")
	other := filepath.Join(home, ".claude/skills/brief/SKILL.md")

	before := readFile(t, manifestFile) + readFile(t, configFile)
	out, _ := runWant(t, 0, "uninstall", "fake-gone", "--dry-run")
	if !strings.Contains(out, "remove  kaneo skill kaneo-work-tracking  "+filepath.FromSlash("~/.claude/skills/")) {
		t.Errorf("stdout = %s", out)
	}
	if !exists(skill) || readFile(t, manifestFile)+readFile(t, configFile) != before {
		t.Error("dry run changed state")
	}

	runWant(t, 0, "uninstall", "fake-gone", "--yes")
	if exists(skill) || !exists(other) {
		t.Errorf("skill = %v, other = %v", exists(skill), exists(other))
	}
	if cat := savedCatalog(t, home); len(cat) != 1 || cat[0]["item"] != "brief" {
		t.Errorf("catalog = %v", cat)
	}
	if strings.Contains(readFile(t, manifestFile), "fake-gone@") {
		t.Error("records remain")
	}

	_, errs := runWant(t, 2, "uninstall", "never-installed", "--yes")
	if !strings.HasPrefix(errs, "error: unknown catalog item \"never-installed\"; available: ") {
		t.Errorf("stderr = %q", errs)
	}
}

func TestUninstallStoppedPartwayShowsWhatWasUndone(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a folder this user cannot write to")
	}
	for _, asJSON := range []bool{false, true} {
		t.Run(fmt.Sprintf("json=%v", asJSON), func(t *testing.T) {
			home := sandbox(t)
			runWant(t, 0, "install", "brief", "--runtime", "claude", "--runtime", "codex", "--yes")
			var m struct {
				Records []struct{ Path, Label string }
			}
			if err := json.Unmarshal([]byte(readFile(t, filepath.Join(home, ".local/state/agent-config/manifest.json"))), &m); err != nil {
				t.Fatal(err)
			}
			if len(m.Records) < 2 {
				t.Fatalf("records = %+v", m.Records)
			}
			// Records are undone newest first, so the oldest is the one not reached.
			dir := filepath.Dir(m.Records[0].Path)
			if err := os.Chmod(dir, 0o555); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
			args := []string{"uninstall", "brief", "--yes"}
			if asJSON {
				args = append(args, "--json")
			}
			out, errs := runWant(t, 1, args...)
			newest := m.Records[len(m.Records)-1]
			want := []string{"removed", newest.Label}
			if asJSON {
				want = []string{`"results": [`, `"outcome": "removed"`}
			}
			for _, w := range want {
				if !strings.Contains(out, w) {
					t.Errorf("stdout lacks %q:\n%s", w, out)
				}
			}
			if !strings.HasPrefix(errs, "error: ") || !exists(m.Records[0].Path) || exists(newest.Path) {
				t.Errorf("stderr = %q", errs)
			}
		})
	}
}

func TestUnknownItemsInStatusAndCatalog(t *testing.T) {
	home := sandbox(t)
	runWant(t, 0, "install", "kaneo", "--runtime", "claude", "--url", "https://k.example.com", "--yes")
	manifestFile := filepath.Join(home, ".local/state/agent-config/manifest.json")
	configFile := filepath.Join(home, ".config/agent-config/config.json")
	for _, cmd := range []string{"status", "catalog"} {
		if out, _ := runWant(t, 0, cmd, "--json"); strings.Contains(out, "unknownItems") {
			t.Errorf("%s --json = %s", cmd, out)
		}
	}
	files := strings.Count(readFile(t, manifestFile), `"track@user"`)
	writeFile(t, manifestFile, strings.ReplaceAll(readFile(t, manifestFile), `"track@user"`, `"fake-gone@user"`))
	writeFile(t, configFile, strings.Replace(readFile(t, configFile), `"track"`, `"fake-gone"`, 1))

	for cmd, want := range map[string]string{
		"status":  fmt.Sprintf("fake-gone (user, not in this version): %d file(s)\n  uninstall: agi uninstall fake-gone\n", files),
		"catalog": "fake-gone (user, not in this version)\n",
	} {
		out, _ := runWant(t, 0, cmd)
		if !strings.Contains(out, want) || !strings.Contains(out, "uninstall: agi uninstall fake-gone\n") {
			t.Errorf("%s = %s", cmd, out)
		}
		out, _ = runWant(t, 0, cmd, "--json")
		var doc struct {
			UnknownItems []struct {
				Item, Scope string
				Runtimes    []string
				Files       int
			} `json:"unknownItems"`
		}
		if err := json.Unmarshal([]byte(out), &doc); err != nil {
			t.Fatal(err)
		}
		u := doc.UnknownItems
		if len(u) != 1 || u[0].Item != "fake-gone" || u[0].Scope != "user" || u[0].Files != files || !slices.Equal(u[0].Runtimes, []string{"claude"}) {
			t.Errorf("%s --json unknownItems = %+v", cmd, u)
		}
	}
}

func TestRenamedRecordIsNotUnknown(t *testing.T) {
	home := sandbox(t)
	runWant(t, 0, "install", "brief", "--runtime", "claude", "--yes")
	manifestFile := filepath.Join(home, ".local/state/agent-config/manifest.json")
	writeFile(t, manifestFile, strings.ReplaceAll(readFile(t, manifestFile), `"brief@user"`, `"kick-off@user"`))
	skill := filepath.Join(home, ".claude/skills/brief/SKILL.md")

	for _, cmd := range []string{"status", "catalog"} {
		if out, _ := runWant(t, 0, cmd); strings.Contains(out, "not in this version") {
			t.Errorf("%s = %s", cmd, out)
		}
	}
	runWant(t, 0, "uninstall", "brief", "--yes")
	if exists(skill) || strings.Contains(readFile(t, manifestFile), "kick-off@") {
		t.Error("files or records remain")
	}
}

func TestUninstallRenamedRecordOfGoneProject(t *testing.T) {
	home := sandbox(t)
	repo := filepath.Join(t.TempDir(), "repo")
	writeFile(t, filepath.Join(repo, "README.md"), "x\n")
	runWant(t, 0, "install", "brief", "--project", repo, "--runtime", "claude", "--yes")
	manifestFile := filepath.Join(home, ".local/state/agent-config/manifest.json")
	writeFile(t, manifestFile, strings.ReplaceAll(readFile(t, manifestFile), `"brief@`, `"kick-off@`))
	if err := os.Remove(filepath.Join(home, ".config/agent-config/config.json")); err != nil {
		t.Fatal(err)
	}
	if err := removeAll(repo); err != nil {
		t.Fatal(err)
	}
	runWant(t, 0, "uninstall", "brief", "--project", repo, "--yes")
	if strings.Contains(readFile(t, manifestFile), "kick-off@") {
		t.Error("records remain")
	}
}

// `uninstall figma-source-of-truth` names the item renamed design-source-of-truth (ACG-27) and
// removes the records the old id left, instead of failing as an unknown item.
func TestUninstallRenamedItemByOldID(t *testing.T) {
	home := sandbox(t)
	runWant(t, 0, "install", "design-source-of-truth", "--runtime", "claude", "--yes")
	skills := filepath.Join(home, ".claude/skills")
	if err := os.Rename(filepath.Join(skills, "design-source-of-truth"), filepath.Join(skills, "figma-source-of-truth")); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(home, ".local/state/agent-config/manifest.json")
	writeFile(t, manifest, strings.ReplaceAll(readFile(t, manifest), "design-source-of-truth", "figma-source-of-truth"))
	out, _ := runWant(t, 0, "uninstall", "figma-source-of-truth", "--dry-run")
	if !strings.Contains(out, filepath.FromSlash("~/.claude/skills/figma-source-of-truth/SKILL.md")) {
		t.Errorf("dry run stdout = %s", out)
	}
	runWant(t, 0, "uninstall", "figma-source-of-truth", "--yes")
	if exists(filepath.Join(skills, "figma-source-of-truth/SKILL.md")) {
		t.Error("the old skill remains")
	}
	if strings.Contains(readFile(t, manifest), "source-of-truth") || len(savedCatalog(t, home)) != 0 {
		t.Errorf("manifest = %s, catalog = %v", readFile(t, manifest), savedCatalog(t, home))
	}
}

// An old id's records in a project directory that is gone still name the renamed item.
func TestUninstallRenamedItemByOldIDInGoneProject(t *testing.T) {
	home := sandbox(t)
	proj := filepath.Join(t.TempDir(), "proj")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	runWant(t, 0, "install", "design-source-of-truth", "--project", proj, "--runtime", "claude", "--yes")
	manifest := filepath.Join(home, ".local/state/agent-config/manifest.json")
	writeFile(t, manifest, strings.ReplaceAll(readFile(t, manifest), "design-source-of-truth@", "figma-source-of-truth@"))
	writeFile(t, filepath.Join(home, ".config/agent-config/config.json"), "{\"version\": 1, \"catalog\": []}\n")
	if err := os.RemoveAll(proj); err != nil {
		t.Fatal(err)
	}
	runWant(t, 0, "uninstall", "figma-source-of-truth", "--project", proj, "--yes")
	if strings.Contains(readFile(t, manifest), "source-of-truth@") {
		t.Errorf("manifest = %s", readFile(t, manifest))
	}
}

// oldFigmaInstall installs the design item and then makes the config, the manifest and the skill
// folder look like an install made under its old id. It returns the skills folder and manifest.
func oldFigmaInstall(t *testing.T, home string) (string, string) {
	t.Helper()
	runWant(t, 0, "install", "design-source-of-truth", "--runtime", "claude", "--yes")
	skills := filepath.Join(home, ".claude/skills")
	if err := os.Rename(filepath.Join(skills, "design-source-of-truth"), filepath.Join(skills, "figma-source-of-truth")); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(home, ".local/state/agent-config/manifest.json")
	for _, file := range []string{manifest, filepath.Join(home, ".config/agent-config/config.json")} {
		writeFile(t, file, strings.ReplaceAll(readFile(t, file), "design-source-of-truth", "figma-source-of-truth"))
	}
	return skills, manifest
}

func TestInstallMigratesFigmaEntry(t *testing.T) {
	t.Run("install", func(t *testing.T) {
		home := sandbox(t)
		skills, manifest := oldFigmaInstall(t, home)
		for _, cmd := range []string{"status", "catalog"} {
			if out, _ := runWant(t, 0, cmd); strings.Contains(out, "not in this version") {
				t.Errorf("%s = %s", cmd, out)
			}
		}
		runWant(t, 0, "install", "--yes")
		if cat := savedCatalog(t, home); len(cat) != 1 || cat[0]["item"] != "design-source-of-truth" {
			t.Errorf("catalog = %v", cat)
		}
		if config := readFile(t, filepath.Join(home, ".config/agent-config/config.json")); strings.Contains(config, "figma-source-of-truth") {
			t.Errorf("config = %s", config)
		}
		if exists(filepath.Join(skills, "figma-source-of-truth/SKILL.md")) || !exists(filepath.Join(skills, "design-source-of-truth/SKILL.md")) {
			t.Error("the skill did not move")
		}
		if strings.Contains(readFile(t, manifest), "figma-source-of-truth") {
			t.Errorf("manifest = %s", readFile(t, manifest))
		}
		out, _ := runWant(t, 0, "catalog", "--json")
		var doc any
		if err := json.Unmarshal([]byte(out), &doc); err != nil {
			t.Fatal(err)
		}
		var ids []string
		var walk func(any)
		walk = func(v any) {
			switch v := v.(type) {
			case map[string]any:
				for k, m := range v {
					if s, ok := m.(string); ok && (k == "id" || k == "item") {
						ids = append(ids, s)
					}
					walk(m)
				}
			case []any:
				for _, m := range v {
					walk(m)
				}
			}
		}
		walk(doc)
		if !slices.Contains(ids, "design-source-of-truth") {
			t.Errorf("catalog ids = %v", ids)
		}
		if slices.ContainsFunc(ids, func(id string) bool { return strings.Contains(id, "figma") }) {
			t.Errorf("catalog ids = %v", ids)
		}
	})
	t.Run("uninstall from the old state", func(t *testing.T) {
		home := sandbox(t)
		skills, manifest := oldFigmaInstall(t, home)
		runWant(t, 0, "uninstall", "design-source-of-truth", "--yes")
		if exists(filepath.Join(skills, "figma-source-of-truth/SKILL.md")) {
			t.Error("the old skill remains")
		}
		if strings.Contains(readFile(t, manifest), "source-of-truth") || len(savedCatalog(t, home)) != 0 {
			t.Errorf("manifest = %s, catalog = %v", readFile(t, manifest), savedCatalog(t, home))
		}
	})
}

// An uninstall that stopped before it wrote a composer's items again does so on the next run, which
// finds no records left: it still names the copy of an edited file.
func TestUninstallRerunNamesTheCopy(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a file this user cannot write to")
	}
	for _, asJSON := range []bool{false, true} {
		t.Run(fmt.Sprintf("json=%v", asJSON), func(t *testing.T) {
			home := sandbox(t)
			runWant(t, 0, "install", "planning", "--runtime", "claude", "--yes")
			runWant(t, 0, "install", "t3-code-integration", "--runtime", "claude", "--yes")
			skill := filepath.Join(home, ".claude/skills/planning/SKILL.md")
			edited := readFile(t, skill) + "mine\n"
			if err := os.WriteFile(skill, []byte(edited), 0o644); err != nil {
				t.Fatal(err)
			}
			conf := filepath.Join(home, ".config/agent-config/config.json")
			if err := os.Chmod(conf, 0o444); err != nil {
				t.Fatal(err)
			}
			runWant(t, 1, "uninstall", "t3-code-integration", "--yes")
			if readFile(t, skill) != edited {
				t.Fatal("the first run already wrote the file")
			}
			if err := os.Chmod(conf, 0o644); err != nil {
				t.Fatal(err)
			}
			args := []string{"uninstall", "t3-code-integration", "--yes"}
			if asJSON {
				args = append(args, "--json")
			}
			out, _ := runWant(t, 0, args...)
			if asJSON != strings.Contains(out, `"notes": [`) || !strings.Contains(out, "your copy was saved to ") || !strings.Contains(out, "planning/SKILL.md") {
				t.Errorf("stdout = %s", out)
			}
		})
	}
}

// seedGuide installs brief and renames it to the guide in the saved configuration and the
// manifest. It returns those two files and the installed ones.
func seedGuide(t *testing.T, home string, runtimes ...string) (conf, state string, files []string) {
	t.Helper()
	args := []string{"install", "brief", "--yes"}
	for _, r := range runtimes {
		args = append(args, "--runtime", r)
	}
	runWant(t, 0, args...)
	conf = filepath.Join(home, ".config/agent-config/config.json")
	state = filepath.Join(home, ".local/state/agent-config/manifest.json")
	writeFile(t, conf, strings.ReplaceAll(readFile(t, conf), `"brief"`, `"guide"`))
	writeFile(t, state, strings.ReplaceAll(readFile(t, state), `"brief@user"`, `"guide@user"`))
	var m struct{ Records []struct{ Path string } }
	if err := json.Unmarshal([]byte(readFile(t, state)), &m); err != nil {
		t.Fatal(err)
	}
	for _, r := range m.Records {
		files = append(files, r.Path)
	}
	if len(files) == 0 {
		t.Fatal("nothing installed")
	}
	return conf, state, files
}

// savedRemoval is the saved list of runtimes the guide was removed from.
func savedRemoval(t *testing.T, conf string) []string {
	t.Helper()
	var doc struct {
		Removed []string `json:"guideRemovedFrom"`
	}
	if err := json.Unmarshal([]byte(readFile(t, conf)), &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Removed
}

// addRemoval records an earlier removal of the guide in an existing configuration.
func addRemoval(t *testing.T, conf string) {
	t.Helper()
	writeFile(t, conf, strings.Replace(readFile(t, conf), "{", `{"guideRemovedFrom": ["pi"],`, 1))
}

func TestUninstallGuideIsRemembered(t *testing.T) {
	for _, c := range []struct {
		name string
		args []string
		want []string
	}{
		{"one runtime", []string{"uninstall", "guide", "--runtime", "codex", "--yes"}, []string{"codex"}},
		{"every runtime", []string{"uninstall", "guide", "--yes"}, []string{"claude", "codex"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			conf, _, _ := seedGuide(t, sandbox(t), "claude", "codex")
			runWant(t, 0, c.args...)
			if got := savedRemoval(t, conf); !slices.Equal(got, c.want) {
				t.Errorf("removed = %v, want %v", got, c.want)
			}
		})
	}
}

func TestUninstallEditedGuideIsRemembered(t *testing.T) {
	home := sandbox(t)
	conf, _, files := seedGuide(t, home, "claude")
	writeFile(t, files[0], "edited\n")
	runWant(t, 3, "uninstall", "guide", "--yes")
	if readFile(t, files[0]) != "edited\n" {
		t.Error("edited file was not kept")
	}
	if cat := savedCatalog(t, home); len(cat) != 0 {
		t.Errorf("catalog = %v", cat)
	}
	if got := savedRemoval(t, conf); !slices.Equal(got, []string{"claude"}) {
		t.Errorf("removed = %v", got)
	}
}

func TestUninstallGuideDryRunChangesNothing(t *testing.T) {
	for _, records := range []bool{true, false} {
		t.Run(fmt.Sprintf("records=%v", records), func(t *testing.T) {
			conf, state, _ := seedGuide(t, sandbox(t), "claude")
			if !records {
				if err := os.Remove(state); err != nil {
					t.Fatal(err)
				}
			}
			before := readFile(t, conf)
			var manifestBefore string
			if records {
				manifestBefore = readFile(t, state)
			}
			runWant(t, 0, "uninstall", "guide", "--dry-run")
			if readFile(t, conf) != before {
				t.Error("config changed")
			}
			if records && readFile(t, state) != manifestBefore || !records && exists(state) {
				t.Error("manifest changed")
			}
		})
	}
}

func TestFullUninstallForgetsGuideRemoval(t *testing.T) {
	t.Run("installed", func(t *testing.T) {
		conf, _, _ := seedGuide(t, sandbox(t), "claude")
		addRemoval(t, conf)
		runWant(t, 0, "uninstall", "--yes")
		if got := savedRemoval(t, conf); got != nil {
			t.Errorf("removed = %v", got)
		}
	})
	t.Run("never sets it", func(t *testing.T) {
		conf, _, files := seedGuide(t, sandbox(t), "claude")
		runWant(t, 0, "uninstall", "--yes")
		if got := savedRemoval(t, conf); got != nil || exists(files[0]) {
			t.Errorf("removed = %v, file = %v", got, exists(files[0]))
		}
	})
	t.Run("nothing installed", func(t *testing.T) {
		conf := filepath.Join(sandbox(t), ".config/agent-config/config.json")
		writeFile(t, conf, "{\"version\": 1}\n")
		addRemoval(t, conf)
		before := readFile(t, conf)
		runWant(t, 0, "uninstall", "--dry-run")
		if readFile(t, conf) != before {
			t.Error("dry run changed config")
		}
		runWant(t, 0, "uninstall", "--yes")
		if got := savedRemoval(t, conf); got != nil {
			t.Errorf("removed = %v", got)
		}
	})
}

func TestUninstallGuideWithUnreadableConfig(t *testing.T) {
	conf, state, files := seedGuide(t, sandbox(t), "claude")
	writeFile(t, conf, "{broken")
	before := readFile(t, state)
	runWant(t, 1, "uninstall", "guide", "--yes")
	if readFile(t, conf) != "{broken" || readFile(t, state) != before || !exists(files[0]) {
		t.Error("something changed")
	}
}

func TestUninstallLastOtherItemNotesDefaultStays(t *testing.T) {
	withDefaultItem(t, "commit")
	for _, asJSON := range []bool{false, true} {
		t.Run(fmt.Sprintf("json=%v", asJSON), func(t *testing.T) {
			home := sandbox(t)
			runWant(t, 0, "install", "continue", "--runtime", "claude", "--yes")
			args := []string{"uninstall", "continue", "--yes"}
			if asJSON {
				args = append(args, "--json")
			}
			out, _ := runWant(t, 0, args...)
			if asJSON {
				if d := parsePlan(t, out); !strings.Contains(strings.Join(d.Notes, "\n"), "agi uninstall commit") {
					t.Errorf("json = %s", out)
				}
			} else if !strings.Contains(out, "note ") || !strings.Contains(out, "agi uninstall commit") {
				t.Errorf("stdout = %s", out)
			}
			if cat := savedCatalog(t, home); len(cat) != 1 || cat[0]["item"] != "commit" {
				t.Errorf("catalog = %v", cat)
			}
			if !exists(filepath.Join(home, ".claude/skills/commit/SKILL.md")) {
				t.Error("commit skill removed")
			}
		})
	}
}
