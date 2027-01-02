package plansettings

import (
	"os"
	"reflect"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/gitroot"
	"github.com/elvisgastelum/agent-config/internal/planrepo"
)

func TestResolveHosts(t *testing.T) {
	const layer = `{"hosts":{"git.example.com":"gitlab"}}`
	root := t.TempDir()
	path := writeLayer(t, root, RepoFile, layer)
	s, err := Resolve(Layers{RepoRoot: root, MainCheckout: root})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]planrepo.Provider{"git.example.com": planrepo.ProviderGitLab}
	if !reflect.DeepEqual(s.Hosts, want) {
		t.Errorf("Hosts = %v, want %v", s.Hosts, want)
	}
	checkSources(t, s.Sources, map[string]string{"hosts": path})

	for _, body := range []string{layer, `{"hosts":{}}`} {
		personal := writeLayer(t, root, PersonalFile, body)
		_, err = Resolve(Layers{RepoRoot: root, MainCheckout: root})
		mustContain(t, err, personal, "hosts: set it in the committed .plans/settings.json only")
	}
}

func TestResolveUnknownHostKind(t *testing.T) {
	root := t.TempDir()
	path := writeLayer(t, root, RepoFile, `{"hosts":{"git.example.com":"svn"}}`)
	_, err := Resolve(Layers{RepoRoot: root, MainCheckout: root})
	mustContain(t, err, path, "hosts.git.example.com", "github, gitlab, gitea or git")
}

func TestConnectKeepsHosts(t *testing.T) {
	info, err := gitroot.Resolve(mkRepo(t, gitEnv(t), "repo"))
	if err != nil {
		t.Fatal(err)
	}
	writeLayer(t, info.Root, RepoFile, `{"hosts":{"git.example.com":"gitlab"}}`)
	path, changed, err := Connect(info, PlanRepo{Remote: "git@github.com:team/plans.git", Product: "yoomi"})
	if err != nil || !changed {
		t.Fatalf("changed = %v, err = %v", changed, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ps, err := ParseLayer(ScopeTeam, data)
	if err != nil || ps.Hosts["git.example.com"] != "gitlab" || ps.PlanRepoProduct != "yoomi" {
		t.Errorf("got %+v, %v", ps, err)
	}
}
