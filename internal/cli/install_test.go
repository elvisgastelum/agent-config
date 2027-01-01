package cli

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	_ "github.com/elvisgastelum/agent-config/internal/items/all"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/ops"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/startup"
	"github.com/elvisgastelum/agent-config/internal/tiers"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// sandbox points the process environment at a fresh home and returns it.
func sandbox(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // the home directory on Windows (paths.Windows)
	t.Setenv("NO_COLOR", "1")
	t.Setenv("PATH", t.TempDir())
	for _, k := range []string{
		"XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME", "CLAUDE_CONFIG_DIR", "CODEX_HOME",
		"PI_CODING_AGENT_DIR", "OPENCODE_CONFIG_DIR", "FORCE_COLOR", "TERM",
	} {
		t.Setenv(k, "")
	}
	return home
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func writeFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// runWant runs the command and fails unless it exits with want.
func runWant(t *testing.T, want int, args ...string) (string, string) {
	t.Helper()
	code, out, errs := run(args...)
	if code != want {
		t.Fatalf("%v: code = %d, want %d\nstdout:\n%s\nstderr:\n%s", args, code, want, out, errs)
	}
	return out, errs
}

// savedCatalog is the catalog array of the saved config.
func savedCatalog(t *testing.T, home string) []map[string]any {
	t.Helper()
	var cfg struct {
		Catalog []map[string]any `json:"catalog"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(home, ".config/agent-config/config.json"))), &cfg); err != nil {
		t.Fatal(err)
	}
	return cfg.Catalog
}

type planDoc struct {
	Plan []struct {
		Runtime, Component, Item, Label, Path, Action, Reason string
	} `json:"plan"`
	Applied bool     `json:"applied"`
	Notes   []string `json:"notes"`
	Errors  []any    `json:"errors"`
}

func parsePlan(t *testing.T, out string) planDoc {
	t.Helper()
	var d planDoc
	if err := json.Unmarshal([]byte(out), &d); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	return d
}

func TestInstallAliasIsInstall(t *testing.T) {
	home := sandbox(t)
	plan, _ := runWant(t, 0, "i", "--runtime", "codex", "--dry-run", "--json")
	again, _ := runWant(t, 0, "install", "--runtime", "codex", "--dry-run", "--json")
	if plan != again {
		t.Errorf("i and install differ:\n%s\n%s", plan, again)
	}
	runWant(t, 0, "apply", "kaneo", "--runtime", "claude", "--url", "https://k.example.com", "--yes")
	if !exists(filepath.Join(home, ".claude/skills/kaneo-work-tracking/SKILL.md")) {
		t.Error("kaneo skill not installed")
	}
}

func TestInstallUninstallRoundTripJSON(t *testing.T) {
	home := sandbox(t)
	out, _ := runWant(t, 0, "install", "--runtime", "claude", "--model", "claude:deep=claude-opus-5-6", "--yes", "--json")
	d := parsePlan(t, out)
	if !d.Applied || len(d.Plan) == 0 || d.Notes == nil || d.Errors == nil {
		t.Errorf("applied doc = %+v", d)
	}
	if !strings.Contains(out, "\n  \"plan\": [\n    {\n      \"runtime\": \"claude\",\n      \"component\": ") {
		t.Errorf("unexpected JSON layout:\n%s", out[:200])
	}
	if !strings.Contains(readFile(t, filepath.Join(home, ".claude/agents/ladder-read-deep.md")), "model: claude-opus-5-6") {
		t.Error("model flag not applied")
	}
	cat := savedCatalog(t, home)
	if len(cat) != 1 || cat[0]["item"] != "model-ladder" {
		t.Errorf("catalog = %v", cat)
	}

	out, _ = runWant(t, 0, "uninstall", "--yes", "--json")
	var removed struct {
		Results []struct{ Path, Label, Outcome string } `json:"results"`
	}
	if err := json.Unmarshal([]byte(out), &removed); err != nil || len(removed.Results) == 0 {
		t.Fatalf("results = %v, %v", removed, err)
	}
	if exists(filepath.Join(home, ".claude/agents/ladder-read-deep.md")) {
		t.Error("agent file left behind")
	}
}

func TestInstallDryRunWritesNothing(t *testing.T) {
	home := sandbox(t)
	out, _ := runWant(t, 0, "install", "--runtime", "codex", "--dry-run")
	if !strings.Contains(out, "ladder-read-fast") || !strings.Contains(out, "\n\n") || !strings.HasSuffix(out, " change(s) (dry run).\n") {
		t.Errorf("stdout = %s", out)
	}
	if !strings.HasPrefix(out, "Codex\n  create    ") {
		t.Errorf("plan layout: %q", out[:60])
	}
	if exists(filepath.Join(home, ".codex")) || exists(filepath.Join(home, ".config/agent-config/config.json")) {
		t.Error("dry run wrote files")
	}
}

func TestInstallRefusesWithoutYes(t *testing.T) {
	home := sandbox(t)
	_, errs := runWant(t, 2, "install", "--runtime", "claude")
	if !strings.Contains(errs, "\n\nerror: refusing to apply without --yes outside a terminal.\n") || !strings.HasPrefix(errs, "Claude Code\n") {
		t.Errorf("stderr = %s", errs)
	}
	if exists(filepath.Join(home, ".claude")) {
		t.Error("refused install wrote files")
	}
}

func TestInstallUsageErrors(t *testing.T) {
	sandbox(t)
	for _, args := range [][]string{
		{"install", "--runtime", "vim"},
		{"install", "--model", "claude:huge=x"},
		{"install", "--model", "nonsense"},
		{"install", "--effort", "claude:fast=max"},
		{"install", "--review", "review-risk=deep"},
		{"install", "--min-lines", "0"},
		{"install", "--component", "bogus"},
		{"frobnicate"},
		{},
	} {
		code, _, errs := run(args...)
		if code != ExitUsage {
			t.Errorf("%v: code = %d", args, code)
		}
		if len(args) > 0 && !strings.HasPrefix(errs, "error: ") {
			t.Errorf("%v: stderr = %q", args, errs)
		}
	}
	_, errs := runWant(t, 2, "install", "--bogus")
	want := "error: Unknown option '--bogus'. To specify a positional argument starting with a '-', place it at the end of the command after '--', as in '-- \"--bogus\"\n" +
		"A task that starts with - goes after --, e.g. agent-config run delegate read -- \"- item\".\n" +
		"Run agent-config --help for usage.\n" +
		"Read the guide: agi guide install\n"
	if errs != want {
		t.Errorf("stderr = %q", errs)
	}
	_, errs = runWant(t, 2, "install", "--runtime", "claude", "--url", "https://kaneo.example.com")
	if errs != "error: --url only applies to install (or apply) <item>\n"+usageTailFor("install") {
		t.Errorf("stderr = %q", errs)
	}
	_, errs = runWant(t, 2, "install", "--binary", "x")
	if !strings.HasPrefix(errs, "error: --binary only applies to run fix-claude-code\n") {
		t.Errorf("stderr = %q", errs)
	}
	_, errs = runWant(t, 2, "install", "--tier", "fast")
	if !strings.HasPrefix(errs, "error: --tier only applies to run delegate\n") {
		t.Errorf("stderr = %q", errs)
	}
}

// The removed review flag and component are refused before anything is written.
func TestInstallRefusesTheRemovedReviewOptions(t *testing.T) {
	home := sandbox(t)
	walk := func() []string {
		var out []string
		err := filepath.WalkDir(home, func(p string, _ fs.DirEntry, err error) error {
			out = append(out, p)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	before := walk()
	flag := "error: --review was removed: agi no longer sets the models of other review agents\n"
	component := "error: component \"review-models\" was removed: agi no longer sets the models of other review agents\n"
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"install", "--review", "review-risk=deep"}, flag},
		{[]string{"install", "model-ladder", "--yes", "--runtime", "claude", "--review=review-risk=deep"}, flag},
		{[]string{"install", "--component=review-models"}, component},
		{[]string{"install", "model-ladder", "--yes", "--runtime", "claude", "--component=review-models"}, component},
	} {
		if _, errs := runWant(t, ExitUsage, c.args...); !strings.HasPrefix(errs, c.want) {
			t.Errorf("%v: stderr = %q", c.args, errs)
		}
		if after := walk(); !slices.Equal(after, before) {
			t.Errorf("%v: home = %v, want %v", c.args, after, before)
		}
	}
	if help, _ := runWant(t, ExitOK, "install", "--help"); strings.Contains(help, "--review ") {
		t.Errorf("help has the removed flag:\n%s", help)
	}
}

// A second item is refused before anything is read or written, not dropped without a word.
func TestInstallAndUninstallTakeOneItem(t *testing.T) {
	home := sandbox(t)
	for _, c := range [][]string{
		{"install", "commit", "brief", "--runtime", "claude", "--yes"},
		{"i", "commit", "brief", "--dry-run", "--json"},
		{"uninstall", "commit", "brief", "--yes"},
	} {
		name := c[0]
		if name == "i" {
			name = "install"
		}
		out, errs := runWant(t, ExitUsage, c...)
		want := "error: " + name + " takes one item at a time, not 2: commit, brief\n" + usageTailFor(name)
		if out != "" || errs != want {
			t.Errorf("%v: stdout = %q, stderr = %q, want %q", c, out, errs, want)
		}
	}
	if exists(filepath.Join(home, ".claude")) || exists(paths.FromOS().ConfigPath()) {
		t.Error("something was written")
	}
	runWant(t, ExitOK, "install", "commit", "--runtime", "claude", "--yes")
	runWant(t, ExitUsage, "uninstall", "commit", "brief", "--yes")
	if !exists(filepath.Join(home, ".claude", "skills", "commit", "SKILL.md")) {
		t.Error("the refused uninstall removed the first item")
	}
	runWant(t, ExitOK, "uninstall", "commit", "--yes")
}

func TestInstallKaneoRoundTrip(t *testing.T) {
	home := sandbox(t)
	args := []string{"install", "kaneo", "--runtime", "claude", "--url", "https://k.example.com/"}
	out, _ := runWant(t, 0, append(args, "--dry-run")...)
	if !strings.Contains(out, "kaneo skill kaneo-work-tracking") || exists(filepath.Join(home, ".claude")) {
		t.Errorf("dry run: %s", out)
	}
	out, _ = runWant(t, 0, append(args, "--yes", "--json")...)
	if !parsePlan(t, out).Applied {
		t.Error("not applied")
	}
	if !strings.Contains(readFile(t, filepath.Join(home, ".claude/skills/kaneo-work-tracking/SKILL.md")), "kaneo-scribe") {
		t.Error("skill lacks kaneo-scribe")
	}
	var mcp struct {
		McpServers map[string]struct{ URL string } `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(home, ".claude.json"))), &mcp); err != nil {
		t.Fatal(err)
	}
	if got := mcp.McpServers["kaneo"].URL; got != "https://k.example.com/api/mcp" {
		t.Errorf("mcp url = %q", got)
	}
	if exists(filepath.Join(home, ".claude/agents/ladder-read-fast.md")) {
		t.Error("the ladder was installed along with kaneo")
	}
	cat := savedCatalog(t, home)
	settings, _ := cat[0]["settings"].(map[string]any)
	if len(cat) != 1 || settings["url"] != "https://k.example.com" {
		t.Errorf("catalog = %v", cat)
	}
	// Re-running reuses the saved URL and changes nothing.
	out, _ = runWant(t, 0, "install", "kaneo", "--yes", "--json")
	if parsePlan(t, out).Applied {
		t.Error("repeat applied changes")
	}
	runWant(t, 0, "uninstall", "kaneo", "--yes", "--json")
	if exists(filepath.Join(home, ".claude/skills/kaneo-work-tracking/SKILL.md")) || exists(filepath.Join(home, ".claude.json")) {
		t.Error("kaneo files left behind")
	}
	if cat := savedCatalog(t, home); len(cat) != 0 {
		t.Errorf("catalog = %v", cat)
	}
}

