package plansettings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/gitroot"
)

func TestResolveMinAgiVersion(t *testing.T) {
	root := t.TempDir()
	writeLayer(t, root, RepoFile, `{"minAgiVersion":"0.36.0"}`)
	if _, err := Resolve(Layers{RepoRoot: root, MainCheckout: root}); err != nil {
		t.Fatal(err)
	}

	bad := writeLayer(t, root, RepoFile, `{"minAgiVersion":"v1"}`)
	_, err := Resolve(Layers{RepoRoot: root, MainCheckout: root})
	mustContain(t, err, bad, "minAgiVersion:", `"v1"`)

	writeLayer(t, root, RepoFile, `{}`)
	personal := writeLayer(t, root, PersonalFile, `{"minAgiVersion":"0.36.0"}`)
	_, err = Resolve(Layers{RepoRoot: root, MainCheckout: root})
	mustContain(t, err, personal, "set it in the committed .plans/settings.json only")
}

func TestSaveKeepsMinAgiVersion(t *testing.T) {
	root := t.TempDir()
	info := gitroot.Info{Root: root, MainCheckout: root}
	path, err := SaveTo(info, ScopeTeam, config.PlanSettings{Tracking: "git", MinAgiVersion: "0.36.0"})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	ps, err := ParseLayer(ScopeTeam, data)
	if err != nil || ps.MinAgiVersion != "0.36.0" {
		t.Fatalf("got %+v, %v", ps, err)
	}
	if _, err := SaveTo(info, ScopePersonal, ps); err == nil {
		t.Error("a personal save kept the minimum")
	}
}

func TestRepoMinimum(t *testing.T) {
	for _, tc := range []struct {
		name, body, min, errHas string // no body means no file
	}{
		{name: "missing"},
		{name: "valid", body: `{"minAgiVersion":"0.36.0"}`, min: "0.36.0"},
		{name: "unknown key", body: `{"minAgiVersion":"0.36.0","later":1}`, min: "0.36.0", errHas: "later: unknown field"},
		{name: "malformed", body: `{"minAgiVersion":"0.36"}`, errHas: "minAgiVersion:"},
		{name: "invalid JSON", body: `{`, errHas: "invalid JSON"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			if tc.body != "" {
				writeLayer(t, root, RepoFile, tc.body)
			}
			min, path, err := RepoMinimum(root)
			if min != tc.min || path != filepath.Join(root, Dir, RepoFile) {
				t.Errorf("got %q, %q", min, path)
			}
			if tc.errHas == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.HasPrefix(err.Error(), path+": ") || !strings.Contains(err.Error(), tc.errHas) {
				t.Errorf("err = %v", err)
			}
		})
	}
}
