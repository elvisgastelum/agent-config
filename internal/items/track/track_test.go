package track_test

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/items/mcp"
	"github.com/elvisgastelum/agent-config/internal/items/track"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/plansettings"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

func TestOutputs(t *testing.T) {
	if err := content.CheckOutputs("track", track.Outputs()); err != nil {
		t.Fatal(err)
	}
}

// box is a home and a code repository in a temporary folder.
type box struct {
	t               *testing.T
	a               *app.App
	home, own, repo string
}

func newBox(t *testing.T) *box {
	t.Helper()
	root := t.TempDir()
	b := &box{t: t, home: filepath.Join(root, "home"), own: filepath.Join(root, "own"), repo: filepath.Join(root, "repo")}
	for _, dir := range []string{b.home, filepath.Join(b.repo, ".git")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	b.a = app.New(paths.New(map[string]string{"HOME": b.home, "USERPROFILE": b.home, "XDG_CONFIG_HOME": b.own, "XDG_STATE_HOME": b.own, "XDG_DATA_HOME": b.own}, paths.Current(), nil))
	b.a.Cwd = root
	return b
}

func (b *box) config() config.Config {
	b.t.Helper()
	cfg, err := b.a.LoadConfig()
	if err != nil {
		b.t.Fatal(err)
	}
	return cfg
}

// install installs an item as the command does; settings may be nil.
func (b *box) install(item, project string, settings map[string]string, runtimes ...string) {
	b.t.Helper()
	if err := b.tryInstall(item, project, settings, runtimes...); err != nil {
		b.t.Fatal(err)
	}
}

func (b *box) tryInstall(item, project string, settings map[string]string, runtimes ...string) error {
	b.t.Helper()
	if len(runtimes) == 0 {
		runtimes = []string{"claude", "opencode", "codex", "pi"}
	}
	o := app.InstallOptions{Runtimes: runtimes, Settings: settings}
	if project != "" {
		o.Project = &project
	}
	cfg := b.config()
	plan, err := b.a.PlanInstall(&cfg, item, o)
	if err != nil {
		return err
	}
	res, err := b.a.Apply(cfg, plan)
	if err == nil && len(res.Errors) > 0 {
		b.t.Fatal(res.Errors)
	}
	return err
}

const kaneoURL = "https://kaneo.example.com"

func (b *box) track(project, mode string, runtimes ...string) {
	b.t.Helper()
	settings := map[string]string{track.Flag: mode}
	if mode == "kaneo" {
		settings["url"] = kaneoURL
	}
	b.install(track.ID, project, settings, runtimes...)
}

func (b *box) uninstall(item, project string, runtimes ...tiers.Runtime) {
	b.t.Helper()
	out, err := b.a.UninstallSelection(app.Selection{Key: catalog.EntryKey(item, project), Runtimes: runtimes}, false)
	if err != nil {
		b.t.Fatal(err)
	}
	if len(out.Kept()) > 0 || len(out.RestoreErrors) > 0 {
		b.t.Fatalf("uninstall of %s kept %v, errors %v", item, out.Kept(), out.RestoreErrors)
	}
}

func (b *box) write(path, text string) {
	b.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		b.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		b.t.Fatal(err)
	}
}

func (b *box) read(path string) string {
	b.t.Helper()
	text, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		b.t.Fatal(err)
	}
	return string(text)
}

// files is the text of every file in the home and the repository.
func (b *box) files() map[string]string {
	b.t.Helper()
	out := map[string]string{}
	for _, dir := range []string{b.home, b.repo} {
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() {
				out[path] = b.read(path)
			}
			return err
		})
		if err != nil {
			b.t.Fatal(err)
		}
	}
	return out
}

func (b *box) settings() string { return b.read(filepath.Join(b.home, ".claude", "settings.json")) }

