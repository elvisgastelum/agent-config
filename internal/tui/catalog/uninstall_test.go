package tuicatalog_test

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/ops"
	"github.com/elvisgastelum/agent-config/internal/tiers"
	"github.com/elvisgastelum/agent-config/internal/tui/apptest"
	tuicatalog "github.com/elvisgastelum/agent-config/internal/tui/catalog"
)

const offer = "Remove the files you changed too?"

func entry(item, project string) config.Entry {
	return config.Entry{Item: item, Project: project, Runtimes: []tiers.Runtime{"codex"}}
}

// install saves entries and applies their plan.
func install(t testing.TB, a *app.App, entries ...config.Entry) {
	t.Helper()
	cfg, err := a.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Catalog = entries
	var keys []string
	for _, e := range entries {
		if e.Project != "" {
			if err := os.MkdirAll(e.Project, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		keys = append(keys, catalog.EntryKey(e.Item, e.Project))
	}
	plan, err := a.BuildPlan(cfg, keys)
	if err != nil {
		t.Fatal(err)
	}
	res, err := a.Apply(cfg, plan)
	if err != nil || len(res.Errors) > 0 {
		t.Fatal(err, res.Errors)
	}
}

func installed(entries ...config.Entry) func(testing.TB, *app.App) {
	return func(t testing.TB, a *app.App) { install(t, a, entries...) }
}

func records(t testing.TB, a *app.App, key string) []app.StatusEntry {
	t.Helper()
	all, err := a.Status()
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(all, func(e app.StatusEntry) bool { return e.Record.Item == nil || *e.Record.Item != key })
}

func saved(t testing.TB, a *app.App, key string) bool {
	t.Helper()
	cfg, err := a.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	return slices.ContainsFunc(cfg.Catalog, func(e config.Entry) bool { return catalog.EntryKey(e.Item, e.Project) == key })
}

// edit changes the first whole file the entry wrote and returns its path.
func edit(t testing.TB, a *app.App, key string) string {
	t.Helper()
	for _, e := range records(t, a, key) {
		if e.Record.Kind == manifest.KindFile {
			if err := os.WriteFile(e.Record.Path, []byte("edited\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			return e.Record.Path
		}
	}
	t.Fatalf("%s wrote no file", key)
	return ""
}

func read(t testing.TB, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// openUninstall picks Uninstall on the installed item.
func openUninstall(t testing.TB, h *apptest.Harness, id string) {
	t.Helper()
	openItem(t, h, id)
	h.WaitFor("remove and restore")
	h.Press("down", "enter")
}

// armed waits for a guarded question and for it to take keys.
func armed(h *apptest.Harness, texts ...string) {
	h.T.Helper()
	h.WaitFor(texts...)
	time.Sleep(tuicatalog.ArmDelay + 50*time.Millisecond)
}

// leave goes from a result view out of the app and returns what it prints.
func leave(h *apptest.Harness) string {
	h.T.Helper()
	h.Press("esc")
	h.WaitFor(menu)
	h.Press("ctrl+c")
	return h.AfterQuit()
}

func assertGone(t testing.TB, a *app.App, key string, paths []app.StatusEntry) {
	t.Helper()
	if saved(t, a, key) {
		t.Errorf("%s is still saved", key)
	}
	if left := records(t, a, key); len(left) > 0 {
		t.Errorf("%s still has %d record(s)", key, len(left))
	}
	for _, e := range paths {
		if e.Record.Kind != manifest.KindFile {
			continue
		}
		if _, err := os.Stat(e.Record.Path); err == nil {
			t.Errorf("%s is still on disk", e.Record.Path)
		}
	}
}

func TestUninstallOneScope(t *testing.T) {
	var entries []config.Entry
	h := apptest.Start(t, apptest.Options{Setup: func(t testing.TB, a *app.App) {
		home := a.Paths().Var("HOME")
		entries = []config.Entry{entry("continue", ""), entry("continue", filepath.Join(home, "p1")),
			entry("continue", filepath.Join(home, "p2")), entry("commit", "")}
		install(t, a, entries...)
	}})
	key := catalog.EntryKey("continue", entries[1].Project)
	gone := records(t, h.App, key)
	others := map[string]int{}
	for _, e := range []config.Entry{entries[0], entries[2], entries[3]} {
		k := catalog.EntryKey(e.Item, e.Project)
		others[k] = len(records(t, h.App, k))
	}
	openUninstall(t, h, "continue")
	h.WaitFor("Uninstall from where?", "project "+h.App.Tildify(entries[1].Project), "project "+h.App.Tildify(entries[2].Project))
	h.Press("down", "enter")
	armed(h, "Scope: project "+h.App.Tildify(entries[1].Project), "change(s)?")
	h.Press("y")
	h.WaitFor("Undid ")
	leave(h)
	assertGone(t, h.App, key, gone)
	for k, n := range others {
		left := records(t, h.App, k)
		if !saved(t, h.App, k) || n == 0 || len(left) != n {
			t.Errorf("%s: saved %v, %d of %d records", k, saved(t, h.App, k), len(left), n)
		}
		for _, e := range left {
			if e.State != ops.StateOK {
				t.Errorf("%s: %s is %s", k, e.Record.Path, e.State)
			}
		}
	}
}

func TestUninstallCancel(t *testing.T) {
	for _, key := range []string{"n", "esc"} {
		t.Run(key, func(t *testing.T) {
			h := apptest.Start(t, apptest.Options{Setup: installed(entry("continue", ""))})
			before := h.State()
			files := records(t, h.App, "continue@user")
			openUninstall(t, h, "continue")
			// One scope: straight to the confirm, which names it.
			armed(h, "Scope: user", "change(s)?")
			h.Press(key)
			if key == "n" {
				h.WaitFor("Nothing changed.")
				h.Press("esc")
			} else {
				h.WaitFor("remove and restore")
				h.Press("esc", "esc")
			}
			h.WaitFor(menu)
			h.Press("ctrl+c")
			h.Finish()
			h.AssertUnchanged(before)
			for _, e := range files {
				if _, err := os.Stat(e.Record.Path); err != nil {
					t.Error(err)
				}
			}
		})
	}
}

func TestUninstallEditedFile(t *testing.T) {
	for _, key := range []string{"n", "esc", "y"} {
		t.Run(key, func(t *testing.T) {
			var p string
			h := apptest.Start(t, apptest.Options{Setup: func(t testing.TB, a *app.App) {
				install(t, a, entry("continue", ""))
				p = edit(t, a, "continue@user")
			}})
			openUninstall(t, h, "continue")
			armed(h, "change(s)?")
			h.Press("y")
			armed(h, offer)
			h.Press(key)
			if key == "y" {
				h.WaitFor("Removed 1 more.")
			}
			out := leave(h)
			if !strings.Contains(out, "Kept "+h.App.Tildify(p)) || strings.Count(out, "Undid ") != 1 {
				t.Errorf("after quit:\n%s", out)
			}
			if key == "y" {
				if _, err := os.Stat(p); err == nil || saved(t, h.App, "continue@user") || !strings.Contains(out, "Removed 1 more.") {
					t.Errorf("not removed:\n%s", out)
				}
			} else if read(t, p) != "edited\n" || !saved(t, h.App, "continue@user") || strings.Contains(out, "Removed") {
				t.Errorf("not kept:\n%s", out)
			}
		})
	}
}

func TestUninstallTypedAheadKeepsFiles(t *testing.T) {
	var p string
	h := apptest.Start(t, apptest.Options{Setup: func(t testing.TB, a *app.App) {
		install(t, a, entry("continue", ""))
		p = edit(t, a, "continue@user")
	}})
	openUninstall(t, h, "continue")
	armed(h, "change(s)?")
	h.Press("y", "enter", "enter")
	h.WaitFor(offer)
	h.Press("ctrl+c")
	out := h.AfterQuit()
	if read(t, p) != "edited\n" || !strings.Contains(out, "Undid ") || strings.Contains(out, "Removed") {
		t.Errorf("after quit:\n%s", out)
	}
}

func TestUninstallGoneFolder(t *testing.T) {
	var dir string
	h := apptest.Start(t, apptest.Options{Setup: func(t testing.TB, a *app.App) {
		dir = filepath.Join(a.Paths().Var("HOME"), "gone")
		install(t, a, entry("continue", dir))
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
	}})
	openUninstall(t, h, "continue")
	armed(h, "Scope: project "+h.App.Tildify(dir)+" (folder is gone)", "change(s)?")
	h.Press("y")
	h.WaitFor("Undid ")
	leave(h)
	assertGone(t, h.App, catalog.EntryKey("continue", dir), nil)
}

func TestUninstallComposer(t *testing.T) {
	var p, plain string
	h := apptest.Start(t, apptest.Options{Setup: func(t testing.TB, a *app.App) {
		install(t, a, entry("continue", ""))
		for _, e := range records(t, a, "continue@user") {
			if e.Record.Kind == manifest.KindFile {
				p, plain = e.Record.Path, read(t, e.Record.Path)
				break
			}
		}
		install(t, a, entry("continue", ""), entry("t3-code-integration", ""))
		if read(t, p) == plain {
			t.Fatalf("%s has no T3 lines", p)
		}
	}})
	it, _ := catalog.Lookup("continue")
	openUninstall(t, h, "t3-code-integration")
	armed(h, "Also updates: "+it.Title, "change(s)?")
	h.Press("y")
	h.WaitFor("Undid ")
	leave(h)
	assertGone(t, h.App, "t3-code-integration@user", nil)
	if got := read(t, p); got != plain {
		t.Errorf("%s still differs from the plain text:\n%s", p, got)
	}
	left := records(t, h.App, "continue@user")
	if !saved(t, h.App, "continue@user") || len(left) == 0 {
		t.Fatal("continue is gone")
	}
	for _, e := range left {
		if e.State != ops.StateOK {
			t.Errorf("%s is %s", e.Record.Path, e.State)
		}
	}
}

func needsReadOnly(t testing.TB) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a folder this user cannot write to")
	}
}

// readOnly makes dir refuse changes until the test ends.
func readOnly(t testing.TB, dir string) {
	t.Helper()
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
}

// A forced run that stops partway does not leave the earlier "Kept" lines as the last word, and
// names a way to finish that exists: the model ladder is no longer in the saved config.
func TestUninstallForcedStoppedPartway(t *testing.T) {
	needsReadOnly(t)
	for item, next := range map[string]string{
		"continue":        "uninstall it again",
		config.LadderItem: "`agi uninstall model-ladder --force`",
	} {
		t.Run(item, func(t *testing.T) {
			e := entry(item, "")
			e.Runtimes = []tiers.Runtime{"claude", "codex"}
			var paths []string
			h := apptest.Start(t, apptest.Options{Setup: func(t testing.TB, a *app.App) {
				install(t, a, e)
				for _, r := range records(t, a, item+"@user") {
					if r.Record.Kind == manifest.KindFile {
						if err := os.WriteFile(r.Record.Path, []byte("edited\n"), 0o644); err != nil {
							t.Fatal(err)
						}
						paths = append(paths, r.Record.Path)
					}
				}
			}})
			first, last := paths[0], paths[len(paths)-1]
			if filepath.Dir(first) == filepath.Dir(last) {
				t.Fatalf("need files in two folders, got %s and %s", first, last)
			}
			openUninstall(t, h, item)
			armed(h, "change(s)?")
			h.Press("y")
			armed(h, offer)
			readOnly(t, filepath.Dir(first))
			h.Press("y")
			h.WaitFor("esc: ")
			out := leave(h)
			for _, want := range []string{"error: ", "some files may already be gone", next} {
				if !strings.Contains(out, want) {
					t.Errorf("after quit lacks %q:\n%s", want, out)
				}
			}
			if _, err := os.Stat(last); err == nil {
				t.Errorf("%s is still there: the error was not partway", last)
			}
			if read(t, first) != "edited\n" {
				t.Errorf("%s changed", first)
			}
		})
	}
}

// An item that carries the composer's lines but cannot be written is reported.
func TestUninstallRestoreErrors(t *testing.T) {
	needsReadOnly(t)
	var p string
	h := apptest.Start(t, apptest.Options{Setup: func(t testing.TB, a *app.App) {
		install(t, a, entry("continue", ""), entry("t3-code-integration", ""))
		for _, e := range records(t, a, "continue@user") {
			if e.Record.Kind == manifest.KindFile {
				p = e.Record.Path
				break
			}
		}
	}})
	openUninstall(t, h, "t3-code-integration")
	armed(h, "change(s)?")
	readOnly(t, filepath.Dir(p))
	h.Press("y")
	h.WaitFor("Could not restore ")
	if out := leave(h); !strings.Contains(out, "Could not restore ") || !strings.Contains(out, h.App.Tildify(p)) {
		t.Errorf("after quit:\n%s", out)
	}
}

// An error partway leaves the entry saved, and a second uninstall finishes the job.
func TestUninstallStoppedPartway(t *testing.T) {
	needsReadOnly(t)
	const unfinished = "The uninstall did not finish; some files may already be gone."
	e := entry("continue", "")
	e.Runtimes = []tiers.Runtime{"claude", "codex"}
	h := apptest.Start(t, apptest.Options{Setup: installed(e)})
	files := records(t, h.App, "continue@user")
	// Records are undone last to first, so the first one fails after the others went.
	first, last := files[0].Record.Path, files[len(files)-1].Record.Path
	dir := filepath.Dir(first)
	if len(files) < 2 || filepath.Dir(last) == dir {
		t.Fatalf("need records in two folders, got %s and %s", first, last)
	}
	openUninstall(t, h, "continue")
	armed(h, "change(s)?")
	readOnly(t, dir)
	h.Press("y")
	h.WaitFor("error: ", unfinished)
	if _, err := os.Stat(last); err == nil {
		t.Errorf("%s is still there: the error was not partway", last)
	}
	if read(t, first) == "" || !saved(t, h.App, "continue@user") {
		t.Error("the entry is no longer saved")
	}
	h.Press("esc")
	h.WaitFor(menu)
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	openUninstall(t, h, "continue")
	armed(h, "change(s)?")
	h.Press("y")
	h.WaitFor("Undid ")
	out := leave(h)
	if !strings.Contains(out, "error: ") || strings.Count(out, unfinished) != 1 {
		t.Errorf("after quit:\n%s", out)
	}
	assertGone(t, h.App, "continue@user", files)
}

// blockMigrations puts a folder in place of the migrations file, so the last step of saving the
// config fails.
func blockMigrations(t testing.TB, a *app.App) {
	t.Helper()
	migrations := a.Paths().MigrationsPath()
	if err := os.RemoveAll(migrations); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(migrations, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// An error after the entry was forgotten does not tell the user to uninstall it again.
func TestUninstallErrorAfterForgetting(t *testing.T) {
	h := apptest.Start(t, apptest.Options{Setup: installed(entry("continue", ""))})
	files := records(t, h.App, "continue@user")
	openUninstall(t, h, "continue")
	armed(h, "change(s)?")
	blockMigrations(t, h.App)
	h.Press("y")
	h.WaitFor("error: ", "It is uninstalled")
	out := leave(h)
	if !strings.Contains(out, "Undid ") || strings.Contains(out, "uninstall it again") {
		t.Errorf("after quit:\n%s", out)
	}
	assertGone(t, h.App, "continue@user", files)
}

// A forced run that fails after it removed the kept files says they are gone.
func TestUninstallErrorAfterRemovingKept(t *testing.T) {
	var p string
	h := apptest.Start(t, apptest.Options{Setup: func(t testing.TB, a *app.App) {
		install(t, a, entry("continue", ""))
		p = edit(t, a, "continue@user")
	}})
	openUninstall(t, h, "continue")
	armed(h, "change(s)?")
	h.Press("y")
	armed(h, offer)
	blockMigrations(t, h.App)
	h.Press("y")
	h.WaitFor("error: ", "Removed 1 more.", "It is uninstalled")
	if out := leave(h); !strings.Contains(out, "Removed 1 more.") || !strings.Contains(out, "It is uninstalled") {
		t.Errorf("after quit:\n%s", out)
	}
	if _, err := os.Stat(p); err == nil {
		t.Errorf("%s is still on disk", p)
	}
}

// An edited file that replaced the user's own is restored, and the result says so.
func TestUninstallForcedRestoreIsReported(t *testing.T) {
	var p string
	h := apptest.Start(t, apptest.Options{Setup: func(t testing.TB, a *app.App) {
		// Learn the path from a first install, then put the user's own file there.
		install(t, a, entry("continue", ""))
		p = edit(t, a, "continue@user")
		if _, err := a.UninstallSelection(app.Selection{Key: "continue@user"}, true); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("mine\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		install(t, a, entry("continue", ""))
		edit(t, a, "continue@user")
	}})
	openUninstall(t, h, "continue")
	armed(h, "change(s)?")
	h.Press("y")
	armed(h, offer)
	h.Press("y")
	h.WaitFor("Removed 1 more.")
	if out := leave(h); !strings.Contains(out, h.App.Tildify(p)+": restored from ") {
		t.Errorf("after quit:\n%s", out)
	}
	if got := read(t, p); got != "mine\n" {
		t.Errorf("%s holds %q", p, got)
	}
}

func TestUninstallBrokenConfig(t *testing.T) {
	h := apptest.Start(t, apptest.Options{Setup: installed(entry("continue", ""), entry("commit", ""))})
	n := len(records(t, h.App, "continue@user"))
	openUninstall(t, h, "continue")
	armed(h, "change(s)?")
	if err := os.WriteFile(h.App.Paths().ConfigPath(), []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.Press("y")
	h.WaitFor("error: config.json is not valid JSON")
	leave(h)
	if got := read(t, h.App.Paths().ConfigPath()); got != "{broken" {
		t.Errorf("config.json was overwritten:\n%s", got)
	}
	if left := len(records(t, h.App, "continue@user")); left != n {
		t.Errorf("%d of %d records left", left, n)
	}
}

func TestUninstallNoRecords(t *testing.T) {
	h := apptest.Start(t, apptest.Options{Setup: saveContinue(false)})
	openUninstall(t, h, "continue")
	armed(h, "None of its files are recorded as installed.", "Forget it?")
	h.Press("enter")
	h.WaitFor("Undid 0 change(s).")
	leave(h)
	assertGone(t, h.App, "continue@user", nil)
}

func TestUninstallOfferStaysVisible(t *testing.T) {
	h := apptest.Start(t, apptest.Options{Setup: func(t testing.TB, a *app.App) {
		ladder := config.Entry{Item: config.LadderItem, Runtimes: []tiers.Runtime{"claude", "codex"}}
		install(t, a, ladder)
		files := records(t, a, config.LadderItem+"@user")
		n := 0
		for _, e := range files {
			if e.Record.Kind == manifest.KindFile {
				if err := os.WriteFile(e.Record.Path, []byte("edited\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				n++
			}
		}
		if n < 20 {
			t.Fatalf("only %d files", n)
		}
	}})
	openUninstall(t, h, config.LadderItem)
	armed(h, "change(s)?")
	h.Press("y")
	h.WaitFor(offer)
	view := h.Model.View()
	for _, want := range []string{offer, "Yes", "No", "more line(s)"} {
		if !strings.Contains(view, want) {
			t.Errorf("the view lacks %q:\n%s", want, view)
		}
	}
	h.Press("ctrl+c")
	h.Finish()
}
