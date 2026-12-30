package all_test

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/cli"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/items/track"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// kaneoBox is a home and a repository as agi v0.36.0 left them with the kaneo item: for the user in all four agents,
// beside t3-code-integration in Claude Code, and in the repository for Claude Code and Codex. testdata/kaneo-v0.36.0.json
// holds every file that was there then, with <HOME> and <PROJECT> for the folders. The user had a CLAUDE.md and an MCP
// server of their own, and the repository an AGENTS.md.
type kaneoBox struct {
	*cliEnv
	t      *testing.T
	stderr string
}

func newKaneoBox(t *testing.T) *kaneoBox {
	t.Helper()
	if os.PathSeparator != '/' {
		t.Skip("posix paths")
	}
	raw := readText(t, "testdata/kaneo-v0.36.0.json")
	b := &kaneoBox{cliEnv: newCLIEnv(t, "user", nil), t: t}
	var files map[string]string
	if err := json.Unmarshal([]byte(strings.NewReplacer("<HOME>", b.home, "<PROJECT>", b.project).Replace(raw)), &files); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		writeText(t, b.path(name), text)
	}
	if err := os.MkdirAll(filepath.Join(b.project, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	return b
}

// path is a file named as the fixture names it.
func (b *kaneoBox) path(name string) string {
	if rel, ok := strings.CutPrefix(name, "PROJECT/"); ok {
		return filepath.Join(b.project, rel)
	}
	return filepath.Join(b.home, strings.TrimPrefix(name, "HOME/"))
}

// files is every file of the home and the repository, named as in the fixture.
func (b *kaneoBox) files() map[string]string {
	b.t.Helper()
	out := map[string]string{}
	for name, dir := range map[string]string{"HOME/": b.home, "PROJECT/": b.project} {
		if _, err := os.Stat(dir); err != nil {
			continue
		}
		err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, err := filepath.Rel(dir, path)
			out[name+rel] = readText(b.t, path)
			return err
		})
		if err != nil {
			b.t.Fatal(err)
		}
	}
	return out
}

// agi runs a command and returns its output; stderr keeps what it said there.
func (b *kaneoBox) agi(want int, args ...string) string {
	b.t.Helper()
	var out, errs bytes.Buffer
	if code := cli.Execute(args, &out, &errs); code != want {
		b.t.Fatalf("%v: code = %d, want %d\nstdout:\n%s\nstderr:\n%s", args, code, want, out.String(), errs.String())
	}
	b.stderr = errs.String()
	return out.String()
}

// setConfig changes the saved configuration that v0.36.0 wrote.
func (b *kaneoBox) setConfig(change func(map[string]any)) {
	b.t.Helper()
	path := filepath.Join(b.configDir(), "config.json")
	var cfg map[string]any
	if err := json.Unmarshal([]byte(readText(b.t, path)), &cfg); err != nil {
		b.t.Fatal(err)
	}
	change(cfg)
	text, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		b.t.Fatal(err)
	}
	writeText(b.t, path, string(text)+"\n")
}

func (b *kaneoBox) config() config.Config {
	b.t.Helper()
	cfg, err := app.New(paths.FromOS()).LoadConfig()
	if err != nil {
		b.t.Fatal(err)
	}
	return cfg
}

// entry is the saved track entry of a scope; the test fails when there are two, or a kaneo entry.
func (b *kaneoBox) entry(project string) *config.Entry {
	b.t.Helper()
	var saved struct {
		Catalog []struct{ Item, Project string }
	}
	if err := json.Unmarshal([]byte(readText(b.t, filepath.Join(b.configDir(), "config.json"))), &saved); err != nil {
		b.t.Fatal(err)
	}
	n := 0
	for _, e := range saved.Catalog {
		if e.Item == config.KaneoItem {
			b.t.Error("the saved configuration still has the kaneo item")
		}
		if e.Item == track.ID && e.Project == project {
			n++
		}
	}
	if n > 1 {
		b.t.Errorf("%d track entries for %q", n, project)
	}
	for _, e := range b.config().Catalog {
		if e.Item == track.ID && e.Project == project {
			return &e
		}
	}
	return nil
}

