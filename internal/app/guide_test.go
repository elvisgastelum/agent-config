package app_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/jsonc"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/ops"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

const (
	defaultKey  = "fake-skill@user"
	removalHint = "agi uninstall fake-skill"
)

func init() {
	catalog.Register(catalog.Item{
		ID: "fake-other",
		Ops: func(ctx catalog.Context, entry config.Entry, rt tiers.Runtime) []manifest.Op {
			return []manifest.Op{{
				Kind:      manifest.KindFile,
				Runtime:   rt,
				Component: "catalog",
				Path:      catalog.LayoutFor(ctx.Paths, rt, entry.Project).Skills + "/fake-other/SKILL.md",
				Label:     "fake other",
				Content:   "fake other body\n",
			}}
		},
	})
	// fake-json cannot be planned when settings.json is malformed.
	catalog.Register(catalog.Item{
		ID:       "fake-json",
		Runtimes: []tiers.Runtime{tiers.Claude},
		Ops: func(ctx catalog.Context, _ config.Entry, rt tiers.Runtime) []manifest.Op {
			return []manifest.Op{{
				Kind:      manifest.KindJSONSet,
				Runtime:   rt,
				Component: "catalog",
				Path:      filepath.Join(ctx.Paths.RuntimeDir(rt), "settings.json"),
				Pointer:   []string{"fake"},
				Value:     jsonc.NewBool(true),
				Label:     "fake json",
			}}
		},
	})
}

func setDefault(t *testing.T, id string) {
	t.Helper()
	old := app.DefaultItem
	app.DefaultItem = id
	t.Cleanup(func() { app.DefaultItem = old })
}

// defaultEnv is a newEnv whose build has fake-skill as the default item and finds bins.
func defaultEnv(t *testing.T, bins ...string) *env {
	t.Helper()
	setDefault(t, "fake-skill")
	e := newEnv(t)
	for _, b := range bins {
		e.found[b] = true
	}
	return e
}

func planFor(e *env, item string, o app.InstallOptions) (config.Config, app.Plan, error) {
	cfg, err := e.a.LoadConfig()
	if err != nil {
		return cfg, app.Plan{}, err
	}
	plan, err := e.a.PlanInstall(&cfg, item, o)
	return cfg, plan, err
}

func planInstall(t *testing.T, e *env, item string, o app.InstallOptions) (app.Plan, app.ApplyResult) {
	t.Helper()
	cfg, plan, err := planFor(e, item, o)
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.a.Apply(cfg, plan)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) != 0 {
		t.Fatalf("apply errors: %v", res.Errors)
	}
	return plan, res
}

func on(rts ...string) app.InstallOptions { return app.InstallOptions{Runtimes: rts} }

type savedItem struct {
	Item, Project string
	Runtimes      []tiers.Runtime
	Automatic     bool
}

// savedItems reads the catalog of config.json itself.
func savedItems(t *testing.T, e *env) []savedItem {
	t.Helper()
	var doc struct{ Catalog []savedItem }
	if err := json.Unmarshal([]byte(read(t, e.a.Paths().ConfigPath())), &doc); err != nil {
		t.Fatal(err)
	}
	return doc.Catalog
}

// defaultEntry is the saved user-scope entry of fake-skill, nil when there is none.
func defaultEntry(t *testing.T, e *env) *savedItem {
	t.Helper()
	for _, s := range savedItems(t, e) {
		if s.Item == "fake-skill" && s.Project == "" {
			return &s
		}
	}
	return nil
}

// wantDefault checks the default's saved runtimes, mark and files; no runtimes means no entry.
func wantDefault(t *testing.T, e *env, automatic bool, rts ...tiers.Runtime) {
	t.Helper()
	got := defaultEntry(t, e)
	switch {
	case len(rts) == 0:
		if got != nil {
			t.Errorf("default entry = %+v, want none", *got)
		}
	case got == nil:
		t.Errorf("no default entry, want %v", rts)
	case !slices.Equal(got.Runtimes, rts) || got.Automatic != automatic:
		t.Errorf("default entry = %+v, want %v automatic=%v", *got, rts, automatic)
	}
	for _, rt := range tiers.Runtimes {
		if has := exists(skillPath(e, rt, "")); has != slices.Contains(rts, rt) {
			t.Errorf("%s default file exists = %v", rt, has)
		}
	}
}

