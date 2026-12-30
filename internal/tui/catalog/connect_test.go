package tuicatalog_test

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/elvisgastelum/agent-config/internal/app"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
	"github.com/elvisgastelum/agent-config/internal/tui/apptest"
	tuicatalog "github.com/elvisgastelum/agent-config/internal/tui/catalog"
)

const (
	planRemote = "git@example.com:team/plans.git"
	connected  = `{"planRepo":{"remote":"` + planRemote + `","product":"web"}}`
)

// gitRepo isolates git from the real user config and returns a new repository in an evaluated temp folder.
func gitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	// An inherited repository (tests run from a git hook) must not leak in.
	for _, k := range []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE"} {
		t.Setenv(k, "")
		_ = os.Unsetenv(k)
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(root))
	dir := filepath.Join(root, "repo")
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	return dir
}

func writeSettings(t *testing.T, repo, content string) {
	t.Helper()
	p := filepath.Join(repo, ".plans", "settings.json")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Error(err)
		return
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Error(err)
	}
}

// stubChildren replaces the runner of the connect flow; what it was given arrives on the channel. done gives the result.
func stubChildren(t *testing.T, done func() tuiapp.ChildDone) <-chan []*exec.Cmd {
	t.Helper()
	ran := make(chan []*exec.Cmd, 1)
	t.Cleanup(tuicatalog.SetRunChildren(func(_ string, list ...*exec.Cmd) tea.Cmd {
		ran <- list
		return func() tea.Msg { return done() }
	}))
	return ran
}

func startConnect(t *testing.T, repo string) *apptest.Harness {
	t.Helper()
	h := apptest.Start(t, apptest.Options{
		Start: func(env *tuiapp.Env) tuiapp.Flow {
			return tuicatalog.ConnectFlow(env, repo, nil, []string{"Next: the rest"})
		},
		Accessible: true, Width: 300, Height: 40,
	})
	h.WaitFor("has no plan repo yet", "Connect", "Create", "Not now")
	return h
}

// checkCommands checks the arguments after the executable and the folder of each command.
func checkCommands(t *testing.T, ran <-chan []*exec.Cmd, repo string, want ...[]string) {
	t.Helper()
	var list []*exec.Cmd
	select {
	case list = <-ran:
	default:
		t.Fatal("no command ran")
	}
	if len(list) != len(want) {
		t.Fatalf("ran %d commands, want %d", len(list), len(want))
	}
	wantDir, err := os.Stat(repo)
	if err != nil {
		t.Fatal(err)
	}
	for i, cmd := range list {
		if got := cmd.Args[1:]; !slices.Equal(got, want[i]) {
			t.Errorf("command %d = %q, want %q", i, got, want[i])
		}
		if got, err := os.Stat(cmd.Dir); err != nil || !os.SameFile(got, wantDir) {
			t.Errorf("command %d runs in %q, want %q (%v)", i, cmd.Dir, repo, err)
		}
	}
}

func succeed(t *testing.T, repo string) func() tuiapp.ChildDone {
	return func() tuiapp.ChildDone {
		writeSettings(t, repo, connected)
		return tuiapp.ChildDone{}
	}
}

func quit(h *apptest.Harness) {
	h.Press("ctrl+c")
	h.Finish()
}

func TestConnectFlowIsNilWithoutAnOffer(t *testing.T) {
	repo := gitRepo(t)
	_, a := apptest.NewApp(t)
	env := &tuiapp.Env{App: a}
	if f := tuicatalog.ConnectFlow(env, t.TempDir(), nil, nil); f != nil {
		t.Error("a flow outside a repository")
	}
	writeSettings(t, repo, connected)
	if f := tuicatalog.ConnectFlow(env, repo, nil, nil); f != nil {
		t.Error("a flow for a connected repository")
	}
}

// A long path and what an install said stay whole at 80 columns.
func TestConnectQuestionWraps(t *testing.T) {
	repo := filepath.Join(gitRepo(t), strings.Repeat("long-", 12)+"name")
	if out, err := exec.Command("git", "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	h := apptest.Start(t, apptest.Options{Start: func(env *tuiapp.Env) tuiapp.Flow {
		return tuicatalog.ConnectFlow(env, repo, []string{strings.Repeat("word ", 20) + "denied"}, nil)
	}})
	h.WaitFor("denied", "Connect it?", "Not now")
	quit(h)

	// More than fits is cut, never the question.
	h = apptest.Start(t, apptest.Options{Start: func(env *tuiapp.Env) tuiapp.Flow {
		return tuicatalog.ConnectFlow(env, repo, slices.Repeat([]string{strings.Repeat("word ", 40)}, 10), nil)
	}})
	h.WaitFor("more line(s)", "Connect it?", "Not now")
	quit(h)
}

func TestConnectRunsTheCommand(t *testing.T) {
	for name, c := range map[string]struct {
		product string
		want    []string
	}{
		"with a product":  {"web", []string{"run", "plan", "repo", "connect", planRemote, "--product", "web"}},
		"without product": {"", []string{"run", "plan", "repo", "connect", planRemote}},
	} {
		t.Run(name, func(t *testing.T) {
			repo := gitRepo(t)
			ran := stubChildren(t, succeed(t, repo))
			h := startConnect(t, repo)
			h.Press("enter")
			h.WaitFor("URL of the plan repo")
			h.Press(planRemote, "enter")
			h.WaitFor("Product of this repository")
			if c.product != "" {
				h.Press(c.product)
			}
			h.Press("enter")
			h.WaitFor("Connected.", "Next: the rest")
			checkCommands(t, ran, repo, c.want)
			quit(h)
		})
	}
}