func (b *box) hooks() []string {
	var out []string
	for _, name := range []string{"inbox-start", "inbox-prompt", "inbox-checkpoint", "inbox-stop"} {
		if strings.Contains(b.settings(), name) {
			out = append(out, name)
		}
	}
	return out
}

// servers are the runtimes that have the agi MCP server at a scope.
func (b *box) servers(project string) []string {
	p := b.a.Paths()
	file := map[string]string{"claude": p.ClaudeJSONPath(), "opencode": filepath.Join(p.OpencodeDir(), "opencode.json"),
		"codex": filepath.Join(p.CodexDir(), "config.toml"), "pi": filepath.Join(p.PiDir(), "mcp.json")}
	if project != "" {
		file = map[string]string{"claude": filepath.Join(project, ".mcp.json"), "opencode": filepath.Join(project, "opencode.json"),
			"codex": filepath.Join(project, ".codex", "config.toml"), "pi": filepath.Join(project, ".pi", "mcp.json")}
	}
	var out []string
	for _, rt := range tiers.Runtimes {
		if text := b.read(file[string(rt)]); strings.Contains(text, `"agi": {`) || strings.Contains(text, "[mcp_servers.agi]") {
			out = append(out, string(rt))
		}
	}
	return out
}

func same(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s: %q, want %q", what, got, want)
	}
}

var everywhere = []string{"claude", "opencode", "codex", "pi"}

// Every mode at both scopes: the setting is saved once, there is one block for it, a second install changes nothing, and
// uninstall leaves what was there before.
func TestInstall(t *testing.T) {
	for _, scope := range []string{"user", "project"} {
		for _, m := range plansettings.Modes() {
			t.Run(scope+" "+m.Name, func(t *testing.T) {
				b := newBox(t)
				project := ""
				if scope == "project" {
					project = b.repo
					b.write(filepath.Join(b.repo, ".plans", "settings.json"), "{\n  \"kaneo\": {\n    \"project\": \"RIG\"\n  }\n}\n")
				}
				instructions := catalog.LayoutFor(b.a.Paths(), tiers.Claude, project).Instructions
				b.write(instructions, "# Mine\n")
				b.write(filepath.Join(b.home, ".claude", "settings.json"), "{\n  \"x\": 1\n}\n")
				before := b.files()

				b.track(project, m.Name)
				cfg := b.config()
				own, rules := config.Settings(nil), "## Track progress"
				if m.Name == "kaneo" {
					own, rules = config.Settings{{Key: "url", Value: kaneoURL}}, "## Kaneo work tracking"
				}
				if e := cfg.Catalog[0]; len(cfg.Catalog) != 1 || !slices.Equal(e.Settings, own) || e.MigratedFrom != "" {
					t.Errorf("the entry is %+v, want only the settings %v", e, own)
				}
				global, team := cfg.Plans.Tracking, ""
				if project != "" {
					var err error
					if team, err = plansettings.TeamTracking(project); err != nil {
						t.Fatal(err)
					}
				}
				want := [2]string{string(m.Tracking), ""}
				if project != "" {
					want = [2]string{"", string(m.Tracking)}
				}
				if got := [2]string{global, team}; got != want {
					t.Errorf("saved %q, want %q", got, want)
				}
				if text := b.read(instructions); strings.Count(text, "## ") != 1 || !strings.Contains(text, rules) || m.Name != "kaneo" && !strings.Contains(text, "the mode `"+m.Name+"`") {
					t.Errorf("the instructions are not one block for the mode:\n%s", text)
				}
				servers, hooks := []string(nil), []string(nil)
				if m.Name == "plan-repo" {
					servers = everywhere
					if project == "" {
						hooks = []string{"inbox-start", "inbox-prompt"}
					}
				}
				same(t, "servers", b.servers(project), servers)
				same(t, "hooks", b.hooks(), hooks)
				if project != "" && b.settings() != before[filepath.Join(b.home, ".claude", "settings.json")] {
					t.Error("a project install changed the settings of the user")
				}

				plan, err := b.a.BuildPlan(b.config(), nil)
				if err != nil {
					t.Fatal(err)
				}
				if n := len(plan.Changes()); n != 0 {
					t.Errorf("a second install has %d changes: %+v", n, plan.Changes())
				}
				b.uninstall(track.ID, project)
				if after := b.files(); !maps.Equal(after, before) {
					t.Errorf("uninstall left\n%q\nwant\n%q", after, before)
				}
			})
		}
	}
}