func opsOf(plan app.Plan, key string) int {
	n := 0
	for _, p := range plan.Ops {
		if p.Op.Item == key {
			n++
		}
	}
	return n
}

func hints(notes []string) int {
	return strings.Count(strings.Join(notes, "\n"), removalHint)
}

func TestBuildPlanNeverAddsDefaultItem(t *testing.T) {
	e := defaultEnv(t, "claude")
	cfg := cfgWith(entry("fake-other", "", tiers.Claude))
	plan, err := e.a.BuildPlan(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if opsOf(plan, defaultKey) != 0 || len(cfg.Catalog) != 1 || len(plan.Notes) != 0 {
		t.Errorf("plan = %+v, catalog = %+v", plan, cfg.Catalog)
	}
}

func TestInstallAddsDefaultItemOnce(t *testing.T) {
	e := defaultEnv(t)
	plan, res := planInstall(t, e, "fake-other", on("claude"))
	if opsOf(plan, defaultKey) == 0 || hints(res.Notes) != 1 {
		t.Errorf("first: plan = %+v, notes = %v", plan.Ops, res.Notes)
	}
	wantDefault(t, e, true, tiers.Claude)
	plan, res = planInstall(t, e, "fake-other", on("claude"))
	if opsOf(plan, defaultKey) != 0 || hints(res.Notes) != 0 {
		t.Errorf("second: plan = %+v, notes = %v", plan.Ops, res.Notes)
	}
	plan, res = planInstall(t, e, "fake-other", on("claude", "codex"))
	if opsOf(plan, defaultKey) == 0 || hints(res.Notes) != 0 {
		t.Errorf("extension: plan = %+v, notes = %v", plan.Ops, res.Notes)
	}
	wantDefault(t, e, true, tiers.Claude, tiers.Codex)
}

func TestDefaultItemRuntimes(t *testing.T) {
	claude, codex := tiers.Claude, tiers.Codex
	type step struct {
		item string
		o    func(*env) app.InstallOptions
	}
	to := func(item string, rts ...string) step {
		return step{item, func(*env) app.InstallOptions { return on(rts...) }}
	}
	inProject := step{"fake-other", func(e *env) app.InstallOptions {
		return app.InstallOptions{Project: &e.proj, Runtimes: []string{"codex"}}
	}}
	for _, c := range []struct {
		name      string
		config    string
		removed   []tiers.Runtime
		steps     []step
		want      []tiers.Runtime
		automatic bool
	}{
		{name: "only the runtimes of this install", steps: []step{to("fake-other", "claude")},
			want: []tiers.Runtime{claude}, automatic: true},
		{name: "a later install extends it", steps: []step{to("fake-other", "claude"), to("fake-other", "codex")},
			want: []tiers.Runtime{claude, codex}, automatic: true},
		{name: "union with other saved entries", steps: []step{to("fake-hook", "claude"), to("fake-other", "codex")},
			want: []tiers.Runtime{claude, codex}, automatic: true},
		{name: "remembered removal", removed: []tiers.Runtime{codex}, steps: []step{to("fake-other", "claude", "codex")},
			want: []tiers.Runtime{claude}, automatic: true},
		{name: "project entries are not followed", steps: []step{inProject, to("fake-other", "claude")},
			want: []tiers.Runtime{claude}, automatic: true},
		{name: "installed by name is not extended", steps: []step{to("fake-skill", "claude"), to("fake-other", "codex")},
			want: []tiers.Runtime{claude}},
		{name: "unknown saved item", config: `{"version": 1, "catalog": [{"item": "nope", "runtimes": ["codex"]}]}`,
			steps: []step{to("fake-other", "claude")}, want: []tiers.Runtime{claude, codex}, automatic: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := defaultEnv(t, "claude", "codex")
			if c.config != "" {
				put(t, e.a.Paths().ConfigPath(), c.config)
			}
			if c.removed != nil {
				rememberGuide(t, e, c.removed...)
			}
			for _, s := range c.steps {
				planInstall(t, e, s.item, s.o(e))
			}
			wantDefault(t, e, c.automatic, c.want...)
		})
	}
	t.Run("no default item", func(t *testing.T) {
		e := newEnv(t)
		setDefault(t, "")
		plan, res := planInstall(t, e, "fake-other", on("claude"))
		if opsOf(plan, defaultKey) != 0 || len(res.Notes) != 0 || len(savedItems(t, e)) != 1 {
			t.Errorf("plan = %+v, notes = %v", plan.Ops, res.Notes)
		}
		wantDefault(t, e, false)
	})
}