func TestInstallKaneoNeedsURLAndWarnsOnHTTP(t *testing.T) {
	sandbox(t)
	_, errs := runWant(t, 2, "install", "kaneo", "--runtime", "claude", "--yes")
	if !strings.HasPrefix(errs, "error: kaneo needs --url <") {
		t.Errorf("stderr = %q", errs)
	}
	_, errs = runWant(t, 0, "install", "kaneo", "--runtime", "claude", "--url", "http://k.example.com", "--dry-run")
	if !strings.Contains(errs, "agent-config: warning: ") || !strings.Contains(errs, "not https") {
		t.Errorf("stderr = %q", errs)
	}
}

func TestInstallModelLadderOnlyKeepsKaneo(t *testing.T) {
	home := sandbox(t)
	runWant(t, 0, "install", "kaneo", "--runtime", "claude", "--url", "https://k.example.com", "--yes")
	out, _ := runWant(t, 0, "install", "model-ladder", "--runtime", "claude", "--model", "claude:deep=claude-opus-5-6", "--yes", "--json")
	for _, p := range parsePlan(t, out).Plan {
		if p.Item != "model-ladder@user" && !strings.Contains(p.Label, "hook shim") {
			t.Errorf("plan has %s", p.Item)
		}
	}
	runWant(t, 0, "uninstall", "model-ladder", "--yes")
	if exists(filepath.Join(home, ".claude/agents/ladder-read-fast.md")) || !exists(filepath.Join(home, ".claude/skills/kaneo-work-tracking/SKILL.md")) {
		t.Error("uninstall model-ladder touched the wrong item")
	}
	cat := savedCatalog(t, home)
	if len(cat) != 1 || cat[0]["item"] != "track" {
		t.Errorf("catalog = %v", cat)
	}
}

