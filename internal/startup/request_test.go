package startup

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/manifest"
)

// A switch re-applies whatever version applied last: the marker is pinned below any version, and
// afterwards holds the installed one, so that its next update is newer than it.
func TestForceReapplyForAnOlderVersion(t *testing.T) {
	home := t.TempDir()
	old := install(t, home, "0.35.0-gueyp.exp.3")
	if err := WriteMarker(old.Paths(), "0.35.0-gueyp.exp.3"); err != nil {
		t.Fatal(err)
	}
	if needed, err := ForceReapply(old.Paths()); err != nil || !needed {
		t.Fatalf("needed = %v, %v", needed, err)
	}
	agent := filepath.Join(home, ".claude", "agents", "ladder-read-fast.md")
	if err := os.Remove(agent); err != nil {
		t.Fatal(err)
	}
	a := at(old, "0.34.0")
	reapply(t, a)
	if _, err := os.Stat(agent); err != nil {
		t.Errorf("agent not restored by the older version: %v", err)
	}
	if err := FinishReapply(a.Paths(), "0.34.0"); err != nil {
		t.Fatal(err)
	}
	if m := readMarker(t, a); m != (Marker{Format: 1, Version: "0.34.0"}) {
		t.Errorf("marker = %+v", m)
	}
	// The next update of the older version re-applies.
	if err := os.Remove(agent); err != nil {
		t.Fatal(err)
	}
	reapply(t, at(old, "0.34.1"))
	if _, err := os.Stat(agent); err != nil {
		t.Errorf("agent not restored by the next update: %v", err)
	}
}

// A restore of an older version with the same files changes nothing on disk, yet the records must
// say that the older version is installed.
func TestForceReapplyStampsAnOlderVersionWithoutChanges(t *testing.T) {
	home := t.TempDir()
	old := install(t, home, "0.35.0")
	if needed, err := ForceReapply(old.Paths()); err != nil || !needed {
		t.Fatalf("needed = %v, %v", needed, err)
	}
	a := at(old, "0.34.0")
	if out := reapply(t, a); out != "" {
		t.Errorf("printed %q", out)
	}
	wantRecordVersions(t, a, "0.34.0")
}

// Once the re-apply finished, the next start of the same version does nothing.
func TestForceReapplyDoesNotLoop(t *testing.T) {
	home := t.TempDir()
	old := install(t, home, "0.34.0")
	if needed, err := ForceReapply(old.Paths()); err != nil || !needed {
		t.Fatalf("needed = %v, %v", needed, err)
	}
	a := at(old, "0.35.0")
	reapply(t, a)
	if err := FinishReapply(a.Paths(), "0.35.0"); err != nil {
		t.Fatal(err)
	}
	before := tree(t, home)
	if out := reapply(t, a); out != "" {
		t.Errorf("second run printed %q", out)
	}
	if !reflect.DeepEqual(before, tree(t, home)) {
		t.Error("second run changed the tree")
	}
}

func TestForceReapplySkips(t *testing.T) {
	setConfig := func(t *testing.T, a *app.App, body string) {
		t.Helper()
		if err := os.WriteFile(a.Paths().ConfigPath(), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name string
		prep func(t *testing.T, a *app.App)
		want bool
	}{
		{"no manifest", func(t *testing.T, a *app.App) {
			if err := os.Remove(a.Paths().StatePaths().Manifest); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"TS-era record", func(t *testing.T, a *app.App) {
			file := a.Paths().StatePaths().Manifest
			m, err := manifest.Load(file)
			if err != nil {
				t.Fatal(err)
			}
			v := "0.26.0"
			m.Records = append(m.Records, &manifest.Record{Kind: manifest.KindFile, Runtime: "claude", Component: "c", Path: "/p", Label: "l", Version: &v})
			if err := manifest.Save(file, m); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"no items", func(t *testing.T, a *app.App) { setConfig(t, a, `{"catalog":[]}`) }, false},
		{"only an unknown item", func(t *testing.T, a *app.App) {
			setConfig(t, a, `{"catalog":[{"item":"later-item","runtimes":["claude"]}]}`)
		}, true},
		{"broken config", func(t *testing.T, a *app.App) { setConfig(t, a, `not json`) }, false},
		{"null config", func(t *testing.T, a *app.App) { setConfig(t, a, `null`) }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := install(t, t.TempDir(), "0.34.0")
			tc.prep(t, a)
			needed, err := ForceReapply(a.Paths())
			if err != nil || needed != tc.want {
				t.Errorf("needed = %v, %v; want %v", needed, err, tc.want)
			}
			if _, found, _ := ReadMarker(a.Paths()); found != tc.want {
				t.Errorf("marker written = %v", found)
			}
		})
	}
	t.Run("newer marker format", func(t *testing.T) {
		a := install(t, t.TempDir(), "0.34.0")
		const content = `{"format":2,"version":"0.30.0"}`
		if err := os.WriteFile(MarkerPath(a.Paths()), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		needed, err := ForceReapply(a.Paths())
		if ferr := FinishReapply(a.Paths(), "0.34.0"); err != nil || ferr != nil || !needed {
			t.Errorf("needed = %v, %v, %v", needed, err, ferr)
		}
		if got, _ := os.ReadFile(MarkerPath(a.Paths())); string(got) != content {
			t.Errorf("marker = %s", got)
		}
	})
}