func TestBareInstallWithNothingSavedAddsDefault(t *testing.T) {
	e := defaultEnv(t, "claude", "codex")
	plan, res := planInstall(t, e, "", app.InstallOptions{})
	if len(plan.Changes()) == 0 || hints(res.Notes) != 1 || len(savedItems(t, e)) != 1 {
		t.Errorf("changes = %v, notes = %v, saved = %+v", plan.Changes(), res.Notes, savedItems(t, e))
	}
	wantDefault(t, e, true, tiers.Claude, tiers.Codex)
}

func TestBareInstallWithOnlyProjectEntries(t *testing.T) {
	for _, c := range []struct {
		name string
		bins []string
		want []tiers.Runtime
	}{
		{"detected", []string{"codex"}, []tiers.Runtime{tiers.Codex}},
		{"none detected", nil, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := defaultEnv(t, c.bins...)
			if err := e.a.SaveConfig(cfgWith(entry("fake-other", e.proj, tiers.Claude))); err != nil {
				t.Fatal(err)
			}
			planInstall(t, e, "", app.InstallOptions{})
			if !exists(catalog.LayoutFor(e.a.Paths(), tiers.Claude, e.proj).Skills + "/fake-other/SKILL.md") {
				t.Error("project entry not applied")
			}
			if got, want := len(savedItems(t, e)), 1+len(c.want); got != want {
				t.Errorf("entries = %d, want %d", got, want)
			}
			wantDefault(t, e, true, c.want...)
		})
	}
}

func TestBareInstallNothingToInstall(t *testing.T) {
	t.Run("none detected", func(t *testing.T) {
		e := defaultEnv(t)
		_, _, err := planFor(e, "", app.InstallOptions{})
		wantUsage(t, err, "nothing to install yet")
		if exists(e.a.Paths().ConfigPath()) {
			t.Error("config written")
		}
	})
	t.Run("default removed by name", func(t *testing.T) {
		e := defaultEnv(t, "claude", "codex")
		planInstall(t, e, "", app.InstallOptions{})
		if _, err := e.a.UninstallSelection(app.Selection{Key: defaultKey, Remember: true}, false); err != nil {
			t.Fatal(err)
		}
		before := read(t, e.a.Paths().ConfigPath())
		_, _, err := planFor(e, "", app.InstallOptions{})
		wantUsage(t, err, "nothing to install yet")
		if read(t, e.a.Paths().ConfigPath()) != before {
			t.Error("config changed")
		}
		wantDefault(t, e, false)
	})
}

func TestInstallRefusesUnreadableConfigWithDefault(t *testing.T) {
	for _, text := range []string{"{broken", "[]"} {
		for _, item := range []string{"", "fake-other"} {
			t.Run(text+" "+item, func(t *testing.T) {
				e := defaultEnv(t, "claude")
				conf := e.a.Paths().ConfigPath()
				put(t, conf, text)
				_, _, err := planFor(e, item, app.InstallOptions{})
				var ue *app.UsageError
				if err == nil || errors.As(err, &ue) {
					t.Errorf("err = %v, want a config error", err)
				}
				if read(t, conf) != text {
					t.Error("config changed")
				}
				if exists(skillPath(e, tiers.Claude, "")) {
					t.Error("default file written")
				}
			})
		}
	}
}

