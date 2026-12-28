package configscreen_test

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/teatest"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/config"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
	"github.com/elvisgastelum/agent-config/internal/tui/apptest"
	"github.com/elvisgastelum/agent-config/internal/tui/configscreen"
)

// wide is a terminal wide enough that a line with a temporary path is not cut.
const wide, high = 300, 40

// Each section has five rows: inherit, solo, team, solo-with-kaneo, team-with-kaneo.
const rowsPerSection = 5

// gitEnv isolates git from the real user config and returns a fresh evaluated temp root. Call it
// before the screen starts: the screen runs git with this environment.
func gitEnv(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "Test")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Test")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.com")
	// An inherited repository (tests run from a git hook) must not leak in.
	for _, k := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE"} {
		t.Setenv(k, "")
		_ = os.Unsetenv(k)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Every directory the tests use lives under root.
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(root))
	return root
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func mkRepo(t *testing.T, parent, name string) string {
	t.Helper()
	dir := filepath.Join(parent, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "init", "-q")
	return dir
}

// plain is a directory under root that is not in any repository.
func plain(t *testing.T, root string) string {
	t.Helper()
	dir := filepath.Join(root, "plain")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// startIn is start with the project set to dir, as --project does.
func startIn(t *testing.T, dir string, setup func(testing.TB, *app.App)) *session {
	t.Helper()
	open := func(e *tuiapp.Env) tuiapp.Flow {
		e.Project = dir
		return configscreen.Open(e)
	}
	return &session{Harness: apptest.Start(t, apptest.Options{
		Start: open, Setup: setup, Accessible: true, Width: wide, Height: high,
	})}
}

// reopenIn is reopen with the project set to dir.
func reopenIn(t *testing.T, s *session, dir string) *session {
	t.Helper()
	env := &tuiapp.Env{App: s.App, Project: dir, Accessible: true}
	m := tuiapp.NewStandalone(env, open)
	tm := teatest.NewTestModel(t, m, teatest.WithInitialTermSize(wide, high))
	return &session{Harness: &apptest.Harness{T: t, Env: s.Env, App: s.App, TM: tm, Model: m}}
}

// openRepository switches to the Repository tab and waits for it and the texts to be on screen;
// it returns what the screen printed from that tab on: the end of the Global tab's frame may
// still come after its first line was seen.
func (s *session) openRepository(texts ...string) string {
	s.T.Helper()
	s.wait("[Global]")
	s.key(tea.KeyTab)
	s.wait(append([]string{"[Repository]"}, texts...)...)
	out := s.seen.String()
	return out[strings.Index(out, "[Repository]"):]
}

// down presses the down key n times.
func (s *session) down(n int) { s.Press(slices.Repeat([]string{"down"}, n)...) }

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// layerFile reads and parses a layer file.
func layerFile(t *testing.T, path string) config.PlanSettings {
	t.Helper()
	ps, err := config.ParsePlanSettings([]byte(readFile(t, path)))
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return ps
}

// tree is every directory and file under dir with its content; a missing dir is an empty tree.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	m := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == dir && errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		if d.IsDir() {
			m[rel+"/"] = ""
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		m[rel] = string(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestRepositoryTeamSave(t *testing.T) {
	root := gitEnv(t)
	repo := mkRepo(t, root, "repo")
	s := startIn(t, repo, nil)
	s.openRepository("Team (committed)", "Personal (this machine)")
	s.down(2) // the cursor starts on the Team inherit row; team is two rows down
	s.Press("enter")
	s.wait("Saved team to")
	if got := layerFile(t, filepath.Join(repo, ".plans", "settings.json")).Tracking; got != "git" {
		t.Errorf("team tracking = %q, want git", got)
	}
	if exists(filepath.Join(repo, ".plans", "settings.local.json")) {
		t.Error("a team save created the personal file")
	}
	s.Press("esc")
	s.Finish()

	r := reopenIn(t, s, repo)
	r.openRepository("team (current)")
	if l := line(r.seen.String(), "team (current)"); !strings.Contains(l, ">") {
		t.Errorf("the cursor is not on the current team row: %q", l)
	}
	r.Press("esc")
	r.Finish()
}

func TestRepositoryPersonalSaveInLinkedWorktree(t *testing.T) {
	root := gitEnv(t)
	main := mkRepo(t, root, "main")
	git(t, main, "commit", "--allow-empty", "-m", "init", "-q")
	wt := filepath.Join(root, "wt")
	git(t, main, "worktree", "add", "-q", wt, "-b", "feature")

	s := startIn(t, wt, nil)
	out := s.openRepository("Personal (this machine)", "main checkout")
	if l := line(out, "Personal (this machine)"); !strings.Contains(l, "main checkout") {
		t.Errorf("the Personal heading does not name the main checkout: %q", l)
	}
	s.down(rowsPerSection + 2) // the Personal team row
	s.Press("enter")
	s.wait("Saved team to")
	if got := layerFile(t, filepath.Join(main, ".plans", "settings.local.json")).Tracking; got != "git" {
		t.Errorf("personal tracking = %q, want git", got)
	}
	if exists(filepath.Join(wt, ".plans")) {
		t.Error("the linked worktree got a .plans directory")
	}
	if got := readFile(t, filepath.Join(main, ".plans", ".gitignore")); !strings.Contains(got, "settings.local.json") {
		t.Errorf("main .gitignore = %q, want it to list settings.local.json", got)
	}
	if exists(filepath.Join(main, ".plans", "settings.json")) {
		t.Error("a personal save created the team file")
	}
	s.Press("esc")
	s.Finish()
}

func TestRepositoryOutsideRepo(t *testing.T) {
	root := gitEnv(t)
	dir := plain(t, root)
	s := startIn(t, dir, nil)
	out := s.openRepository("not inside a git repository", "--project <dir>")
	if strings.Contains(out, "Team (committed)") {
		t.Errorf("the sections are shown outside a repository:\n%s", out)
	}
	before := tree(t, dir)
	s.Press("enter", "down", "enter")
	// Back on Global, a save still works.
	s.key(tea.KeyShiftTab)
	s.wait("[Global]", "team-with-kaneo")
	s.Press("down", "enter")
	s.wait("Saved team to")
	s.Press("esc")
	s.Finish()

	if after := tree(t, dir); !maps.Equal(before, after) {
		t.Errorf("files appeared under the project: %v, was %v", after, before)
	}
	if got := load(t, s.App).Plans.Tracking; got != "git" {
		t.Errorf("global tracking = %q, want git", got)
	}
}

func TestRepositoryWithoutProjectIsDisabled(t *testing.T) {
	s := startIn(t, "", nil)
	out := s.openRepository("the project directory is not inside a git repository", "--project <dir>")
	if strings.Contains(out, "Team (committed)") {
		t.Errorf("the sections are shown without a project:\n%s", out)
	}
	before := tree(t, s.Env.Root)
	state := s.State()
	s.Press("enter", "down", "enter", "up", "enter")
	s.Press("esc")
	s.Finish()
	if after := tree(t, s.Env.Root); !maps.Equal(before, after) {
		t.Errorf("files changed: %v, was %v", after, before)
	}
	s.AssertUnchanged(state)
}

func TestRepositoryKaneoRowsBothCurrent(t *testing.T) {
	for name, file := range map[string]string{"team": "settings.json", "personal": "settings.local.json"} {
		t.Run(name, func(t *testing.T) {
			root := gitEnv(t)
			repo := mkRepo(t, root, "repo")
			writeFile(t, filepath.Join(repo, ".plans", file), `{"tracking":"kaneo"}`)
			s := startIn(t, repo, nil)
			out := s.openRepository("solo-with-kaneo (current)", "team-with-kaneo (current)", "same saved setting as team-with-kaneo")
			if l := line(out, "solo-with-kaneo (current)"); !strings.Contains(l, "same saved setting as team-with-kaneo") {
				t.Errorf("solo-with-kaneo has no hint: %q", l)
			}
			if name == "team" {
				if l := line(out, "team-with-kaneo (current)"); !strings.Contains(l, ">") {
					t.Errorf("the cursor is not on team-with-kaneo: %q", l)
				}
				if l := line(out, "solo-with-kaneo (current)"); strings.Contains(l, ">") {
					t.Errorf("the cursor is on solo-with-kaneo: %q", l)
				}
			}
			for _, other := range []string{"solo (current)", "team (current)"} {
				if l := line(out, other); l != "" {
					t.Errorf("%q is current although the file says kaneo: %q", other, l)
				}
			}
			s.Press("esc")
			s.Finish()
		})
	}
}

func TestRepositoryKaneoFieldsKept(t *testing.T) {
	root := gitEnv(t)
	repo := mkRepo(t, root, "repo")
	file := filepath.Join(repo, ".plans", "settings.json")
	writeFile(t, file, `{"tracking":"git","kaneo":{"url":"https://k.example.com","project":"p"}}`)
	s := startIn(t, repo, nil)
	s.openRepository("team (current)")
	s.Press("up", "enter") // solo
	s.wait("Saved solo to")
	s.Press("esc")
	s.Finish()

	got := layerFile(t, file)
	if got.Tracking != "local" {
		t.Errorf("tracking = %q, want local", got.Tracking)
	}
	if got.KaneoURL != "https://k.example.com" || got.KaneoProject != "p" || got.KaneoInstance != "" {
		t.Errorf("the Kaneo fields changed: %+v", got)
	}
}

func TestRepositoryKeepsTeamOnlyKeys(t *testing.T) {
	root := gitEnv(t)
	repo := mkRepo(t, root, "repo")
	file := filepath.Join(repo, ".plans", "settings.json")
	writeFile(t, file, `{"minAgiVersion":"0.36.0","tracking":"git","planRepo":{"remote":"git@github.com:team/plans.git","product":"yoomi"}}`)
	s := startIn(t, repo, nil)
	s.openRepository("team (current)")
	s.Press("up", "enter") // solo
	s.wait("Saved solo to")
	s.Press("esc")
	s.Finish()

	got := layerFile(t, file)
	if got.MinAgiVersion != "0.36.0" || got.Tracking != "local" ||
		got.PlanRepoRemote != "git@github.com:team/plans.git" || got.PlanRepoProduct != "yoomi" {
		t.Errorf("got %+v", got)
	}
}

func TestRepositoryInheritClearsTrackingOnly(t *testing.T) {
	root := gitEnv(t)
	repo := mkRepo(t, root, "repo")
	file := filepath.Join(repo, ".plans", "settings.json")
	writeFile(t, file, `{"tracking":"git","kaneo":{"url":"https://k.example.com","project":"p"}}`)
	s := startIn(t, repo, nil)
	s.openRepository("team (current)")
	s.Press("up", "up", "enter") // inherit
	s.wait("Saved inherit to")
	s.Press("esc")
	s.Finish()

	got := layerFile(t, file)
	if got.Tracking != "" {
		t.Errorf("tracking = %q, want it cleared", got.Tracking)
	}
	if got.KaneoURL != "https://k.example.com" || got.KaneoProject != "p" {
		t.Errorf("the Kaneo fields changed: %+v", got)
	}
}

func TestRepositoryInvalidLayerIsNeverSavedOver(t *testing.T) {
	cases := map[string]string{
		"invalid json":   `{`,
		"empty array":    `[]`,
		"bad value":      `{"tracking":"x"}`,
		"unknown member": `{"tracking":"git","extra":1}`,
		"token key":      `{"tracking":"git","kaneoToken":"secret"}`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			root := gitEnv(t)
			repo := mkRepo(t, root, "repo")
			team := filepath.Join(repo, ".plans", "settings.json")
			personal := filepath.Join(repo, ".plans", "settings.local.json")
			writeFile(t, team, content)
			s := startIn(t, repo, nil)
			s.openRepository("Could not use", "Personal (this machine)")
			// The cursor starts on the Personal section and never enters the Team one: up wraps over
			// its rows to the end of the Personal section.
			s.Press("up", "down", "down", "down", "enter") // Personal team
			s.wait("Saved team to")
			s.Press("esc")
			s.Finish()

			if got := readFile(t, team); got != content {
				t.Errorf("the Team file changed: %q, was %q", got, content)
			}
			if got := layerFile(t, personal).Tracking; got != "git" {
				t.Errorf("personal tracking = %q, want git", got)
			}
		})
	}
}

