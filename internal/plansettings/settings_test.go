package plansettings

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/paths"
)

func writeLayer(t *testing.T, root, name, body string) string {
	t.Helper()
	dir := filepath.Join(root, Dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func mustContain(t *testing.T, err error, parts ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("want error containing %q, got nil", parts)
	}
	for _, p := range parts {
		if !strings.Contains(err.Error(), p) {
			t.Errorf("error %q lacks %q", err, p)
		}
	}
}

func TestPrecedence(t *testing.T) {
	repo, main := t.TempDir(), t.TempDir()
	repoFile := writeLayer(t, repo, RepoFile, `{"tracking":"kaneo","kaneo":{"project":"P2"}}`)
	personal := writeLayer(t, main, PersonalFile, `{"kaneo":{"project":"P3"}}`)
	l := Layers{
		ConfigPath: "/cfg/config.json",
		Global: config.Config{Plans: config.PlanSettings{
			Tracking: "git", KaneoURL: "https://a.example", KaneoProject: "P1",
		}},
		RepoRoot:     repo,
		MainCheckout: main,
	}
	got, err := Resolve(l)
	if err != nil {
		t.Fatal(err)
	}
	if got.Tracking != TrackingKaneo || got.KaneoURL != "https://a.example" || got.KaneoProject != "P3" {
		t.Errorf("got %+v", got)
	}
	want := map[string]string{"tracking": repoFile, "kaneo.url": "/cfg/config.json", "kaneo.project": personal}
	for k, v := range want {
		if got.Sources[k] != v {
			t.Errorf("Sources[%q] = %q, want %q", k, got.Sources[k], v)
		}
	}
	if len(got.Sources) != len(want) {
		t.Errorf("Sources = %v", got.Sources)
	}
}

func TestPersonalFromMainCheckout(t *testing.T) {
	worktree, main := t.TempDir(), t.TempDir()
	writeLayer(t, worktree, PersonalFile, `{"tracking":"git"}`)
	l := Layers{RepoRoot: worktree, MainCheckout: main}
	got, err := Resolve(l)
	if err != nil {
		t.Fatal(err)
	}
	if got.Tracking != TrackingLocal {
		t.Errorf("worktree personal file was read: %+v", got)
	}
	writeLayer(t, main, PersonalFile, `{"tracking":"git"}`)
	got, err = Resolve(l)
	if err != nil {
		t.Fatal(err)
	}
	if got.Tracking != TrackingGit {
		t.Errorf("main checkout personal file ignored: %+v", got)
	}
}

func TestNothingSet(t *testing.T) {
	got, err := Resolve(Layers{RepoRoot: t.TempDir(), MainCheckout: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if got.Tracking != TrackingLocal || len(got.Sources) != 0 || got.KaneoURL != "" || got.KaneoProject != "" {
		t.Errorf("got %+v", got)
	}
}

func TestInvalidLayerFiles(t *testing.T) {
	tests := []struct {
		name, file, body string
		want             string
	}{
		{"unknown value", RepoFile, `{"tracking":"svn"}`, `tracking: unknown value "svn"`},
		{"unknown field", PersonalFile, `{"color":"red"}`, "color: unknown field"},
		{"token", PersonalFile, `{"kaneo":{"token":"x"}}`, "token"},
		{"bad json", RepoFile, `{`, "invalid JSON"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, main := t.TempDir(), t.TempDir()
			root := repo
			if tt.file == PersonalFile {
				root = main
			}
			p := writeLayer(t, root, tt.file, tt.body)
			_, err := Resolve(Layers{RepoRoot: repo, MainCheckout: main})
			mustContain(t, err, p, tt.want)
		})
	}
}

func TestGlobalPlansErr(t *testing.T) {
	cfg, err := config.Parse([]byte(`{"plans":{"tracking":"svn"}}`), config.DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	_, err = Resolve(Layers{ConfigPath: "/cfg/config.json", Global: cfg})
	mustContain(t, err, "/cfg/config.json", `plans.tracking: unknown value "svn"`)
}

func TestInstanceLookup(t *testing.T) {
	repo := t.TempDir()
	global := config.Config{KaneoInstances: []config.KaneoInstance{{Name: "work", URL: "https://k.example"}}}
	repoFile := writeLayer(t, repo, RepoFile, `{"kaneo":{"instance":"work"}}`)
	l := Layers{ConfigPath: "/cfg/config.json", Global: global, RepoRoot: repo, MainCheckout: repo}
	got, err := Resolve(l)
	if err != nil {
		t.Fatal(err)
	}
	if got.KaneoURL != "https://k.example" || got.Sources["kaneo.url"] != repoFile {
		t.Errorf("got %+v", got)
	}

	writeLayer(t, repo, RepoFile, `{"kaneo":{"instance":"nope"}}`)
	_, err = Resolve(l)
	mustContain(t, err, repoFile, `kaneo.instance: unknown Kaneo instance "nope"`, "/cfg/config.json")

	l.Global.Plans.KaneoInstance = "gone"
	l.RepoRoot, l.MainCheckout = "", ""
	_, err = Resolve(l)
	mustContain(t, err, "/cfg/config.json", "plans.kaneo.instance")
}

func TestLoad(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	cfgPath := filepath.Join(t.TempDir(), "config.json")

	outside := t.TempDir()
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(outside))
	got, err := Load(cfgPath, outside)
	if err != nil {
		t.Fatal(err)
	}
	if got.Tracking != TrackingLocal {
		t.Errorf("outside a repo: %+v", got)
	}

	repo := t.TempDir()
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(repo))
	if out, err := exec.Command("git", "-C", repo, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	writeLayer(t, repo, RepoFile, `{"tracking":"git"}`)
	got, err = Load(cfgPath, repo)
	if err != nil {
		t.Fatal(err)
	}
	if got.Tracking != TrackingGit {
		t.Errorf("in repo: %+v", got)
	}
}

func gitCmd(t *testing.T, dir string, args ...string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	full := append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com",
		"-c", "init.defaultBranch=main", "-c", "init.templateDir=", "-c", "commit.gpgsign=false"}, args...)
	cmd := exec.Command("git", full...)
	cmd.Dir = dir
	var env []string
	for _, kv := range paths.FromOS().Environ() {
		switch strings.ToUpper(strings.SplitN(kv, "=", 2)[0]) {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE":
			continue
		}
		env = append(env, kv)
	}
	cmd.Env = append(env, "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

func realPath(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatalf("EvalSymlinks(%s): %v", p, err)
	}
	return filepath.Clean(r)
}

func newRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitCmd(t, dir, "init")
	if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitCmd(t, dir, "add", "f.txt")
	gitCmd(t, dir, "commit", "-q", "-m", "init")
	return dir
}