// changed is the names of the files that differ between two states, without those that agi keeps for itself.
func changed(before, after map[string]string) []string {
	var out []string
	all := maps.Clone(before)
	maps.Copy(all, after)
	for _, name := range slices.Sorted(maps.Keys(all)) {
		if strings.HasPrefix(name, "HOME/.config/agent-config/") || strings.HasPrefix(name, "HOME/.local/state/agent-config/") {
			continue
		}
		x, inBefore := before[name]
		y, inAfter := after[name]
		if x != y || inBefore != inAfter {
			out = append(out, name)
		}
	}
	return out
}

// reapplied checks that another re-apply changes nothing at all.
func (b *kaneoBox) reapplied() {
	b.t.Helper()
	before := b.files()
	b.agi(cli.ExitOK, "install", "--yes")
	if after := b.files(); !maps.Equal(before, after) {
		b.t.Errorf("a second re-apply changed %v or a file of agi", changed(before, after))
	}
}

var userInstructions = []string{"HOME/.claude/CLAUDE.md", "HOME/.codex/AGENTS.md", "HOME/.config/opencode/AGENTS.md", "HOME/.pi/agent/AGENTS.md"}

// hasKaneo reports whether a scope has the skill, one block of rules and the MCP server in Claude Code; the test fails
// when it has only some of them.
func (b *kaneoBox) hasKaneo(project bool) bool {
	b.t.Helper()
	skill, rules, server := "HOME/.claude/skills/kaneo-work-tracking/SKILL.md", "HOME/.claude/CLAUDE.md", "HOME/.claude.json"
	if project {
		skill, rules, server = "PROJECT/.claude/skills/kaneo-work-tracking/SKILL.md", "PROJECT/CLAUDE.md", "PROJECT/.mcp.json"
	}
	files := b.files()
	got := []bool{
		files[skill] != "", strings.Count(files[rules], "BEGIN agent-config:kaneo") == 1,
		strings.Contains(files[server], "https://kaneo.example.com/api/mcp"),
	}
	if slices.Contains(got, !got[0]) {
		b.t.Errorf("only a part of the Kaneo install is there (project %v): %v", project, got)
	}
	return got[0]
}

// An install of the kaneo item becomes the kaneo mode of the track item with the first re-apply: the MCP server, the
// skill and the agent stay as they are, the rules too but for one sentence, and nothing is there twice.
func TestKaneoItemMigrates(t *testing.T) {
	b := newKaneoBox(t)
	before := b.files()
	b.agi(cli.ExitOK, "install", "--dry-run")
	if after := b.files(); !maps.Equal(before, after) {
		t.Fatalf("a dry run changed %v or a file of agi", changed(before, after))
	}

	b.agi(cli.ExitOK, "install", "--yes")
	if b.stderr != "" {
		t.Errorf("stderr = %q", b.stderr)
	}
	after := b.files()
	if got := changed(before, after); !slices.Equal(got, userInstructions) {
		t.Errorf("changed %v, want only the instructions of the user", got)
	}
	for _, name := range userInstructions {
		start, rest, found := strings.Cut(after[name], " A repository that sets another `tracking` than `kaneo`")
		_, end, _ := strings.Cut(rest, "\n")
		if !found || start+"\n"+end != before[name] {
			t.Errorf("%s changed by something else than one sentence:\n%s", name, after[name])
		}
	}
	if e := b.entry(""); e == nil || e.MigratedFrom != "" || b.config().Plans.Tracking != "kaneo" || !slices.Equal(e.Runtimes, tiers.Runtimes) {
		t.Errorf("user entry %+v, tracking %q", e, b.config().Plans.Tracking)
	}
	if e := b.entry(b.project); e == nil || !slices.Equal(e.Runtimes, []tiers.Runtime{tiers.Claude, tiers.Codex}) {
		t.Errorf("project entry %+v", e)
	}
	b.reapplied()

	if status := b.agi(cli.ExitOK, "status", "--json"); strings.Contains(status, `"kaneo@`) || !strings.Contains(status, `"track@user"`) {
		t.Errorf("status = %s", status)
	}
	if out := b.agi(cli.ExitOK, "catalog"); strings.Contains(out, "\nkaneo ") || strings.Contains(out, "install kaneo") {
		t.Errorf("catalog lists the kaneo item:\n%s", out)
	}

	// The old name still takes it out, and then only what the user had is left.
	b.agi(cli.ExitOK, "uninstall", "kaneo", "--project", b.project, "--yes")
	b.agi(cli.ExitOK, "uninstall", "t3-code-integration", "--yes")
	b.agi(cli.ExitOK, "uninstall", "kaneo", "--yes")
	mine := map[string]string{
		"HOME/.claude/CLAUDE.md": "# Mine\n", "PROJECT/AGENTS.md": "# Ours\n",
		"HOME/.claude.json": "{\n  \"mcpServers\": {\n    \"other\": {\n      \"type\": \"stdio\"\n    }\n  }\n}\n",
	}
	if got := changed(mine, b.files()); len(got) != 0 {
		t.Errorf("after the uninstall these differ from what the user had: %v", got)
	}
}

