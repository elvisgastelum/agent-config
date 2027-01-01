package app_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/hookcmd"
	"github.com/elvisgastelum/agent-config/internal/jsonc"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/ops"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

var sharedMarkers = manifest.Markers{catalog.BlockMarkers("fake-shared", false)}

// These items register from outside the package; none collides with a real item.
func init() {
	catalog.Register(catalog.Item{
		ID: "fake-skill",
		Ops: func(ctx catalog.Context, entry config.Entry, rt tiers.Runtime) []manifest.Op {
			return []manifest.Op{{
				Kind:      manifest.KindFile,
				Runtime:   rt,
				Component: "catalog",
				Path:      catalog.LayoutFor(ctx.Paths, rt, entry.Project).Skills + "/fake/SKILL.md",
				Label:     "fake skill",
				Content:   catalog.Compose(ctx, "fake-skill", entry.Project, rt, "fake body\n"),
			}}
		},
	})
	catalog.Register(catalog.Item{
		ID:       "fake-experimental",
		Maturity: catalog.MaturityExperimental,
		Ops: func(ctx catalog.Context, entry config.Entry, rt tiers.Runtime) []manifest.Op {
			return []manifest.Op{{
				Kind:      manifest.KindFile,
				Runtime:   rt,
				Component: "catalog",
				Path:      catalog.LayoutFor(ctx.Paths, rt, entry.Project).Skills + "/fake-experimental/SKILL.md",
				Label:     "fake experimental",
				Content:   "fake experimental body\n",
			}}
		},
	})
	catalog.Register(catalog.Item{
		ID:       "fake-shared",
		Runtimes: []tiers.Runtime{tiers.OpenCode, tiers.Codex, tiers.Pi},
		Ops: func(_ catalog.Context, entry config.Entry, rt tiers.Runtime) []manifest.Op {
			if entry.Project == "" {
				return nil
			}
			return []manifest.Op{{
				Kind:      manifest.KindBlock,
				Runtime:   rt,
				Component: "catalog",
				Path:      filepath.Join(entry.Project, "AGENTS.md"),
				Label:     "fake shared",
				Content:   "fake shared block\n",
				Markers:   sharedMarkers,
			}}
		},
	})
	catalog.Register(catalog.Item{
		ID:       "fake-hook",
		Runtimes: []tiers.Runtime{tiers.Claude},
		Ops: func(ctx catalog.Context, entry config.Entry, rt tiers.Runtime) []manifest.Op {
			if entry.Project != "" || rt != tiers.Claude {
				return nil
			}
			return []manifest.Op{hookcmd.Hook{
				Runtime:   tiers.Claude,
				Component: "catalog",
				Settings:  filepath.Join(ctx.Paths.RuntimeDir(tiers.Claude), "settings.json"),
				Event:     "PreToolUse",
				Matcher:   "Read",
				Name:      "fake",
				Scope:     hookcmd.ScopeUser,
			}.Op(ctx.Paths)}
		},
	})
	catalog.RegisterComposer(catalog.Composer{
		Item:    "fake-composer",
		Targets: []string{"fake-skill"},
		Section: func(catalog.Context, config.Entry, string, tiers.Runtime) (string, bool) {
			return "composed line", true
		},
	})
	catalog.Register(catalog.Item{
		ID: "fake-composer",
		Ops: func(catalog.Context, config.Entry, tiers.Runtime) []manifest.Op {
			return nil
		},
	})
	app.RegisterCheck("fake-before-managed", app.OrderGitBash-1, func(app.DoctorEnv) ([]app.Check, error) {
		return []app.Check{{Name: "fake-before-managed", OK: true, Detail: "x"}}, nil
	})
}

type env struct {
	a     *app.App
	home  string
	proj  string
	found map[string]bool
}

func newEnv(t *testing.T) *env {
	t.Helper()
	home := t.TempDir()
	p := paths.New(map[string]string{"HOME": home}, paths.Posix(), func() string { return home })
	a := app.New(p)
	a.Engine.Version = "9.9.9"
	n := 0
	a.Engine.Now = func() time.Time {
		n++
		return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC).Add(time.Duration(n) * time.Second)
	}
	e := &env{a: a, home: home, proj: t.TempDir(), found: map[string]bool{}}
	a.LookPath = func(bin string) (string, error) {
		if e.found[bin] {
			return "/bin/" + bin, nil
		}
		return "", os.ErrNotExist
	}
	a.Cwd = e.proj
	return e
}

func cfgWith(entries ...config.Entry) config.Config {
	c := config.Default()
	c.Catalog = entries
	return c
}

func entry(item, project string, rts ...tiers.Runtime) config.Entry {
	return config.Entry{Item: item, Project: project, Runtimes: rts}
}

func skillPath(e *env, rt tiers.Runtime, project string) string {
	return catalog.LayoutFor(e.a.Paths(), rt, project).Skills + "/fake/SKILL.md"
}

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// install plans cfg (limited to only) and applies it.
func install(t *testing.T, e *env, cfg config.Config, only []string) app.ApplyResult {
	t.Helper()
	plan, err := e.a.BuildPlan(cfg, only)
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
	return res
}

func records(t *testing.T, e *env) []*manifest.Record {
	t.Helper()
	m, err := manifest.Load(e.a.Paths().StatePaths().Manifest)
	if err != nil {
		t.Fatal(err)
	}
	return m.Records
}

func str(s string) *string { return &s }

func loadedKeys(t *testing.T, e *env) []string {
	t.Helper()
	cfg, err := e.a.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, en := range cfg.Catalog {
		keys = append(keys, catalog.EntryKey(en.Item, en.Project))
	}
	return keys
}

func skipOnWindows(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the shim is not written on windows")
	}
}