// A project's install saves the same file, so it refuses too: the saved items and the remembered
// removal of the default would be lost.
func TestProjectInstallRefusesUnreadableConfig(t *testing.T) {
	e := defaultEnv(t, "claude")
	conf := e.a.Paths().ConfigPath()
	put(t, conf, "{broken")
	if _, _, err := planFor(e, "fake-other", app.InstallOptions{Project: &e.proj, Runtimes: []string{"claude"}}); err == nil {
		t.Error("no error")
	}
	if read(t, conf) != "{broken" {
		t.Error("config changed")
	}
}

// The files come before the save, so a configuration that cannot be saved must keep the default out
// of the plan: agi would not know that it added it.
func TestInstallReadOnlyConfigAddsNoDefault(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes a read-only file")
	}
	e := defaultEnv(t, "claude")
	setDefault(t, "")
	planInstall(t, e, "fake-other", on("claude"))
	setDefault(t, "fake-skill")
	conf := e.a.Paths().ConfigPath()
	if err := os.Chmod(conf, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(conf, 0o644) }) // Windows removes no read-only file
	for name, item := range map[string]string{"bare": "", "item": "fake-other"} {
		t.Run(name, func(t *testing.T) {
			o := on("claude")
			if item == "" {
				o = app.InstallOptions{}
			}
			cfg, plan, err := planFor(e, item, o)
			if err != nil {
				t.Fatal(err)
			}
			if len(cfg.Catalog) != 1 || len(plan.Changes()) != 0 {
				t.Errorf("catalog = %+v, changes = %+v", cfg.Catalog, plan.Changes())
			}
			if len(plan.Notes) != 1 || !strings.Contains(plan.Notes[0], "fake-skill was not added: ") {
				t.Errorf("notes = %q", plan.Notes)
			}
		})
	}
}

func TestInstallReadOnlyEmptyConfigNamesTheFile(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes a read-only file")
	}
	e := defaultEnv(t, "claude")
	conf := e.a.Paths().ConfigPath()
	put(t, conf, `{"version": 1}`)
	if err := os.Chmod(conf, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(conf, 0o644) }) // Windows removes no read-only file
	if _, _, err := planFor(e, "", app.InstallOptions{}); err == nil || !strings.Contains(err.Error(), "cannot be written") {
		t.Errorf("err = %v", err)
	}
}

func TestProjectInstallAddsNoDefault(t *testing.T) {
	e := defaultEnv(t, "claude", "codex")
	planInstall(t, e, "fake-other", app.InstallOptions{Project: &e.proj, Runtimes: []string{"claude"}})
	if len(savedItems(t, e)) != 1 {
		t.Errorf("saved = %+v", savedItems(t, e))
	}
	wantDefault(t, e, false)
	for _, rt := range tiers.Runtimes {
		if _, err := os.Stat(e.a.Paths().RuntimeDir(rt)); !os.IsNotExist(err) {
			t.Errorf("%s user folder: %v", rt, err)
		}
	}
}

func TestDefaultEntryAutomaticMark(t *testing.T) {
	e := defaultEnv(t)
	conf := e.a.Paths().ConfigPath()
	planInstall(t, e, "fake-other", on("claude"))
	if !strings.Contains(read(t, conf), `"automatic": true`) {
		t.Errorf("config:\n%s", read(t, conf))
	}
	planInstall(t, e, "fake-skill", on("claude"))
	if strings.Contains(read(t, conf), `"automatic"`) {
		t.Errorf("mark stays after installing by name:\n%s", read(t, conf))
	}
	wantDefault(t, e, false, tiers.Claude)
}

