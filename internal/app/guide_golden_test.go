package app_test

import (
	"bytes"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	guidetext "github.com/elvisgastelum/agent-config/internal/guide"
	"github.com/elvisgastelum/agent-config/internal/hookcmd"
	"github.com/elvisgastelum/agent-config/internal/startup"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

var update = flag.Bool("update", false, "rewrite testdata")

func TestShippedDefaultItem(t *testing.T) {
	if shippedDefault != "guide" || config.GuideItem != "guide" {
		t.Errorf("shipped default = %q, config.GuideItem = %q, want guide", shippedDefault, config.GuideItem)
	}
}

// report is the text of a golden file.
type report struct{ strings.Builder }

func (r *report) section(name string, lines []string) {
	fmt.Fprintf(r, "%s:\n", name)
	if len(lines) == 0 {
		r.WriteString("  (none)\n")
	}
	for _, l := range lines {
		fmt.Fprintf(r, "  %s\n", l)
	}
}

// install runs an install and reports its plan and notes under title.
func (r *report) install(t *testing.T, e *env, title, item string, o app.InstallOptions) app.ApplyResult {
	t.Helper()
	plan, res := planInstall(t, e, item, o)
	fmt.Fprintf(r, "== %s\n", title)
	var lines []string
	for _, p := range plan.Ops {
		// The hook shim is left out, here and in the files: agi does not write it on Windows.
		if p.Op.Item != hookcmd.ShimItem {
			// No %q: normalize would turn its backslashes into slashes on Windows.
			lines = append(lines, fmt.Sprintf("%s %s [%s] %s", p.Action, p.Op.Runtime, p.Op.Label, p.Op.Path))
		}
	}
	r.section("plan", lines)
	r.section("notes", res.Notes)
	return res
}

// uninstall removes a user-scope item by name and reports the notes.
func (r *report) uninstall(t *testing.T, e *env, item string) []string {
	t.Helper()
	out, err := e.a.UninstallSelection(app.Selection{Key: catalog.EntryKey(item, ""), Remember: true}, false)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(r, "== uninstall %s\n", item)
	r.section("notes", out.Notes)
	return out.Notes
}

// state reports what is saved and which files are under the home and the project.
func (r *report) state(t *testing.T, e *env) {
	t.Helper()
	r.WriteString("== state\n")
	var saved []string
	for _, s := range savedItems(t, e) {
		scope := "user"
		if s.Project != "" {
			scope = s.Project
		}
		saved = append(saved, fmt.Sprintf("%s scope=%s runtimes=%v automatic=%v", s.Item, scope, s.Runtimes, s.Automatic))
	}
	cfg, err := e.a.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.GuideRemoved) > 0 {
		saved = append(saved, fmt.Sprintf("guideRemovedFrom=%v", cfg.GuideRemoved))
	}
	r.section("saved", saved)
	var files []string
	for _, root := range []string{e.home, e.proj} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() && path != hookcmd.ShimPath(e.a.Paths()) {
				files = append(files, filepath.ToSlash(path))
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	// Sorted after normalizing, so the order does not depend on where the temp dirs are.
	for i, f := range files {
		files[i] = normalize(e, f)
	}
	slices.Sort(files)
	r.section("files", files)
}

// normalize replaces the temp dirs, resolved or not, and uses forward slashes.
func normalize(e *env, text string) string {
	text = filepath.ToSlash(text)
	for _, dir := range []struct{ path, token string }{{e.home, "~"}, {e.proj, "<project>"}} {
		// The resolved form goes first: on macOS it contains the unresolved one.
		if real, err := filepath.EvalSymlinks(dir.path); err == nil {
			text = strings.ReplaceAll(text, filepath.ToSlash(real), dir.token)
		}
		text = strings.ReplaceAll(text, filepath.ToSlash(dir.path), dir.token)
	}
	return text
}

// wantGuide checks the guide's saved entry and skill files; no runtimes means no guide.
func wantGuide(t *testing.T, e *env, rts ...tiers.Runtime) {
	t.Helper()
	var entries []savedItem
	for _, s := range savedItems(t, e) {
		if s.Item == config.GuideItem {
			entries = append(entries, s)
		}
	}
	switch {
	case len(rts) == 0:
		if len(entries) != 0 {
			t.Errorf("guide entries = %+v, want none", entries)
		}
	case len(entries) != 1 || entries[0].Project != "" || !entries[0].Automatic || !slices.Equal(entries[0].Runtimes, rts):
		t.Errorf("guide entries = %+v, want one automatic user entry for %v", entries, rts)
	}
	for _, rt := range tiers.Runtimes {
		path := filepath.Join(catalog.LayoutFor(e.a.Paths(), rt, "").Skills, "agi", "SKILL.md")
		got, err := os.ReadFile(path)
		switch {
		case !slices.Contains(rts, rt):
			if !os.IsNotExist(err) {
				t.Errorf("%s guide skill: err = %v, want no file", rt, err)
			}
		case err != nil:
			t.Errorf("%s guide skill: %v", rt, err)
		case !bytes.Equal(got, []byte(guidetext.Text())):
			t.Errorf("%s guide skill differs from the guide's text", rt)
		}
	}
}

// seedProject installs commit for claude in the project as version 0.30.0, with no default
// item, deletes its skill so a later re-apply shows, and switches the default on as 0.31.0.
func seedProject(t *testing.T, e *env) (skill string) {
	t.Helper()
	setDefault(t, "")
	e.a.Engine.Version = "0.30.0"
	plan, _ := planInstall(t, e, "commit", app.InstallOptions{Project: &e.proj, Runtimes: []string{"claude"}})
	for _, p := range plan.Ops {
		if filepath.Base(p.Op.Path) == "SKILL.md" {
			skill = p.Op.Path
		}
	}
	if err := os.Remove(skill); err != nil {
		t.Fatal(err)
	}
	setDefault(t, shippedDefault)
	e.a.Engine.Version = "0.31.0"
	return skill
}

func TestGuideGoldens(t *testing.T) {
	claude, codex := tiers.Claude, tiers.Codex
	bare := app.InstallOptions{}
	for _, c := range []struct {
		name string
		run  func(*testing.T, *env, *report)
		want []tiers.Runtime
	}{
		{name: "bare-install-nothing-saved", want: []tiers.Runtime{claude, codex},
			run: func(t *testing.T, e *env, r *report) {
				r.install(t, e, "install", "", bare)
			}},
		{name: "bare-install-project-only", want: []tiers.Runtime{claude, codex},
			run: func(t *testing.T, e *env, r *report) {
				setDefault(t, "")
				planInstall(t, e, "commit", app.InstallOptions{Project: &e.proj, Runtimes: []string{"claude"}})
				setDefault(t, shippedDefault)
				r.install(t, e, "install", "", bare)
			}},
		{name: "install-commit-claude", want: []tiers.Runtime{claude},
			run: func(t *testing.T, e *env, r *report) {
				r.install(t, e, "install commit --runtime claude", "commit", on("claude"))
			}},
		{name: "install-commit-project",
			run: func(t *testing.T, e *env, r *report) {
				r.install(t, e, "install commit --project", "commit", app.InstallOptions{Project: &e.proj})
			}},
		{name: "install-after-uninstall-guide",
			run: func(t *testing.T, e *env, r *report) {
				planInstall(t, e, "commit", on("claude"))
				wantGuide(t, e, claude)
				r.uninstall(t, e, config.GuideItem)
				r.install(t, e, "install continue --runtime claude", "continue", on("claude"))
				wantGuide(t, e)
				r.install(t, e, "install", "", bare)
			}},
		{name: "uninstall-last-other-item", want: []tiers.Runtime{claude},
			run: func(t *testing.T, e *env, r *report) {
				planInstall(t, e, "commit", on("claude"))
				notes := r.uninstall(t, e, "commit")
				if !strings.Contains(strings.Join(notes, "\n"), "agi uninstall guide") {
					t.Errorf("notes = %v, want the guide's removal command", notes)
				}
			}},
		{name: "startup-reapply-project-only",
			run: func(t *testing.T, e *env, r *report) {
				skill := seedProject(t, e)
				var out bytes.Buffer
				if err := startup.Reapply(e.a, &out); err != nil {
					t.Fatal(err)
				}
				if !exists(skill) {
					t.Error("the re-apply did not run")
				}
				r.WriteString("== startup re-apply\n")
				r.section("output", strings.Split(strings.TrimRight(out.String(), "\n"), "\n"))
			}},
		{name: "self-update-project-only",
			run: func(t *testing.T, e *env, r *report) {
				skill := seedProject(t, e)
				r.install(t, e, "self-update re-apply", "", app.InstallOptions{Refresh: true})
				if !exists(skill) {
					t.Error("the re-apply did not run")
				}
			}},
	} {
		t.Run(c.name, func(t *testing.T) {
			setDefault(t, shippedDefault)
			e := newEnv(t)
			e.found["claude"], e.found["codex"] = true, true
			var r report
			c.run(t, e, &r)
			wantGuide(t, e, c.want...)
			r.state(t, e)
			checkGolden(t, c.name, normalize(e, r.String()))
		})
	}
}

func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", "guide", name+".golden")
	if *update {
		if t.Failed() {
			return
		}
		put(t, path, got)
		return
	}
	if want := read(t, path); got != want {
		t.Errorf("%s differs; to update: go test ./internal/app -run TestGuideGoldens -update\n--- got\n%s--- want\n%s", path, got, want)
	}
}
