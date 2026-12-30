package configscreen_test

import (
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/teatest"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/tiers"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
	"github.com/elvisgastelum/agent-config/internal/tui/apptest"
	"github.com/elvisgastelum/agent-config/internal/tui/configscreen"
)

// installTrack installs the Track progress item for Claude Code in the mode, at user scope when project is "".
func installTrack(project, mode string) func(testing.TB, *app.App) {
	return func(t testing.TB, a *app.App) {
		t.Helper()
		cfg, err := a.LoadConfig()
		if err != nil {
			t.Fatal(err)
		}
		o := app.InstallOptions{Runtimes: []string{"claude"}, Settings: map[string]string{"tracking": mode}}
		if project != "" {
			o.Project = &project
		}
		plan, err := a.PlanInstall(&cfg, "track", o)
		if err != nil {
			t.Fatal(err)
		}
		res, err := a.Apply(cfg, plan)
		if err != nil || len(res.Errors) > 0 {
			t.Fatal(err, res.Errors)
		}
	}
}

// optional is the content of the file, "" when it does not exist.
func optional(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

// hooks are the inbox hooks in the settings of the user.
func (s *session) hooks() []string {
	s.T.Helper()
	text := optional(s.T.(*testing.T), filepath.Join(s.Env.Home, ".claude", "settings.json"))
	var out []string
	for _, name := range []string{"inbox-start", "inbox-prompt", "inbox-checkpoint", "inbox-stop"} {
		if strings.Contains(text, name) {
			out = append(out, name)
		}
	}
	return out
}

// hasServer reports whether Claude Code has the agi MCP server at user scope.
func (s *session) hasServer() bool {
	s.T.Helper()
	return strings.Contains(optional(s.T.(*testing.T), s.App.Paths().ClaudeJSONPath()), `"agi": {`)
}

// rest is what the screen printed after the last wait, once it has ended.
func (s *session) rest() string {
	s.T.Helper()
	b, err := io.ReadAll(s.TM.FinalOutput(s.T, teatest.WithFinalTimeout(apptest.Timeout)))
	if err != nil {
		s.T.Fatal(err)
	}
	return string(b)
}

func writeConfig(content string) func(testing.TB, *app.App) {
	return func(t testing.TB, a *app.App) {
		p := a.Paths().ConfigPath()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

var bannedWord = regexp.MustCompile(`(?i)\bhubs?\b`)

func TestGlobalShowsModesByName(t *testing.T) {
	root := gitEnv(t)
	repo := mkRepo(t, root, "repo")
	s := startIn(t, repo, seed(func(c *config.Config) { c.Plans.Tracking = "plan-repo" }))
	s.wait("[Global]", "plan-repo (current)")
	out := s.seen.String()
	for _, name := range []string{"solo", "shared", "plan-repo", "kaneo"} {
		if line(out, " "+name) == "" {
			t.Errorf("the mode %q is not shown:\n%s", name, out)
		}
	}
	if l := line(out, "plan-repo (current)"); !strings.Contains(l, ">") {
		t.Errorf("the cursor is not on plan-repo: %q", l)
	}
	s.key(tea.KeyTab)
	s.wait("[Repository]", "Personal (this machine)")
	repository := s.seen.String()
	s.key(tea.KeyShiftTab)
	s.wait("[Global]")
	s.Press("enter") // saving shows what is left to do for the mode
	s.wait("Saved plan-repo to", "Next: install Track progress", "Next: "+repo)
	global := s.seen.String()
	s.Press("esc")
	s.Finish()
	for _, view := range []string{global, repository, s.rest()} {
		if bannedWord.MatchString(view) {
			t.Errorf("the screen says %q:\n%s", bannedWord.FindString(view), view)
		}
	}
}

func TestGlobalInboxModeChangesTheHooks(t *testing.T) {
	gitEnv(t)
	s := startIn(t, "", installTrack("", "plan-repo"))
	s.wait("[Global]", "plan-repo (current)", "deltas (current)")
	if got := s.hooks(); !slices.Equal(got, []string{"inbox-start", "inbox-prompt"}) {
		t.Fatalf("hooks after the install: %q", got)
	}
	// The cursor starts on plan-repo; the inbox modes follow kaneo.
	for _, step := range []struct {
		keys []string
		mode config.InboxMode
		want []string
	}{
		{[]string{"down", "down", "down", "down", "down"}, config.InboxOff, nil},
		{[]string{"up"}, config.InboxCheckpoints, []string{"inbox-start", "inbox-checkpoint", "inbox-stop"}},
		{[]string{"up", "up"}, config.InboxDeltas, []string{"inbox-start", "inbox-prompt"}},
	} {
		s.Press(step.keys...)
		s.Press("enter")
		s.wait("Saved " + string(step.mode) + " to")
		if got := load(t, s.App).InboxMode; got != step.mode {
			t.Errorf("saved inbox mode = %q, want %q", got, step.mode)
		}
		if got := s.hooks(); !slices.Equal(got, step.want) {
			t.Errorf("%s: hooks = %q, want %q", step.mode, got, step.want)
		}
	}
	s.Press("esc")
	s.Finish()
}

func TestGlobalLeavingPlanRepo(t *testing.T) {
	t.Run("item installed", func(t *testing.T) {
		gitEnv(t)
		s := startIn(t, "", installTrack("", "plan-repo"))
		s.wait("[Global]", "plan-repo (current)")
		if !s.hasServer() || len(s.hooks()) == 0 {
			t.Fatalf("the install has no server or hooks: %v, %q", s.hasServer(), s.hooks())
		}
		s.Press("up", "enter") // shared
		s.wait("Saved shared to")
		if s.hasServer() || len(s.hooks()) != 0 {
			t.Errorf("left server %v, hooks %q", s.hasServer(), s.hooks())
		}
		s.Press("esc")
		s.Finish()
	})
	t.Run("without the item", func(t *testing.T) {
		gitEnv(t)
		s := startIn(t, "", seed(func(c *config.Config) { c.Plans.Tracking = "plan-repo" }))
		s.wait("[Global]", "plan-repo (current)")
		before := tree(t, s.Env.Root)
		s.Press("up", "enter") // shared
		s.wait("Saved shared to")
		s.Press("esc")
		s.Finish()
		after := tree(t, s.Env.Root)
		rel, err := filepath.Rel(s.Env.Root, s.App.Paths().ConfigPath())
		if err != nil {
			t.Fatal(err)
		}
		if after[rel] == before[rel] {
			t.Error("config.json did not change")
		}
		delete(before, rel)
		delete(after, rel)
		if !maps.Equal(before, after) {
			t.Errorf("other files changed: %v, was %v", after, before)
		}
	})
}

func TestGlobalUnknownInboxModeIsKept(t *testing.T) {
	gitEnv(t)
	s := startIn(t, "", writeConfig(`{"inboxMode":"later"}`))
	s.wait("[Global]", "solo (current)", "Could not use the saved mode", "later")
	// Up from the first row wraps to the last tracking mode, not to an inbox row.
	s.Press("up", "enter")
	s.wait("Saved kaneo to")
	s.Press("down", "enter")
	s.wait("Saved solo to")
	s.Press("down", "down", "down", "down", "enter") // all the way round
	s.Press("down", "enter")
	s.wait("Saved shared to")
	s.Press("esc")
	s.Finish()

	if got := readFile(t, s.App.Paths().ConfigPath()); !strings.Contains(got, `"later"`) {
		t.Errorf("the unknown inbox mode was written over:\n%s", got)
	}
	if got := load(t, s.App).Plans.Tracking; got != "git" {
		t.Errorf("saved tracking = %q, want git", got)
	}
}

func TestGlobalUnknownTrackingIsNeverSavedOver(t *testing.T) {
	gitEnv(t)
	const content = `{"plans":{"tracking":"later"}}`
	s := startIn(t, "", writeConfig(content))
	s.wait("Could not use the saved configuration", "later")
	s.Press("enter", "down", "enter")
	s.Press("esc")
	s.Finish()
	if got := readFile(t, s.App.Paths().ConfigPath()); got != content {
		t.Errorf("config.json changed: %q", got)
	}
	if strings.Contains(s.seen.String()+s.rest(), "Saved") {
		t.Error("a save was reported")
	}
}

func TestRepositoryTeamSaveUpdatesTheTrackBlock(t *testing.T) {
	root := gitEnv(t)
	repo := mkRepo(t, root, "repo")
	var block string
	s := startIn(t, repo, func(tb testing.TB, a *app.App) {
		installTrack(repo, "solo")(tb, a)
		block = catalog.LayoutFor(a.Paths(), tiers.Claude, repo).Instructions
	})
	s.openRepository("solo (current)")
	if got := readFile(t, block); !strings.Contains(got, "the mode `solo`") {
		t.Fatalf("block after the install:\n%s", got)
	}
	s.Press("down", "enter") // Team shared
	s.wait("Saved shared to")
	saved := readFile(t, block)
	if !strings.Contains(saved, "the mode `shared`") || strings.Contains(saved, "the mode `solo`") {
		t.Errorf("block after the team save:\n%s", saved)
	}
	s.down(rowsPerSection + 2) // Personal kaneo
	s.Press("enter")
	s.wait("Saved kaneo to")
	s.Press("esc")
	s.Finish()

	if got := layerFile(t, filepath.Join(repo, ".plans", "settings.local.json")).Tracking; got != "kaneo" {
		t.Errorf("personal tracking = %q, want kaneo", got)
	}
	if got := readFile(t, block); got != saved {
		t.Errorf("a personal save changed the block:\n%s\nwas:\n%s", got, saved)
	}
}

// On a small full screen terminal the whole of the next command is there, from both tabs.
func TestNextStepsOnASmallTerminal(t *testing.T) {
	for _, tab := range []string{"Global", "Repository"} {
		t.Run(tab, func(t *testing.T) {
			root := gitEnv(t)
			repo := mkRepo(t, root, "repo")
			h := apptest.Start(t, apptest.Options{Start: func(e *tuiapp.Env) tuiapp.Flow {
				e.Project = repo
				return configscreen.Open(e)
			}})
			h.WaitFor("Track progress", "kaneo")
			if tab == "Repository" {
				h.TM.Send(tea.KeyMsg{Type: tea.KeyTab})
				h.WaitFor("Personal (this machine)")
				h.Press("down")
			}
			h.Press("down", "down", "enter") // plan-repo
			h.WaitFor("Next: install Track progress.", "agi install track --tracking plan-repo")
			h.Press("esc")
			h.Finish()
		})
	}
}

// A step that failed is told after the app too, when the save opens the offer to connect.
func TestRepositoryReportsAFailedStepBesideTheOffer(t *testing.T) {
	root := gitEnv(t)
	repo := mkRepo(t, root, "repo")
	var env *tuiapp.Env
	h := apptest.Start(t, apptest.Options{Setup: installTrack(repo, "solo"), Start: func(e *tuiapp.Env) tuiapp.Flow {
		env, e.Project = e, repo
		return configscreen.Open(e)
	}})
	// The file of the MCP server cannot be written.
	if err := os.Mkdir(filepath.Join(repo, ".mcp.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	h.WaitFor("[Global]", "kaneo")
	h.TM.Send(tea.KeyMsg{Type: tea.KeyTab})
	h.WaitFor("Personal (this machine)")
	h.Press("down", "down", "enter") // from solo to plan-repo
	h.WaitFor("A step of the Track progress item failed", "Not now")
	h.Press("ctrl+c")
	h.Finish()
	if got := strings.Join(env.Results(), "\n"); !strings.Contains(got, "Saved plan-repo to") || !strings.Contains(got, ".mcp.json") {
		t.Errorf("after quit: %q", got)
	}
}

// The commands that connect come with an item, so without one there is no offer.
func TestRepositoryPlanRepoWithoutTheCommands(t *testing.T) {
	root := gitEnv(t)
	repo := mkRepo(t, root, "repo")
	s := startIn(t, repo, nil)
	s.openRepository("Team (committed)")
	s.down(3) // Team plan-repo
	s.Press("enter")
	s.wait("Saved plan-repo to", "Next: install Track progress")
	s.Press("esc")
	s.Finish()
	if out := s.seen.String() + s.rest(); strings.Contains(out, "Not now") {
		t.Errorf("an offer that cannot work:\n%s", out)
	}
}

func TestRepositoryPlanRepoOffersToConnect(t *testing.T) {
	root := gitEnv(t)
	repo := mkRepo(t, root, "repo")
	s := startIn(t, repo, installTrack("", "solo"))
	s.openRepository("Team (committed)")
	s.down(3) // Team plan-repo
	s.Press("enter")
	s.wait("has no plan repo yet", "Connect", "Create", "Not now")
	s.Press("ctrl+c")
	s.Finish()
	if got := layerFile(t, filepath.Join(repo, ".plans", "settings.json")).Tracking; got != "plan-repo" {
		t.Errorf("team tracking = %q, want plan-repo", got)
	}
}

func TestRepositoryPlanRepoWithAPlanRepoDoesNotOffer(t *testing.T) {
	root := gitEnv(t)
	repo := mkRepo(t, root, "repo")
	file := filepath.Join(repo, ".plans", "settings.json")
	writeFile(t, file, `{"planRepo":{"remote":"git@example.com:team/plans.git","product":"web"}}`)
	s := startIn(t, repo, nil)
	s.openRepository("Team (committed)")
	s.down(3) // Team plan-repo
	s.Press("enter")
	s.wait("Saved plan-repo to")
	s.Press("esc")
	s.Finish()
	if out := s.seen.String() + s.rest(); strings.Contains(out, "Not now") {
		t.Errorf("a connected repository got the offer:\n%s", out)
	}
	if got := layerFile(t, file); got.Tracking != "plan-repo" || got.PlanRepoProduct != "web" {
		t.Errorf("got %+v", got)
	}
}

// installOldKaneo leaves an install of the retired kaneo item for the user beside another saved tracking.
func installOldKaneo(t testing.TB, a *app.App) {
	cfg, err := a.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	plan, err := a.PlanInstall(&cfg, "kaneo", app.InstallOptions{Runtimes: []string{"claude"}, Settings: map[string]string{"url": "https://k.example.com"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Apply(cfg, plan); err != nil {
		t.Fatal(err)
	}
	cfg.Plans.Tracking = "git"
	cfg.Catalog[0].MigratedFrom = "kaneo"
	if err := a.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
}

func TestGlobalChoiceForTheOldKaneoItem(t *testing.T) {
	const notice = "The kaneo item of before is still installed here"
	for _, mode := range []string{"kaneo", "shared"} {
		t.Run(mode, func(t *testing.T) {
			gitEnv(t)
			s := startIn(t, "", installOldKaneo)
			s.wait("[Global]", "shared (current)", notice)
			if mode == "kaneo" {
				s.Press("down", "down")
			}
			s.Press("enter")
			s.wait("Saved " + mode + " to")
			s.Press("esc")
			s.Finish()
			cfg := load(t, s.App)
			if e := cfg.Catalog[0]; e.MigratedFrom != "" {
				t.Errorf("entry %+v", e)
			}
			skill := optional(t, filepath.Join(s.Env.Home, ".claude", "skills", "kaneo-work-tracking", "SKILL.md"))
			if (skill != "") != (mode == "kaneo") {
				t.Errorf("mode %s, the Kaneo skill is there: %v", mode, skill != "")
			}
		})
	}
}

// The Team section of a repository with the kaneo item of before opens on inherit, since nothing is saved there. Enter on
// it chooses no mode, so what the item installed stays.
func TestRepositoryInheritKeepsTheOldKaneoItem(t *testing.T) {
	root := gitEnv(t)
	repo := mkRepo(t, root, "repo")
	s := startIn(t, repo, func(t testing.TB, a *app.App) {
		cfg, err := a.LoadConfig()
		if err != nil {
			t.Fatal(err)
		}
		plan, err := a.PlanInstall(&cfg, "kaneo", app.InstallOptions{Runtimes: []string{"claude"}, Project: &repo, Settings: map[string]string{"url": "https://k.example.com"}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := a.Apply(cfg, plan); err != nil {
			t.Fatal(err)
		}
	})
	server := filepath.Join(repo, ".mcp.json")
	before := readFile(t, server)
	s.openRepository("inherit (current)")
	s.Press("enter")
	s.wait("Saved inherit to")
	if got := optional(t, server); got != before {
		t.Errorf(".mcp.json = %q, want %q", got, before)
	}
	s.Press("down", "enter")
	s.wait("Saved solo to")
	s.Press("esc")
	s.Finish()
	if got := optional(t, server); got != "" {
		t.Errorf("the Kaneo server stayed after another mode was chosen: %s", got)
	}
}