// Leaving the plan repo mode takes out what it installed, and only that.
func TestSwitchMode(t *testing.T) {
	b := newBox(t)
	b.track("", "plan-repo")
	b.track("", "solo")
	same(t, "servers after solo", b.servers(""), nil)
	same(t, "hooks after solo", b.hooks(), nil)
	if text := b.read(filepath.Join(b.home, ".claude", "CLAUDE.md")); !strings.Contains(text, "the mode `solo`") || strings.Contains(text, "`plan-repo`,") {
		t.Errorf("instructions after the switch:\n%s", text)
	}
	// Without the flag the saved mode stays.
	b.track("", "shared")
	b.install(track.ID, "", nil)
	if got := b.config().Plans.Tracking; got != "git" {
		t.Errorf("an install without a mode saved %q", got)
	}
}

// The inbox mode of the user's config decides which hooks there are.
func TestInboxMode(t *testing.T) {
	b := newBox(t)
	b.track("", "plan-repo")
	for mode, want := range map[config.InboxMode][]string{
		config.InboxOff: nil, config.InboxSessionStart: {"inbox-start"}, config.InboxDeltas: {"inbox-start", "inbox-prompt"},
		config.InboxCheckpoints: {"inbox-start", "inbox-checkpoint", "inbox-stop"},
	} {
		cfg := b.config()
		cfg.InboxMode = mode
		if _, installed, err := b.a.ApplySaved(cfg, track.ID, ""); err != nil || !installed {
			t.Fatal(installed, err)
		}
		same(t, string(mode), b.hooks(), want)
		if got := b.config().InboxMode; got != mode {
			t.Errorf("saved %q, want %q", got, mode)
		}
	}
}

// The mcp-server item and the plan repo mode install the same server. Whichever goes, the other one keeps it, and the
// last one takes it along.
func TestBesideMCPServer(t *testing.T) {
	for _, scope := range []string{"user", "project"} {
		for _, order := range [][2]string{{track.ID, mcp.ID}, {mcp.ID, track.ID}} {
			for _, first := range order {
				t.Run(scope+" "+order[0]+" first, then without "+first, func(t *testing.T) {
					b := newBox(t)
					project := ""
					if scope == "project" {
						project = b.repo
					}
					before := b.files()
					for _, item := range order {
						if item == track.ID {
							b.track(project, "plan-repo")
						} else {
							b.install(item, project, nil)
						}
					}
					m, err := manifest.Load(b.a.Paths().StatePaths().Manifest)
					if err != nil {
						t.Fatal(err)
					}
					preview, err := b.a.Removals(app.Selection{Key: catalog.EntryKey(first, project)}, m.Records)
					if err != nil || slices.ContainsFunc(preview, func(r *manifest.Record) bool { return strings.Contains(r.Label, "MCP server") }) {
						t.Errorf("the preview names the server, which stays: %v", err)
					}
					b.uninstall(first, project)
					same(t, "servers after the first uninstall", b.servers(project), everywhere)
					last := mcp.ID
					if first == mcp.ID {
						last = track.ID
					}
					plan, err := b.a.BuildPlan(b.config(), nil)
					if err != nil || len(plan.Changes()) != 0 {
						t.Errorf("a re-apply after it would change %+v, %v", plan.Changes(), err)
					}
					b.uninstall(last, project)
					if after := b.files(); !maps.Equal(after, before) {
						t.Errorf("both uninstalled, left %q", after)
					}
				})
			}
		}
	}
	t.Run("switch", func(t *testing.T) {
		b := newBox(t)
		before := b.files()
		b.install(mcp.ID, "", nil)
		b.track("", "plan-repo")
		b.track("", "solo")
		same(t, "servers after the switch", b.servers(""), everywhere)
		b.uninstall(track.ID, "")
		b.uninstall(mcp.ID, "")
		if after := b.files(); !maps.Equal(after, before) {
			t.Errorf("left %q", after)
		}
	})
}