func loadEnv(t *testing.T, ceilings ...string) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CEILING_DIRECTORIES", strings.Join(ceilings, string(os.PathListSeparator)))
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	body := `{"plans":{"tracking":"local","kaneo":{"url":"https://global.example","project":"G"}}}`
	if err := os.WriteFile(cfgPath, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return cfgPath
}

func checkSources(t *testing.T, got, want map[string]string) {
	t.Helper()
	for k, v := range want {
		if got[k] != v {
			t.Errorf("Sources[%q] = %q, want %q", k, got[k], v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("Sources = %v, want %v", got, want)
	}
}

func TestLoadFromSubdirectory(t *testing.T) {
	repo := newRepo(t)
	cfgPath := loadEnv(t, filepath.Dir(repo))
	writeLayer(t, repo, RepoFile, `{"tracking":"git","kaneo":{"project":"R"}}`)
	writeLayer(t, repo, PersonalFile, `{"kaneo":{"project":"P"}}`)
	sub := filepath.Join(repo, "a", "b")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sub)
	got, err := Load(cfgPath, sub)
	if err != nil {
		t.Fatal(err)
	}
	if got.Tracking != TrackingGit || got.KaneoURL != "https://global.example" || got.KaneoProject != "P" {
		t.Errorf("got %+v", got)
	}
	root := realPath(t, repo)
	checkSources(t, got.Sources, map[string]string{
		"tracking":      filepath.Join(root, Dir, RepoFile),
		"kaneo.url":     cfgPath,
		"kaneo.project": filepath.Join(root, Dir, PersonalFile),
	})
}

func TestLoadFromLinkedWorktree(t *testing.T) {
	main := newRepo(t)
	wt := filepath.Join(t.TempDir(), "wt")
	gitCmd(t, main, "worktree", "add", "-q", "-b", "feature", wt)
	cfgPath := loadEnv(t, filepath.Dir(main), filepath.Dir(wt))
	writeLayer(t, wt, RepoFile, `{"tracking":"git","kaneo":{"project":"W"}}`)
	writeLayer(t, main, RepoFile, `{"kaneo":{"url":"https://main-repo.example"}}`)
	writeLayer(t, main, PersonalFile, `{"kaneo":{"project":"P"}}`)
	writeLayer(t, wt, PersonalFile, `{"tracking":"local","kaneo":{"url":"https://wt-personal.example"}}`)
	t.Chdir(wt)
	got, err := Load(cfgPath, wt)
	if err != nil {
		t.Fatal(err)
	}
	if got.Tracking != TrackingGit || got.KaneoURL != "https://global.example" || got.KaneoProject != "P" {
		t.Errorf("got %+v", got)
	}
	checkSources(t, got.Sources, map[string]string{
		"tracking":      filepath.Join(realPath(t, wt), Dir, RepoFile),
		"kaneo.url":     cfgPath,
		"kaneo.project": filepath.Join(realPath(t, main), Dir, PersonalFile),
	})
}
