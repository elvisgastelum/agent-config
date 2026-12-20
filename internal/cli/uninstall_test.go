package cli

import (
	"os"
	"path/filepath"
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