// The runtimes of a project share its settings file: it stays as long as one of them does.
func TestUninstallOneRuntime(t *testing.T) {
	b := newBox(t)
	before := b.files()
	b.track(b.repo, "shared", "claude", "codex", "pi")
	for _, rt := range []tiers.Runtime{tiers.Claude, tiers.Codex} {
		b.uninstall(track.ID, b.repo, rt)
		if got, err := plansettings.TeamTracking(b.repo); err != nil || got != "git" {
			t.Errorf("without %s the tracking is %q, %v", rt, got, err)
		}
		if !strings.Contains(b.read(filepath.Join(b.repo, "AGENTS.md")), "## Track progress") {
			t.Errorf("without %s the shared block is gone", rt)
		}
	}
	b.uninstall(track.ID, b.repo, tiers.Pi)
	if after := b.files(); !maps.Equal(after, before) {
		t.Errorf("left %q", after)
	}

	// The same without naming an item.
	b.track(b.repo, "shared", "claude", "codex")
	for _, rt := range []tiers.Runtime{tiers.Claude, tiers.Codex} {
		if out, err := b.a.UninstallSelection(app.Selection{Runtimes: []tiers.Runtime{rt}}, false); err != nil || len(out.Kept()) > 0 {
			t.Fatal(out.Kept(), err)
		}
		want := "git"
		if rt == tiers.Codex {
			want = ""
		}
		if got, err := plansettings.TeamTracking(b.repo); err != nil || got != want {
			t.Errorf("with everything of %s uninstalled the tracking is %q, %v, want %q", rt, got, err, want)
		}
	}
	if after := b.files(); !maps.Equal(after, before) {
		t.Errorf("left %q", after)
	}
}

