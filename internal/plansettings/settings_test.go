package plansettings

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/config"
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