func TestRepositoryOpeningWritesNothing(t *testing.T) {
	cases := map[string]func(*testing.T, string){
		"no plans dir": func(*testing.T, string) {},
		"both layers": func(t *testing.T, repo string) {
			writeFile(t, filepath.Join(repo, ".plans", "settings.json"), `{"tracking":"git"}`)
			writeFile(t, filepath.Join(repo, ".plans", "settings.local.json"), `{"tracking":"kaneo"}`)
		},
	}
	for name, prepare := range cases {
		t.Run(name, func(t *testing.T) {
			root := gitEnv(t)
			repo := mkRepo(t, root, "repo")
			prepare(t, repo)
			plans := filepath.Join(repo, ".plans")
			before := tree(t, plans)
			s := startIn(t, repo, nil)
			state := s.State()
			s.openRepository("Team (committed)")
			s.Press("down", "up")
			s.Press("esc")
			s.Finish()
			if after := tree(t, plans); !maps.Equal(before, after) {
				t.Errorf(".plans changed: %v, was %v", after, before)
			}
			s.AssertUnchanged(state)
		})
	}
}

func TestRepositoryLayerIsReadAtSaveTime(t *testing.T) {
	root := gitEnv(t)
	repo := mkRepo(t, root, "repo")
	file := filepath.Join(repo, ".plans", "settings.json")
	s := startIn(t, repo, nil)
	s.openRepository("Team (committed)")
	// The file appears after the tab was opened; the save keeps what it holds.
	writeFile(t, file, `{"tracking":"git","kaneo":{"url":"https://k.example.com","project":"p"}}`)
	s.Press("down", "enter") // Team solo
	s.wait("Saved solo to")
	s.Press("esc")
	s.Finish()

	got := layerFile(t, file)
	if got.Tracking != "local" {
		t.Errorf("tracking = %q, want local", got.Tracking)
	}
	if got.KaneoURL != "https://k.example.com" || got.KaneoProject != "p" {
		t.Errorf("the Kaneo fields were lost: %+v", got)
	}
}