// A mode or a file that this agi cannot read stays, with everything that was installed for it.
func TestUnknownSetting(t *testing.T) {
	reapply := func(b *box, want string) {
		b.t.Helper()
		before := b.files()
		cfg := b.config()
		plan, err := b.a.BuildPlan(cfg, nil)
		if err != nil {
			b.t.Fatal(err)
		}
		if len(plan.Changes()) != 0 || !strings.Contains(strings.Join(plan.Warnings, "\n"), want) {
			b.t.Errorf("re-apply: changes %+v, warnings %q, want none and %q", plan.Changes(), plan.Warnings, want)
		}
		if _, err := b.a.Apply(cfg, plan); err != nil {
			b.t.Fatal(err)
		}
		if after := b.files(); !maps.Equal(after, before) {
			b.t.Errorf("the re-apply changed files")
		}
	}
	replace := func(b *box, file, old, new string) {
		b.t.Helper()
		text := b.read(file)
		if !strings.Contains(text, old) {
			b.t.Fatalf("%s has no %s:\n%s", file, old, text)
		}
		b.write(file, strings.Replace(text, old, new, 1))
	}
	t.Run("global tracking", func(t *testing.T) {
		b := newBox(t)
		b.track("", "plan-repo")
		file := b.a.Paths().ConfigPath()
		replace(b, file, `"plan-repo"`, `"later"`)
		reapply(b, "later")
		if err := b.tryInstall(track.ID, "", map[string]string{track.Flag: "solo"}); err == nil || !strings.Contains(err.Error(), "later") {
			t.Errorf("an install over an unknown mode: %v", err)
		}
		if !strings.Contains(b.read(file), `"later"`) {
			t.Error("the unknown mode was written over")
		}
	})
	t.Run("inbox mode", func(t *testing.T) {
		b := newBox(t)
		cfg := b.config()
		cfg.InboxMode = config.InboxOff
		if err := b.a.SaveConfig(cfg); err != nil {
			t.Fatal(err)
		}
		b.track("", "plan-repo")
		file := b.a.Paths().ConfigPath()
		replace(b, file, `"inboxMode": "off"`, `"inboxMode": "later"`)
		reapply(b, "later")
		if !strings.Contains(b.read(file), `"later"`) {
			t.Error("the unknown mode was written over")
		}
	})
	t.Run("beside the mcp-server item", func(t *testing.T) {
		for _, c := range [][3]string{{"tracking", `"plan-repo"`, `"later"`}, {"inbox mode", `"inboxMode": "off"`, `"inboxMode": "later"`}} {
			b := newBox(t)
			cfg := b.config()
			cfg.InboxMode = config.InboxOff
			if err := b.a.SaveConfig(cfg); err != nil {
				t.Fatal(err)
			}
			b.track("", "plan-repo")
			b.install(mcp.ID, "", nil)
			replace(b, b.a.Paths().ConfigPath(), c[1], c[2])
			b.install(mcp.ID, "", nil, "claude") // the other runtimes no longer have it
			same(t, c[0]+": servers of the narrowed item", b.servers(""), everywhere)
			b.uninstall(mcp.ID, "")
			same(t, c[0]+": servers without the item", b.servers(""), everywhere)
		}
	})
	t.Run("team tracking", func(t *testing.T) {
		b := newBox(t)
		b.track(b.repo, "plan-repo")
		replace(b, filepath.Join(b.repo, ".plans", "settings.json"), `"plan-repo"`, `"later"`)
		reapply(b, "later")
		if err := b.tryInstall(track.ID, b.repo, map[string]string{track.Flag: "solo"}); err == nil || !strings.Contains(err.Error(), "later") {
			t.Errorf("an install over an unknown mode: %v", err)
		}
	})
	t.Run("some runtimes of a project", func(t *testing.T) {
		for _, c := range [][2]string{{`"plan-repo"`, `"later"`}, {`"tracking"`, `"new": 1, "tracking"`}} {
			b := newBox(t)
			before := b.files()
			b.track(b.repo, "plan-repo", "codex", "pi")
			file := filepath.Join(b.repo, ".plans", "settings.json")
			replace(b, file, c[0], c[1])
			installed := b.files()
			for _, key := range []string{"", catalog.EntryKey(track.ID, b.repo)} {
				_, err := b.a.UninstallSelection(app.Selection{Key: key, Runtimes: []tiers.Runtime{tiers.Codex}}, false)
				if err == nil || !strings.Contains(err.Error(), "only some of its runtimes") || !maps.Equal(b.files(), installed) {
					t.Errorf("%s, item %q: %v, files changed %v", c[1], key, err, !maps.Equal(b.files(), installed))
				}
			}
			replace(b, file, c[1], c[0])
			b.uninstall(track.ID, b.repo)
			if after := b.files(); !maps.Equal(after, before) {
				t.Errorf("left %q", after)
			}
		}
	})
}

// A project whose settings lost their tracking has nothing of its own any more, and its older value does not come back.
func TestProjectInherits(t *testing.T) {
	b := newBox(t)
	file := filepath.Join(b.repo, ".plans", "settings.json")
	b.write(file, "{\n  \"tracking\": \"kaneo\"\n}\n")
	b.track(b.repo, "plan-repo")
	b.write(file, "{}\n")
	if _, _, err := b.a.ApplySaved(b.config(), track.ID, b.repo); err != nil {
		t.Fatal(err)
	}
	if got := b.read(file); got != "{}\n" {
		t.Errorf("settings: %q", got)
	}
	same(t, "servers", b.servers(b.repo), nil)
	if strings.Contains(b.read(filepath.Join(b.repo, "AGENTS.md")), "Track progress") {
		t.Error("the block stayed")
	}
}

