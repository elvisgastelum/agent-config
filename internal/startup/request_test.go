package startup

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/manifest"
)

func request(t *testing.T, a *app.App, from, to string) bool {
	t.Helper()
	wrote, err := RequestReapply(a.Paths(), from, to)
	if err != nil {
		t.Fatal(err)
	}
	return wrote
}

func TestRequestReapplyWritesAndReapplies(t *testing.T) {
	home := t.TempDir()
	old := install(t, home, "0.30.0")
	agent := filepath.Join(home, ".claude", "agents", "ladder-read-fast.md")
	if !request(t, old, "0.30.0", "0.31.0") {
		t.Fatal("did not write")
	}
	if m := readMarker(t, old); m != (Marker{Format: 1, Version: "0.30.0"}) {
		t.Fatalf("marker = %+v", m)
	}
	if err := os.Remove(agent); err != nil {
		t.Fatal(err)
	}
	a := at(old, "0.31.0")
	reapply(t, a)
	if _, err := os.Stat(agent); err != nil {
		t.Errorf("agent not restored: %v", err)
	}
	if m := readMarker(t, a); m.Version != "0.31.0" {
		t.Errorf("marker = %+v", m)
	}
	before := tree(t, home)
	if out := reapply(t, a); out != "" {
		t.Errorf("second run printed %q", out)
	}
	if !reflect.DeepEqual(before, tree(t, home)) {
		t.Error("second run changed the tree")
	}

	// The next self-update writes again.
	if !request(t, a, "0.31.0", "0.32.0") {
		t.Fatal("did not write on a new version")
	}
	if m := readMarker(t, a); m.Version != "0.31.0" {
		t.Fatalf("marker = %+v", m)
	}
	if err := os.Remove(agent); err != nil {
		t.Fatal(err)
	}
	b := at(old, "0.32.0")
	reapply(t, b)
	if _, err := os.Stat(agent); err != nil {
		t.Errorf("agent not restored: %v", err)
	}
	if m := readMarker(t, b); m.Version != "0.32.0" {
		t.Errorf("marker = %+v", m)
	}
	before = tree(t, home)
	if out := reapply(t, b); out != "" {
		t.Errorf("second run printed %q", out)
	}
	if !reflect.DeepEqual(before, tree(t, home)) {
		t.Error("second run changed the tree")
	}
}

func TestRequestReapplyNoopOnSameVersionOrDowngrade(t *testing.T) {
	home := t.TempDir()
	a := install(t, home, "0.31.0")
	before := tree(t, home)
	for _, c := range [][2]string{{"0.31.0", "0.31.0"}, {"0.31.0", "0.30.0"}, {"dev", "0.32.0"}, {"0.31.0", "dev"}} {
		if request(t, a, c[0], c[1]) {
			t.Errorf("%v wrote", c)
		}
	}
	if !reflect.DeepEqual(before, tree(t, home)) {
		t.Error("tree changed")
	}
}

func TestRequestReapplySkipsWithoutManifest(t *testing.T) {
	p := newPaths(t.TempDir())
	wrote, err := RequestReapply(p, "0.31.0", "0.32.0")
	if err != nil || wrote {
		t.Fatalf("wrote=%v err=%v", wrote, err)
	}
	if _, err := os.Stat(MarkerPath(p)); !os.IsNotExist(err) {
		t.Errorf("marker written: %v", err)
	}
}

func TestRequestReapplySkipsTSEraRecord(t *testing.T) {
	home := t.TempDir()
	old := install(t, home, "0.30.0")
	file := old.Paths().StatePaths().Manifest
	m, err := manifest.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	v := "0.26.0"
	m.Records = append(m.Records, &manifest.Record{Kind: manifest.KindFile, Runtime: "claude", Component: "c", Path: "/p", Label: "l", Version: &v})
	if err := manifest.Save(file, m); err != nil {
		t.Fatal(err)
	}
	if request(t, old, "0.30.0", "0.31.0") {
		t.Error("wrote")
	}
	if _, err := os.Stat(MarkerPath(old.Paths())); !os.IsNotExist(err) {
		t.Errorf("marker written: %v", err)
	}
}

func TestRequestReapplyLeavesNewerMarkerFormat(t *testing.T) {
	home := t.TempDir()
	old := install(t, home, "0.30.0")
	file := MarkerPath(old.Paths())
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	content := []byte(`{"format":2,"version":"0.30.0"}` + "\n")
	if err := os.WriteFile(file, content, 0o644); err != nil {
		t.Fatal(err)
	}
	if request(t, old, "0.31.0", "0.32.0") {
		t.Error("wrote")
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != string(content) {
		t.Errorf("marker = %q, %v", got, err)
	}
}

func TestRequestReapplyAnotherCopyNewer(t *testing.T) {
	home := t.TempDir()
	old := install(t, home, "0.30.0")
	if err := WriteMarker(old.Paths(), "0.33.0"); err != nil {
		t.Fatal(err)
	}
	if request(t, old, "0.31.0", "0.32.0") {
		t.Error("wrote")
	}
	if m := readMarker(t, old); m.Version != "0.33.0" {
		t.Errorf("marker = %+v", m)
	}
}

func TestRequestReapplyKeepsLowerBaseline(t *testing.T) {
	home := t.TempDir()
	old := install(t, home, "0.30.0")
	if err := WriteMarker(old.Paths(), "0.30.0"); err != nil {
		t.Fatal(err)
	}
	if !request(t, old, "0.31.0", "0.32.0") {
		t.Fatal("did not write")
	}
	if m := readMarker(t, old); m.Version != "0.30.0" {
		t.Errorf("marker = %+v", m)
	}
}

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
	if !request(t, a, "0.34.0", "0.34.1") {
		t.Error("the next update asks for no re-apply")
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
		{"no items", func(t *testing.T, a *app.App) { setConfig(t, a, `{"catalog":[]}`) }, false},
		{"only an unknown item", func(t *testing.T, a *app.App) {
			setConfig(t, a, `{"catalog":[{"item":"later-item","runtimes":["claude"]}]}`)
		}, true},
		{"broken config", func(t *testing.T, a *app.App) { setConfig(t, a, `not json`) }, true},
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