func TestBuildPlanApplyAndReapply(t *testing.T) {
	e := newEnv(t)
	cfg := cfgWith(entry("fake-skill", "", tiers.Claude, tiers.Codex))
	plan, err := e.a.BuildPlan(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Ops) != 2 {
		t.Fatalf("plan = %+v", plan.Ops)
	}
	for _, o := range plan.Ops {
		if o.Action != ops.ActionCreate {
			t.Errorf("action = %s", o.Action)
		}
	}
	res, err := e.a.Apply(cfg, plan)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Applied || res.Count(ops.ActionCreate) != 2 {
		t.Fatalf("res = %+v", res)
	}
	for _, rt := range []tiers.Runtime{tiers.Claude, tiers.Codex} {
		if !exists(skillPath(e, rt, "")) {
			t.Errorf("%s skill missing", rt)
		}
	}
	recs := records(t, e)
	if len(recs) != 2 {
		t.Fatalf("records = %d", len(recs))
	}
	for _, r := range recs {
		if r.Item == nil || *r.Item != "fake-skill@user" || r.Version == nil || *r.Version != "9.9.9" {
			t.Errorf("record = %+v", r)
		}
	}

	if err := os.Remove(e.a.Paths().ConfigPath()); err != nil {
		t.Fatal(err)
	}
	plan, err = e.a.BuildPlan(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range plan.Ops {
		if o.Action != ops.ActionUnchanged && o.Action != ops.ActionSkip {
			t.Errorf("second plan action = %s", o.Action)
		}
	}
	res, err = e.a.Apply(cfg, plan)
	if err != nil {
		t.Fatal(err)
	}
	if res.Applied {
		t.Error("second apply reported Applied")
	}
	if !exists(e.a.Paths().ConfigPath()) {
		t.Error("config not saved by a no-change apply")
	}
}

func TestDroppedRuntimePlansRemovals(t *testing.T) {
	e := newEnv(t)
	install(t, e, cfgWith(entry("fake-skill", "", tiers.Claude, tiers.OpenCode)), nil)
	cfg := cfgWith(entry("fake-skill", "", tiers.Claude))
	plan, err := e.a.BuildPlan(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Ops) < 2 {
		t.Fatalf("plan = %+v", plan.Ops)
	}
	seenOther := false
	removed := 0
	for _, o := range plan.Ops {
		if o.Action == ops.ActionRemove {
			if seenOther {
				t.Error("a removal comes after a non-removal")
			}
			if o.Op.Runtime != tiers.OpenCode || o.Reason != "no longer part of the configuration" {
				t.Errorf("removal = %+v", o)
			}
			removed++
			continue
		}
		seenOther = true
		if o.Op.Runtime == tiers.OpenCode {
			t.Errorf("opencode op not removed: %+v", o)
		}
	}
	if removed != 1 {
		t.Errorf("removed = %d", removed)
	}
}

func TestMissingProjectWarning(t *testing.T) {
	e := newEnv(t)
	gone := filepath.Join(t.TempDir(), "gone")
	if err := os.MkdirAll(gone, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := cfgWith(entry("fake-skill", "", tiers.Claude), entry("fake-skill", gone, tiers.Claude))
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	goneKey := catalog.EntryKey("fake-skill", gone)

	plan, err := e.a.BuildPlan(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range plan.Ops {
		if o.Op.Item == goneKey {
			t.Errorf("op for the gone project: %+v", o)
		}
	}
	if len(plan.Warnings) != 1 || !strings.Contains(plan.Warnings[0], "is gone") {
		t.Errorf("warnings = %v", plan.Warnings)
	}
	plan, err = e.a.BuildPlan(cfg, []string{goneKey})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Warnings) != 0 {
		t.Errorf("only=gone warnings = %v", plan.Warnings)
	}
	plan, err = e.a.BuildPlan(cfg, []string{"fake-skill@user"})
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Warnings) != 0 {
		t.Errorf("only=user warnings = %v", plan.Warnings)
	}
}

// retire renames the item of every record to gone and sets its version when ver is not "".
func retire(t *testing.T, e *env, from, to, ver string) {
	t.Helper()
	file := e.a.Paths().StatePaths().Manifest
	m, err := manifest.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range m.Records {
		if r.Item != nil && strings.HasPrefix(*r.Item, from+"@") {
			r.Item = str(to + (*r.Item)[len(from):])
			if ver != "" {
				r.Version = str(ver)
			}
		}
	}
	if err := manifest.Save(file, m); err != nil {
		t.Fatal(err)
	}
}

func removals(plan app.Plan) []ops.Planned {
	var out []ops.Planned
	for _, o := range plan.Ops {
		if o.Action == ops.ActionRemove {
			out = append(out, o)
		}
	}
	return out
}

func TestHiddenItemIsNotRetired(t *testing.T) {
	e := newEnv(t)
	cfg := cfgWith(entry("fake-experimental", "", tiers.Claude))
	install(t, e, cfg, nil)
	t.Cleanup(catalog.SetChannel("stable"))
	for name, c := range map[string]config.Config{"saved entry": cfg, "no entry": cfgWith()} {
		plan, err := e.a.BuildPlan(c, nil)
		if err != nil {
			t.Fatal(err)
		}
		if rm := removals(plan); len(rm) != 0 {
			t.Errorf("%s: removals = %+v", name, rm)
		}
	}
}

func TestRetiredItems(t *testing.T) {
	t.Run("removed on a full plan, kept with only", func(t *testing.T) {
		e := newEnv(t)
		install(t, e, cfgWith(entry("fake-skill", "", tiers.Claude)), nil)
		retire(t, e, "fake-skill", "fake-gone", "")
		empty := cfgWith()
		plan, err := e.a.BuildPlan(empty, nil)
		if err != nil {
			t.Fatal(err)
		}
		rm := removals(plan)
		if len(rm) != 1 || rm[0].Op.Item != "fake-gone@user" {
			t.Fatalf("removals = %+v", rm)
		}
		plan, err = e.a.BuildPlan(empty, []string{"fake-skill@user"})
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.Ops) != 0 {
			t.Errorf("only plan = %+v", plan.Ops)
		}
	})
	t.Run("a newer version is kept", func(t *testing.T) {
		e := newEnv(t)
		install(t, e, cfgWith(entry("fake-skill", "", tiers.Claude)), nil)
		retire(t, e, "fake-skill", "fake-gone", "99.0.0")
		plan, err := e.a.BuildPlan(cfgWith(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.Ops) != 0 {
			t.Errorf("plan = %+v", plan.Ops)
		}
	})
	t.Run("a gone project is left alone", func(t *testing.T) {
		e := newEnv(t)
		proj := filepath.Join(t.TempDir(), "proj")
		if err := os.MkdirAll(proj, 0o755); err != nil {
			t.Fatal(err)
		}
		install(t, e, cfgWith(entry("fake-skill", proj, tiers.Claude)), nil)
		retire(t, e, "fake-skill", "fake-gone", "")
		plan, err := e.a.BuildPlan(cfgWith(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(removals(plan)) != 1 {
			t.Fatalf("with the project present: %+v", plan.Ops)
		}
		if err := os.RemoveAll(proj); err != nil {
			t.Fatal(err)
		}
		plan, err = e.a.BuildPlan(cfgWith(), nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.Ops) != 0 {
			t.Errorf("plan = %+v", plan.Ops)
		}
	})
}

// saveUnknown installs fake-skill at project scope (user when empty), then renames it in the
// records and the saved entry to an item this version does not have. It returns the file of the
// first runtime (Claude when none is given).
func saveUnknown(t *testing.T, e *env, project string, runtimes ...tiers.Runtime) string {
	t.Helper()
	if len(runtimes) == 0 {
		runtimes = []tiers.Runtime{tiers.Claude}
	}
	cfg := cfgWith(entry("fake-skill", project, runtimes...))
	install(t, e, cfg, nil)
	if err := e.a.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	retire(t, e, "fake-skill", "fake-gone", "")
	file := e.a.Paths().ConfigPath()
	put(t, file, strings.Replace(read(t, file), `"fake-skill"`, `"fake-gone"`, 1))
	return skillPath(e, runtimes[0], project)
}

// The files of a runtime only another version has stay when this one applies.
func TestUnknownRuntimeRecordsStay(t *testing.T) {
	e := newEnv(t)
	cfg := cfgWith(entry("fake-skill", "", tiers.Claude, tiers.Codex))
	install(t, e, cfg, nil)
	skill, other := skillPath(e, tiers.Claude, ""), skillPath(e, tiers.Codex, "")
	path := e.a.Paths().StatePaths().Manifest
	m, err := manifest.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range m.Records {
		if r.Runtime == tiers.Codex {
			r.Runtime = "mars"
		}
	}
	if err := manifest.Save(path, m); err != nil {
		t.Fatal(err)
	}
	for _, only := range [][]string{nil, {"fake-skill@user"}} {
		cfg := cfgWith(entry("fake-skill", "", tiers.Claude))
		plan, err := e.a.BuildPlan(cfg, only)
		if err != nil {
			t.Fatal(err)
		}
		if got := removals(plan); len(got) != 0 {
			t.Errorf("only %v: removals = %+v", only, got)
		}
		install(t, e, cfg, only)
	}
	if !exists(skill) || !exists(other) {
		t.Errorf("skill = %v, other = %v", exists(skill), exists(other))
	}
}

func TestUnknownItems(t *testing.T) {
	for _, scope := range []string{"user", "project"} {
		t.Run("a saved entry keeps its files at "+scope+" scope", func(t *testing.T) {
			e := newEnv(t)
			project := ""
			if scope == "project" {
				project = e.proj
			}
			skill := saveUnknown(t, e, project)
			cfg, err := e.a.LoadConfig()
			if err != nil {
				t.Fatal(err)
			}
			before := len(records(t, e))
			install(t, e, cfg, nil)
			if err := e.a.SaveConfig(cfg); err != nil {
				t.Fatal(err)
			}
			if !exists(skill) || before == 0 || len(records(t, e)) != before {
				t.Errorf("file or records lost: %d -> %d", before, len(records(t, e)))
			}
			after, err := e.a.LoadConfig()
			if err != nil {
				t.Fatal(err)
			}
			if len(after.Unknown) != 1 || after.Unknown[0].Item != "fake-gone" || after.Unknown[0].Project != project {
				t.Errorf("unknown = %+v", after.Unknown)
			}
		})
	}
	t.Run("without a saved entry it is removed", func(t *testing.T) {
		e := newEnv(t)
		skill := saveUnknown(t, e, "")
		install(t, e, cfgWith(), nil)
		if exists(skill) {
			t.Error("file remains")
		}
	})
	t.Run("a bare uninstall removes files and entry", func(t *testing.T) {
		e := newEnv(t)
		skill := saveUnknown(t, e, "")
		if _, err := e.a.UninstallSelection(app.Selection{}, false); err != nil {
			t.Fatal(err)
		}
		cfg, err := e.a.LoadConfig()
		if err != nil {
			t.Fatal(err)
		}
		if exists(skill) || len(cfg.Unknown) != 0 {
			t.Errorf("left: file=%v unknown=%+v", exists(skill), cfg.Unknown)
		}
	})
	t.Run("uninstall of one runtime keeps the other", func(t *testing.T) {
		e := newEnv(t)
		skill := saveUnknown(t, e, "", tiers.Claude, tiers.Codex)
		other := skillPath(e, tiers.Codex, "")
		sel := app.Selection{Key: "fake-gone@user", Runtimes: []tiers.Runtime{tiers.Claude}}
		if _, err := e.a.UninstallSelection(sel, false); err != nil {
			t.Fatal(err)
		}
		if exists(skill) || !exists(other) {
			t.Errorf("skill = %v, other = %v", exists(skill), exists(other))
		}
		var kept []tiers.Runtime
		for _, r := range records(t, e) {
			if r.Item != nil && *r.Item == sel.Key {
				kept = append(kept, r.Runtime)
			}
		}
		if len(kept) == 0 || slices.Contains(kept, tiers.Claude) {
			t.Errorf("record runtimes = %v", kept)
		}
		cfg, err := e.a.LoadConfig()
		if err != nil {
			t.Fatal(err)
		}
		if len(cfg.Unknown) != 1 || !slices.Equal(cfg.Unknown[0].Runtimes, []tiers.Runtime{tiers.Codex}) {
			t.Errorf("unknown = %+v", cfg.Unknown)
		}
	})
	for _, edited := range []bool{false, true} {
		name := "uninstall by key"
		if edited {
			name += " keeps an edited file until forced"
		}
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			skill := saveUnknown(t, e, "")
			cfg, err := e.a.LoadConfig()
			if err != nil {
				t.Fatal(err)
			}
			cfg.Catalog = []config.Entry{entry("fake-skill", e.proj, tiers.Claude)}
			install(t, e, cfg, nil)
			if err := e.a.SaveConfig(cfg); err != nil {
				t.Fatal(err)
			}
			other := skillPath(e, tiers.Claude, e.proj)
			sel := app.Selection{Key: "fake-gone@user"}
			check := func(kept int) {
				t.Helper()
				out, err := e.a.UninstallSelection(sel, edited && kept == 0)
				if err != nil {
					t.Fatal(err)
				}
				after, err := e.a.LoadConfig()
				if err != nil {
					t.Fatal(err)
				}
				var recorded int
				for _, r := range records(t, e) {
					if r.Item != nil && *r.Item == sel.Key {
						recorded++
					}
				}
				if len(out.Kept()) != kept || exists(skill) != (kept > 0) || len(after.Unknown) != kept || recorded != kept {
					t.Errorf("kept = %d, file = %v, unknown = %d, records = %d, want %d",
						len(out.Kept()), exists(skill), len(after.Unknown), recorded, kept)
				}
				if !exists(other) || !slices.Contains(loadedKeys(t, e), catalog.EntryKey("fake-skill", e.proj)) {
					t.Error("the other item is gone")
				}
			}
			if edited {
				put(t, skill, "edited\n")
				check(1)
			}
			check(0)
		})
	}
}

func TestReinstallKeepsUnknownSettings(t *testing.T) {
	e := newEnv(t)
	file := e.a.Paths().ConfigPath()
	put(t, file, `{"catalog":[{"item":"fake-skill","runtimes":["claude"],"note":"keep","settings":{"later":"kept"}}]}`)
	cfg, err := e.a.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	plan, err := e.a.PlanInstall(&cfg, "fake-skill", app.InstallOptions{Runtimes: []string{"claude"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.a.Apply(cfg, plan); err != nil {
		t.Fatal(err)
	}
	saved := read(t, file)
	for _, want := range []string{`"note": "keep"`, `"later": "kept"`} {
		if !strings.Contains(saved, want) {
			t.Errorf("saved lacks %s:\n%s", want, saved)
		}
	}
}

func TestUninstallWholeEntry(t *testing.T) {
	e := newEnv(t)
	install(t, e, cfgWith(entry("fake-skill", "", tiers.Claude)), nil)
	skill := skillPath(e, tiers.Claude, "")
	out, err := e.a.UninstallSelection(app.Selection{Key: "fake-skill@user"}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Results) != 1 || len(out.Kept()) != 0 {
		t.Errorf("results = %+v", out.Results)
	}
	if exists(skill) {
		t.Error("skill remains")
	}
	if slices.Contains(loadedKeys(t, e), "fake-skill@user") {
		t.Error("entry still saved")
	}
}

func TestUninstallKeepsModified(t *testing.T) {
	e := newEnv(t)
	install(t, e, cfgWith(entry("fake-skill", "", tiers.Claude)), nil)
	skill := skillPath(e, tiers.Claude, "")
	put(t, skill, "edited\n")
	out, err := e.a.UninstallSelection(app.Selection{Key: "fake-skill@user"}, false)
	if err != nil {
		t.Fatal(err)
	}
	kept := out.Kept()
	if len(kept) != 1 || kept[0].Outcome != ops.UndoKeptModified {
		t.Fatalf("kept = %+v", kept)
	}
	if read(t, skill) != "edited\n" {
		t.Error("edited file changed")
	}
	if !slices.Contains(loadedKeys(t, e), "fake-skill@user") {
		t.Error("entry forgotten")
	}
	if _, err := e.a.UninstallSelection(app.Selection{Key: "fake-skill@user"}, true); err != nil {
		t.Fatal(err)
	}
	if exists(skill) {
		t.Error("forced uninstall kept the file")
	}
	if slices.Contains(loadedKeys(t, e), "fake-skill@user") {
		t.Error("forced uninstall kept the entry")
	}
}

func TestPartialUninstallRestoresShared(t *testing.T) {
	e := newEnv(t)
	key := catalog.EntryKey("fake-shared", e.proj)
	install(t, e, cfgWith(entry("fake-shared", e.proj, tiers.OpenCode, tiers.Codex)), nil)
	agents := filepath.Join(e.proj, "AGENTS.md")
	if !strings.Contains(read(t, agents), "fake shared block") {
		t.Fatal("block not installed")
	}
	out, err := e.a.UninstallSelection(app.Selection{Key: key, Runtimes: []tiers.Runtime{tiers.OpenCode}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.RestoreErrors) != 0 {
		t.Errorf("restore errors = %v", out.RestoreErrors)
	}
	if !strings.Contains(read(t, agents), "fake shared block") {
		t.Error("block not put back for codex")
	}
	cfg, err := e.a.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Catalog) != 1 || !slices.Equal(cfg.Catalog[0].Runtimes, []tiers.Runtime{tiers.Codex}) {
		t.Errorf("catalog = %+v", cfg.Catalog)
	}
}

func TestRestoreSharedDirectoryTarget(t *testing.T) {
	e := newEnv(t)
	key := catalog.EntryKey("fake-shared", e.proj)
	install(t, e, cfgWith(entry("fake-shared", e.proj, tiers.OpenCode, tiers.Codex)), nil)
	agents := filepath.Join(e.proj, "AGENTS.md")
	if _, err := e.a.Engine.Uninstall(func(r *manifest.Record) bool {
		return r.Item != nil && *r.Item == key && r.Runtime == tiers.OpenCode
	}, false); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(agents); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(agents, 0o755); err != nil {
		t.Fatal(err)
	}
	errs, err := e.a.RestoreShared(cfgWith(entry("fake-shared", e.proj, tiers.Codex)), []ops.UndoResult{{Record: &manifest.Record{Path: agents}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(errs) != 1 {
		t.Errorf("errors = %v", errs)
	}
}

func TestComposer(t *testing.T) {
	e := newEnv(t)
	cfg := cfgWith(entry("fake-skill", "", tiers.Claude), entry("fake-composer", "", tiers.Claude))
	install(t, e, cfg, []string{"fake-composer@user"})
	skill := skillPath(e, tiers.Claude, "")
	if !strings.Contains(read(t, skill), "composed line") {
		t.Fatalf("skill = %q", read(t, skill))
	}
	if _, err := e.a.UninstallSelection(app.Selection{Key: "fake-composer@user"}, false); err != nil {
		t.Fatal(err)
	}
	got := read(t, skill)
	if strings.Contains(got, "composed line") || !strings.Contains(got, "fake body") {
		t.Errorf("skill after uninstall = %q", got)
	}
}

func TestShimLifecycle(t *testing.T) {
	skipOnWindows(t)
	e := newEnv(t)
	shim := hookcmd.ShimPath(e.a.Paths())
	cfg := cfgWith(entry("fake-hook", "", tiers.Claude), entry("fake-skill", "", tiers.Claude))
	plan, err := e.a.BuildPlan(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	shimAt, hookAt := -1, -1
	for i, o := range plan.Ops {
		switch {
		case o.Op.Path == shim && o.Op.Kind == manifest.KindFile:
			shimAt = i
		case o.Op.Kind == manifest.KindJSONHook:
			hookAt = i
		}
	}
	if shimAt < 0 || hookAt < 0 || shimAt > hookAt {
		t.Fatalf("shim at %d, hook at %d: %+v", shimAt, hookAt, plan.Ops)
	}
	if _, err := e.a.Apply(cfg, plan); err != nil {
		t.Fatal(err)
	}
	if !exists(shim) {
		t.Fatal("shim not written")
	}

	// Another entry goes while the hook stays: the shim stays.
	if _, err := e.a.UninstallSelection(app.Selection{Key: "fake-skill@user"}, false); err != nil {
		t.Fatal(err)
	}
	if !exists(shim) {
		t.Fatal("shim removed while the hook stays")
	}

	if _, err := e.a.UninstallSelection(app.Selection{Key: "fake-hook@user"}, false); err != nil {
		t.Fatal(err)
	}
	if exists(shim) {
		t.Error("shim remains")
	}
	for _, r := range records(t, e) {
		if r.Path == shim {
			t.Errorf("shim record remains: %+v", r)
		}
		if r.Kind == manifest.KindJSONHook {
			t.Errorf("hook record remains: %+v", r)
		}
	}
}

func removalsAt(plan app.Plan, path string) int {
	n := 0
	for _, o := range removals(plan) {
		if o.Op.Path == path || (o.Record != nil && o.Record.Path == path) {
			n++
		}
	}
	return n
}

func TestShimReconcileOnFullAndPartialPlans(t *testing.T) {
	skipOnWindows(t)
	hookCfg := cfgWith(entry("fake-hook", "", tiers.Claude), entry("fake-skill", "", tiers.Claude))

	t.Run("a second full plan keeps the shim unchanged", func(t *testing.T) {
		e := newEnv(t)
		shim := hookcmd.ShimPath(e.a.Paths())
		install(t, e, hookCfg, nil)
		plan, err := e.a.BuildPlan(hookCfg, nil)
		if err != nil {
			t.Fatal(err)
		}
		seen := 0
		for _, o := range plan.Ops {
			if o.Op.Kind == manifest.KindFile && o.Op.Path == shim {
				seen++
				if o.Action != ops.ActionUnchanged {
					t.Errorf("shim action = %s", o.Action)
				}
			}
		}
		if seen != 1 {
			t.Errorf("shim ops = %d: %+v", seen, plan.Ops)
		}
		if n := removalsAt(plan, shim); n != 0 {
			t.Errorf("shim removals = %d", n)
		}
	})

	// A dropped entry of a registered item is left to uninstall, so the hook entry is made
	// retired (an item this version does not have) to be removed by a full plan.
	t.Run("a retired hook removes the shim once", func(t *testing.T) {
		e := newEnv(t)
		shim := hookcmd.ShimPath(e.a.Paths())
		install(t, e, hookCfg, nil)
		retire(t, e, "fake-hook", "fake-gone", "")
		cfg := cfgWith(entry("fake-skill", "", tiers.Claude))
		plan, err := e.a.BuildPlan(cfg, nil)
		if err != nil {
			t.Fatal(err)
		}
		if n := removalsAt(plan, shim); n != 1 {
			t.Fatalf("shim removals = %d: %+v", n, plan.Ops)
		}
		hooks := 0
		for _, o := range removals(plan) {
			if o.Record != nil && o.Record.Kind == manifest.KindJSONHook {
				hooks++
			}
		}
		if hooks != 1 {
			t.Errorf("hook removals = %d", hooks)
		}
		if _, err := e.a.Apply(cfg, plan); err != nil {
			t.Fatal(err)
		}
		if exists(shim) {
			t.Error("shim remains")
		}
	})

	t.Run("a partial plan leaves the hook and shim alone", func(t *testing.T) {
		e := newEnv(t)
		shim := hookcmd.ShimPath(e.a.Paths())
		install(t, e, hookCfg, nil)
		plan, err := e.a.BuildPlan(hookCfg, []string{"fake-skill@user"})
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range removals(plan) {
			t.Errorf("unexpected removal: %+v", o)
		}
		if n := removalsAt(plan, shim); n != 0 {
			t.Errorf("shim removals = %d", n)
		}
	})
}

func TestLadderRecordFilter(t *testing.T) {
	e := newEnv(t)
	file := e.a.Paths().StatePaths().Manifest
	m, err := manifest.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	rec := func(rt tiers.Runtime, component, path string) *manifest.Record {
		return &manifest.Record{Kind: manifest.KindFile, Runtime: rt, Component: component, Path: path, Label: path, Item: str(manifest.LadderItem)}
	}
	skill := filepath.Join(e.home, "ladder", "skill")
	codex := filepath.Join(e.home, "ladder", "codex")
	agents := filepath.Join(e.home, "ladder", "agents")
	m.Records = append(m.Records,
		rec(tiers.Claude, "skill", skill),
		rec(tiers.Codex, "skill", codex),
		rec(tiers.Claude, "agents", agents),
	)
	if err := manifest.Save(file, m); err != nil {
		t.Fatal(err)
	}
	cfg := cfgWith(config.Entry{Item: config.LadderItem, Runtimes: []tiers.Runtime{tiers.Claude}})
	cfg.Components = []string{"skill"}
	plan, err := e.a.BuildPlan(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if removalsAt(plan, skill) != 1 {
		t.Errorf("claude skill record not removed: %+v", plan.Ops)
	}
	if removalsAt(plan, codex) != 0 {
		t.Errorf("codex record removed though not a ladder runtime: %+v", plan.Ops)
	}
	if removalsAt(plan, agents) != 0 {
		t.Errorf("agents record removed though not a component: %+v", plan.Ops)
	}
}

// retiredFile is a file that the retired review-models component edited: as it was before, and what
// the user may have changed the installed values to.
type retiredFile struct {
	path, before string
	ops          []manifest.Op
}

// retiredFiles is what older versions wrote for rt; with previous false the files had no value.
func retiredFiles(e *env, rt tiers.Runtime, previous bool) []retiredFile {
	op := func(kind manifest.Kind, path string) manifest.Op {
		return manifest.Op{Kind: kind, Runtime: rt, Component: "review-models", Path: path, Label: "review-risk", Item: manifest.LadderItem}
	}
	front := func(path string, keys ...string) retiredFile {
		f := retiredFile{path: path, before: "---\nname: review-risk\n---\nbody\n"}
		for _, k := range keys {
			o := op(manifest.KindFrontmatter, path)
			o.Key, o.FrontmatterValue = k, "installed"
			f.ops = append(f.ops, o)
			if previous {
				f.before = strings.Replace(f.before, "---\nbody", k+": old\n---\nbody", 1)
			}
		}
		return f
	}
	set := func(path string, parent []string, keys ...string) retiredFile {
		f := retiredFile{path: path}
		var members []string
		for _, k := range keys {
			o := op(manifest.KindJSONSet, path)
			o.Pointer, o.Value, o.RequireParent = append(slices.Clone(parent), k), jsonc.NewString("installed"), true
			f.ops = append(f.ops, o)
			if previous {
				members = append(members, `"`+k+`": "old"`)
			}
		}
		inner := strings.Join(append(members, `"sibling": "keep"`), ", ")
		for i := len(parent) - 1; i >= 0; i-- {
			inner = `"` + parent[i] + `": {` + inner + `}`
		}
		// Indented as agi writes it, so that an undo can give back the same bytes.
		var text bytes.Buffer
		if err := json.Indent(&text, []byte("{"+inner+"}\n"), "", "  "); err != nil {
			panic(err)
		}
		f.before = text.String()
		return f
	}
	p := e.a.Paths()
	switch rt {
	case tiers.Claude:
		return []retiredFile{front(filepath.Join(e.home, ".claude", "agents", "review-risk.md"), "model")}
	case tiers.OpenCode:
		return []retiredFile{set(catalog.OpencodeConfigPath(p.OpencodeDir()), []string{"agent", "review-risk"}, "model")}
	}
	return []retiredFile{
		front(filepath.Join(p.PiDir(), "agents", "review-risk.md"), "model", "thinking"),
		set(filepath.Join(filepath.Dir(p.PiDir()), "gentle-ai", "models.json"), []string{"review-risk"}, "model", "thinking"),
		set(filepath.Join(p.PiDir(), "subagents.json"), []string{"model_profiles", "review-risk"}, "model", "effort"),
	}
}

// installRetired writes the files and applies their ops, so that the records have the real shape.
func installRetired(t *testing.T, e *env, files []retiredFile) {
	t.Helper()
	var planned []ops.Planned
	for _, f := range files {
		put(t, f.path, f.before)
		for _, o := range f.ops {
			p, err := e.a.Engine.PlanOp(o, nil)
			if err != nil {
				t.Fatal(err)
			}
			planned = append(planned, p)
		}
	}
	res, err := e.a.Engine.ApplyPlan(planned)
	if err != nil || len(res.Errors) != 0 {
		t.Fatalf("apply: %v %v", err, res.Errors)
	}
	for _, f := range files {
		if read(t, f.path) == f.before {
			t.Fatalf("%s was not changed", f.path)
		}
	}
}

func retiredRecords(t *testing.T, e *env) int {
	t.Helper()
	n := 0
	for _, r := range records(t, e) {
		if r.Component == "review-models" {
			n++
		}
	}
	return n
}

func TestRetiredLadderRecords(t *testing.T) {
	for _, rt := range []tiers.Runtime{tiers.Claude, tiers.OpenCode, tiers.Pi} {
		for _, state := range []string{"restored", "no previous value", "edited", "missing"} {
			t.Run(string(rt)+" "+state, func(t *testing.T) {
				e := newEnv(t)
				files := retiredFiles(e, rt, state != "no previous value")
				installRetired(t, e, files)
				want := map[string]string{}
				for _, f := range files {
					want[f.path] = f.before
					switch state {
					case "edited":
						want[f.path] = strings.ReplaceAll(read(t, f.path), "installed", "mine")
						put(t, f.path, want[f.path])
					case "missing":
						if err := os.Remove(f.path); err != nil {
							t.Fatal(err)
						}
					}
				}
				install(t, e, cfgWith(entry(config.LadderItem, "", rt)), nil)
				for path, text := range want {
					if state == "missing" {
						if exists(path) {
							t.Errorf("%s was made again", path)
						}
					} else if got := read(t, path); got != text {
						t.Errorf("%s = %q, want %q", path, got, text)
					}
				}
				if n := retiredRecords(t, e); n != 0 {
					t.Errorf("%d records left", n)
				}
			})
		}
	}

	claudeLadder := entry(config.LadderItem, "", tiers.Claude)
	for _, c := range []struct {
		name   string
		cfg    config.Config
		only   []string
		undone bool
	}{
		{"runtime off the ladder", cfgWith(claudeLadder), nil, true},
		{"no ladder entry", cfgWith(), nil, true},
		{"partial plan of another item", cfgWith(claudeLadder, entry("fake-skill", "", tiers.Claude)), []string{"fake-skill@user"}, false},
		{"partial plan of the ladder", cfgWith(claudeLadder), []string{manifest.LadderItem}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			files := retiredFiles(e, tiers.OpenCode, true)
			installRetired(t, e, files)
			installed, count := read(t, files[0].path), retiredRecords(t, e)
			install(t, e, c.cfg, c.only)
			want, left := installed, count
			if c.undone {
				want, left = files[0].before, 0
			}
			if got := read(t, files[0].path); got != want {
				t.Errorf("file = %q, want %q", got, want)
			}
			if n := retiredRecords(t, e); n != left {
				t.Errorf("%d records, want %d", n, left)
			}
		})
	}
}

func TestDetect(t *testing.T) {
	e := newEnv(t)
	e.found["codex"] = true
	if err := os.MkdirAll(e.a.Paths().RuntimeDir(tiers.OpenCode), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, d := range e.a.Detect() {
		switch d.Runtime {
		case tiers.Codex:
			if !d.Bin || d.Dir {
				t.Errorf("codex = %+v", d)
			}
		case tiers.OpenCode:
			if d.Bin || !d.Dir {
				t.Errorf("opencode = %+v", d)
			}
		}
	}
	got := e.a.DetectedRuntimes()
	if want := []tiers.Runtime{tiers.OpenCode, tiers.Codex}; !slices.Equal(got, want) {
		t.Errorf("detected = %v, want %v", got, want)
	}
}

func TestStatus(t *testing.T) {
	e := newEnv(t)
	install(t, e, cfgWith(entry("fake-skill", "", tiers.Claude)), nil)
	state := func() ops.RecordState {
		st, err := e.a.Status()
		if err != nil {
			t.Fatal(err)
		}
		if len(st) != 1 {
			t.Fatalf("status = %+v", st)
		}
		return st[0].State
	}
	if got := state(); got != ops.StateOK {
		t.Errorf("after apply: %s", got)
	}
	skill := skillPath(e, tiers.Claude, "")
	put(t, skill, "edited\n")
	if got := state(); got != ops.StateDrifted {
		t.Errorf("after edit: %s", got)
	}
	if err := os.Remove(skill); err != nil {
		t.Fatal(err)
	}
	if got := state(); got != ops.StateMissing {
		t.Errorf("after delete: %s", got)
	}
}

const old55Config = `{
  "version": 1,
  "components": ["agents", "skill", "read-guard"],
  "tiers": {
    "claude": {
      "fast": {"model": "claude-haiku-5-5", "effort": "low"},
      "balanced": {"model": "claude-sonnet-5-5", "effort": "medium"},
      "deep": {"model": "claude-opus-5-5", "effort": "high"}
    },
    "opencode": {
      "fast": {"model": "anthropic/claude-haiku-5-5", "effort": "low"},
      "balanced": {"model": "anthropic/claude-sonnet-5-5", "effort": "medium"},
      "deep": {"model": "anthropic/claude-opus-5-5", "effort": "high"}
    }
  },
  "catalog": []
}
`

func TestSaveConfigWritesMarker(t *testing.T) {
	e := newEnv(t)
	if err := e.a.SaveConfig(config.Default()); err != nil {
		t.Fatal(err)
	}
	cfgText := read(t, e.a.Paths().ConfigPath())
	if !strings.Contains(cfgText, "claude-sonnet-5-6") {
		t.Errorf("config lacks 5-6: %s", cfgText)
	}
	if strings.Contains(cfgText, "migrations") || strings.Contains(cfgText, "claude56Defaults") {
		t.Errorf("config leaks the marker: %s", cfgText)
	}
	if m := read(t, e.a.Paths().MigrationsPath()); !strings.Contains(m, `"claude56Defaults": true`) {
		t.Errorf("marker = %s", m)
	}
}

func TestLoadConfigMigratesInMemoryOnly(t *testing.T) {
	e := newEnv(t)
	put(t, e.a.Paths().ConfigPath(), old55Config)
	cfg, err := e.a.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Tiers[tiers.Claude][tiers.Balanced].Model; got != "claude-sonnet-5-6" {
		t.Errorf("claude balanced = %q", got)
	}
	if got := cfg.Tiers[tiers.Claude][tiers.Deep].Model; got != "claude-opus-5-6" {
		t.Errorf("claude deep = %q", got)
	}
	if got := cfg.Tiers[tiers.OpenCode][tiers.Deep].Model; got != "anthropic/claude-opus-5-6" {
		t.Errorf("opencode deep = %q", got)
	}
	if read(t, e.a.Paths().ConfigPath()) != old55Config {
		t.Error("LoadConfig rewrote config.json")
	}
	if exists(e.a.Paths().MigrationsPath()) {
		t.Error("LoadConfig wrote the marker")
	}
}

func TestSaveConfigKeepsExplicit55(t *testing.T) {
	e := newEnv(t)
	put(t, e.a.Paths().ConfigPath(), old55Config)
	cfg, err := e.a.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Tiers[tiers.Claude][tiers.Balanced] = tiers.TierModel{Model: "claude-sonnet-5-5", Effort: tiers.EffortMedium}
	if err := e.a.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(t, e.a.Paths().ConfigPath()), "claude-sonnet-5-5") {
		t.Error("explicit 5-5 not saved")
	}
	if !exists(e.a.Paths().MigrationsPath()) {
		t.Error("marker missing after save")
	}
	again, err := e.a.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if got := again.Tiers[tiers.Claude][tiers.Balanced].Model; got != "claude-sonnet-5-5" {
		t.Errorf("reload = %q", got)
	}
}

func TestLoadConfigMarkerPresentKeeps55(t *testing.T) {
	e := newEnv(t)
	put(t, e.a.Paths().ConfigPath(), old55Config)
	put(t, e.a.Paths().MigrationsPath(), `{"claude56Defaults": true}`)
	cfg, err := e.a.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Tiers[tiers.Claude][tiers.Balanced].Model; got != "claude-sonnet-5-5" {
		t.Errorf("claude balanced = %q", got)
	}
}

func TestMarkerKeepsOtherKeysAndIgnoresMalformed(t *testing.T) {
	e := newEnv(t)
	put(t, e.a.Paths().MigrationsPath(), `{"other": 1}`)
	if err := e.a.SaveConfig(config.Default()); err != nil {
		t.Fatal(err)
	}
	m := read(t, e.a.Paths().MigrationsPath())
	if !strings.Contains(m, `"other": 1`) || !strings.Contains(m, `"claude56Defaults": true`) {
		t.Errorf("marker = %s", m)
	}

	for _, bad := range []string{`not json`, `{"claude56Defaults": "true"}`, `[true]`} {
		e := newEnv(t)
		put(t, e.a.Paths().ConfigPath(), old55Config)
		put(t, e.a.Paths().MigrationsPath(), bad)
		cfg, err := e.a.LoadConfig()
		if err != nil {
			t.Fatal(err)
		}
		if got := cfg.Tiers[tiers.Claude][tiers.Balanced].Model; got != "claude-sonnet-5-6" {
			t.Errorf("marker %q treated as present: %q", bad, got)
		}
		if err := e.a.SaveConfig(cfg); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(read(t, e.a.Paths().MigrationsPath()), `"claude56Defaults": true`) {
			t.Errorf("marker %q not repaired", bad)
		}
	}
}

func setKind(t *testing.T, e *env, path string, kind manifest.Kind) {
	t.Helper()
	file := e.a.Paths().StatePaths().Manifest
	m, err := manifest.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range m.Records {
		if r.Path == path {
			r.Kind = kind
		}
	}
	if err := manifest.Save(file, m); err != nil {
		t.Fatal(err)
	}
}

func TestStatusUnsupportedKind(t *testing.T) {
	e := newEnv(t)
	install(t, e, cfgWith(entry("fake-skill", "", tiers.Claude, tiers.Codex)), nil)
	future := skillPath(e, tiers.Claude, "")
	setKind(t, e, future, "future-kind")
	st, err := e.a.Status()
	if err != nil {
		t.Fatal(err)
	}
	if len(st) != 2 {
		t.Fatalf("status = %+v", st)
	}
	for _, s := range st {
		want := ops.StateOK
		if s.Record.Path == future {
			want = ops.StateUnknown
		}
		if s.State != want {
			t.Errorf("%s: state = %s, want %s", s.Record.Path, s.State, want)
		}
	}
	checks, err := e.a.Doctor()
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(checks, func(c app.Check) bool { return c.Name == "managed files" })
	if i < 0 || !checks[i].OK || !strings.HasSuffix(checks[i].Detail, "; 1 not checked, installed by a newer version") {
		t.Errorf("checks = %+v", checks)
	}
}

func TestListUnknownItems(t *testing.T) {
	rec := func(item string, rt tiers.Runtime) *manifest.Record {
		return &manifest.Record{Item: str(item), Runtime: rt}
	}
	saved := func(item, project string, rts ...tiers.Runtime) config.Config {
		return config.Config{Unknown: []config.UnknownEntry{{Entry: entry(item, project, rts...)}}}
	}
	one := func(files int) []app.UnknownItem {
		return []app.UnknownItem{{Key: "fake-gone@user", Item: "fake-gone", Runtimes: []tiers.Runtime{tiers.Claude}, Files: files}}
	}
	for _, c := range []struct {
		name    string
		cfg     config.Config
		records []*manifest.Record
		want    []app.UnknownItem
	}{
		{name: "none"},
		{name: "known and itemless records", records: []*manifest.Record{rec("fake-skill@user", tiers.Claude), rec("fake-hook-shim", tiers.Claude), {}}},
		{name: "saved and recorded", cfg: saved("fake-gone", "", tiers.Claude), records: []*manifest.Record{rec("fake-gone@user", tiers.Claude)}, want: one(1)},
		{name: "saved only", cfg: saved("fake-gone", "", tiers.Claude), want: one(0)},
		{name: "recorded only", records: []*manifest.Record{rec("fake-gone@user", tiers.Claude), rec("fake-gone@user", tiers.Claude)}, want: one(2)},
		{
			name:    "by item then project",
			records: []*manifest.Record{rec("fake-z@user", tiers.Codex), rec("fake-gone@/p", tiers.Claude), rec("fake-gone@user", tiers.Claude)},
			want: append(one(1),
				app.UnknownItem{Key: "fake-gone@/p", Item: "fake-gone", Project: "/p", Runtimes: []tiers.Runtime{tiers.Claude}, Files: 1},
				app.UnknownItem{Key: "fake-z@user", Item: "fake-z", Runtimes: []tiers.Runtime{tiers.Codex}, Files: 1}),
		},
	} {
		if got := app.UnknownItemsIn(c.cfg, c.records); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}

	e := newEnv(t)
	saveUnknown(t, e, "")
	got, err := e.a.UnknownItems()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, one(1)) {
		t.Errorf("loaded: %+v", got)
	}
}

func TestKeptFiles(t *testing.T) {
	kept := func(t *testing.T, e *env, key string) (app.Selection, bool) {
		t.Helper()
		cfg, err := e.a.LoadConfig()
		if err != nil {
			t.Fatal(err)
		}
		return e.a.KeptFiles(cfg, records(t, e), key)
	}
	uninstall := func(t *testing.T, e *env, key string) {
		t.Helper()
		if _, err := e.a.UninstallSelection(app.Selection{Key: key}, false); err != nil {
			t.Fatal(err)
		}
	}
	remove := func(t *testing.T, path string) {
		t.Helper()
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
	for _, key := range []string{"fake-skill@user", "fake-gone@user"} {
		t.Run(key, func(t *testing.T) {
			e := newEnv(t)
			if key == "fake-gone@user" {
				saveUnknown(t, e, "", tiers.Claude, tiers.Codex)
			} else {
				install(t, e, cfgWith(entry("fake-skill", "", tiers.Claude, tiers.Codex)), nil)
			}
			claude, codex := skillPath(e, tiers.Claude, ""), skillPath(e, tiers.Codex, "")
			check := func(stage string, want bool) {
				t.Helper()
				sel, ok := kept(t, e, key)
				wantSel := app.Selection{}
				if want {
					wantSel.Key = key
				}
				if ok != want || !reflect.DeepEqual(sel, wantSel) {
					t.Errorf("%s: %+v, %v; want %v", stage, sel, ok, want)
				}
			}
			check("installed", false)
			put(t, claude, "edited\n")
			check("one still unchanged", false)
			put(t, codex, "edited\n")
			uninstall(t, e, key)
			check("uninstalled", true)
			remove(t, claude)
			check("one deleted", true)
			remove(t, codex)
			check("all deleted", false)
		})
	}
	t.Run("leftover of a runtime no longer saved", func(t *testing.T) {
		e := newEnv(t)
		install(t, e, cfgWith(entry("fake-skill", "", tiers.Claude, tiers.Codex)), nil)
		put(t, skillPath(e, tiers.Codex, ""), "edited\n")
		if err := e.a.SaveConfig(cfgWith(entry("fake-skill", "", tiers.Claude))); err != nil {
			t.Fatal(err)
		}
		sel, ok := kept(t, e, "fake-skill@user")
		want := app.Selection{Key: "fake-skill@user", Runtimes: []tiers.Runtime{tiers.Codex}}
		if !ok || !reflect.DeepEqual(sel, want) {
			t.Errorf("sel = %+v, %v", sel, ok)
		}
	})
}

func TestUninstallSelectionStopsAtAnIOError(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a folder this user cannot write to")
	}
	e := newEnv(t)
	install(t, e, cfgWith(entry("fake-skill", "", tiers.Claude, tiers.Codex)), nil)
	first := records(t, e)[0].Path
	dir := filepath.Dir(first)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	out, err := e.a.UninstallSelection(app.Selection{Key: "fake-skill@user"}, false)
	if err == nil || len(out.Results) != 1 || out.Results[0].Record.Path == first {
		t.Fatalf("results = %+v, err = %v", out.Results, err)
	}
	if !slices.Contains(loadedKeys(t, e), "fake-skill@user") {
		t.Error("entry forgotten")
	}
}

// The runtimes that stay get their shared block back even when the uninstall fails after
// removing it: the rerun no longer has its record.
func TestUninstallStoppedPartwayRestoresShared(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a folder this user cannot write to")
	}
	e := newEnv(t)
	cfg := cfgWith(entry("fake-skill", "", tiers.OpenCode), entry("fake-shared", e.proj, tiers.OpenCode, tiers.Codex))
	install(t, e, cfg, nil)
	if err := e.a.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	agents := filepath.Join(e.proj, "AGENTS.md")
	block := read(t, agents)
	dir := filepath.Dir(records(t, e)[0].Path)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	sel := app.Selection{Runtimes: []tiers.Runtime{tiers.OpenCode}}
	check := func(wantErr bool) {
		t.Helper()
		out, err := e.a.UninstallSelection(sel, false)
		if (err != nil) != wantErr || len(out.Results) == 0 {
			t.Fatalf("results = %+v, err = %v", out.Results, err)
		}
		if !exists(agents) || read(t, agents) != block {
			t.Error("the shared block was not put back")
		}
	}
	check(true)
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	check(false)
	for _, r := range records(t, e) {
		if r.Runtime != tiers.Codex {
			t.Errorf("%s record left: %s", r.Runtime, r.Path)
		}
	}
}

// The same when only saving the configuration fails.
func TestUninstallConfigNotSavedRestoresShared(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("needs a folder this user cannot write to")
	}
	e := newEnv(t)
	cfg := cfgWith(entry("fake-shared", e.proj, tiers.OpenCode, tiers.Codex))
	install(t, e, cfg, nil)
	if err := e.a.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	agents := filepath.Join(e.proj, "AGENTS.md")
	block := read(t, agents)
	file := e.a.Paths().ConfigPath()
	for p, mode := range map[string]os.FileMode{file: 0o444, filepath.Dir(file): 0o555} {
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Dir(file), 0o755) })
	out, err := e.a.UninstallSelection(app.Selection{Runtimes: []tiers.Runtime{tiers.OpenCode}}, false)
	if err == nil || len(out.Results) == 0 {
		t.Fatalf("results = %+v, err = %v", out.Results, err)
	}
	if !exists(agents) || read(t, agents) != block {
		t.Error("the shared block was not put back")
	}
}

func TestStatusTextUnknownItems(t *testing.T) {
	tildify := func(p string) string { return strings.Replace(p, "/h", "~", 1) }
	entries := []app.StatusEntry{{Record: &manifest.Record{Runtime: tiers.Claude, Label: "skill", Path: "/h/f"}, State: ops.StateUnknown}}
	unknown := []app.UnknownItem{
		{Key: "fake-gone@user", Item: "fake-gone", Files: 2},
		{Key: "fake-gone@/h/p", Item: "fake-gone", Project: "/h/p"},
	}
	items := "fake-gone (user, not in this version): 2 file(s)\n" +
		"  uninstall: agi uninstall fake-gone\n" +
		"fake-gone (project ~/p, not in this version): 0 file(s)\n" +
		"  uninstall: agi uninstall fake-gone --project \"/h/p\""
	line := "unknown  claude    skill  ~/f"
	for _, c := range []struct {
		entries []app.StatusEntry
		unknown []app.UnknownItem
		want    string
	}{
		{nil, unknown, items},
		{entries, unknown, line + "\n\n" + items},
		{entries, nil, line},
		{nil, nil, "Nothing installed."},
	} {
		if got := app.StatusText(c.entries, c.unknown, tildify); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
}

// seedGuide installs fake-skill for runtimes and renames it to the guide in the saved
// configuration and the manifest.
func seedGuide(t *testing.T, e *env, runtimes ...tiers.Runtime) {
	t.Helper()
	cfg := cfgWith(entry("fake-skill", "", runtimes...))
	install(t, e, cfg, nil)
	if err := e.a.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	conf, state := e.a.Paths().ConfigPath(), e.a.Paths().StatePaths().Manifest
	put(t, conf, strings.ReplaceAll(read(t, conf), `"fake-skill"`, `"guide"`))
	put(t, state, strings.ReplaceAll(read(t, state), `"fake-skill@user"`, `"guide@user"`))
}

// rememberGuide records an earlier removal of the guide from runtimes.
func rememberGuide(t *testing.T, e *env, runtimes ...tiers.Runtime) {
	t.Helper()
	cfg, err := e.a.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	cfg.RemoveGuide(runtimes)
	if err := e.a.SaveConfig(cfg); err != nil {
		t.Fatal(err)
	}
}

// savedGuide reads config.json itself, so it holds whether or not this binary has the guide: the
// remembered removals and the runtimes of the saved guide entry.
func savedGuide(t *testing.T, e *env) (removed, saved []tiers.Runtime) {
	t.Helper()
	var doc struct {
		Removed []tiers.Runtime `json:"guideRemovedFrom"`
		Catalog []struct {
			Item     string
			Runtimes []tiers.Runtime
		}
	}
	if err := json.Unmarshal([]byte(read(t, e.a.Paths().ConfigPath())), &doc); err != nil {
		t.Fatal(err)
	}
	for _, en := range doc.Catalog {
		if en.Item == config.GuideItem {
			saved = en.Runtimes
		}
	}
	return doc.Removed, saved
}

func TestUninstallRemembersGuideRemoval(t *testing.T) {
	claude, codex, pi := tiers.Claude, tiers.Codex, tiers.Pi
	both := []tiers.Runtime{claude, codex}
	byName := app.Selection{Key: "guide@user", Remember: true}
	for _, c := range []struct {
		name        string
		seed        []tiers.Runtime // runtimes the guide is installed for
		dropEntry   bool
		before      []tiers.Runtime // removals already remembered
		sel         app.Selection
		want, saved []tiers.Runtime
		gone, kept  []tiers.Runtime // whose file is removed or stays
	}{
		{name: "one runtime", seed: both, sel: app.Selection{Key: "guide@user", Remember: true, Runtimes: []tiers.Runtime{codex}},
			want: []tiers.Runtime{codex}, saved: []tiers.Runtime{claude}, gone: []tiers.Runtime{codex}, kept: []tiers.Runtime{claude}},
		{name: "every runtime of the entry", seed: both, sel: byName, want: both, gone: both},
		{name: "records without an entry", seed: both, dropEntry: true, sel: byName, want: both, gone: both},
		{name: "nothing installed or saved", sel: byName, want: tiers.Runtimes},
		{name: "without Remember", seed: both, sel: app.Selection{Key: "guide@user"}, gone: both},
		{name: "another item", sel: app.Selection{Key: "fake-skill@user", Remember: true}},
		{name: "full uninstall", seed: both, before: []tiers.Runtime{pi}, sel: app.Selection{}, gone: both},
		{name: "everything", seed: both, before: []tiers.Runtime{pi}, gone: []tiers.Runtime{codex}, kept: []tiers.Runtime{claude},
			sel:   app.Selection{Key: "guide@user", Remember: true, Everything: true, Runtimes: []tiers.Runtime{codex}},
			saved: []tiers.Runtime{claude}},
		{name: "runtimes only", seed: both, before: []tiers.Runtime{pi}, sel: app.Selection{Runtimes: []tiers.Runtime{codex}},
			want: []tiers.Runtime{pi}, saved: []tiers.Runtime{claude}, gone: []tiers.Runtime{codex}, kept: []tiers.Runtime{claude}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			if c.seed != nil {
				seedGuide(t, e, c.seed...)
			}
			if c.dropEntry {
				put(t, e.a.Paths().ConfigPath(), `{"version": 1, "catalog": []}`)
			}
			if c.before != nil {
				rememberGuide(t, e, c.before...)
			}
			if _, err := e.a.UninstallSelection(c.sel, false); err != nil {
				t.Fatal(err)
			}
			removed, saved := savedGuide(t, e)
			if !slices.Equal(removed, c.want) || !slices.Equal(saved, c.saved) {
				t.Errorf("removed = %v, want %v; entry = %v, want %v", removed, c.want, saved, c.saved)
			}
			for _, rt := range c.gone {
				if exists(skillPath(e, rt, "")) {
					t.Errorf("%s file remains", rt)
				}
			}
			for _, rt := range c.kept {
				if !exists(skillPath(e, rt, "")) {
					t.Errorf("%s file removed", rt)
				}
			}
		})
	}
}

func TestUninstallRemembersEditedGuide(t *testing.T) {
	e := newEnv(t)
	seedGuide(t, e, tiers.Claude)
	skill := skillPath(e, tiers.Claude, "")
	put(t, skill, "edited\n")
	sel := app.Selection{Key: "guide@user", Remember: true}
	for _, force := range []bool{false, true} {
		if _, err := e.a.UninstallSelection(sel, force); err != nil {
			t.Fatal(err)
		}
		removed, saved := savedGuide(t, e)
		if !slices.Equal(removed, []tiers.Runtime{tiers.Claude}) || saved != nil {
			t.Errorf("force=%v: removed = %v, entry = %v", force, removed, saved)
		}
		if exists(skill) == force || (len(records(t, e)) == 0) != force {
			t.Errorf("force=%v: file = %v, records = %d", force, exists(skill), len(records(t, e)))
		}
	}
}

func TestGuideRemovalWithUnreadableConfig(t *testing.T) {
	e := newEnv(t)
	seedGuide(t, e, tiers.Claude)
	conf, state := e.a.Paths().ConfigPath(), e.a.Paths().StatePaths().Manifest
	put(t, conf, "{broken")
	before := read(t, state)
	if _, err := e.a.UninstallSelection(app.Selection{Key: "guide@user", Remember: true}, false); err == nil {
		t.Error("UninstallSelection: no error")
	}
	if err := e.a.ForgetGuideRemoval(); err == nil {
		t.Error("ForgetGuideRemoval: no error")
	}
	if read(t, conf) != "{broken" || read(t, state) != before || !exists(skillPath(e, tiers.Claude, "")) {
		t.Error("something changed")
	}
}

func TestForgetGuideRemoval(t *testing.T) {
	e := newEnv(t)
	conf := e.a.Paths().ConfigPath()
	if err := e.a.ForgetGuideRemoval(); err != nil || exists(conf) {
		t.Fatalf("err = %v, config exists = %v", err, exists(conf))
	}
	const none = `{"version":1}`
	put(t, conf, none)
	if err := e.a.ForgetGuideRemoval(); err != nil || read(t, conf) != none {
		t.Fatalf("err = %v, config = %s", err, read(t, conf))
	}
	rememberGuide(t, e, tiers.Pi)
	if err := e.a.ForgetGuideRemoval(); err != nil {
		t.Fatal(err)
	}
	if removed, _ := savedGuide(t, e); removed != nil {
		t.Errorf("removed = %v", removed)
	}
}