func TestConnectCreateRunsCreateThenConnect(t *testing.T) {
	repo := gitRepo(t)
	ran := stubChildren(t, succeed(t, repo))
	h := startConnect(t, repo)
	h.Press("down", "enter")
	h.WaitFor("URL of the plan repo")
	h.Press(planRemote, "enter")
	h.WaitFor("Id of the product")
	h.Press("web", "enter")
	h.WaitFor("Connected.")
	checkCommands(t, ran, repo,
		[]string{"run", "plan", "repo", "create", planRemote, "--product", "web"},
		[]string{"run", "plan", "repo", "connect", planRemote, "--product", "web"})
	quit(h)
}

func TestConnectRefusesAnInvalidURL(t *testing.T) {
	repo := gitRepo(t)
	ran := stubChildren(t, succeed(t, repo))
	h := startConnect(t, repo)
	h.Press("enter")
	h.WaitFor("URL of the plan repo")
	h.Press("ext::sh", "enter")
	h.WaitFor("is not a git remote URL")
	if len(ran) != 0 {
		t.Error("a command ran")
	}
	quit(h)
}

func TestConnectFailureShowsTheCommands(t *testing.T) {
	repo := gitRepo(t)
	stubChildren(t, func() tuiapp.ChildDone { return tuiapp.ChildDone{Err: errors.New("exit status 1")} })
	h := startConnect(t, repo)
	h.Press("down", "enter")
	h.WaitFor("URL of the plan repo")
	h.Press(planRemote, "enter")
	h.WaitFor("Id of the product")
	h.Press("web", "enter")
	h.WaitFor("The repository was not connected.",
		"agi run plan repo create "+planRemote+" --product web",
		"agi run plan repo connect "+planRemote+" --product web", "Next: the rest")
	quit(h)
}

func TestConnectNotNowNamesTheCommands(t *testing.T) {
	for _, keys := range [][]string{{"down", "down", "enter"}, {"esc"}} {
		repo := gitRepo(t)
		ran := stubChildren(t, succeed(t, repo))
		h := startConnect(t, repo)
		h.Press(keys...)
		h.WaitFor("Nothing was connected.", "agi run plan repo connect", "agi run plan repo create", "Next: the rest")
		if len(ran) != 0 {
			t.Error("a command ran")
		}
		quit(h)
	}
}

// Installing Track progress in the plan repo mode for a project without a plan repo offers to connect it.
func TestCatalogTrackPlanRepoOffersToConnect(t *testing.T) {
	repo := gitRepo(t)
	h := apptest.Start(t, apptest.Options{Accessible: true, Width: 300, Height: 40,
		Setup: func(_ testing.TB, a *app.App) { a.Cwd = repo }})
	openItem(t, h, "track")
	h.WaitFor("Install where?")
	h.Press("down", "enter")
	h.WaitFor("Project directory")
	ctrlU(h)
	h.Press(repo, "enter")
	h.WaitFor("For which agents?")
	h.Press(" ", "enter")
	h.WaitFor("Track progress where?")
	h.Press("down", "down", "enter") // plan-repo
	h.WaitFor("change(s)?")
	h.Press("enter")
	h.WaitFor("Applied", "has no plan repo yet", "Not now")
	h.Press("down", "down", "enter")
	h.WaitFor("Nothing was connected.", "agi install track --tracking plan-repo")
	quit(h)
	b, err := os.ReadFile(filepath.Join(repo, ".plans", "settings.json"))
	if err != nil || !strings.Contains(string(b), `"plan-repo"`) {
		t.Errorf("the install did not save the mode: %s (%v)", b, err)
	}
}

// Installing the old kaneo item again from the catalog, with its mode as it is, updates it and saves no tracking in the
// repository, also in a folder that is not the top of a checkout.
func TestCatalogUpdatesTheOldKaneoItem(t *testing.T) {
	dir := t.TempDir()
	h := apptest.Start(t, apptest.Options{Accessible: true, Width: 300, Height: 40,
		Setup: func(t testing.TB, a *app.App) {
			a.Cwd = dir
			path := a.Paths().ConfigPath()
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			body := fmt.Sprintf(`{"catalog":[{"item":"kaneo","project":%q,"runtimes":["claude"],"settings":{"url":"https://old.example.com"}}]}`, dir)
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}})
	openItem(t, h, "track")
	h.WaitFor("Install or update")
	h.Press("enter")
	h.WaitFor("Install where?")
	h.Press("down", "enter")
	h.WaitFor("Project directory")
	ctrlU(h)
	h.Press(dir, "enter")
	h.WaitFor("For which agents?")
	h.Press("enter")
	h.WaitFor("Track progress where?")
	h.Press("enter") // kaneo, as it is
	h.WaitFor("URL")
	ctrlU(h)
	h.Press("https://new.example.com", "enter")
	h.WaitFor("change(s)?")
	h.Press("enter")
	h.WaitFor("Applied")
	quit(h)
	if b, err := os.ReadFile(filepath.Join(dir, ".mcp.json")); err != nil || !strings.Contains(string(b), "https://new.example.com") {
		t.Errorf("the address was not updated: %s (%v)", b, err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".plans")); err == nil {
		t.Error("the install wrote a .plans folder")
	}
}