func TestBareInstallPlansLadderFirst(t *testing.T) {
	sandbox(t)
	runWant(t, 0, "install", "kaneo", "--runtime", "claude", "--url", "https://k.example.com", "--yes")
	runWant(t, 0, "install", "model-ladder", "--runtime", "claude", "--yes")
	out, _ := runWant(t, 0, "install", "--dry-run", "--json")
	plan := parsePlan(t, out).Plan
	firstKaneo := -1
	for i, p := range plan {
		if p.Item == "track@user" {
			firstKaneo = i
			break
		}
	}
	if plan[0].Item != "model-ladder@user" || firstKaneo <= 0 {
		t.Fatalf("order: first=%s kaneo at %d", plan[0].Item, firstKaneo)
	}
	for _, p := range plan[firstKaneo:] {
		if p.Item != "track@user" {
			t.Errorf("%s after kaneo", p.Item)
		}
	}
}

func TestBareInstallNothingSaved(t *testing.T) {
	home := sandbox(t)
	_, errs := runWant(t, 2, "install", "--yes")
	if !strings.Contains(errs, "agent-config install model-ladder") || !strings.HasSuffix(errs, usageTailFor("install")) {
		t.Errorf("stderr = %q", errs)
	}
	if exists(filepath.Join(home, ".claude")) {
		t.Error("wrote files")
	}
}