// A project folder that is gone is named once, as for the other items.
func TestMissingProject(t *testing.T) {
	b := newBox(t)
	b.track(b.repo, "plan-repo")
	if err := os.RemoveAll(b.repo); err != nil {
		t.Fatal(err)
	}
	plan, err := b.a.BuildPlan(b.config(), nil)
	if err != nil || len(plan.Changes()) != 0 || len(plan.Warnings) != 1 || !strings.Contains(plan.Warnings[0], "is gone") {
		t.Errorf("changes %+v, warnings %q, %v", plan.Changes(), plan.Warnings, err)
	}
}

// The address of the Kaneo server is asked for only where it counts, and stays saved for the way back.
func TestKaneoURL(t *testing.T) {
	b := newBox(t)
	if err := b.tryInstall(track.ID, "", map[string]string{track.Flag: "kaneo"}); err == nil || !strings.Contains(err.Error(), "needs --url") {
		t.Errorf("kaneo without a url: %v", err)
	}
	if err := b.tryInstall(track.ID, "", map[string]string{track.Flag: "shared", "url": kaneoURL}); err == nil || !strings.Contains(err.Error(), "--url does not apply to track here: it needs --tracking kaneo") {
		t.Errorf("shared with a url: %v", err)
	}
	b.track("", "kaneo")
	b.track("", "shared")
	if text := b.read(filepath.Join(b.home, ".claude.json")); strings.Contains(text, kaneoURL) {
		t.Errorf("the Kaneo server stayed: %s", text)
	}
	b.install(track.ID, "", map[string]string{track.Flag: "kaneo"})
	if text := b.read(filepath.Join(b.home, ".claude.json")); !strings.Contains(text, kaneoURL+"/api/mcp") {
		t.Errorf("the Kaneo server is not back: %s", text)
	}
}

func TestNotTheTopFolder(t *testing.T) {
	b := newBox(t)
	sub := filepath.Join(b.repo, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := b.tryInstall(track.ID, sub, map[string]string{track.Flag: "solo"}); err == nil || !strings.Contains(err.Error(), "top folder") {
		t.Errorf("an install in a folder of a repository: %v", err)
	}
}

func TestNextSteps(t *testing.T) {
	b := newBox(t)
	next := func(project string) string { return strings.Join(b.a.NextSteps(b.config(), track.ID, project), "\n") }
	b.track("", "solo")
	if got := next(""); got != "" {
		t.Errorf("solo: %q", got)
	}
	// The Configuration screen can choose Kaneo without the address of its server.
	cfg := b.config()
	cfg.Plans.Tracking = "kaneo"
	if _, _, err := b.a.ApplySaved(cfg, track.ID, ""); err != nil {
		t.Fatal(err)
	}
	if got := next(""); !strings.Contains(got, "agi install track --tracking kaneo --url") {
		t.Errorf("kaneo without a server: %q", got)
	}
	b.track("", "kaneo")
	if got := next(""); got != "" {
		t.Errorf("kaneo: %q", got)
	}
}

// TestBlockForbidsWritesWhilePlanning: the plan repo mode installs the MCP server, and runtimes without the guards have
// only this text to keep a planning session from its tools that write.
func TestBlockForbidsWritesWhilePlanning(t *testing.T) {
	mode, _ := plansettings.ModeNamed("plan-repo")
	for _, project := range []bool{false, true} {
		text := track.InstructionsBlock(mode, project)
		for _, line := range strings.Split(text, "\n") {
			if !strings.HasPrefix(line, "- Never call ") {
				continue
			}
			for _, tool := range content.MCPWriteTools() {
				if !strings.Contains(line, "`"+tool+"`") {
					t.Errorf("project %v: the rule %q does not name %s", project, line, tool)
				}
			}
			text = ""
		}
		if text != "" {
			t.Errorf("project %v: no rule forbids the tools that write", project)
		}
	}
}