func TestRepositoryFileBrokenAfterOpeningIsNotSavedOver(t *testing.T) {
	root := gitEnv(t)
	repo := mkRepo(t, root, "repo")
	file := filepath.Join(repo, ".plans", "settings.json")
	s := startIn(t, repo, nil)
	s.openRepository("Team (committed)")
	writeFile(t, file, `{`)
	s.Press("enter") // the cursor is on a Team row
	s.wait("Could not save:")
	s.Press("esc")
	s.Finish()

	if got := readFile(t, file); got != `{` {
		t.Errorf("the Team file changed: %q", got)
	}
}

func TestRepositoryUnusablePersonalKeepsTeamSaving(t *testing.T) {
	root := gitEnv(t)
	repo := mkRepo(t, root, "repo")
	personal := filepath.Join(repo, ".plans", "settings.local.json")
	writeFile(t, personal, `[]`)
	s := startIn(t, repo, nil)
	out := s.openRepository("Could not use", "Team (committed)")
	if strings.Index(out, "Could not use") < strings.Index(out, "Personal (this machine)") {
		t.Errorf("the error is not in the Personal section:\n%s", out)
	}
	s.down(2) // Team team
	s.Press("enter")
	s.wait("Saved team to")
	s.Press("esc")
	s.Finish()

	if got := layerFile(t, filepath.Join(repo, ".plans", "settings.json")).Tracking; got != "git" {
		t.Errorf("team tracking = %q, want git", got)
	}
	if got := readFile(t, personal); got != `[]` {
		t.Errorf("the Personal file changed: %q", got)
	}
}