func TestLadderRefusesProjectAndURL(t *testing.T) {
	home := sandbox(t)
	_, errs := runWant(t, 2, "install", "model-ladder", "--project", home, "--runtime", "claude")
	if !strings.Contains(errs, "user scope only") {
		t.Errorf("stderr = %q", errs)
	}
	_, errs = runWant(t, 2, "install", "model-ladder", "--url", "https://k.example.com", "--runtime", "claude")
	if !strings.Contains(errs, "--url does not apply to model-ladder") {
		t.Errorf("stderr = %q", errs)
	}
	if exists(filepath.Join(home, ".config/agent-config/config.json")) {
		t.Error("config saved after a refusal")
	}
}

func TestCatalogUsageErrors(t *testing.T) {
	home := sandbox(t)
	_, errs := runWant(t, 2, "install", "nope", "--runtime", "claude")
	if !strings.Contains(errs, `unknown catalog item "nope"; available: `) {
		t.Errorf("stderr = %q", errs)
	}
	_, errs = runWant(t, 2, "install", "kaneo", "--runtime", "claude", "--url", "ftp://x")
	if !strings.Contains(errs, "--url expects a value like ") {
		t.Errorf("stderr = %q", errs)
	}
	_, errs = runWant(t, 2, "install", "kaneo", "--model", "claude:fast=x")
	if !strings.Contains(errs, "--model configures the model ladder; run `agent-config install model-ladder`") {
		t.Errorf("stderr = %q", errs)
	}
	_, errs = runWant(t, 2, "install", "kaneo", "--project", filepath.Join(home, "missing"), "--runtime", "claude")
	if !strings.Contains(errs, "is not a directory") {
		t.Errorf("stderr = %q", errs)
	}
	_, errs = runWant(t, 2, "install", "bypass-permissions", "--project", home, "--runtime", "claude")
	if !strings.Contains(errs, "installs at user scope only; drop --project") {
		t.Errorf("stderr = %q", errs)
	}
	_, errs = runWant(t, 2, "install", "statusline", "--runtime", "codex")
	if !strings.Contains(errs, "statusline supports only claude") {
		t.Errorf("stderr = %q", errs)
	}
}

func TestInstallKaneoProjectReusesUserURL(t *testing.T) {
	home := sandbox(t)
	repo := t.TempDir()
	runWant(t, 0, "install", "kaneo", "--runtime", "claude", "--url", "https://k.example.com", "--yes")
	runWant(t, 0, "install", "kaneo", "--project", repo, "--runtime", "claude", "--yes")
	if !exists(filepath.Join(repo, ".claude/skills/kaneo-work-tracking/SKILL.md")) {
		t.Error("project copy missing")
	}
	var found bool
	for _, e := range savedCatalog(t, home) {
		if e["project"] == repo {
			found = true
			if s, _ := e["settings"].(map[string]any); s["url"] != "https://k.example.com" {
				t.Errorf("settings = %v", s)
			}
		}
	}
	if !found {
		t.Error("project entry not saved")
	}
}

func TestInstallZeroChangesIsNotApplied(t *testing.T) {
	sandbox(t)
	runWant(t, 0, "install", "commit", "--runtime", "claude", "--yes")
	out, _ := runWant(t, 0, "install", "commit", "--runtime", "claude", "--yes")
	if !strings.HasSuffix(out, "0 change(s).\n") {
		t.Errorf("stdout = %q", out[len(out)-40:])
	}
}

// After an upgrade that changes no file, install alone must clear doctor's version warning.
func TestInstallZeroChangesClearsVersionWarning(t *testing.T) {
	contentEnv(t)
	project := t.TempDir()
	withVersion(t, "0.34.0")
	runWant(t, 0, "install", "commit", "--runtime", "claude", "--yes")
	runWant(t, 0, "install", "commit", "--runtime", "claude", "--project", project, "--yes")
	version.Version = "0.35.0"
	// Otherwise the start-up re-apply would stamp the records before install could.
	if err := startup.WriteMarker(paths.FromOS(), "0.35.0"); err != nil {
		t.Fatal(err)
	}
	manifestFile := paths.FromOS().StatePaths().Manifest
	before := readFile(t, manifestFile)
	runWant(t, 0, "install", "--dry-run")
	if readFile(t, manifestFile) != before {
		t.Error("dry run changed the manifest")
	}
	// doctor can fail on the sandbox's missing tools, so only its output counts.
	if _, out, _ := run("doctor"); !strings.Contains(out, "installed by another version (0.34.0)") {
		t.Errorf("doctor before = %s", out)
	}
	// Nothing to apply, so no --yes is needed outside a terminal.
	out, _ := runWant(t, 0, "install")
	if !strings.HasSuffix(out, "0 change(s).\n") {
		t.Errorf("stdout = %q", out)
	}
	if _, out, _ := run("doctor"); !strings.Contains(out, "all at 0.35.0") {
		t.Errorf("doctor after = %s", out)
	}
}