func TestDefaultNoteWithoutChanges(t *testing.T) {
	e := defaultEnv(t)
	planInstall(t, e, "fake-other", on("claude"))
	put(t, e.a.Paths().ConfigPath(), `{"version": 1}`)
	plan, res := planInstall(t, e, "fake-other", on("claude"))
	if len(plan.Changes()) != 0 || res.Applied || hints(res.Notes) != 1 {
		t.Errorf("changes = %v, res = %+v", plan.Changes(), res)
	}
	wantDefault(t, e, true, tiers.Claude)
}

func TestUninstallNotesDefaultStays(t *testing.T) {
	other := app.Selection{Key: "fake-other@user", Remember: true}
	everything := other
	everything.Everything = true
	for _, c := range []struct {
		name  string
		items []string
		sel   app.Selection
		note  bool
		stays bool
	}{
		{name: "last other item", items: []string{"fake-other"}, sel: other, note: true, stays: true},
		{name: "another item remains", items: []string{"fake-other", "fake-hook"}, sel: other, stays: true},
		{name: "default installed by name", items: []string{"fake-skill", "fake-other"}, sel: other, stays: true},
		{name: "everything", items: []string{"fake-other"}, sel: everything, stays: true},
		{name: "full uninstall", items: []string{"fake-other"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := defaultEnv(t)
			for _, item := range c.items {
				planInstall(t, e, item, on("claude"))
			}
			out, err := e.a.UninstallSelection(c.sel, false)
			if err != nil {
				t.Fatal(err)
			}
			if got := hints(out.Notes) == 1; got != c.note {
				t.Errorf("notes = %v, want note %v", out.Notes, c.note)
			}
			if got := defaultEntry(t, e) != nil; got != c.stays || exists(skillPath(e, tiers.Claude, "")) != c.stays {
				t.Errorf("entry = %v, file = %v, want %v", got, exists(skillPath(e, tiers.Claude, "")), c.stays)
			}
		})
	}
}

func otherPath(e *env) string {
	return catalog.LayoutFor(e.a.Paths(), tiers.Claude, "").Skills + "/fake-other/SKILL.md"
}

// applyInstall plans and applies an install, leaving failed ops to the caller.
func applyInstall(t *testing.T, e *env, item string, o app.InstallOptions) (app.Plan, app.ApplyResult) {
	t.Helper()
	cfg, plan, err := planFor(e, item, o)
	if err != nil {
		t.Fatal(err)
	}
	res, err := e.a.Apply(cfg, plan)
	if err != nil {
		t.Fatal(err)
	}
	return plan, res
}

// failedNotes counts the notes that say the default item is not fully installed.
func failedNotes(notes []string) int {
	return strings.Count(strings.Join(notes, "\n"), "is not fully installed")
}

func hasPath(planned []ops.Planned, path string) bool {
	return slices.ContainsFunc(planned, func(p ops.Planned) bool { return p.Op.Path == path })
}

func TestAutomaticDefaultWriteFailureIsANote(t *testing.T) {
	e := defaultEnv(t)
	bad := skillPath(e, tiers.Claude, "")
	// A non-empty directory in the way makes the write fail on every OS.
	put(t, filepath.Join(bad, "keep"), "x")
	plan, res := applyInstall(t, e, "fake-other", on("claude"))
	if len(res.Errors) != 0 || failedNotes(res.Notes) != 1 {
		t.Fatalf("errors = %v, notes = %v", res.Errors, res.Notes)
	}
	note := res.Notes[slices.IndexFunc(res.Notes, func(n string) bool { return failedNotes([]string{n}) == 1 })]
	if !strings.Contains(note, e.a.Tildify(bad)) || !strings.Contains(note, "agi install fake-skill") {
		t.Errorf("note = %q", note)
	}
	if !exists(otherPath(e)) {
		t.Error("fake-other not written")
	}
	if got := defaultEntry(t, e); got == nil || !got.Automatic {
		t.Errorf("default entry = %+v", got)
	}
	if hasPath(res.Changes(), bad) || !hasPath(plan.Ops, bad) {
		t.Errorf("result changes = %v, plan = %v", res.Changes(), plan.Ops)
	}
	if err := os.RemoveAll(bad); err != nil {
		t.Fatal(err)
	}
	planInstall(t, e, "", app.InstallOptions{})
	wantDefault(t, e, true, tiers.Claude)
}

