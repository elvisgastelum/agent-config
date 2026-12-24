package all_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/cli"
	_ "github.com/elvisgastelum/agent-config/internal/items/all"
	"github.com/elvisgastelum/agent-config/internal/items/planning"
	"github.com/elvisgastelum/agent-config/internal/items/prd"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

var guarded = []string{"prd", "sprint"}

// cliEnv is a fresh home and project that the CLI runs against.
type cliEnv struct {
	home, project string
	scope         string
	runtimes      []tiers.Runtime
}

func newCLIEnv(t *testing.T, scope string, runtimes []tiers.Runtime) *cliEnv {
	t.Helper()
	e := &cliEnv{home: t.TempDir(), project: t.TempDir(), scope: scope, runtimes: runtimes}
	t.Setenv("HOME", e.home)
	t.Setenv("USERPROFILE", e.home)
	t.Setenv("PATH", t.TempDir())
	t.Setenv("NO_COLOR", "1")
	for _, k := range append(slices.Clone(paths.PathEnvVars[2:]), "OPENCODE_CONFIG_DIR", "FORCE_COLOR", "TERM") {
		t.Setenv(k, "")
	}
	t.Chdir(t.TempDir())
	return e
}

// root is the project directory at project scope and "" at user scope.
func (e *cliEnv) root() string {
	if e.scope == "project" {
		return e.project
	}
	return ""
}

func (e *cliEnv) claudeSettings() string {
	if e.scope == "project" {
		return filepath.Join(e.project, ".claude", "settings.json")
	}
	return filepath.Join(e.home, ".claude", "settings.json")
}

func (e *cliEnv) configDir() string { return filepath.Join(e.home, ".config", "agent-config") }

func (e *cliEnv) run(t *testing.T, want int, args ...string) string {
	t.Helper()
	var out, errs bytes.Buffer
	if code := cli.Execute(args, &out, &errs); code != want {
		t.Fatalf("%v: code = %d, want %d\nstdout:\n%s\nstderr:\n%s", args, code, want, out.String(), errs.String())
	}
	return out.String()
}

func (e *cliEnv) scoped(args ...string) []string {
	if e.scope == "project" {
		args = append(args, "--project", e.project)
	}
	return args
}

func (e *cliEnv) install(t *testing.T, item string, extra ...string) {
	t.Helper()
	args := e.scoped(append([]string{"install", item, "--yes"}, extra...)...)
	for _, rt := range e.runtimes {
		args = append(args, "--runtime", string(rt))
	}
	e.run(t, cli.ExitOK, args...)
}

func (e *cliEnv) uninstall(t *testing.T, want int, item string, extra ...string) {
	t.Helper()
	e.run(t, want, e.scoped(append([]string{"uninstall", item, "--yes"}, extra...)...)...)
}

// baseline writes user-owned files and then installs the items that prd and sprint compose with.
func (e *cliEnv) baseline(t *testing.T) {
	t.Helper()
	writeText(t, e.claudeSettings(), `{
  "userKey": "mine",
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "Bash",
        "hooks": [
          {
            "type": "command",
            "command": "my-hook"
          }
        ]
      }
    ]
  }
}
`)
	for _, rt := range e.runtimes {
		p := paths.New(map[string]string{"HOME": e.home}, paths.Posix(), nil)
		writeText(t, catalog.LayoutFor(p, rt, e.root()).Instructions, "My own instructions.\n")
	}
	e.install(t, "planning")
	e.install(t, "design-source-of-truth")
	e.install(t, "kaneo", "--url", "https://kaneo.example.com")
}

