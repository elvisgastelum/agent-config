package startup

import (
	"bytes"
	"crypto/sha256"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/items/commit"
	"github.com/elvisgastelum/agent-config/internal/items/macfixskill"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/ops"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
	"github.com/elvisgastelum/agent-config/internal/version"

	_ "github.com/elvisgastelum/agent-config/internal/items/all"
)

type fileState struct {
	mode  fs.FileMode
	mtime time.Time
	sum   [32]byte
}

// tree records mode, mtime and content of every file under root.
func tree(t *testing.T, root string) map[string]fileState {
	t.Helper()
	out := map[string]fileState{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if runtime.GOOS == "windows" {
			// On Windows the FileInfo cached in the directory entry can carry stale times, so take a fresh
			// one from Lstat; mtime is kept so that a rewrite is still seen.
			info, err = os.Lstat(path)
		}
		if err != nil {
			return err
		}
		st := fileState{mode: info.Mode(), mtime: info.ModTime()}
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			st.sum = sha256.Sum256(data)
		}
		out[path] = st
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// bare is an app of version v over home that finds no runtime binaries.
func bare(home, v string) *app.App {
	a := app.New(paths.New(map[string]string{"HOME": home}, paths.Posix(), nil))
	a.Engine.Version = v
	a.LookPath = func(string) (string, error) { return "", os.ErrNotExist }
	return a
}

// install saves the model ladder for claude at user scope as version v.
func install(t *testing.T, home, v string) *app.App {
	t.Helper()
	a := bare(home, v)
	apply(t, a, func(cfg *config.Config) (app.Plan, error) {
		return a.PlanInstall(cfg, "", app.InstallOptions{Runtimes: []string{"claude"}})
	})
	return a
}

func apply(t *testing.T, a *app.App, plan func(*config.Config) (app.Plan, error)) {
	t.Helper()
	cfg, err := a.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	pl, err := plan(&cfg)
	if err != nil {
		t.Fatal(err)
	}
	res, err := a.Apply(cfg, pl)
	if err != nil || len(res.Errors) > 0 {
		t.Fatalf("apply: %v %v", err, res.Errors)
	}
}

// at is the same install seen by a binary of version v.
func at(a *app.App, v string) *app.App {
	b := app.New(a.Paths())
	b.Engine.Version = v
	b.LookPath = a.LookPath
	return b
}

func readMarker(t *testing.T, a *app.App) Marker {
	t.Helper()
	m, ok, err := ReadMarker(a.Paths())
	if err != nil || !ok {
		t.Fatalf("marker: ok=%v err=%v", ok, err)
	}
	return m
}

func reapply(t *testing.T, a *app.App) string {
	t.Helper()
	var w bytes.Buffer
	if err := Reapply(a, &w); err != nil {
		t.Fatal(err)
	}
	return w.String()
}

// wantRecordVersions fails unless there are records and all of them carry version v.
func wantRecordVersions(t *testing.T, a *app.App, v string) {
	t.Helper()
	m, err := manifest.Load(a.Paths().StatePaths().Manifest)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Records) == 0 {
		t.Fatal("no records")
	}
	for _, r := range m.Records {
		if r.Version == nil || *r.Version != v {
			t.Errorf("%s: version = %v, want %s", r.Path, r.Version, v)
		}
	}
}

func TestMarkerRoundTrip(t *testing.T) {
	p := newPaths(t.TempDir())
	if err := WriteMarker(p, "0.31.0"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(MarkerPath(p))
	if err != nil || string(data) != `{"format":1,"version":"0.31.0"}`+"\n" {
		t.Fatalf("content = %q, %v", data, err)
	}
	m, ok, err := ReadMarker(p)
	if err != nil || !ok || m != (Marker{Format: 1, Version: "0.31.0"}) {
		t.Errorf("read = %+v %v %v", m, ok, err)
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(MarkerPath(p)), "*.tmp"))
	if len(left) != 0 {
		t.Errorf("temp files left: %v", left)
	}
}