func TestWriteFailuresThatStayErrors(t *testing.T) {
	for _, c := range []struct {
		name  string
		item  string
		bad   []func(*env) string
		notes int
	}{
		{name: "other item with a failed default", item: "fake-other", notes: 1,
			bad: []func(*env) string{otherPath, func(e *env) string { return skillPath(e, tiers.Claude, "") }}},
		{name: "default installed by name", item: "fake-skill",
			bad: []func(*env) string{func(e *env) string { return skillPath(e, tiers.Claude, "") }}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := defaultEnv(t)
			for _, bad := range c.bad {
				put(t, filepath.Join(bad(e), "keep"), "x")
			}
			_, res := applyInstall(t, e, c.item, on("claude"))
			if len(res.Errors) != 1 || res.Errors[0].Op.Path != c.bad[0](e) || failedNotes(res.Notes) != c.notes {
				t.Errorf("errors = %v, notes = %v", res.Errors, res.Notes)
			}
		})
	}
}

func TestRefreshInstall(t *testing.T) {
	refresh := app.InstallOptions{Refresh: true}
	t.Run("only project entries", func(t *testing.T) {
		e := defaultEnv(t, "claude")
		if err := e.a.SaveConfig(cfgWith(entry("fake-other", e.proj, tiers.Claude))); err != nil {
			t.Fatal(err)
		}
		plan, res := planInstall(t, e, "", refresh)
		if opsOf(plan, defaultKey) != 0 || hints(res.Notes) != 0 || len(savedItems(t, e)) != 1 {
			t.Errorf("plan = %+v, notes = %v", plan.Ops, res.Notes)
		}
		wantDefault(t, e, false)
	})
	t.Run("a user entry", func(t *testing.T) {
		e := defaultEnv(t, "claude", "codex")
		if err := e.a.SaveConfig(cfgWith(entry("fake-other", "", tiers.Claude))); err != nil {
			t.Fatal(err)
		}
		_, res := planInstall(t, e, "", refresh)
		if hints(res.Notes) != 1 {
			t.Errorf("notes = %v", res.Notes)
		}
		wantDefault(t, e, true, tiers.Claude)
	})
	t.Run("nothing saved", func(t *testing.T) {
		e := defaultEnv(t, "claude")
		_, _, err := planFor(e, "", refresh)
		wantUsage(t, err, "nothing to install yet")
	})
}

func TestBuildPlanUnplannableDefault(t *testing.T) {
	for _, automatic := range []bool{true, false} {
		t.Run(fmt.Sprintf("automatic=%v", automatic), func(t *testing.T) {
			setDefault(t, "fake-json")
			e := newEnv(t)
			put(t, filepath.Join(e.a.Paths().RuntimeDir(tiers.Claude), "settings.json"), "{broken")
			def := entry("fake-json", "", tiers.Claude)
			def.Automatic = automatic
			plan, err := e.a.BuildPlan(cfgWith(entry("fake-other", "", tiers.Claude), def), nil)
			switch {
			case !automatic:
				if err == nil {
					t.Errorf("no error, notes = %v", plan.Notes)
				}
			case err != nil:
				t.Fatal(err)
			case len(plan.Notes) != 1 || failedNotes(plan.Notes) != 1 || !hasPath(plan.Ops, otherPath(e)):
				t.Errorf("notes = %v, plan = %+v", plan.Notes, plan.Ops)
			case !slices.ContainsFunc(plan.Ops, func(p ops.Planned) bool {
				return p.Op.Item == "fake-json@user" && p.Action == ops.ActionSkip &&
					strings.HasPrefix(p.Reason, "cannot be written: ") && !strings.Contains(p.Reason, "\n")
			}):
				t.Errorf("no skip op, plan = %+v", plan.Ops)
			}
		})
	}
}