func TestRepositoryBareRepository(t *testing.T) {
	root := gitEnv(t)
	bare := filepath.Join(root, "bare.git")
	seed := mkRepo(t, root, "seed")
	git(t, seed, "commit", "--allow-empty", "-m", "init", "-q")
	git(t, root, "init", "--bare", "-q", bare)
	git(t, seed, "push", "-q", bare, "HEAD:refs/heads/main")
	wt := filepath.Join(root, "wt")
	git(t, bare, "worktree", "add", "-q", wt, "main")

	s := startIn(t, wt, nil)
	out := s.openRepository("Personal (this machine)")
	if strings.Contains(out, "main checkout") {
		t.Errorf("the Personal heading names a main checkout of a bare repository:\n%s", out)
	}
	s.down(rowsPerSection + 2) // the Personal team row
	s.Press("enter")
	s.wait("Saved team to")
	s.Press("esc")
	s.Finish()

	if got := layerFile(t, filepath.Join(wt, ".plans", "settings.local.json")).Tracking; got != "git" {
		t.Errorf("personal tracking = %q, want git", got)
	}
	if exists(filepath.Join(bare, ".plans")) {
		t.Error("the bare repository got a .plans directory")
	}

	d := startIn(t, bare, nil)
	out = d.openRepository("--project <dir>")
	if strings.Contains(out, "Team (committed)") {
		t.Errorf("the sections are shown for a bare repository:\n%s", out)
	}
	d.Press("esc")
	d.Finish()
}