// A teammate re-applied a committed project install with a newer version and this machine pulled it:
// install takes the new content over, and a file the user edited is still reported.
func TestInstallAfterPullOfNewerProjectInstall(t *testing.T) {
	contentEnv(t)
	project := t.TempDir()
	runWant(t, 0, "install", "commit", "--runtime", "claude", "--project", project, "--yes")
	manifestFile := paths.FromOS().StatePaths().Manifest
	m, err := manifest.Load(manifestFile)
	if err != nil {
		t.Fatal(err)
	}
	// The record as an older version left it: the file it wrote had other content.
	var skill string
	for _, r := range m.Records {
		if r.Kind == manifest.KindFile && strings.HasPrefix(r.Path, project) {
			older := ops.Sha256("an older version's text\n")
			r.Sha, skill = &older, r.Path
		}
	}
	if skill == "" {
		t.Fatal("no project file")
	}
	if err := manifest.Save(manifestFile, m); err != nil {
		t.Fatal(err)
	}
	body := readFile(t, skill)
	drifted := func() bool {
		t.Helper()
		out, _ := runWant(t, 0, "status", "--json")
		// doctor can fail on the sandbox's missing tools, so only its output counts.
		_, doc, _ := run("doctor")
		inStatus, inDoctor := strings.Contains(out, `"drifted"`), strings.Contains(doc, "changed or missing")
		if inStatus != inDoctor {
			t.Errorf("status and doctor differ:\n%s\n%s", out, doc)
		}
		return inStatus
	}
	if !drifted() {
		t.Fatal("the old record is not reported")
	}
	runWant(t, 0, "install", "--dry-run")
	if !drifted() {
		t.Error("a dry run wrote the record")
	}
	if out, _ := runWant(t, 0, "install"); !strings.HasSuffix(out, "0 change(s).\n") {
		t.Errorf("stdout = %q", out)
	}
	if drifted() {
		t.Error("still reported after install")
	}
	if readFile(t, skill) != body {
		t.Error("install wrote the file")
	}

	if err := os.WriteFile(skill, []byte(body+"my line\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, _ := runWant(t, 0, "install", "--dry-run"); !strings.Contains(out, "edited since install") {
		t.Errorf("stdout = %q", out)
	}
	if !drifted() {
		t.Error("an edited file is not reported")
	}
}

func TestInstallReplacesExistingFileAndReports(t *testing.T) {
	home := sandbox(t)
	skill := filepath.Join(home, ".claude/skills/commit/SKILL.md")
	writeFile(t, skill, "old\n")
	out, _ := runWant(t, 0, "install", "commit", "--runtime", "claude", "--yes")
	if !strings.Contains(out, "\nApplied ") || !strings.Contains(out, " change(s). Restart running agent sessions to load them.\n") {
		t.Errorf("stdout tail: %q", out[len(out)-120:])
	}
	if !strings.Contains(out, "  update    commit skill commit "+filepath.FromSlash("~/.claude/skills/commit/SKILL.md")+"\n") {
		t.Errorf("no update line in:\n%s", out)
	}
}

func TestHookFailsClosed(t *testing.T) {
	home := sandbox(t)
	for name, want := range map[string]string{
		"whatever": "error: unknown hook \"whatever\" (known: brief-guard, commit-guard, planning-guard, prd-guard, read-guard, sprint-guard, inbox-checkpoint, inbox-prompt, inbox-start, inbox-stop)\n",
	} {
		withStdin(t, "{}")
		if _, errs := runWant(t, 2, "run", "hook", name); errs != want {
			t.Errorf("%s: stderr = %q", name, errs)
		}
	}
	runWant(t, 2, "run", "hook")
	// read-guard runs and fails open: no input, no decision, exit 0.
	withStdin(t, "")
	if out, errs := runWant(t, 0, "run", "hook", "read-guard"); out != "" || errs != "" {
		t.Errorf("read-guard on empty stdin: stdout %q stderr %q", out, errs)
	}
	if entries, _ := os.ReadDir(home); len(entries) != 0 {
		t.Errorf("agi run hook wrote under HOME: %v", entries)
	}
}

func removeAll(path string) error { return os.RemoveAll(path) }

func TestUnchangedHookShimIsHidden(t *testing.T) {
	sandbox(t)
	runWant(t, 0, "install", "model-ladder", "--runtime", "claude", "--yes")
	runWant(t, 0, "install", "kaneo", "--runtime", "claude", "--url", "https://k.example.com", "--yes")
	// Kaneo has no hook entry: its unchanged re-plan shows no shim line, in text or JSON.
	out, _ := runWant(t, 0, "install", "kaneo", "--dry-run")
	if strings.Contains(out, "hook shim") {
		t.Errorf("text shows the shim:\n%s", out)
	}
	out, _ = runWant(t, 0, "install", "kaneo", "--dry-run", "--json")
	if strings.Contains(out, "agi-hook-shim") || strings.Contains(out, "hook shim") {
		t.Errorf("json shows the shim:\n%s", out)
	}
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no unchanged sh hook shim line in the model-ladder re-plan (an .exe launcher replaces the shim)")
	}
	// The ladder has a hook entry, so its unchanged shim stays.
	out, _ = runWant(t, 0, "install", "model-ladder", "--dry-run")
	if !strings.Contains(out, "unchanged hook shim") {
		t.Errorf("shim hidden alongside a hook entry:\n%s", out)
	}
}

func TestVersionFlagAfterCommand(t *testing.T) {
	sandbox(t)
	for _, args := range [][]string{{"install", "--version"}, {"uninstall", "-v"}, {"install", "--version", "--yes"}} {
		out, _ := runWant(t, 0, args...)
		if out != version.Version+"\n" {
			t.Errorf("%v: stdout = %q", args, out)
		}
	}
	out, _ := runWant(t, 0, "install", "--version", "--json")
	if out != "{\n  \"version\": \""+version.Version+"\"\n}\n" {
		t.Errorf("stdout = %q", out)
	}
}