func TestMarkerMissingOrCorrupt(t *testing.T) {
	p := newPaths(t.TempDir())
	if _, ok, err := ReadMarker(p); ok || err != nil {
		t.Errorf("missing: ok=%v err=%v", ok, err)
	}
	if err := os.MkdirAll(filepath.Dir(MarkerPath(p)), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{"not json", "", `{"format":1}`, `{"format":1,"version":""}`} {
		if err := os.WriteFile(MarkerPath(p), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, ok, err := ReadMarker(p); ok || err != nil {
			t.Errorf("%q: ok=%v err=%v", content, ok, err)
		}
	}
}

func TestReapplyAfterUpgrade(t *testing.T) {
	home := t.TempDir()
	old := install(t, home, "0.30.0")
	agent := filepath.Join(home, ".claude", "agents", "ladder-read-fast.md")
	want, err := os.ReadFile(agent)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(agent); err != nil {
		t.Fatal(err)
	}
	a := at(old, "0.31.0")
	out := reapply(t, a)
	if !strings.Contains(out, "agent-config: re-applied the configuration for 0.31.0 after an upgrade: user scope\n") {
		t.Errorf("stderr = %q", out)
	}
	if got, err := os.ReadFile(agent); err != nil || !bytes.Equal(got, want) {
		t.Errorf("agent not restored: %v", err)
	}
	if m := readMarker(t, a); m.Version != "0.31.0" {
		t.Errorf("marker = %+v", m)
	}
	before := tree(t, home)
	if out := reapply(t, a); out != "" {
		t.Errorf("second run printed %q", out)
	}
	if after := tree(t, home); !reflect.DeepEqual(before, after) {
		t.Error("second run changed the tree")
	}
}

func TestReapplyKeepsUnknownItem(t *testing.T) {
	home := t.TempDir()
	old := install(t, home, "0.30.0")
	// What a newer binary does not have: a saved entry, its file and its record.
	extra := filepath.Join(home, "later.md")
	if err := os.WriteFile(extra, []byte("later\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	file := old.Paths().StatePaths().Manifest
	m, err := manifest.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	item, v := "later-item@user", "0.30.0"
	m.Records = append(m.Records, &manifest.Record{Kind: manifest.KindFile, Runtime: "claude", Component: "catalog", Path: extra, Label: "l", Item: &item, Version: &v})
	if err := manifest.Save(file, m); err != nil {
		t.Fatal(err)
	}
	cfgFile := old.Paths().ConfigPath()
	data, err := os.ReadFile(cfgFile)
	if err != nil {
		t.Fatal(err)
	}
	saved := strings.Replace(string(data), `"catalog": [`, `"catalog": [{"item":"later-item","runtimes":["claude"],"settings":{}},`, 1)
	if err := os.WriteFile(cfgFile, []byte(saved), 0o644); err != nil {
		t.Fatal(err)
	}
	agent := filepath.Join(home, ".claude", "agents", "ladder-read-fast.md")
	if err := os.Remove(agent); err != nil {
		t.Fatal(err)
	}
	a := at(old, "0.31.0")
	if out := reapply(t, a); !strings.Contains(out, "re-applied") {
		t.Errorf("stderr = %q", out)
	}
	if _, err := os.Stat(agent); err != nil {
		t.Errorf("known item not updated: %v", err)
	}
	if got, err := os.ReadFile(extra); err != nil || string(got) != "later\n" {
		t.Errorf("unknown item's file = %q, %v", got, err)
	}
	m, err = manifest.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(m.Records, func(r *manifest.Record) bool { return r.Item != nil && *r.Item == item }) {
		t.Error("record lost")
	}
	cfg, err := a.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Unknown) != 1 || cfg.Unknown[0].Item != "later-item" {
		t.Errorf("unknown = %+v", cfg.Unknown)
	}
}

func TestReapplyUnchangedPrintsNothingButStamps(t *testing.T) {
	home := t.TempDir()
	a := at(install(t, home, "0.30.0"), "0.31.0")
	before := tree(t, filepath.Join(home, ".claude"))
	if out := reapply(t, a); out != "" {
		t.Errorf("printed %q", out)
	}
	wantRecordVersions(t, a, "0.31.0")
	if !reflect.DeepEqual(before, tree(t, filepath.Join(home, ".claude"))) {
		t.Error("installed files changed")
	}
	if m := readMarker(t, a); m.Version != "0.31.0" {
		t.Errorf("marker = %+v", m)
	}
}

func TestReapplySameVersionChangesNothing(t *testing.T) {
	home := t.TempDir()
	a := install(t, home, "0.31.0")
	if err := WriteMarker(a.Paths(), "0.31.0"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(home, ".claude", "agents", "ladder-read-fast.md")); err != nil {
		t.Fatal(err)
	}
	before := tree(t, home)
	if out := reapply(t, a); out != "" {
		t.Errorf("printed %q", out)
	}
	if !reflect.DeepEqual(before, tree(t, home)) {
		t.Error("tree changed")
	}
}

func TestReapplyOlderBinaryLeavesMarker(t *testing.T) {
	home := t.TempDir()
	a := install(t, home, "0.30.0")
	if err := WriteMarker(a.Paths(), "0.32.0"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(home, ".claude", "agents", "ladder-read-fast.md")); err != nil {
		t.Fatal(err)
	}
	before := tree(t, home)
	for _, v := range []string{"0.31.0", "0.32.0"} {
		if out := reapply(t, at(a, v)); out != "" {
			t.Errorf("%s printed %q", v, out)
		}
		if !reflect.DeepEqual(before, tree(t, home)) {
			t.Errorf("%s changed the tree", v)
		}
	}
	if m := readMarker(t, a); m.Version != "0.32.0" {
		t.Errorf("marker = %+v", m)
	}
}

func TestReapplySkipsTSEraRecord(t *testing.T) {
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
	if err := os.Remove(filepath.Join(home, ".claude", "agents", "ladder-read-fast.md")); err != nil {
		t.Fatal(err)
	}
	before := tree(t, home)
	if out := reapply(t, at(old, "0.31.0")); out != "" {
		t.Errorf("printed %q", out)
	}
	if !reflect.DeepEqual(before, tree(t, home)) {
		t.Error("tree changed")
	}
	if _, err := os.Stat(MarkerPath(old.Paths())); !os.IsNotExist(err) {
		t.Errorf("marker written: %v", err)
	}
}

func TestReapplyEmptyCatalog(t *testing.T) {
	home := t.TempDir()
	old := install(t, home, "0.30.0")
	cfg, err := old.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Catalog = nil
	if err := old.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	before := tree(t, home)
	if out := reapply(t, at(old, "0.31.0")); out != "" {
		t.Errorf("printed %q", out)
	}
	if !reflect.DeepEqual(before, tree(t, home)) {
		t.Error("tree changed")
	}
}

func TestReapplyGoneProject(t *testing.T) {
	home := t.TempDir()
	// Codex has a kaneo MCP server of its own, so every plan skips the one of the kaneo item.
	codex := filepath.Join(home, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(codex), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(codex, []byte("[mcp_servers.kaneo]\nurl = \"https://kaneo.example.com/mcp\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := install(t, home, "0.30.0")
	apply(t, old, func(cfg *config.Config) (app.Plan, error) {
		return old.PlanInstall(cfg, "kaneo", app.InstallOptions{Runtimes: []string{"codex"}, Settings: map[string]string{"url": "https://kaneo.example.com"}})
	})
	project := t.TempDir()
	apply(t, old, func(cfg *config.Config) (app.Plan, error) {
		return old.PlanInstall(cfg, "commit", app.InstallOptions{Project: &project, Runtimes: []string{"claude"}})
	})
	if err := os.RemoveAll(project); err != nil {
		t.Fatal(err)
	}
	// A deleted user-scope file makes the first re-apply a real one.
	if err := os.Remove(filepath.Join(home, ".claude", "agents", "ladder-read-fast.md")); err != nil {
		t.Fatal(err)
	}
	a := at(old, "0.31.0")
	cfg, err := a.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	plan, err := a.BuildPlan(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	skips := 0
	for _, o := range plan.Ops {
		if o.Action == ops.ActionSkip {
			skips++
		}
	}
	if skips == 0 {
		t.Fatal("plan has no skip")
	}
	out := reapply(t, a)
	if strings.Count(out, "re-applied") != 1 {
		t.Errorf("first run stderr = %q", out)
	}
	if m := readMarker(t, a); m.Version != "0.31.0" {
		t.Fatalf("marker = %+v", m)
	}
	before := tree(t, home)
	if out := reapply(t, a); out != "" {
		t.Errorf("second run printed %q", out)
	}
	if !reflect.DeepEqual(before, tree(t, home)) {
		t.Error("second run changed the tree")
	}
}

func TestReapplyNewerMarkerFormatLeftAlone(t *testing.T) {
	home := t.TempDir()
	old := install(t, home, "0.30.0")
	file := MarkerPath(old.Paths())
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(`{"format":2,"version":"0.30.0"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(home, ".claude", "agents", "ladder-read-fast.md")); err != nil {
		t.Fatal(err)
	}
	before := tree(t, home)
	if out := reapply(t, at(old, "0.31.0")); out != "" {
		t.Errorf("printed %q", out)
	}
	if !reflect.DeepEqual(before, tree(t, home)) {
		t.Error("tree changed")
	}
}

func TestReapplyUnparsableBinaryVersion(t *testing.T) {
	home := t.TempDir()
	old := install(t, home, "0.30.0")
	if err := os.Remove(filepath.Join(home, ".claude", "agents", "ladder-read-fast.md")); err != nil {
		t.Fatal(err)
	}
	before := tree(t, home)
	if out := reapply(t, at(old, "dev")); out != "" {
		t.Errorf("printed %q", out)
	}
	if !reflect.DeepEqual(before, tree(t, home)) {
		t.Error("tree changed")
	}
}

func setDefault(t *testing.T, id string) {
	t.Helper()
	old := app.DefaultItem
	app.DefaultItem = id
	t.Cleanup(func() { app.DefaultItem = old })
}

// installItem saves item for claude at version 0.30.0, with no default item in the build.
func installItem(t *testing.T, home, item string, project *string) *app.App {
	t.Helper()
	setDefault(t, "")
	a := bare(home, "0.30.0")
	apply(t, a, func(cfg *config.Config) (app.Plan, error) {
		return a.PlanInstall(cfg, item, app.InstallOptions{Project: project, Runtimes: []string{"claude"}})
	})
	return a
}

// block puts a non-empty directory where a file goes, so that writing it fails on every OS.
func block(t *testing.T, path string) {
	t.Helper()
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "keep"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// userCommit is the saved user-scope commit entry, nil when there is none.
func userCommit(t *testing.T, a *app.App) *config.Entry {
	t.Helper()
	cfg, err := a.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range cfg.Catalog {
		if e.Item == commit.ID && e.Project == "" {
			return &e
		}
	}
	return nil
}

func wantAutomaticCommit(t *testing.T, a *app.App) {
	t.Helper()
	got := userCommit(t, a)
	if got == nil || !got.Automatic || !slices.Equal(got.Runtimes, []tiers.Runtime{tiers.Claude}) {
		t.Errorf("commit entry = %+v", got)
	}
}

// wantAdded checks that the added note was printed once.
func wantAdded(t *testing.T, out string) {
	t.Helper()
	if strings.Count(out, "agent-config: commit was added too") != 1 || strings.Count(out, "agi uninstall commit") != 1 {
		t.Errorf("stderr = %q", out)
	}
}

func TestReapplyAddsDefaultItem(t *testing.T) {
	setDefault(t, "")
	home := t.TempDir()
	old := install(t, home, "0.30.0")
	setDefault(t, commit.ID)
	a := at(old, "0.31.0")
	wantAdded(t, reapply(t, a))
	wantAutomaticCommit(t, a)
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
}

// Without a configuration that can be saved, agi would forget that it added the default and that the
// user removed it, so it leaves the default out and says so once.
func TestReapplyReadOnlyConfigAddsNoDefault(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes a read-only file")
	}
	setDefault(t, "")
	home := t.TempDir()
	old := install(t, home, "0.30.0")
	conf := old.Paths().ConfigPath()
	if err := os.Chmod(conf, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(conf, 0o644) }) // Windows removes no read-only file
	setDefault(t, commit.ID)
	before := tree(t, filepath.Join(home, ".claude"))
	saved := tree(t, conf)
	a := at(old, "0.31.0")
	out := reapply(t, a)
	if !strings.Contains(out, "commit was not added: "+a.Tildify(conf)+" cannot be written") || !strings.Contains(out, "`agi install`") {
		t.Errorf("printed %q", out)
	}
	if !reflect.DeepEqual(before, tree(t, filepath.Join(home, ".claude"))) || !reflect.DeepEqual(saved, tree(t, conf)) {
		t.Error("something changed")
	}
	if out := reapply(t, a); out != "" {
		t.Errorf("second run printed %q", out)
	}
}

// A configuration that cannot be written does not keep an upgrade from updating the installed files.
func TestReapplyReadOnlyConfigUpdatesFiles(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes a read-only file")
	}
	setDefault(t, "")
	home := t.TempDir()
	old := install(t, home, "0.30.0")
	conf := old.Paths().ConfigPath()
	if err := os.Chmod(conf, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(conf, 0o644) }) // Windows removes no read-only file
	agent := filepath.Join(home, ".claude", "agents", "ladder-read-fast.md")
	if err := os.Remove(agent); err != nil {
		t.Fatal(err)
	}
	setDefault(t, commit.ID)
	saved := tree(t, conf)
	a := at(old, "0.31.0")
	out := reapply(t, a)
	if strings.Count(out, "commit was not added: ") != 1 || !strings.Contains(out, "re-applied the configuration for 0.31.0") {
		t.Errorf("printed %q", out)
	}
	if _, err := os.Stat(agent); err != nil {
		t.Error(err)
	}
	if !reflect.DeepEqual(saved, tree(t, conf)) {
		t.Error("the configuration changed")
	}
	if m := readMarker(t, a); m.Version != "0.31.0" {
		t.Errorf("marker = %+v", m)
	}
	if out := reapply(t, a); out != "" {
		t.Errorf("second run printed %q", out)
	}
}

// Starts at the same time must not take each other's new files for the user's own: an uninstall
// would put them back.
func TestReapplyAtTheSameTime(t *testing.T) {
	setDefault(t, "")
	home := t.TempDir()
	old := install(t, home, "0.30.0")
	setDefault(t, commit.ID)
	outs := make([]bytes.Buffer, 8)
	errs := make([]error, len(outs))
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range outs {
		wg.Go(func() {
			a := at(old, "0.31.0")
			<-start
			errs[i] = Reapply(a, &outs[i])
		})
	}
	close(start)
	wg.Wait()
	told := 0
	for i := range outs {
		if errs[i] != nil {
			t.Error(errs[i])
		}
		if outs[i].Len() > 0 {
			told++
			wantAdded(t, outs[i].String())
		}
	}
	if told != 1 {
		t.Errorf("%d starts re-applied, want 1", told)
	}
	a := at(old, "0.31.0")
	wantAutomaticCommit(t, a)
	m, err := manifest.Load(a.Paths().StatePaths().Manifest)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range m.Records {
		if r.Kind == manifest.KindFile && r.Backup != nil {
			t.Errorf("%s has the backup %s", r.Path, *r.Backup)
		}
	}
}

// Another agi that never ends: the start says so and tries again next time.
func TestReapplyWaitsNoLongerThanLockWait(t *testing.T) {
	setDefault(t, "")
	old := install(t, t.TempDir(), "0.30.0")
	wait := lockWait
	lockWait = 50 * time.Millisecond
	t.Cleanup(func() { lockWait = wait })
	a := at(old, "0.31.0")
	release, err := lockReapply(a.Paths())
	if err != nil {
		t.Fatal(err)
	}
	if err := Reapply(a, io.Discard); err == nil || !strings.Contains(err.Error(), "another agi") {
		t.Errorf("err = %v", err)
	}
	if _, found, _ := ReadMarker(a.Paths()); found {
		t.Error("the start counts as done")
	}
	release()
	reapply(t, a)
	if m := readMarker(t, a); m.Version != "0.31.0" {
		t.Errorf("marker = %+v", m)
	}
}

// seedRetired adds to the saved configuration the names that older versions had, and an unknown key.
func seedRetired(t *testing.T, a *app.App) {
	t.Helper()
	path := a.Paths().ConfigPath()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	saved := strings.Replace(string(data), `"components": [`, `"reviewTiers": {"review-risk": "fast"}, "laterKey": 1, "components": ["review-models",`, 1)
	if saved == string(data) {
		t.Fatalf("no components in %s", data)
	}
	if err := os.WriteFile(path, []byte(saved), 0o644); err != nil {
		t.Fatal(err)
	}
}

// wantCleanConfig checks that the retired names are gone and the rest stays.
func wantCleanConfig(t *testing.T, a *app.App) {
	t.Helper()
	data, err := os.ReadFile(a.Paths().ConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if strings.Contains(text, "review-models") || strings.Contains(text, "reviewTiers") ||
		!strings.Contains(text, `"laterKey"`) || !strings.Contains(text, `"model-ladder"`) {
		t.Errorf("config = %s", text)
	}
}

func TestReapplyDropsRetiredNames(t *testing.T) {
	setDefault(t, "")
	home := t.TempDir()
	old := install(t, home, "0.30.0")
	seedRetired(t, old)
	before := tree(t, filepath.Join(home, ".claude"))
	a := at(old, "0.31.0")
	if out := reapply(t, a); out != "" {
		t.Errorf("printed %q", out)
	}
	wantCleanConfig(t, a)
	if !reflect.DeepEqual(before, tree(t, filepath.Join(home, ".claude"))) {
		t.Error("installed files changed")
	}
	if m := readMarker(t, a); m.Version != "0.31.0" {
		t.Errorf("marker = %+v", m)
	}
}

func TestReapplyReadOnlyConfigKeepsRetiredNames(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes a read-only file")
	}
	setDefault(t, "")
	home := t.TempDir()
	old := install(t, home, "0.30.0")
	seedRetired(t, old)
	conf := old.Paths().ConfigPath()
	if err := os.Chmod(conf, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(conf, 0o644) }) // Windows removes no read-only file
	saved := tree(t, conf)
	a := at(old, "0.31.0")
	if out := reapply(t, a); out != "" {
		t.Errorf("printed %q", out)
	}
	if !reflect.DeepEqual(saved, tree(t, conf)) {
		t.Error("the configuration changed")
	}
	if m := readMarker(t, a); m.Version != "0.31.0" {
		t.Errorf("marker = %+v", m)
	}
}

func TestReapplyUndoesRetiredComponent(t *testing.T) {
	setDefault(t, "")
	home := t.TempDir()
	old := install(t, home, "0.30.0")
	agent := filepath.Join(home, ".claude", "agents", "review-risk.md")
	before := []byte("---\nname: review-risk\nmodel: old\n---\nbody\n")
	if err := os.WriteFile(agent, before, 0o644); err != nil {
		t.Fatal(err)
	}
	planned, err := old.Engine.PlanOp(manifest.Op{
		Kind: manifest.KindFrontmatter, Runtime: tiers.Claude, Component: "review-models", Path: agent,
		Label: "review-risk", Item: manifest.LadderItem, Key: "model", FrontmatterValue: "installed",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res, err := old.Engine.ApplyPlan([]ops.Planned{planned}); err != nil || len(res.Errors) > 0 {
		t.Fatalf("apply: %v %v", err, res.Errors)
	}
	seedRetired(t, old)
	a := at(old, "0.31.0")
	if out := reapply(t, a); !strings.Contains(out, "re-applied") {
		t.Errorf("printed %q", out)
	}
	if got, err := os.ReadFile(agent); err != nil || !bytes.Equal(got, before) {
		t.Errorf("agent = %q, %v", got, err)
	}
	m, err := manifest.Load(a.Paths().StatePaths().Manifest)
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(m.Records, func(r *manifest.Record) bool { return r.Component == "review-models" }) {
		t.Error("record left")
	}
	wantCleanConfig(t, a)
}

// The default's files are there but its entry is not: only the configuration changes.
func TestReapplySavesDefaultEntryWithoutFileChanges(t *testing.T) {
	setDefault(t, commit.ID)
	home := t.TempDir()
	old := install(t, home, "0.30.0")
	cfg, err := old.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Catalog = slices.DeleteFunc(cfg.Catalog, func(e config.Entry) bool { return e.Item == commit.ID })
	if err := old.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	before := tree(t, filepath.Join(home, ".claude"))
	a := at(old, "0.31.0")
	wantAdded(t, reapply(t, a))
	wantAutomaticCommit(t, a)
	if !reflect.DeepEqual(before, tree(t, filepath.Join(home, ".claude"))) {
		t.Error("installed files changed")
	}
}

func TestReapplyProjectOnlyAddsNoDefault(t *testing.T) {
	home, project := t.TempDir(), t.TempDir()
	old := installItem(t, home, commit.ID, &project)
	setDefault(t, commit.ID)
	a := at(old, "0.31.0")
	if out := reapply(t, a); strings.Contains(out, "added too") {
		t.Errorf("stderr = %q", out)
	}
	if got := userCommit(t, a); got != nil {
		t.Errorf("commit entry = %+v", got)
	}
	for _, rt := range tiers.Runtimes {
		if _, err := os.Stat(a.Paths().RuntimeDir(rt)); !os.IsNotExist(err) {
			t.Errorf("%s user folder: %v", rt, err)
		}
	}
}

func TestReapplyNothingSavedAddsNoDefault(t *testing.T) {
	setDefault(t, "")
	home := t.TempDir()
	old := install(t, home, "0.30.0")
	cfg, err := old.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Catalog = nil
	if err := old.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	setDefault(t, commit.ID)
	before := tree(t, home)
	if out := reapply(t, at(old, "0.31.0")); out != "" {
		t.Errorf("printed %q", out)
	}
	if !reflect.DeepEqual(before, tree(t, home)) {
		t.Error("tree changed")
	}
}

func TestReapplyFailedDefaultIsANote(t *testing.T) {
	home := t.TempDir()
	// A skill-only item: it writes no CLAUDE.md of its own.
	old := installItem(t, home, macfixskill.ID, nil)
	instructions := filepath.Join(home, ".claude", "CLAUDE.md")
	if _, err := os.Stat(instructions); !os.IsNotExist(err) {
		t.Fatalf("CLAUDE.md before: %v", err)
	}
	block(t, instructions)
	setDefault(t, commit.ID)
	a := at(old, "0.31.0")
	out := reapply(t, a)
	failed := 0
	for line := range strings.Lines(out) {
		if strings.Contains(line, filepath.FromSlash("~/.claude/CLAUDE.md")) && strings.Contains(line, "agi install commit") {
			failed++
		}
	}
	if failed != 1 {
		t.Errorf("stderr = %q", out)
	}
	if m := readMarker(t, a); m != (Marker{Format: 1, Version: "0.31.0"}) {
		t.Errorf("marker = %+v", m)
	}
	before := tree(t, home)
	if out := reapply(t, a); out != "" {
		t.Errorf("second run printed %q", out)
	}
	if !reflect.DeepEqual(before, tree(t, home)) {
		t.Error("second run changed the tree")
	}
}

func TestReapplyOtherFailureIsAnError(t *testing.T) {
	home := t.TempDir()
	old := installItem(t, home, macfixskill.ID, nil)
	block(t, filepath.Join(home, ".claude", "skills", macfixskill.Skill, "SKILL.md"))
	setDefault(t, commit.ID)
	a := at(old, "0.31.0")
	if err := Reapply(a, io.Discard); err == nil {
		t.Fatal("no error")
	}
	if m := readMarker(t, a); m != (Marker{Format: 1, Version: "0.30.0", Tried: true}) {
		t.Errorf("marker = %+v", m)
	}
}

func TestTakeRefresh(t *testing.T) {
	pinned := `{"format":1,"version":"` + version.FirstGoVersion + `"}` + "\n"
	for _, c := range []struct {
		name, marker string
		want         bool
	}{
		{name: "no marker"},
		{name: "pinned", marker: pinned, want: true},
		{name: "another version", marker: `{"format":1,"version":"0.31.0"}`},
		{name: "newer format", marker: `{"format":2,"version":"` + version.FirstGoVersion + `"}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := newPaths(t.TempDir())
			if c.marker != "" {
				if err := os.MkdirAll(filepath.Dir(MarkerPath(p)), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(MarkerPath(p), []byte(c.marker), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			if got := TakeRefresh(p); got != c.want {
				t.Errorf("first = %v, want %v", got, c.want)
			}
			if TakeRefresh(p) {
				t.Error("second = true")
			}
			if !c.want && c.marker != "" {
				if data, err := os.ReadFile(MarkerPath(p)); err != nil || string(data) != c.marker {
					t.Errorf("marker = %q, %v", data, err)
				}
			}
		})
	}
}

// ForceReapply leaves nothing for a typed install to take for self-update's, neither before the
// re-apply (self-update killed, or its child never started) nor after a failed one; the next start
// still retries it.
func TestTakeRefreshAfterFailedReapply(t *testing.T) {
	home := t.TempDir()
	old := installItem(t, home, macfixskill.ID, nil)
	if needed, err := ForceReapply(old.Paths()); err != nil || !needed {
		t.Fatalf("needed = %v, %v", needed, err)
	}
	pinned := Marker{Format: 1, Version: version.FirstGoVersion, Tried: true}
	a := at(old, "0.31.0")
	if m := readMarker(t, a); m != pinned {
		t.Errorf("marker = %+v", m)
	}
	if TakeRefresh(old.Paths()) {
		t.Error("after ForceReapply = true")
	}
	skill := filepath.Join(home, ".claude", "skills", macfixskill.Skill, "SKILL.md")
	block(t, skill)
	for range 2 {
		if err := Reapply(a, io.Discard); err == nil {
			t.Fatal("no error")
		}
		if m := readMarker(t, a); m != pinned {
			t.Errorf("marker = %+v", m)
		}
		if TakeRefresh(old.Paths()) {
			t.Error("after a failed re-apply = true")
		}
	}
}

// Nobody runs `agi install` after an upgrade, so the automatic re-apply names the choice that the retired kaneo item left.
func TestReapplyNamesAChoice(t *testing.T) {
	home := t.TempDir()
	old := install(t, home, "0.36.0")
	apply(t, old, func(cfg *config.Config) (app.Plan, error) {
		cfg.Plans.Tracking = "kaneo"
		return old.PlanInstall(cfg, "kaneo", app.InstallOptions{Runtimes: []string{"claude"}, Settings: map[string]string{"url": "https://k.example.com"}})
	})
	path := old.Paths().ConfigPath()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	saved := strings.NewReplacer(`"item": "track"`, `"item": "kaneo"`, `"tracking": "kaneo"`, `"tracking": "git"`).Replace(string(text))
	if err := os.WriteFile(path, []byte(saved), 0o600); err != nil {
		t.Fatal(err)
	}
	a := at(old, "0.37.0")
	if got := reapply(t, a); !strings.Contains(got, "agent-config: track (user) was left as it is") || !strings.Contains(got, "agi install track --tracking kaneo") {
		t.Errorf("output = %q", got)
	}
	if got := reapply(t, a); got != "" {
		t.Errorf("the next start says it again: %q", got)
	}
}