// Each case is a state that v0.36.0, or a build between it and this one, can have left, and what the first re-apply
// makes of it. The second changes nothing.
func TestKaneoItemMigrationCases(t *testing.T) {
	tracking := func(value string) func(*kaneoBox) {
		return func(b *kaneoBox) {
			b.setConfig(func(cfg map[string]any) { cfg["plans"] = map[string]any{"tracking": value} })
		}
	}
	addTrack := func(value string, runtimes ...any) func(*kaneoBox) {
		return func(b *kaneoBox) {
			b.setConfig(func(cfg map[string]any) {
				cfg["plans"] = map[string]any{"tracking": value}
				cfg["catalog"] = append(cfg["catalog"].([]any), map[string]any{"item": "track", "runtimes": runtimes, "settings": map[string]any{}})
			})
		}
	}
	settings := func(text string) func(*kaneoBox) {
		return func(b *kaneoBox) { writeText(b.t, filepath.Join(b.project, ".plans", "settings.json"), text) }
	}
	const (
		left   = "track (user) was left as it is"
		choose = "Choose one: `agi install track --tracking kaneo"
	)
	for _, c := range []struct {
		name   string
		before func(*kaneoBox)
		says   []string
		waits  bool // the user scope keeps everything as it is
		check  func(*testing.T, *kaneoBox)
	}{
		{name: "the user has Kaneo as the tracking", before: tracking("kaneo")},
		{name: "the user has another tracking", before: tracking("git"), waits: true, says: []string{left, "is shared", choose},
			check: func(t *testing.T, b *kaneoBox) {
				if e := b.entry(""); e == nil || e.MigratedFrom != "kaneo" || b.config().Plans.Tracking != "git" {
					t.Errorf("entry %+v, tracking %q", e, b.config().Plans.Tracking)
				}
			}},
		{name: "the track item in its kaneo mode is there too", before: addTrack("kaneo", "claude"),
			check: func(t *testing.T, b *kaneoBox) {
				if e := b.entry(""); e == nil || !slices.Equal(e.Runtimes, tiers.Runtimes) {
					t.Errorf("entry %+v, want the agents of both", e)
				}
			}},
		{name: "the track item in another mode is there too", before: addTrack("local", "claude"), waits: true, says: []string{left, "is solo", choose}},
		{name: "the plans setting cannot be read", before: tracking("svn"), waits: true, says: []string{left, `unknown value "svn"`}},
		{name: "the project has Kaneo as the tracking", before: settings("{\n  \"tracking\": \"kaneo\"\n}\n")},
		{name: "the project has no tracking in its settings", before: settings("{}\n")},
		{name: "the project has another tracking", before: settings("{\n  \"tracking\": \"local\"\n}\n"), says: []string{"was left as it is", "is solo", choose, "--project "}},
		{name: "the settings of the project cannot be read", before: settings("{"), says: []string{"was left as it is", "settings.json"}},
		{name: "the project folder is gone", before: func(b *kaneoBox) {
			if err := os.RemoveAll(b.project); err != nil {
				b.t.Fatal(err)
			}
		}, says: []string{"is gone; skipped", "uninstall track --project"}},
		{name: "the project is no repository", before: func(b *kaneoBox) {
			if err := os.Remove(filepath.Join(b.project, ".git")); err != nil {
				b.t.Fatal(err)
			}
		}},
		{name: "only the user has it", before: func(b *kaneoBox) {
			b.setConfig(func(cfg map[string]any) { cfg["catalog"] = cfg["catalog"].([]any)[:2] })
		}, check: func(t *testing.T, b *kaneoBox) {
			if b.entry(b.project) != nil {
				t.Error("the project got an entry")
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			b := newKaneoBox(t)
			c.before(b)
			before := b.files()
			b.agi(cli.ExitOK, "install", "--yes")
			var want []string
			if !c.waits {
				want = userInstructions
			}
			if got := changed(before, b.files()); !slices.Equal(got, want) {
				t.Errorf("changed %v, want %v", got, want)
			}
			for _, part := range c.says {
				if !strings.Contains(b.stderr, part) {
					t.Errorf("stderr lacks %q: %q", part, b.stderr)
				}
			}
			if len(c.says) == 0 && b.stderr != "" {
				t.Errorf("stderr = %q", b.stderr)
			}
			if b.entry("") == nil {
				t.Error("no entry for the user")
			}
			if c.check != nil {
				c.check(t, b)
			}
			b.reapplied()
		})
	}
}

// An entry that waits for a choice goes by the one that the user makes, with either command that the warning names.
func TestKaneoItemChoice(t *testing.T) {
	for _, scope := range []string{"user", "project"} {
		for _, mode := range []string{"kaneo", "shared"} {
			t.Run(scope+" "+mode, func(t *testing.T) {
				b := newKaneoBox(t)
				project := ""
				var at []string
				if scope == "project" {
					project, at = b.project, []string{"--project", b.project}
					writeText(t, filepath.Join(b.project, ".plans", "settings.json"), "{\n  \"tracking\": \"git\"\n}\n")
				} else {
					b.setConfig(func(cfg map[string]any) { cfg["plans"] = map[string]any{"tracking": "git"} })
				}
				run := func(want int, args ...string) {
					t.Helper()
					b.agi(want, append(append(args, "--yes"), at...)...)
				}
				b.agi(cli.ExitOK, "install", "--yes")

				// Without a choice every install refuses, and changes nothing.
				before := b.files()
				for _, item := range []string{"track", "kaneo"} {
					run(cli.ExitFailure, "install", item)
					if !strings.Contains(b.stderr, "Choose one:") {
						t.Errorf("install %s: %q", item, b.stderr)
					}
				}
				if after := b.files(); !maps.Equal(before, after) {
					t.Error("a refused install changed files")
				}

				run(cli.ExitOK, "install", "track", "--tracking", mode)
				if got := b.hasKaneo(project != ""); got != (mode == "kaneo") {
					t.Errorf("the Kaneo parts are there: %v", got)
				}
				if e := b.entry(project); e == nil || e.MigratedFrom != "" {
					t.Errorf("entry %+v", e)
				}
				b.reapplied()
				if b.stderr != "" {
					t.Errorf("stderr after the choice: %q", b.stderr)
				}
				if !b.hasKaneo(project == "") {
					t.Error("the other scope lost its Kaneo parts")
				}
				if mode == "kaneo" {
					return
				}
				// The old name does not take out another mode, and the address of the server is still known.
				run(cli.ExitUsage, "uninstall", "kaneo")
				if named := strings.Contains(b.stderr, "agi install track --tracking <mode> --project "); !strings.Contains(b.stderr, "in another mode") || named != (project != "") {
					t.Errorf("uninstall kaneo: %q", b.stderr)
				}
				run(cli.ExitOK, "install", "track", "--tracking", "kaneo")
				if !b.hasKaneo(project != "") {
					t.Error("switching back to kaneo did not install it again")
				}
			})
		}
	}
}

// Where agi cannot read the mode, the old name says so and names the command that works.
func TestKaneoUninstallWithoutAMode(t *testing.T) {
	for name, spoil := range map[string]func(*kaneoBox) string{
		"the project settings cannot be read": func(b *kaneoBox) string {
			writeText(b.t, filepath.Join(b.project, ".plans", "settings.json"), "{")
			return b.project
		},
		"the plans setting cannot be read": func(b *kaneoBox) string {
			b.setConfig(func(cfg map[string]any) { cfg["plans"] = map[string]any{"tracking": "svn"} })
			return ""
		},
	} {
		t.Run(name, func(t *testing.T) {
			b := newKaneoBox(t)
			b.agi(cli.ExitOK, "install", "--yes")
			var at []string
			project := spoil(b)
			if project != "" {
				at = []string{"--project", project}
			}
			b.agi(cli.ExitUsage, append([]string{"uninstall", "kaneo", "--yes"}, at...)...)
			if !strings.Contains(b.stderr, "no mode that it can read") || !strings.Contains(b.stderr, "agi uninstall track") {
				t.Errorf("stderr = %q", b.stderr)
			}
			b.agi(cli.ExitOK, append([]string{"uninstall", "track", "--yes"}, at...)...)
			if b.hasKaneo(project != "") {
				t.Error("the Kaneo parts stayed")
			}
		})
	}
}

// The kaneo item could be in any folder, but a mode cannot be chosen for one that is not the top folder of a checkout.
func TestKaneoItemInAPlainFolder(t *testing.T) {
	b := newKaneoBox(t)
	if err := os.Remove(filepath.Join(b.project, ".git")); err != nil {
		t.Fatal(err)
	}
	writeText(t, filepath.Join(b.project, ".plans", "settings.json"), "{\n  \"tracking\": \"git\"\n}\n")
	b.agi(cli.ExitOK, "install", "--yes")
	if !strings.Contains(b.stderr, "`agi uninstall track --project ") || strings.Contains(b.stderr, "Choose one") {
		t.Errorf("stderr = %q", b.stderr)
	}
	b.agi(cli.ExitOK, "uninstall", "track", "--project", b.project, "--yes")
	if b.hasKaneo(true) || b.entry(b.project) != nil {
		t.Error("the Kaneo parts or the entry stayed")
	}
}

// The T3 Code lines are in the Kaneo skill while the track item is in its kaneo mode, and only then.
func TestKaneoModeTakesT3Lines(t *testing.T) {
	b := newKaneoBox(t)
	has := func() bool {
		return strings.Contains(b.files()["HOME/.claude/skills/kaneo-work-tracking/SKILL.md"], content.T3SectionHeading)
	}
	b.agi(cli.ExitOK, "install", "--yes")
	if !has() {
		t.Error("the migrated skill lost its T3 Code lines")
	}
	b.agi(cli.ExitOK, "uninstall", "t3-code-integration", "--yes")
	if has() || !b.hasKaneo(false) {
		t.Error("the T3 Code lines stayed, or the Kaneo mode went with them")
	}
	b.agi(cli.ExitOK, "install", "t3-code-integration", "--runtime", "claude", "--yes")
	if !has() {
		t.Error("installing T3 Code did not add its lines")
	}

	// The Configuration screen saves the tracking with ApplySaved.
	a := app.New(paths.FromOS())
	for _, step := range []struct {
		tracking string
		kaneo    bool
	}{{"git", false}, {"kaneo", true}} {
		cfg := b.config()
		cfg.Plans.Tracking = step.tracking
		if _, installed, err := a.ApplySaved(cfg, track.ID, ""); err != nil || !installed {
			t.Fatal(installed, err)
		}
		if b.hasKaneo(false) != step.kaneo || has() != step.kaneo {
			t.Errorf("tracking %s: Kaneo %v, T3 Code lines %v", step.tracking, b.hasKaneo(false), has())
		}
	}
}

// An uninstall under the old name keeps a file that the user edited, and the entry that owns it.
func TestKaneoItemEditedFile(t *testing.T) {
	b := newKaneoBox(t)
	skill := b.path("HOME/.claude/skills/kaneo-work-tracking/SKILL.md")
	writeText(t, skill, "mine\n")
	b.agi(cli.ExitOK, "install", "--dry-run")
	if readText(t, skill) != "mine\n" {
		t.Fatal("a dry run changed the edited file")
	}
	b.agi(3, "uninstall", "kaneo", "--yes")
	if readText(t, skill) != "mine\n" || b.entry("") == nil {
		t.Error("the uninstall took the edited file, or forgot the entry")
	}
}

// Nothing copies the plans or tickets of a plan repo to Kaneo: agi only reads Kaneo, in the few places below, and its
// client has no call that writes.
func TestNoKaneoMirror(t *testing.T) {
	const client = `"github.com/elvisgastelum/agent-config/internal/kaneo"`
	readers := []string{"internal/cli", "internal/progress"}
	root := filepath.Join("..", "..", "..")
	err := filepath.WalkDir(filepath.Join(root, "internal"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		rel, err := filepath.Rel(root, path)
		dir, text := filepath.ToSlash(filepath.Dir(rel)), readText(t, path)
		uses := strings.Contains(text, client)
		if uses && !slices.Contains(readers, dir) {
			t.Errorf("%s uses the Kaneo client", rel)
		}
		if uses || dir == "internal/kaneo" {
			for _, method := range []string{"MethodPost", "MethodPut", "MethodPatch", "MethodDelete", `"POST"`, `"PUT"`, `"PATCH"`, `"DELETE"`} {
				if strings.Contains(text, method) {
					t.Errorf("%s has a call that writes to Kaneo (%s)", rel, method)
				}
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
