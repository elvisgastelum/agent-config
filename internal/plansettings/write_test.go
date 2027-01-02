package plansettings

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/gitroot"
)

// gitEnv isolates git from the real user config and returns a fresh evaluated temp root.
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

func TestMarshal(t *testing.T) {
	tests := []struct {
		name string
		ps   config.PlanSettings
		want string
	}{
		{"zero", config.PlanSettings{}, "{}\n"},
		{"tracking only", config.PlanSettings{Tracking: "git"}, "{\n  \"tracking\": \"git\"\n}\n"},
		{
			"full",
			config.PlanSettings{Tracking: "kaneo", KaneoURL: "https://k.example", KaneoProject: "RIG"},
			"{\n  \"tracking\": \"kaneo\",\n  \"kaneo\": {\n    \"url\": \"https://k.example\",\n    \"project\": \"RIG\"\n  }\n}\n",
		},
		{
			"instance and project",
			config.PlanSettings{KaneoInstance: "work", KaneoProject: "RIG"},
			"{\n  \"kaneo\": {\n    \"instance\": \"work\",\n    \"project\": \"RIG\"\n  }\n}\n",
		},
		{
			"minimum comes first",
			config.PlanSettings{Tracking: "git", MinAgiVersion: "0.36.0"},
			"{\n  \"minAgiVersion\": \"0.36.0\",\n  \"tracking\": \"git\"\n}\n",
		},
		{
			"plan repo comes last",
			config.PlanSettings{Tracking: "git", PlanRepoRemote: "git@github.com:team/plans.git", PlanRepoProduct: "yoomi"},
			"{\n  \"tracking\": \"git\",\n  \"planRepo\": {\n    \"remote\": \"git@github.com:team/plans.git\",\n    \"product\": \"yoomi\"\n  }\n}\n",
		},
		{
			"hosts come last, sorted",
			config.PlanSettings{Tracking: "git", PlanRepoRemote: "git@github.com:team/plans.git", PlanRepoProduct: "yoomi",
				Hosts: map[string]string{"z.example.com": "gitea", "a.example.com": "gitlab"}},
			"{\n  \"tracking\": \"git\",\n  \"planRepo\": {\n    \"remote\": \"git@github.com:team/plans.git\",\n    \"product\": \"yoomi\"\n  },\n" +
				"  \"hosts\": {\n    \"a.example.com\": \"gitlab\",\n    \"z.example.com\": \"gitea\"\n  }\n}\n",
		},
		{
			"url is not html-escaped",
			config.PlanSettings{KaneoURL: "https://k.example/?a=1&b=2"},
			"{\n  \"kaneo\": {\n    \"url\": \"https://k.example/?a=1&b=2\"\n  }\n}\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := string(Marshal(tt.ps)); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSaveFreshRepo(t *testing.T) {
	root := gitEnv(t)
	repo := mkRepo(t, root, "repo")

	team := config.PlanSettings{Tracking: "git"}
	path, err := Save(repo, ScopeTeam, team)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(repo, ".plans", "settings.json"); path != want {
		t.Errorf("team path = %q, want %q", path, want)
	}
	if got := readFile(t, path); got != string(Marshal(team)) {
		t.Errorf("team content = %q", got)
	}

	path, err = Save(repo, ScopePersonal, config.PlanSettings{KaneoProject: "RIG"})
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(repo, ".plans", "settings.local.json"); path != want {
		t.Errorf("personal path = %q, want %q", path, want)
	}
	ignore := filepath.Join(repo, ".plans", ".gitignore")
	const wantIgnore = "settings.local.json\n*.sqlite*\n"
	if got := readFile(t, ignore); got != wantIgnore {
		t.Errorf(".gitignore = %q, want %q", got, wantIgnore)
	}
	if _, err := Save(repo, ScopePersonal, config.PlanSettings{KaneoProject: "RIG"}); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, ignore); got != wantIgnore {
		t.Errorf(".gitignore after second save = %q", got)
	}

	got, err := Load(filepath.Join(t.TempDir(), "config.json"), repo)
	if err != nil {
		t.Fatal(err)
	}
	if got.Tracking != TrackingGit || got.KaneoProject != "RIG" {
		t.Errorf("Load = %+v", got)
	}
}

func TestSaveLinkedWorktree(t *testing.T) {
	root := gitEnv(t)
	main := mkRepo(t, root, "main")
	git(t, main, "commit", "--allow-empty", "-m", "init", "-q")
	wt := filepath.Join(root, "wt")
	git(t, main, "worktree", "add", "-q", wt, "-b", "feature")

	path, err := Save(wt, ScopeTeam, config.PlanSettings{Tracking: "git"})
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(wt, ".plans", "settings.json"); path != want {
		t.Errorf("team path = %q, want %q", path, want)
	}
	if exists(filepath.Join(main, ".plans", "settings.json")) {
		t.Error("team file written in main checkout")
	}

	path, err = Save(wt, ScopePersonal, config.PlanSettings{KaneoProject: "RIG"})
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(main, ".plans", "settings.local.json"); path != want {
		t.Errorf("personal path = %q, want %q", path, want)
	}
	if exists(filepath.Join(wt, ".plans", "settings.local.json")) {
		t.Error("personal file written in worktree")
	}
	if got := readFile(t, filepath.Join(main, ".plans", ".gitignore")); got != "settings.local.json\n*.sqlite*\n" {
		t.Errorf("main .gitignore = %q", got)
	}
	if exists(filepath.Join(wt, ".plans", ".gitignore")) {
		t.Error(".gitignore written in worktree")
	}
}

func TestSaveExistingGitignore(t *testing.T) {
	root := gitEnv(t)
	repo := mkRepo(t, root, "repo")
	ignore := filepath.Join(repo, ".plans", ".gitignore")
	if err := os.MkdirAll(filepath.Dir(ignore), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ignore, []byte("foo\n*.sqlite*"), 0o644); err != nil {
		t.Fatal(err)
	}
	const want = "foo\n*.sqlite*\nsettings.local.json\n"
	for i := 0; i < 2; i++ {
		if _, err := Save(repo, ScopePersonal, config.PlanSettings{Tracking: "local"}); err != nil {
			t.Fatal(err)
		}
		if got := readFile(t, ignore); got != want {
			t.Errorf("save %d: .gitignore = %q, want %q", i+1, got, want)
		}
	}
}

func TestSaveInvalid(t *testing.T) {
	root := gitEnv(t)
	repo := mkRepo(t, root, "repo")
	path := filepath.Join(repo, ".plans", "settings.json")

	tests := []struct {
		name string
		ps   config.PlanSettings
		want string
	}{
		{"bad url", config.PlanSettings{KaneoURL: "ftp://x"}, "kaneo.url"},
		{"instance and url", config.PlanSettings{KaneoInstance: "w", KaneoURL: "https://x"}, "set instance or url, not both"},
		{"bad tracking", config.PlanSettings{Tracking: "svn"}, "tracking"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Save(repo, ScopeTeam, tt.ps)
			mustContain(t, err, path, tt.want)
			if exists(path) {
				t.Error("file created for invalid settings")
			}
		})
	}
}

func TestSaveNotInRepo(t *testing.T) {
	root := gitEnv(t)
	_, err := Save(root, ScopeTeam, config.PlanSettings{Tracking: "git"})
	if !errors.Is(err, gitroot.ErrNotInRepo) {
		t.Errorf("err = %v, want ErrNotInRepo", err)
	}
}

func TestPathForUnknownScope(t *testing.T) {
	_, err := PathFor(gitroot.Info{Root: "/r", MainCheckout: "/r"}, Scope("shared"))
	mustContain(t, err, `unknown scope "shared"`)
	_, err = PathFor(gitroot.Info{}, ScopeTeam)
	if err == nil {
		t.Error("empty root: want error")
	}
}