func TestBooleanFlagRefusesValue(t *testing.T) {
	sandbox(t)
	for args, want := range map[string]string{
		"--yes=false": "Option '-y, --yes' does not take an argument",
		"--dry-run=1": "Option '--dry-run' does not take an argument",
		"--json=true": "Option '--json' does not take an argument",
	} {
		_, errs := runWant(t, 2, "install", args)
		if errs != "error: "+want+"\n"+parseArgsHint+"\n"+usageTailFor("install") {
			t.Errorf("%s: stderr = %q", args, errs)
		}
	}
}

// oldSavedLadder installs the ladder on Claude, OpenCode and Pi with the 5.5 sonnet and opus
// models and then removes the migrations marker, leaving what a pre-0.32 install saved.
func oldSavedLadder(t *testing.T, home string) string {
	t.Helper()
	runWant(t, 0, "install", "model-ladder", "--runtime", "claude", "--runtime", "opencode", "--runtime", "pi",
		"--model", "claude:balanced=claude-sonnet-5-5", "--model", "claude:deep=claude-opus-5-5",
		"--model", "opencode:balanced=anthropic/claude-sonnet-5-5", "--model", "opencode:deep=anthropic/claude-opus-5-5",
		"--model", "pi:balanced=anthropic/claude-sonnet-5-5", "--model", "pi:deep=anthropic/claude-opus-5-5", "--yes")
	marker := filepath.Join(home, ".config/agent-config/migrations.json")
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(home, ".config/agent-config/config.json")
	if !strings.Contains(readFile(t, cfg), "claude-sonnet-5-5") {
		t.Fatal("seed config has no 5.5 model")
	}
	return marker
}

func TestInstallMovesSaved55Defaults(t *testing.T) {
	home := sandbox(t)
	marker := oldSavedLadder(t, home)
	runWant(t, 0, "install", "--yes")
	agent := func(dir, rung string) string {
		return readFile(t, filepath.Join(home, dir, "ladder-read-"+rung+".md"))
	}
	for _, c := range []struct{ dir, prefix string }{
		{".claude/agents", ""}, {".config/opencode/agents", "anthropic/"}, {".pi/agent/agents", "anthropic/"},
	} {
		if got := agent(c.dir, "balanced"); !strings.Contains(got, "model: "+c.prefix+"claude-sonnet-5-6") {
			t.Errorf("%s balanced lacks sonnet 5-6:\n%s", c.dir, got)
		}
		if got := agent(c.dir, "deep"); !strings.Contains(got, "model: "+c.prefix+"claude-opus-5-6") {
			t.Errorf("%s deep lacks opus 5-6:\n%s", c.dir, got)
		}
		if got := agent(c.dir, "fast"); !strings.Contains(got, "model: "+c.prefix+"claude-haiku-5-5") {
			t.Errorf("%s fast lost haiku 5-5:\n%s", c.dir, got)
		}
	}
	cfg := readFile(t, filepath.Join(home, ".config/agent-config/config.json"))
	if strings.Contains(cfg, "sonnet-5-5") || strings.Contains(cfg, "opus-5-5") || !strings.Contains(cfg, "claude-sonnet-5-6") {
		t.Errorf("config not moved:\n%s", cfg)
	}
	if !exists(marker) {
		t.Error("migrations.json was not written")
	}
}

func TestInstallExplicit55ModelSurvivesMove(t *testing.T) {
	home := sandbox(t)
	marker := oldSavedLadder(t, home)
	runWant(t, 0, "install", "--model", "claude:balanced=claude-sonnet-5-5", "--yes")
	if got := readFile(t, filepath.Join(home, ".claude/agents/ladder-read-balanced.md")); !strings.Contains(got, "model: claude-sonnet-5-5") {
		t.Errorf("balanced agent lost the explicit 5-5:\n%s", got)
	}
	if got := readFile(t, filepath.Join(home, ".claude/agents/ladder-read-deep.md")); !strings.Contains(got, "model: claude-opus-5-6") {
		t.Errorf("deep agent not moved:\n%s", got)
	}
	cfg := readFile(t, filepath.Join(home, ".config/agent-config/config.json"))
	if !strings.Contains(cfg, `"claude-sonnet-5-5"`) {
		t.Errorf("config lost the explicit 5-5:\n%s", cfg)
	}
	if !exists(marker) {
		t.Error("migrations.json was not written")
	}
}

// withExperimentalItem registers an experimental item for the test only.
func withExperimentalItem(t *testing.T, id string) {
	t.Helper()
	t.Cleanup(catalog.RegisterTemporary(catalog.Item{
		ID:       id,
		Maturity: catalog.MaturityExperimental,
		Ops:      func(catalog.Context, config.Entry, tiers.Runtime) []manifest.Op { return nil },
	}))
}

