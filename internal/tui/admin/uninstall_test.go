package admin_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/catalog"
	conf "github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/golden"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/tiers"
	"github.com/elvisgastelum/agent-config/internal/tui/admin"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
	"github.com/elvisgastelum/agent-config/internal/tui/apptest"

	_ "github.com/elvisgastelum/agent-config/internal/items/all"
)

const menu = "What do you want to do?"

// seedInstall installs the ladder for claude and codex like `install --runtime claude
// --runtime codex --yes` (01-install), then edits one codex file (02-edit).
func seedInstall(t testing.TB, a *app.App) {
	t.Helper()
	cfg, err := a.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	plan, err := a.PlanInstall(&cfg, "", app.InstallOptions{Runtimes: []string{"claude", "codex"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Apply(cfg, plan); err != nil {
		t.Fatal(err)
	}
}

func seedEdited(t testing.TB, a *app.App) {
	t.Helper()
	seedInstall(t, a)
	p := filepath.Join(a.Paths().Var("HOME"), ".codex", "agents", "ladder-read-fast.toml")
	if err := os.WriteFile(p, []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// tree is every file under root with its digest.
func tree(t *testing.T, root string) map[string][32]byte {
	t.Helper()
	out := map[string][32]byte{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		raw, err := os.ReadFile(p)
		out[p] = sha256.Sum256(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// openUninstall opens Uninstall from the menu: it sits three above the last entry.
func openUninstall(h *apptest.Harness) {
	h.WaitFor(menu)
	h.Press("end", "up", "up", "up", "enter")
}

// pickAgents answers the first question with Agents.
func pickAgents(h *apptest.Harness) {
	h.WaitFor("What do you want to uninstall?")
	h.Press("down", "enter")
}

func exitApp(h *apptest.Harness) {
	h.WaitFor(menu)
	h.Press("end", "enter")
}

func TestUninstallGolden(t *testing.T) {
	h := apptest.Start(t, apptest.Options{Setup: seedEdited})
	openUninstall(h)
	pickAgents(h)
	h.WaitFor("Uninstall from which agents?", "Claude Code", "Codex")
	h.Press(" ", "enter") // uncheck Claude Code, the first one
	h.WaitFor("Remove agent-config files and restore what they replaced?", "Yes / No")
	admin.Settle()
	h.Press("y")
	h.WaitFor("Kept", "Remove the files you changed too?")
	h.DiffGoldenIn("cli", "uninstall-runtime-exit-3", "03-uninstall-codex")
	admin.Settle()
	h.Press("y")
	h.WaitFor("Removed")
	h.DiffGoldenIn("cli", "uninstall-runtime-exit-3", "04-uninstall-codex-force")
	h.Press("esc")
	exitApp(h)
	out := h.AfterQuit()
	for _, want := range []string{"Undid ", filepath.FromSlash("Kept ~/.codex/agents/ladder-read-fast.toml"), "Removed 1 more."} {
		if !strings.Contains(out, want) {
			t.Errorf("after quit lacks %q:\n%s", want, out)
		}
	}
	if !strings.HasSuffix(out, "Done.\n") {
		t.Errorf("after quit does not end with Done.:\n%s", out)
	}
}

func TestUninstallDeclineKeepsFiles(t *testing.T) {
	for _, key := range []string{"n", "esc"} {
		t.Run(key, func(t *testing.T) {
			h := apptest.Start(t, apptest.Options{Setup: seedEdited})
			before := tree(t, h.Env.Root)
			openUninstall(h)
			pickAgents(h)
			h.WaitFor("Uninstall from which agents?")
			h.Press("enter")
			h.WaitFor("Remove agent-config files")
			admin.Settle()
			h.Press(key)
			h.WaitFor(menu)
			if after := tree(t, h.Env.Root); !maps.Equal(before, after) {
				t.Error("the file tree changed after declining")
			}
			h.Press("ctrl+c")
			if out := h.AfterQuit(); strings.Contains(out, "Undid") {
				t.Errorf("declining reported results:\n%s", out)
			}
		})
	}
}

func TestUninstallDeclineForce(t *testing.T) {
	h := apptest.Start(t, apptest.Options{Setup: seedEdited})
	openUninstall(h)
	pickAgents(h)
	h.WaitFor("Uninstall from which agents?")
	h.Press("enter")
	h.WaitFor("Remove agent-config files")
	admin.Settle()
	h.Press("y")
	h.WaitFor("Remove the files you changed too?")
	admin.Settle()
	h.Press("n")
	h.Press("enter")
	exitApp(h)
	out := h.AfterQuit()
	if !strings.Contains(out, filepath.FromSlash("Kept ~/.codex/agents/ladder-read-fast.toml")) || strings.Contains(out, "Removed") {
		t.Errorf("after quit:\n%s", out)
	}
	b, err := os.ReadFile(filepath.Join(h.Env.Home, ".codex", "agents", "ladder-read-fast.toml"))
	if err != nil || string(b) != "edited\n" {
		t.Errorf("the changed file was not kept: %q, %v", b, err)
	}
}

func TestUninstallNothingInstalled(t *testing.T) {
	h := apptest.Start(t, apptest.Options{})
	openUninstall(h)
	h.WaitFor("Nothing to uninstall.")
	h.Press("esc")
	exitApp(h)
	h.Finish()
}

func TestUninstallRequiresOne(t *testing.T) {
	h := apptest.Start(t, apptest.Options{Setup: seedInstall})
	openUninstall(h)
	pickAgents(h)
	h.WaitFor("Uninstall from which agents?")
	h.Press("a", "enter") // all off, then submit
	h.WaitFor("Select at least one.")
	h.Press("a")
	h.Press("enter")
	h.WaitFor("Remove agent-config files")
	admin.Settle()
	h.Press("ctrl+c")
	if h.Finish().ExitCode() != 130 {
		t.Error("ctrl+c did not exit 130")
	}
}

func TestUninstallAccessible(t *testing.T) {
	h := apptest.Start(t, apptest.Options{Setup: seedEdited, Accessible: true})
	openUninstall(h)
	pickAgents(h)
	h.WaitFor("[x] Claude Code", "[x] Codex", "> [x]")
	h.Press(" ", "enter")
	h.WaitFor("Yes / No", "> Yes")
	admin.Settle()
	h.Press("enter")
	h.WaitFor("Kept", "> Yes / No")
	admin.Settle()
	h.Press("n")
	h.Press("ctrl+c")
	out := h.AfterQuit()
	if !strings.Contains(out, "Undid") || !strings.HasSuffix(out, "Cancelled.\n") {
		t.Errorf("after quit:\n%s", out)
	}
	if strings.Contains(out, "\x1b") {
		t.Errorf("accessible output has escape sequences:\n%q", out)
	}
}

func TestUninstallKeys(t *testing.T) {
	h := apptest.Start(t, apptest.Options{Setup: seedInstall})
	openUninstall(h)
	pickAgents(h)
	h.WaitFor("Uninstall from which agents?")
	h.Press("?")
	h.WaitFor("Keys")
	h.Press("?")
	h.WaitFor("Uninstall from which agents?")
	h.Press("esc")
	h.WaitFor(menu)
	h.Press("end", "up", "up", "up", "enter")
	pickAgents(h)
	h.WaitFor("Uninstall from which agents?")
	h.Press("ctrl+c")
	m := h.Finish()
	if m.ExitCode() != 130 {
		t.Errorf("exit code %d, want 130", m.ExitCode())
	}
}

func TestUninstallTypedAheadNeverForces(t *testing.T) {
	h := apptest.Start(t, apptest.Options{Setup: seedEdited})
	openUninstall(h)
	pickAgents(h)
	h.WaitFor("Uninstall from which agents?", "Claude Code", "Codex")
	h.Press(" ", "enter")
	h.WaitFor("Remove agent-config files and restore what they replaced?")
	admin.Settle()
	h.TM.Send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("yy")})
	h.WaitFor("Kept", "Remove the files you changed too?")
	h.DiffGoldenIn("cli", "uninstall-runtime-exit-3", "03-uninstall-codex")
	p := filepath.Join(h.Env.Home, ".codex", "agents", "ladder-read-fast.toml")
	if b, err := os.ReadFile(p); err != nil || string(b) != "edited\n" {
		t.Errorf("the changed file did not stay: %q, %v", b, err)
	}
	h.Press("ctrl+c")
	h.Finish()
}

func TestUninstallQuestionStaysVisible(t *testing.T) {
	_, a := apptest.NewApp(t)
	seedInstall(t, a)
	dir := filepath.Join(a.Paths().Var("HOME"), ".codex", "agents")
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) < 10 {
		t.Fatalf("%d codex agents, %v", len(entries), err)
	}
	for _, e := range entries[:10] {
		if err := os.WriteFile(filepath.Join(dir, e.Name()), []byte("edited\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	env := &tuiapp.Env{App: a}
	var f tuiapp.Flow = admin.UninstallFlow(env)
	f, _ = f.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	f, _ = f.Update(tea.KeyMsg{Type: tea.KeyDown}) // Agents
	f, _ = f.Update(tea.KeyMsg{Type: tea.KeyEnter})
	// uncheck Claude Code, keep Codex
	f, _ = f.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(" ")})
	f, cmd := f.Update(tea.KeyMsg{Type: tea.KeyEnter})
	f, _ = f.Update(cmd())
	f, cmd = f.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	view := f.View()
	if !strings.Contains(view, "Remove the files you changed too?") || !strings.Contains(view, "Yes") || !strings.Contains(view, "earlier line(s)") {
		t.Errorf("the question is not visible:\n%s", view)
	}
	if n := strings.Count(view, "\n") + 1; n > 24-4 {
		t.Errorf("the view has %d lines, more than the room the shell gives it", n)
	}
	if cmd == nil {
		t.Error("the force question is not guarded")
	}
}

// install is `install <id> --runtime <runtimes> [--project <project>] --yes`.
func install(t testing.TB, a *app.App, id, project string, runtimes ...string) {
	t.Helper()
	cfg, err := a.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	o := app.InstallOptions{Runtimes: runtimes}
	if project != "" {
		o.Project = &project
	}
	plan, err := a.PlanInstall(&cfg, id, o)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Apply(cfg, plan); err != nil {
		t.Fatal(err)
	}
}

// screen drives the flow without the shell, so every view is read whole.
type screen struct {
	t    *testing.T
	env  golden.Env
	app  *app.App
	flow tuiapp.Flow // nil once the flow closed
}

func newScreen(t *testing.T) *screen {
	t.Helper()
	env, a := apptest.NewApp(t)
	return &screen{t: t, env: env, app: a}
}

func (s *screen) open(accessible bool, width, height int) *screen {
	s.flow = admin.UninstallFlow(&tuiapp.Env{App: s.app, Accessible: accessible})
	s.flow, _ = s.flow.Update(tea.WindowSizeMsg{Width: width, Height: height})
	return s
}

// press sends each key and waits for the guard of a new question to arm.
func (s *screen) press(names ...string) {
	s.t.Helper()
	types := map[string]tea.KeyType{"enter": tea.KeyEnter, "esc": tea.KeyEsc, "up": tea.KeyUp, "down": tea.KeyDown}
	for _, n := range names {
		if s.flow == nil {
			s.t.Fatalf("the flow closed before %q", n)
		}
		k, ok := types[n]
		msg := tea.KeyMsg{Type: k}
		if !ok {
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(n)}
		}
		var cmd tea.Cmd
		s.flow, cmd = s.flow.Update(msg)
		if cmd != nil {
			s.flow, _ = s.flow.Update(cmd())
		}
	}
}

// check moves to the option naming label and toggles it.
func (s *screen) check(label string) {
	s.t.Helper()
	for range 50 {
		s.press("up")
	}
	for range 50 {
		for _, line := range strings.Split(s.flow.View(), "\n") {
			if strings.HasPrefix(line, "› ") && strings.Contains(line, label) {
				s.press(" ")
				return
			}
		}
		s.press("down")
	}
	s.t.Fatalf("no option %q:\n%s", label, s.flow.View())
}

func (s *screen) has(texts ...string) {
	s.t.Helper()
	view := s.flow.View()
	for _, want := range texts {
		if !strings.Contains(view, want) {
			s.t.Errorf("the view lacks %q:\n%s", want, view)
		}
	}
}

func (s *screen) manifestPath() string { return s.app.Paths().StatePaths().Manifest }

// records are the manifest's records of an entry.
func (s *screen) records(key string) []manifest.Record {
	s.t.Helper()
	m, err := manifest.Load(s.manifestPath())
	if err != nil {
		s.t.Fatal(err)
	}
	var out []manifest.Record
	for _, r := range m.Records {
		if r.Item != nil && *r.Item == key {
			out = append(out, *r)
		}
	}
	return out
}

// files is the content of every whole file an entry's records own; shared files such as
// settings.json outlive any one item.
func (s *screen) files(key string) map[string]string {
	s.t.Helper()
	out := map[string]string{}
	for _, r := range s.records(key) {
		if r.Kind != manifest.KindFile {
			continue
		}
		b, err := os.ReadFile(r.Path)
		if err != nil {
			s.t.Fatal(err)
		}
		out[r.Path] = string(b)
	}
	return out
}

// saved is the keys of the saved entries, unknown ones included.
func (s *screen) saved() []string {
	s.t.Helper()
	cfg, err := s.app.LoadConfig()
	if err != nil {
		s.t.Fatal(err)
	}
	var out []string
	for _, e := range cfg.Catalog {
		out = append(out, catalog.EntryKey(e.Item, e.Project))
	}
	for _, u := range cfg.Unknown {
		out = append(out, catalog.EntryKey(u.Item, u.Project))
	}
	return out
}

// gone fails unless the entry's files, records and saved entry are removed.
func (s *screen) gone(key string, files map[string]string) {
	s.t.Helper()
	for p := range files {
		if _, err := os.Stat(p); err == nil {
			s.t.Errorf("%s remains", p)
		}
	}
	if len(s.records(key)) != 0 || slices.Contains(s.saved(), key) {
		s.t.Errorf("%s: %d records, saved %v", key, len(s.records(key)), s.saved())
	}
}

// untouched fails unless the entry's files, records and saved entry are as before.
func (s *screen) untouched(key string, files map[string]string, records []manifest.Record) {
	s.t.Helper()
	// Removing another item may hand over what it created to these records.
	plain := func(records []manifest.Record) []manifest.Record {
		out := slices.Clone(records)
		for i := range out {
			out[i].CreatedDirs, out[i].CreatedFile, out[i].HookCreated = nil, nil, nil
		}
		return out
	}
	if !maps.Equal(files, s.files(key)) || !reflect.DeepEqual(plain(records), plain(s.records(key))) || !slices.Contains(s.saved(), key) {
		s.t.Errorf("%s changed: saved %v", key, s.saved())
	}
}

func (s *screen) rewrite(path, old, new string) {
	s.t.Helper()
	b, err := os.ReadFile(path)
	if err == nil {
		err = os.WriteFile(path, []byte(strings.ReplaceAll(string(b), old, new)), 0o644)
	}
	if err != nil {
		s.t.Fatal(err)
	}
}

// renameBrief makes the installed brief an item this version does not have, in the manifest
// and, when config is true, in the saved configuration.
func (s *screen) renameBrief(config bool) {
	s.t.Helper()
	s.rewrite(s.manifestPath(), `"brief@user"`, `"fake-gone@user"`)
	if config {
		s.rewrite(s.app.Paths().ConfigPath(), `"brief"`, `"fake-gone"`)
	}
}

// saveUnknown writes a saved configuration naming items this version does not have.
func (s *screen) saveUnknown(ids ...string) {
	s.t.Helper()
	entries := make([]string, len(ids))
	for i, id := range ids {
		entries[i] = `{"item":"` + id + `","runtimes":["claude"]}`
	}
	p := s.app.Paths().ConfigPath()
	err := os.MkdirAll(filepath.Dir(p), 0o755)
	if err == nil {
		err = os.WriteFile(p, []byte(`{"catalog":[`+strings.Join(entries, ",")+`]}`), 0o644)
	}
	if err != nil {
		s.t.Fatal(err)
	}
}

const (
	ladderKey  = "model-ladder@user"
	briefKey   = "brief@user"
	briefLabel = "Brief a Kaneo epic"
)

func ladderAndBrief(t *testing.T) *screen {
	t.Helper()
	s := newScreen(t)
	seedInstall(t, s.app)
	install(t, s.app, "brief", "", "claude")
	return s
}

func TestUninstallPickOneItem(t *testing.T) {
	s := ladderAndBrief(t)
	ladder, brief := s.files(ladderKey), s.files(briefKey)
	records := s.records(ladderKey)
	s.open(false, 200, 60).has("What do you want to uninstall?", "› Items:")
	s.press("enter")
	s.has("Which items do you want to uninstall?", "◻ "+briefLabel)
	s.check(briefLabel)
	s.press("enter")
	s.has(briefLabel, "Remove 1 item(s) and restore what they replaced?")
	s.press("y")
	s.has(": undid ")
	s.gone(briefKey, brief)
	s.untouched(ladderKey, ladder, records)
}

func TestUninstallChangesNothing(t *testing.T) {
	cases := map[string][]string{
		"first question": {"esc"},
		"item picker":    {"enter", "esc"},
		"agent picker":   {"down", "enter", "esc"},
		"confirm n":      {"enter", " ", "enter", "n"},
		"confirm esc":    {"enter", " ", "enter", "esc"},
	}
	for name, keys := range cases {
		t.Run(name, func(t *testing.T) {
			s := ladderAndBrief(t)
			before := tree(t, s.env.Root)
			s.open(false, 80, 24).press(keys...)
			if s.flow != nil {
				t.Errorf("the flow is still open:\n%s", s.flow.View())
			}
			if !maps.Equal(before, tree(t, s.env.Root)) {
				t.Error("the file tree changed")
			}
		})
	}
	t.Run("nothing picked", func(t *testing.T) {
		s := ladderAndBrief(t)
		before := tree(t, s.env.Root)
		s.open(false, 80, 24).press("enter", "enter")
		s.has("Select at least one.")
		if !maps.Equal(before, tree(t, s.env.Root)) {
			t.Error("the file tree changed")
		}
	})
}

func TestUninstallUnknownItem(t *testing.T) {
	for name, config := range map[string]bool{"saved and recorded": true, "manifest only": false} {
		t.Run(name, func(t *testing.T) {
			s := ladderAndBrief(t)
			if !config {
				cfg, err := s.app.LoadConfig()
				if err != nil {
					t.Fatal(err)
				}
				cfg.Catalog = slices.DeleteFunc(cfg.Catalog, func(e conf.Entry) bool { return e.Item == "brief" })
				if err := s.app.SaveConfig(cfg); err != nil {
					t.Fatal(err)
				}
			}
			s.renameBrief(config)
			files := s.files("fake-gone@user")
			s.open(false, 200, 60).press("enter")
			s.check("fake-gone (user, not in this version)")
			s.press("enter", "y")
			s.has("fake-gone (user, not in this version): undid ")
			s.gone("fake-gone@user", files)
		})
	}
	t.Run("config only", func(t *testing.T) {
		s := newScreen(t)
		s.saveUnknown("fake-gone")
		// no agent has records, so the item picker opens first
		s.open(false, 200, 60).has("Which items")
		s.press(" ", "enter", "y")
		s.has("fake-gone (user, not in this version): no files to remove, forgot its saved entry.")
		s.gone("fake-gone@user", nil)
	})
}

// An installed item above the channel is a known one: it lists in catalog order, before the
// unknown items.
func TestUninstallHiddenItem(t *testing.T) {
	const id, title = "zz-hidden", "Zz Hidden"
	t.Cleanup(catalog.RegisterTemporary(catalog.Item{
		ID:       id,
		Title:    title,
		Maturity: catalog.MaturityExperimental,
		Ops: func(ctx catalog.Context, entry conf.Entry, rt tiers.Runtime) []manifest.Op {
			return []manifest.Op{{
				Kind:      manifest.KindFile,
				Runtime:   rt,
				Component: "catalog",
				Path:      catalog.LayoutFor(ctx.Paths, rt, entry.Project).Skills + "/zz-hidden/SKILL.md",
				Label:     "zz hidden",
				Content:   "zz hidden body\n",
			}}
		},
	}))
	t.Cleanup(catalog.SetChannel("experimental"))
	s := ladderAndBrief(t)
	install(t, s.app, id, "", "claude")
	s.renameBrief(true)
	t.Cleanup(catalog.SetChannel("stable"))
	const key = id + "@user"
	hidden, ladder, unknown := s.files(key), s.files(ladderKey), s.files("fake-gone@user")
	ladderRecords, unknownRecords := s.records(ladderKey), s.records("fake-gone@user")
	s.open(false, 200, 60).press("enter")
	view := s.flow.View()
	at, gone := strings.Index(view, title), strings.Index(view, "fake-gone (user, not in this version)")
	if at < 0 || gone < 0 || at > gone || strings.Count(view, "not in this version") != 1 {
		t.Errorf("listed wrongly:\n%s", view)
	}
	s.check(title)
	s.press("enter", "y")
	s.has(": undid ")
	s.gone(key, hidden)
	s.untouched(ladderKey, ladder, ladderRecords)
	s.untouched("fake-gone@user", unknown, unknownRecords)
}

func TestUninstallAgentsWithUnknownItem(t *testing.T) {
	const note = "Left fake-gone (user, not in this version): it can only be removed from every agent at once. Pick it under Items."
	setup := func(t *testing.T) *screen {
		s := newScreen(t)
		seedInstall(t, s.app)
		install(t, s.app, "brief", "", "claude", "codex")
		s.renameBrief(true)
		return s
	}
	t.Run("one agent", func(t *testing.T) {
		s := setup(t)
		files, records := s.files("fake-gone@user"), s.records("fake-gone@user")
		s.open(false, 200, 60).press("down", "enter")
		s.check("Claude Code")
		s.press("enter")
		s.has(note, "Remove agent-config files")
		s.press("y")
		s.has(note, "Undid ")
		s.untouched("fake-gone@user", files, records)
		for _, r := range s.records(ladderKey) {
			if r.Runtime == "codex" {
				t.Errorf("%s remains for codex", r.Path)
			}
		}
		if len(s.records(ladderKey)) == 0 {
			t.Error("the claude ladder is gone")
		}
	})
	t.Run("every agent", func(t *testing.T) {
		s := setup(t)
		files := s.files("fake-gone@user")
		s.open(false, 200, 60).press("down", "enter", "enter", "y")
		s.gone("fake-gone@user", files)
		if len(s.records(ladderKey)) != 0 {
			t.Error("ladder records remain")
		}
	})
	t.Run("nothing to run", func(t *testing.T) {
		s := newScreen(t)
		install(t, s.app, "brief", "", "claude", "codex")
		s.renameBrief(true)
		before := tree(t, s.env.Root)
		s.open(false, 200, 60).press("down", "enter")
		s.check("Claude Code")
		s.press("enter")
		s.has(note)
		if strings.Contains(s.flow.View(), "Yes") || !maps.Equal(before, tree(t, s.env.Root)) {
			t.Errorf("asked or changed something:\n%s", s.flow.View())
		}
	})
}

func TestUninstallScopesAreSeparate(t *testing.T) {
	s := newScreen(t)
	install(t, s.app, "brief", "", "claude")
	install(t, s.app, "brief", s.env.Project, "claude")
	projectKey := catalog.EntryKey("brief", s.env.Project)
	user, files, records := s.files(briefKey), s.files(projectKey), s.records(projectKey)
	s.open(false, 300, 60).press("enter")
	s.has("(user)", "(project "+s.env.Project+")")
	s.press(" ", "enter", "y")
	s.gone(briefKey, user)
	s.untouched(projectKey, files, records)
}

func TestUninstallOneFailureKeepsGoing(t *testing.T) {
	s := ladderAndBrief(t)
	brief := s.files(briefKey)
	// give one ladder record a kind this version does not support
	raw, err := os.ReadFile(s.manifestPath())
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	var broken string
	for _, v := range m["records"].([]any) {
		if r := v.(map[string]any); broken == "" && r["item"] == ladderKey && r["kind"] == "file" {
			r["kind"], broken = "later-kind", r["path"].(string)
		}
	}
	if raw, err = json.Marshal(m); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.manifestPath(), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(broken); err != nil || len(s.records(ladderKey)) == 0 {
		t.Fatalf("broken record %q: %v", broken, err)
	}
	s.open(false, 300, 60).press("enter", "a", "enter", "y")
	s.has("error: Model ladder", "later-kind", briefLabel, ": undid ")
	s.gone(briefKey, brief)
}

// Records keep the name an item was installed under: a renamed one is listed once, as itself.
func TestUninstallRecordsUnderAnOldName(t *testing.T) {
	s := ladderAndBrief(t)
	files := s.files(briefKey)
	s.rewrite(s.manifestPath(), `"brief@user"`, `"kick-off@user"`)
	s.open(false, 200, 60).press("enter")
	view := s.flow.View()
	if strings.Count(view, briefLabel) != 1 || strings.Contains(view, "kick-off") || strings.Contains(view, "not in this version") {
		t.Errorf("listed wrongly:\n%s", view)
	}
	s.check(briefLabel)
	s.press("enter", "y")
	s.gone(briefKey, files)
	if left := s.records("kick-off@user"); len(files) == 0 || len(left) != 0 {
		t.Errorf("%d files, %d record(s) under the old name", len(files), len(left))
	}
}

func TestUninstallErrorPartwayShowsUndone(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a folder this user cannot write to")
	}
	s := newScreen(t)
	install(t, s.app, "brief", "", "claude", "codex")
	// records are undone last to first, so the first one fails after the others went
	records := s.records(briefKey)
	dir := filepath.Dir(records[0].Path)
	if len(records) < 2 || filepath.Dir(records[len(records)-1].Path) == dir {
		t.Fatalf("need records in two folders: %v", records)
	}
	// an edited file kept before the error does not offer to force the whole item
	edited := records[len(records)-1].Path
	if err := os.WriteFile(edited, []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.open(false, 300, 60).press("enter")
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	s.press(" ", "enter", "y")
	s.has("error: "+briefLabel, ": undid ")
	if !regexp.MustCompile(`: undid [1-9]\d* change\(s\)`).MatchString(s.flow.View()) {
		t.Errorf("nothing reported as undone:\n%s", s.flow.View())
	}
	s.has("Kept ")
	if strings.Contains(s.flow.View(), "Remove the files you changed too?") {
		t.Errorf("offers to force after an error:\n%s", s.flow.View())
	}
}

func TestUninstallItemsForce(t *testing.T) {
	s := newScreen(t)
	seedEdited(t, s.app)
	install(t, s.app, "brief", "", "claude")
	ladder, brief := s.files(ladderKey), s.files(briefKey)
	s.open(false, 200, 60).press("enter", "a", "enter", "y")
	s.has("Kept "+filepath.FromSlash("~/.codex/agents/ladder-read-fast.toml"), "Remove the files you changed too?")
	s.press("y")
	s.has("Removed 1 more.")
	if n := strings.Count(s.flow.View(), briefLabel); n != 1 {
		t.Errorf("brief is reported %d times:\n%s", n, s.flow.View())
	}
	s.gone(ladderKey, ladder)
	s.gone(briefKey, brief)
}

// The default item is said to stay only when it does.
func TestUninstallNotesDefaultItemStays(t *testing.T) {
	const commitKey, hint = "commit@user", "agi uninstall commit"
	for _, all := range []bool{false, true} {
		t.Run(fmt.Sprintf("all=%v", all), func(t *testing.T) {
			old := app.DefaultItem
			app.DefaultItem = "commit"
			t.Cleanup(func() { app.DefaultItem = old })
			s := newScreen(t)
			// commit is older than brief, so it is removed after it.
			install(t, s.app, "continue", "", "claude")
			if _, err := s.app.UninstallSelection(app.Selection{Key: "continue@user"}, false); err != nil {
				t.Fatal(err)
			}
			install(t, s.app, "brief", "", "claude")
			brief, commit := s.files(briefKey), s.files(commitKey)
			s.open(false, 200, 60).press("enter")
			if all {
				s.press("a")
			} else {
				s.check(briefLabel)
			}
			s.press("enter", "y")
			s.has(": undid ")
			s.gone(briefKey, brief)
			if all {
				s.gone(commitKey, commit)
			} else if len(commit) == 0 || !slices.Equal(s.saved(), []string{commitKey}) {
				t.Errorf("commit files = %d, saved = %v", len(commit), s.saved())
			}
			if got := strings.Contains(s.flow.View(), hint); got == all {
				t.Errorf("note = %v:\n%s", got, s.flow.View())
			}
		})
	}
}

func TestUninstallComposerAndComposed(t *testing.T) {
	const t3Key = "t3-code-integration@user"
	for _, answer := range []string{"n", "y"} {
		t.Run(answer, func(t *testing.T) {
			s := newScreen(t)
			install(t, s.app, "brief", "", "claude", "codex")
			install(t, s.app, "t3-code-integration", "", "claude", "codex")
			// An edit to each. The composer's own edited file is kept, so it stays installed and the
			// composed item's file does not change: that edit is kept too.
			kept := map[string]string{}
			for _, key := range []string{briefKey, t3Key} {
				p := slices.Sorted(maps.Keys(s.files(key)))[0]
				kept[key] = p
				if err := os.WriteFile(p, []byte("edited\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			s.open(false, 200, 60).press("enter", "a", "enter", "y")
			s.has("Remove the files you changed too?")
			s.press(answer)
			for key, p := range kept {
				b, err := os.ReadFile(p)
				if answer == "y" {
					if err == nil {
						t.Errorf("%s remains after force", p)
					}
					s.gone(key, nil)
					continue
				}
				if err != nil || string(b) != "edited\n" || len(s.records(key)) != 1 || !slices.Contains(s.saved(), key) {
					t.Errorf("the edited file was not kept: %q, %v, saved %v", b, err, s.saved())
				}
			}
		})
	}
}

// Removing a composer names the copy of an edited file it writes again.
func TestUninstallComposerNamesBackup(t *testing.T) {
	for _, name := range []string{"items", "forced"} {
		t.Run(name, func(t *testing.T) {
			s := newScreen(t)
			install(t, s.app, "brief", "", "claude")
			install(t, s.app, "t3-code-integration", "", "claude")
			skill := filepath.Join(s.env.Home, ".claude", "skills", "brief", "SKILL.md")
			if err := os.WriteFile(skill, []byte("edited\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			if name == "forced" {
				// Its own file is edited too, so only the second, forced run removes it.
				own := slices.Sorted(maps.Keys(s.files("t3-code-integration@user")))[0]
				if err := os.WriteFile(own, []byte("edited\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			s.open(false, 400, 60).press("enter")
			s.check("T3 Code")
			s.press("enter", "y")
			if name == "forced" {
				s.has("Remove the files you changed too?")
				s.press("y")
			}
			s.has(skill + " was edited since install; your copy was saved to ")
		})
	}
}

// Whatever the order, no empty shared file is left behind.
func TestUninstallLeavesNoEmptySharedFiles(t *testing.T) {
	for name, keys := range map[string][]string{
		"items":                       {"enter", "a", "enter", "y"},
		"agents with an unknown item": {"down", "enter", "enter", "y"},
	} {
		t.Run(name, func(t *testing.T) {
			s := ladderAndBrief(t)
			install(t, s.app, "commit", "", "claude", "codex")
			s.renameBrief(true)
			shared := []string{".claude/CLAUDE.md", ".claude/settings.json", ".codex/AGENTS.md"}
			for _, p := range shared {
				if _, err := os.Stat(filepath.Join(s.env.Home, p)); err != nil {
					t.Fatal(err)
				}
			}
			s.open(false, 200, 60).press(keys...)
			for _, p := range shared {
				if b, err := os.ReadFile(filepath.Join(s.env.Home, p)); err == nil {
					t.Errorf("%s remains: %q", p, b)
				}
			}
		})
	}
}

func TestUninstallShowsRestoreErrors(t *testing.T) {
	s := newScreen(t)
	install(t, s.app, "commit", s.env.Project, "codex", "opencode")
	// the agents share the project's AGENTS.md, recorded under one of them
	shared := filepath.Join(s.env.Project, "AGENTS.md")
	owner := ""
	for _, r := range s.records(catalog.EntryKey("commit", s.env.Project)) {
		if r.Path == shared {
			owner = string(r.Runtime)
		}
	}
	other := map[string]string{"codex": "OpenCode", "opencode": "Codex"}[owner]
	if other == "" {
		t.Fatalf("AGENTS.md is recorded under %q", owner)
	}
	// a folder where the restore writes its temporary file makes only the restore fail
	if err := os.MkdirAll(filepath.Join(shared+".agent-config-tmp", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	s.open(false, 300, 60).press("down", "enter")
	s.check(other)
	s.press("enter", "y")
	s.has("Undid ", "Could not restore ", shared)
}

func TestUninstallLongListScrolls(t *testing.T) {
	s := newScreen(t)
	ids := make([]string, 30)
	for i := range ids {
		ids[i] = fmt.Sprintf("item-%02d", i)
		if i%3 == 0 {
			ids[i] += strings.Repeat("-long", 20)
		}
	}
	s.saveUnknown(ids...)
	s.open(false, 80, 24)
	at := 0
	for _, want := range []int{0, 15, 29} {
		for ; at < want; at++ {
			s.press("down")
		}
		s.has(fmt.Sprintf("› ◻ item-%02d", want), "Which items")
		if n := strings.Count(s.flow.View(), "\n") + 1; n > 24-4 {
			t.Errorf("%d rows at option %d:\n%s", n, want, s.flow.View())
		}
	}
	s.has("more above")
	s.press("enter")
	s.has("Select at least one.", "› ◻ item-29")
	if n := strings.Count(s.flow.View(), "\n") + 1; n > 24-4 {
		t.Errorf("%d rows with the error", n)
	}
}

func TestUninstallAccessibleFirstQuestion(t *testing.T) {
	s := ladderAndBrief(t)
	s.open(true, 80, 24).has("What do you want to uninstall?", "> Items:", "  Agents:")
	s.press("j")
	s.has("  Items:", "> Agents:")
	s.press("k")
	s.has("> Items:")
}

const guideKey = "guide@user"

// seedGuide installs brief for claude and codex and, with runtimes, commit, renamed to the guide
// as an item this version does not have. earlier is a removal of the guide recorded before.
func seedGuide(t *testing.T, earlier []tiers.Runtime, runtimes ...string) *screen {
	t.Helper()
	s := newScreen(t)
	install(t, s.app, "brief", "", "claude", "codex")
	if len(runtimes) > 0 {
		install(t, s.app, "commit", "", runtimes...)
		s.rewrite(s.manifestPath(), `"commit@user"`, `"guide@user"`)
		s.rewrite(s.app.Paths().ConfigPath(), `"commit"`, `"guide"`)
		if len(s.records(guideKey)) == 0 || !slices.Contains(s.saved(), guideKey) {
			t.Fatalf("the guide is not seeded: saved %v", s.saved())
		}
	}
	if len(earlier) > 0 {
		cfg, err := s.app.LoadConfig()
		if err != nil {
			t.Fatal(err)
		}
		cfg.RemoveGuide(earlier)
		if err := s.app.SaveConfig(cfg); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

// removedGuide fails unless the runtimes the guide is remembered as removed from are want.
func (s *screen) removedGuide(want ...tiers.Runtime) {
	s.t.Helper()
	cfg, err := s.app.LoadConfig()
	if err != nil {
		s.t.Fatal(err)
	}
	if !slices.Equal(cfg.GuideRemoved, want) || cfg.HasGuideRemoval() != (len(want) > 0) {
		s.t.Errorf("guide removed from %v, want %v", cfg.GuideRemoved, want)
	}
}

func TestUninstallGuideByName(t *testing.T) {
	s := seedGuide(t, nil, "claude", "codex")
	guide, brief := s.files(guideKey), s.files(briefKey)
	records := s.records(briefKey)
	s.open(false, 200, 60).press("enter")
	label := app.EntryLabel(guideKey, s.app.Tildify)
	s.check(label)
	s.press("enter", "y")
	s.has(label + ": undid ")
	s.gone(guideKey, guide)
	s.untouched(briefKey, brief, records)
	s.removedGuide("claude", "codex")
}

func TestUninstallEverythingForgetsGuideRemoval(t *testing.T) {
	for name, runtimes := range map[string][]string{"guide installed": {"claude", "codex"}, "no guide": nil} {
		t.Run(name, func(t *testing.T) {
			s := seedGuide(t, []tiers.Runtime{"opencode"}, runtimes...)
			guide, brief := s.files(guideKey), s.files(briefKey)
			s.removedGuide("opencode")
			s.open(false, 200, 60).press("down", "enter", "enter", "y")
			s.gone(guideKey, guide)
			s.gone(briefKey, brief)
			s.removedGuide()
		})
	}
}

// Removing one agent does not name the guide, whether it goes with the agent or some of it stays.
// An item this version does not have stays whole; a known one loses only that agent's part.
func TestUninstallAgentKeepsGuideRemoval(t *testing.T) {
	for name, runtimes := range map[string][]string{
		"guide goes":  {"codex"},
		"guide stays": {"claude", "codex"},
		"no guide":    nil,
	} {
		t.Run(name, func(t *testing.T) {
			s := seedGuide(t, []tiers.Runtime{"opencode"}, runtimes...)
			guide, records := s.files(guideKey), s.records(guideKey)
			s.open(false, 200, 60).press("down", "enter")
			s.check("Claude Code") // uncheck it: Codex only
			s.press("enter", "y")
			s.has("ndid ")
			for _, r := range s.records(briefKey) {
				if r.Runtime == "codex" {
					t.Errorf("%s remains for codex", r.Path)
				}
			}
			switch name {
			case "guide goes":
				s.gone(guideKey, guide)
			case "guide stays":
				if _, known := catalog.Lookup(conf.GuideItem); !known {
					s.untouched(guideKey, guide, records)
					break
				}
				claude := slices.DeleteFunc(slices.Clone(records), func(r manifest.Record) bool { return r.Runtime != "claude" })
				claudeFiles := maps.Clone(guide)
				for _, r := range records {
					if r.Runtime != "codex" || r.Kind != manifest.KindFile {
						continue
					}
					delete(claudeFiles, r.Path)
					if _, err := os.Stat(r.Path); err == nil {
						t.Errorf("%s remains", r.Path)
					}
				}
				if len(claude) == 0 || len(claude) == len(records) {
					t.Fatalf("need guide records of both agents: %v", records)
				}
				// only Claude's records and files are left
				s.untouched(guideKey, claudeFiles, claude)
				cfg, err := s.app.LoadConfig()
				if err != nil {
					t.Fatal(err)
				}
				for _, e := range cfg.Catalog {
					if e.Item == conf.GuideItem && !slices.Equal(e.Runtimes, []tiers.Runtime{"claude"}) {
						t.Errorf("the guide is saved for %v, want claude", e.Runtimes)
					}
				}
			}
			s.removedGuide("opencode")
		})
	}
}