func writeText(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

// state is what the user can see: both status outputs, every file and every empty directory.
type state struct {
	status, statusJSON string
	files              map[string]string
	emptyDirs          []string
}

func (e *cliEnv) state(t *testing.T) state {
	t.Helper()
	s := state{status: e.run(t, cli.ExitOK, "status"), statusJSON: e.run(t, cli.ExitOK, "status", "--json"), files: map[string]string{}}
	// Backups are kept on purpose after uninstall, so the folder is not compared.
	backups := filepath.Join(e.home, ".local", "state", "agent-config", "backups")
	for _, root := range []string{e.home, e.project} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			switch {
			case err != nil:
				return err
			case path == backups:
				return filepath.SkipDir
			case d.IsDir():
				entries, err := os.ReadDir(path)
				if len(entries) == 0 && path != root {
					s.emptyDirs = append(s.emptyDirs, path)
				}
				return err
			}
			b, err := os.ReadFile(path)
			s.files[path] = string(b)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return s
}

// assertSame fails for every difference from before. With fresh, agent-config's own bookkeeping
// may be new: config.json and manifest.json record that nothing is installed, and
// migrations.json records which one-time config migrations already ran.
func (e *cliEnv) assertSame(t *testing.T, before state, fresh bool) {
	t.Helper()
	after := e.state(t)
	if after.status != before.status {
		t.Errorf("status changed:\nbefore:\n%s\nafter:\n%s", before.status, after.status)
	}
	if after.statusJSON != before.statusJSON {
		t.Errorf("status --json changed:\nbefore:\n%s\nafter:\n%s", before.statusJSON, after.statusJSON)
	}
	if fresh {
		for _, own := range []string{
			filepath.Join(e.configDir(), "config.json"),
			filepath.Join(e.configDir(), "migrations.json"),
			filepath.Join(e.home, ".local", "state", "agent-config", "manifest.json"),
		} {
			if _, ok := before.files[own]; !ok {
				delete(after.files, own)
			}
		}
	}
	all := maps.Clone(before.files)
	maps.Copy(all, after.files)
	for _, path := range slices.Sorted(maps.Keys(all)) {
		was, had := before.files[path]
		is, has := after.files[path]
		switch {
		case !had:
			t.Errorf("left behind %s:\n%s", path, is)
		case !has:
			t.Errorf("missing %s:\n%s", path, was)
		case was != is:
			t.Errorf("%s differs:\nbefore:\n%s\nafter:\n%s", path, was, is)
		}
	}
	for _, dir := range after.emptyDirs {
		if !slices.Contains(before.emptyDirs, dir) {
			t.Errorf("empty directory left: %s", dir)
		}
	}
}

type record struct{ Kind, Path, Item, Runtime string }

func (e *cliEnv) records(t *testing.T, item string) []record {
	t.Helper()
	var doc struct{ Entries []record }
	if err := json.Unmarshal([]byte(e.run(t, cli.ExitOK, "status", "--json")), &doc); err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(doc.Entries, func(r record) bool { return !strings.HasPrefix(r.Item, item+"@") })
}

func (e *cliEnv) hasGuard(t *testing.T, item string) bool {
	t.Helper()
	return strings.Contains(readText(t, e.claudeSettings()), item+"-guard")
}

// assertInstalled checks the item's files for every runtime and that only Claude has a guard hook.
// It returns the action files.
func (e *cliEnv) assertInstalled(t *testing.T, item string) []string {
	t.Helper()
	status := e.run(t, cli.ExitOK, "status")
	var actions []string
	found := map[tiers.Runtime]bool{}
	for _, r := range e.records(t, item) {
		rt := tiers.Runtime(r.Runtime)
		if strings.Contains(r.Kind, "hook") {
			if rt != tiers.Claude {
				t.Errorf("%s has a hook for %s", item, rt)
			}
			continue
		}
		if !strings.Contains(status, strings.Replace(r.Path, e.home, "~", 1)) {
			t.Errorf("status does not name %s:\n%s", r.Path, status)
		}
		if _, err := os.Stat(r.Path); err != nil {
			t.Errorf("%s: %v", item, err)
		}
		if filepath.Base(r.Path) == "SKILL.md" || filepath.Base(r.Path) == item+".md" {
			actions, found[rt] = append(actions, r.Path), true
		}
	}
	for _, rt := range e.runtimes {
		if !found[rt] {
			t.Errorf("no %s action file for %s", item, rt)
		}
	}
	if want := slices.Contains(e.runtimes, tiers.Claude); e.hasGuard(t, item) != want {
		t.Errorf("%s guard present = %v, want %v", item, !want, want)
	}
	return actions
}

// planningActions is the baseline's planning action file for each runtime.
func (e *cliEnv) planningActions(t *testing.T) map[tiers.Runtime]string {
	t.Helper()
	files := map[tiers.Runtime]string{}
	for _, r := range e.records(t, "planning") {
		base := filepath.Base(r.Path)
		if base == "planning.md" || (base == "SKILL.md" && filepath.Base(filepath.Dir(r.Path)) == "planning") {
			files[tiers.Runtime(r.Runtime)] = r.Path
		}
	}
	for _, rt := range e.runtimes {
		if files[rt] == "" {
			t.Errorf("no planning action file for %s", rt)
		}
	}
	return files
}

// removeIPT78Residue checks and deletes exactly what prd-first leaves behind: only the record that
// created a shared file or folder deletes it (IPT-78). Delete this helper when IPT-78 is fixed.
func (e *cliEnv) removeIPT78Residue(t *testing.T, before state, first, second []string) {
	t.Helper()
	const fixed = "IPT-78 looks fixed, delete removeIPT78Residue"
	if got := e.run(t, cli.ExitOK, "status"); got != before.status {
		t.Errorf("status changed:\nbefore:\n%s\nafter:\n%s", before.status, got)
	}
	for _, item := range guarded {
		if e.hasGuard(t, item) {
			t.Errorf("%s guard hook remains", item)
		}
	}

	var got any
	if err := json.Unmarshal([]byte(readText(t, e.claudeSettings())), &got); err != nil {
		t.Fatalf("%s: settings.json: %v", fixed, err)
	}
	group := map[string]any{"matcher": planning.PlanningGuardMatcher, "hooks": []any{}}
	want := map[string]any{"hooks": map[string]any{"PreToolUse": []any{group}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s: settings.json = %v", fixed, got)
	}
	if err := os.Remove(e.claudeSettings()); err != nil {
		t.Fatal(err)
	}

	// The shared folder is the closest one that holds both items' action files of a runtime.
	var shared []string
	for _, a := range first {
		for _, b := range second {
			dir := filepath.Dir(a)
			for !strings.HasPrefix(b, dir+string(os.PathSeparator)) {
				dir = filepath.Dir(dir)
			}
			// Files of different runtimes only meet at the home or project folder.
			if dir != e.home && dir != e.project && !slices.Contains(shared, dir) {
				shared = append(shared, dir)
			}
		}
	}
	if len(shared) != len(e.runtimes) {
		t.Fatalf("shared folders = %v, want one for each runtime", shared)
	}
	for _, dir := range shared {
		if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
			t.Fatalf("%s: %s is not an empty folder (%v)", fixed, dir, err)
		}
	}
	for _, dir := range shared {
		for ; dir != e.home && dir != e.project; dir = filepath.Dir(dir) {
			// A parent that still has content, or is already gone, ends the walk.
			if os.Remove(dir) != nil {
				break
			}
		}
	}
}

func TestPRDAndSprintUninstallCleanly(t *testing.T) {
	// internal/paths maps Windows to other variables, and the item tests use posix paths.
	if os.PathSeparator != '/' {
		t.Skip("posix paths")
	}
	t.Cleanup(catalog.SetChannel("stable"))
	scopes := []string{"user", "project"}
	sets := map[string][]tiers.Runtime{"all": tiers.Runtimes}
	for _, rt := range tiers.Runtimes {
		sets[string(rt)] = []tiers.Runtime{rt}
	}

	for _, scope := range scopes {
		for _, set := range slices.Sorted(maps.Keys(sets)) {
			for _, item := range guarded {
				for _, base := range []string{"baseline", "empty"} {
					t.Run(base+"/"+scope+"/"+set+"/"+item, func(t *testing.T) {
						e := newCLIEnv(t, scope, sets[set])
						if base == "baseline" {
							e.baseline(t)
						}
						before := e.state(t)
						var actions map[tiers.Runtime]string
						if base == "baseline" {
							actions = e.planningActions(t)
						}
						e.install(t, item)
						// Only prd adds a section to planning; the snapshot below proves it is removed.
						for rt, path := range actions {
							section, got := prd.PlanningSection(rt), readText(t, path)
							if item == "prd" && (strings.Contains(before.files[path], section) || !strings.Contains(got, section)) {
								t.Errorf("prd did not add its section to %s", path)
							}
							if item == "sprint" && got != before.files[path] {
								t.Errorf("sprint changed %s", path)
							}
						}
						if e.state(t).status == before.status {
							t.Error("status did not change after install")
						}
						e.assertInstalled(t, item)
						e.uninstall(t, cli.ExitOK, item)
						e.assertSame(t, before, base == "empty")
					})
				}
			}
		}

		for _, order := range [][]string{{"prd", "sprint"}, {"sprint", "prd"}} {
			t.Run("both/"+scope+"/"+order[0]+"-first", func(t *testing.T) {
				e := newCLIEnv(t, scope, tiers.Runtimes)
				before := e.state(t)
				for _, item := range guarded {
					e.install(t, item)
				}
				actions := map[string][]string{}
				for _, item := range guarded {
					actions[item] = e.assertInstalled(t, item)
				}
				e.uninstall(t, cli.ExitOK, order[0])
				e.assertInstalled(t, order[1])
				e.uninstall(t, cli.ExitOK, order[1])
				// prd was installed first, so its records created the shared file and folders.
				if order[0] == "prd" {
					e.removeIPT78Residue(t, before, actions[order[0]], actions[order[1]])
				}
				e.assertSame(t, before, true)
			})
		}

		t.Run("edited/"+scope, func(t *testing.T) {
			e := newCLIEnv(t, scope, tiers.Runtimes)
			for _, item := range guarded {
				e.install(t, item)
				actions := e.assertInstalled(t, item)
				for _, path := range actions {
					writeText(t, path, readText(t, path)+"my line\n")
				}
				e.uninstall(t, cli.ExitPartial, item)
				for _, path := range actions {
					if !strings.HasSuffix(readText(t, path), "my line\n") {
						t.Errorf("edited file not kept: %s", path)
					}
				}
				if e.hasGuard(t, item) {
					t.Errorf("%s guard hook remains", item)
				}
				e.uninstall(t, cli.ExitOK, item, "--force")
				for _, path := range actions {
					if _, err := os.Stat(path); !os.IsNotExist(err) {
						t.Errorf("--force left %s", path)
					}
				}
			}
		})

		t.Run("products/"+scope, func(t *testing.T) {
			e := newCLIEnv(t, scope, tiers.Runtimes)
			products := filepath.Join(e.configDir(), "products.json")
			text := fmt.Sprintf(`{
  "version": 1,
  "products": [{"id": "boxha", "name": "Boxha Boox", "prd_path": %q}],
  "company": {"path": %q}
}
`, t.TempDir(), t.TempDir())
			writeText(t, products, text)
			for _, item := range guarded {
				e.install(t, item)
			}
			for _, item := range guarded {
				e.uninstall(t, cli.ExitOK, item)
			}
			if got := readText(t, products); got != text {
				t.Errorf("products.json = %q", got)
			}
		})
	}
}