func TestInstallExperimentalItemOnStableIsRefused(t *testing.T) {
	home := sandbox(t)
	withExperimentalItem(t, "cli-fake-experimental")
	t.Cleanup(catalog.SetChannel("stable"))
	code, _, errs := run("install", "cli-fake-experimental", "--runtime", "claude")
	if code != ExitUsage || !strings.Contains(errs, "agent-config self-update --channel experimental") {
		t.Errorf("code = %d, stderr = %q", code, errs)
	}
	if _, err := os.Stat(filepath.Join(home, ".config/agent-config/config.json")); err == nil {
		t.Error("a config was saved")
	}
}

func withDefaultItem(t *testing.T, id string) {
	t.Helper()
	old := app.DefaultItem
	app.DefaultItem = id
	t.Cleanup(func() { app.DefaultItem = old })
}

// homeFiles is every path under home.
func homeFiles(t *testing.T, home string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(home, func(path string, _ fs.DirEntry, err error) error {
		out = append(out, path)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestInstallNotesDefaultItemOnce(t *testing.T) {
	withDefaultItem(t, "commit")
	home := sandbox(t)
	args := []string{"install", "continue", "--runtime", "claude", "--yes"}
	out, _ := runWant(t, 0, args...)
	if !strings.Contains(out, "note ") || !strings.Contains(out, "agi uninstall commit") {
		t.Errorf("stdout = %s", out)
	}
	if cat := savedCatalog(t, home); len(cat) != 2 || cat[1]["item"] != "commit" || cat[1]["automatic"] != true {
		t.Errorf("catalog = %v", cat)
	}
	out, _ = runWant(t, 0, args...)
	if strings.Contains(out, "agi uninstall commit") {
		t.Errorf("second run: %s", out)
	}
}

func TestInstallDryRunWithDefaultItemWritesNothing(t *testing.T) {
	withDefaultItem(t, "commit")
	for _, args := range [][]string{
		{"install", "--dry-run"},
		{"install", "continue", "--runtime", "claude", "--dry-run"},
	} {
		home := sandbox(t)
		if err := os.Mkdir(filepath.Join(home, ".claude"), 0o755); err != nil {
			t.Fatal(err)
		}
		before := homeFiles(t, home)
		out, _ := runWant(t, 0, args...)
		if !strings.Contains(out, "skill commit") {
			t.Errorf("%v: plan lacks the default item: %s", args, out)
		}
		if after := homeFiles(t, home); !slices.Equal(after, before) {
			t.Errorf("%v: home = %v", args, after)
		}
	}
}

func TestInstallZeroChangesShowsDefaultNote(t *testing.T) {
	withDefaultItem(t, "commit")
	home := sandbox(t)
	conf := filepath.Join(home, ".config/agent-config/config.json")
	args := []string{"install", "continue", "--runtime", "claude", "--yes"}
	runWant(t, 0, args...)
	writeFile(t, conf, `{"version": 1}`)
	out, _ := runWant(t, 0, args...)
	if !strings.Contains(out, "note ") || !strings.Contains(out, "agi uninstall commit") || !strings.HasSuffix(out, "0 change(s).\n") {
		t.Errorf("stdout = %s", out)
	}
	writeFile(t, conf, `{"version": 1}`)
	out, _ = runWant(t, 0, append(args, "--json")...)
	if d := parsePlan(t, out); d.Applied || !strings.Contains(strings.Join(d.Notes, "\n"), "agi uninstall commit") {
		t.Errorf("json = %s", out)
	}
}

func TestBareInstallAddsDefaultItem(t *testing.T) {
	withDefaultItem(t, "commit")
	home := sandbox(t)
	if err := os.Mkdir(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	runWant(t, 0, "install", "--yes")
	if cat := savedCatalog(t, home); len(cat) != 1 || cat[0]["item"] != "commit" || cat[0]["automatic"] != true {
		t.Errorf("catalog = %v", cat)
	}
	if !exists(filepath.Join(home, ".claude/skills/commit/SKILL.md")) {
		t.Error("commit skill not installed")
	}
}

func TestBareInstallKeepsBrokenConfigWithDefaultItem(t *testing.T) {
	withDefaultItem(t, "commit")
	home := sandbox(t)
	conf := filepath.Join(home, ".config/agent-config/config.json")
	writeFile(t, conf, "{broken")
	if err := os.Mkdir(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	before := homeFiles(t, home)
	if code, out, errs := run("install", "--yes"); code == 0 {
		t.Errorf("code = 0\n%s\n%s", out, errs)
	}
	if readFile(t, conf) != "{broken" || !slices.Equal(homeFiles(t, home), before) {
		t.Error("something changed")
	}
}

// seedPinnedProject is a sandbox with ~/.claude and only a project item, with the marker as the
// self-update of 0.35 and 0.36 leaves it, then makes commit the default of a newer binary. It returns
// HOME and the project item's skill file.
func seedPinnedProject(t *testing.T) (home, skill string) {
	t.Helper()
	home = sandbox(t)
	t.Chdir(t.TempDir())
	project := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	withDefaultItem(t, "")
	withVersion(t, "0.35.0")
	runWant(t, 0, "install", "continue", "--runtime", "claude", "--yes", "--project", project)
	writeFile(t, markerFile(home), `{"format":1,"version":"0.30.0-0"}`)
	app.DefaultItem, version.Version = "commit", "0.36.0"
	return home, filepath.Join(project, ".claude", "skills", "continue", "SKILL.md")
}

func TestInstallAfterOldSelfUpdateWaitsForDefaultItem(t *testing.T) {
	t.Run("the first install --yes is the refresh", func(t *testing.T) {
		home, _ := seedPinnedProject(t)
		runWant(t, 0, "install", "--yes")
		if cat := savedCatalog(t, home); len(cat) != 1 || cat[0]["item"] != "continue" {
			t.Errorf("catalog = %v", cat)
		}
		runWant(t, 0, "install", "--yes")
		if cat := savedCatalog(t, home); len(cat) != 2 || cat[1]["item"] != "commit" || cat[1]["automatic"] != true {
			t.Errorf("catalog = %v", cat)
		}
	})
	t.Run("an install with other flags is typed", func(t *testing.T) {
		home, _ := seedPinnedProject(t)
		runWant(t, 0, "install", "--yes", "--json")
		if cat := savedCatalog(t, home); len(cat) != 2 || cat[1]["item"] != "commit" || cat[1]["automatic"] != true {
			t.Errorf("catalog = %v", cat)
		}
	})
	t.Run("a failed re-apply is not the refresh twice", func(t *testing.T) {
		home, skill := seedPinnedProject(t)
		if err := os.Remove(skill); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(skill, "keep"), "x")
		if code, out, errs := run("install", "--yes"); code == 0 {
			t.Errorf("code = 0\n%s\n%s", out, errs)
		}
		if cat := savedCatalog(t, home); len(cat) != 1 || cat[0]["item"] != "continue" {
			t.Errorf("catalog = %v", cat)
		}
		if m, _, err := startup.ReadMarker(paths.FromOS()); err != nil || m.Version != version.FirstGoVersion {
			t.Errorf("marker = %+v, %v", m, err)
		}
		if err := os.RemoveAll(skill); err != nil {
			t.Fatal(err)
		}
		runWant(t, 0, "install", "--yes")
		if cat := savedCatalog(t, home); len(cat) != 2 || cat[1]["item"] != "commit" || cat[1]["automatic"] != true {
			t.Errorf("catalog = %v", cat)
		}
		if !exists(skill) {
			t.Errorf("%s was not re-applied", skill)
		}
	})
}

// Another start of agi can re-apply and rewrite the pinned marker before self-update's child reads
// it; the variable still tells the child that it is the refresh.
func TestInstallSpawnedBySelfUpdateAfterAnotherStart(t *testing.T) {
	home, skill := seedPinnedProject(t)
	runWant(t, 0, "status")
	if m, _, err := startup.ReadMarker(paths.FromOS()); err != nil || m.Version != version.Version {
		t.Fatalf("status did not rewrite the marker: %+v, %v", m, err)
	}
	t.Setenv(startup.EnvRefresh, "1")
	runWant(t, 0, "install", "--yes")
	if cat := savedCatalog(t, home); len(cat) != 1 || cat[0]["item"] != "continue" || cat[0]["project"] == nil {
		t.Errorf("catalog = %v", cat)
	}
	if exists(filepath.Join(home, ".claude", "skills", "commit")) {
		t.Error("commit was installed")
	}
	if !exists(skill) {
		t.Errorf("%s is missing", skill)
	}
	if got := paths.FromOS().Var(startup.EnvRefresh); got != "" {
		t.Errorf("%s = %q, still set", startup.EnvRefresh, got)
	}
	runWant(t, 0, "install", "--yes")
	if cat := savedCatalog(t, home); len(cat) != 2 || cat[1]["item"] != "commit" || cat[1]["automatic"] != true {
		t.Errorf("catalog = %v", cat)
	}
}

func TestInstallDefaultItemWriteFailureIsANote(t *testing.T) {
	withDefaultItem(t, "commit")
	blocked := func(t *testing.T) {
		t.Helper()
		home := sandbox(t)
		t.Chdir(t.TempDir())
		writeFile(t, filepath.Join(home, ".claude", "CLAUDE.md", "keep"), "x")
	}
	args := []string{"install", "continue", "--runtime", "claude", "--yes"}
	wantNote := func(t *testing.T, text string) {
		t.Helper()
		if !strings.Contains(text, filepath.FromSlash("~/.claude/CLAUDE.md")) || !strings.Contains(text, "agi install commit") {
			t.Errorf("note = %s", text)
		}
	}
	t.Run("text", func(t *testing.T) {
		blocked(t)
		out, _ := runWant(t, 0, args...)
		if !strings.Contains(out, "note ") {
			t.Errorf("stdout = %s", out)
		}
		wantNote(t, out)
	})
	t.Run("json", func(t *testing.T) {
		blocked(t)
		out, _ := runWant(t, 0, append(args, "--json")...)
		d := parsePlan(t, out)
		if len(d.Errors) != 0 {
			t.Errorf("errors = %v", d.Errors)
		}
		wantNote(t, strings.Join(d.Notes, "\n"))
	})
	t.Run("by name", func(t *testing.T) {
		blocked(t)
		if code, out, errs := run("install", "commit", "--runtime", "claude", "--yes"); code == 0 {
			t.Errorf("code = 0\n%s\n%s", out, errs)
		}
	})
}
