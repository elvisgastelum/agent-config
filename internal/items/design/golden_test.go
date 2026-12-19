package design_test

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/content"
	"github.com/elvisgastelum/agent-config/internal/golden/tsrename"
	_ "github.com/elvisgastelum/agent-config/internal/items/brief"
	_ "github.com/elvisgastelum/agent-config/internal/items/continue"
	"github.com/elvisgastelum/agent-config/internal/items/design"
	"github.com/elvisgastelum/agent-config/internal/items/planning"
	"github.com/elvisgastelum/agent-config/internal/ops"
	"github.com/elvisgastelum/agent-config/internal/paths"
)

// The planning item is not registered by its package: the catalog wiring does that, so the
// tests do, unless the wiring already has.
func TestMain(m *testing.M) {
	if _, ok := catalog.Lookup(planning.Planning); !ok {
		catalog.Register(planning.Item())
	}
	os.Exit(m.Run())
}

const (
	goldenBase = "../../../testdata/golden/base"
	baseBlobs  = goldenBase + "/_blobs"
)

var goldenScenarios = func() []struct {
	name    string
	project bool
} {
	var out []struct {
		name    string
		project bool
	}
	for _, scope := range []string{"user", "project"} {
		for _, rt := range []string{"claude", "codex", "opencode", "pi", "claude-custom"} {
			out = append(out, struct {
				name    string
				project bool
			}{"figma-source-of-truth-" + scope + "-" + rt, scope == "project"})
		}
	}
	return out
}()

type treeFile struct{ mode, sha string }

// readTree parses a golden tree.txt into its file lines, keyed by path.
func readTree(t *testing.T, file string) map[string]treeFile {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]treeFile{}
	for _, line := range strings.Split(string(raw), "\n") {
		f := strings.Split(line, "\t")
		if len(f) == 3 {
			files[tsrename.Text(f[0])] = treeFile{f[1], f[2]}
		}
	}
	return files
}

// isState says whether a tree path is one the run itself writes: the saved config and the
// manifest, which the test does not compare.
func isState(rel string) bool {
	return rel == "HOME/.config/agent-config/config.json" || rel == "HOME/.local/state/agent-config/manifest.json"
}

// isGuard says whether a tree path belongs to the brief and planning guard hooks. The
// TypeScript CLI installs them as node scripts; the Go CLI registers `agi hook <name>` in
// settings.json instead (testdata/differences/brief.yaml, planning.yaml), so those files
// are not compared here.
func isGuard(rel string) bool {
	return strings.HasPrefix(rel, "HOME/.claude/hooks/agent-config/") || rel == "HOME/.claude/settings.json" ||
		strings.HasPrefix(rel, "HOME/.local/share/agent-config/")
}

// checkTree compares every file under home and project with the golden tree: each tree file
// byte for byte and by mode, and no produced file outside it.
func checkTree(t *testing.T, blobs, step, treeFile_ string, home, project string, skipGuard bool) {
	t.Helper()
	want := readTree(t, treeFile_)
	swap := strings.NewReplacer("<HOME>", home, "<PROJECT>", project)
	jswap := strings.NewReplacer("<HOME>", jsonPath(home), "<PROJECT>", jsonPath(project))
	translate := func(sw *strings.Replacer, blob []byte) string { return tsrename.Text(sw.Replace(string(blob))) }
	for rel, f := range want {
		if isState(rel) || skipGuard && isGuard(rel) {
			continue
		}
		path := filepath.Join(home, strings.TrimPrefix(rel, "HOME/"))
		if strings.HasPrefix(rel, "PROJECT/") {
			path = filepath.Join(project, strings.TrimPrefix(rel, "PROJECT/"))
		}
		blob, err := os.ReadFile(filepath.Join(blobs, f.sha))
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("%s: %s: %v", step, rel, err)
			continue
		}
		sw := swap
		if strings.HasSuffix(rel, ".json") {
			sw = jswap
		}
		gotText := normalizeDesign(rel, string(got))
		if runtime.GOOS == "windows" {
			// The Git for Windows paragraph is an intended Windows difference from the TypeScript text.
			gotText = strings.ReplaceAll(gotText, content.PythonFallbackWindows, content.PythonFallback)
		}
		// Since ACG-29 the skill text is Go-only, tool-agnostic with Figma and FigCraft adapters; the
		// departure is listed in testdata/differences/design-rename.yaml, so only its mode is checked here.
		// TestWindowsGoldensJustified (internal/golden) still pins its full bytes on Linux and macOS against
		// the Go-recorded Windows goldens.
		if !strings.HasSuffix(rel, "/skills/"+design.DesignSkill+"/SKILL.md") {
			if wantText := translate(sw, blob); gotText != wantText {
				t.Errorf("%s: %s differs from the golden: %s", step, rel, firstDiff(gotText, wantText))
			}
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS == "windows" {
			continue // Windows reports 0666 for writable files; contents are compared above
		}
		if mode := fmt.Sprintf("%04o", info.Mode().Perm()); mode != f.mode {
			t.Errorf("%s: %s has mode %s, want %s", step, rel, mode, f.mode)
		}
	}
	for _, root := range []struct{ dir, prefix string }{{home, "HOME/"}, {project, "PROJECT/"}} {
		if root.dir == "" {
			continue
		}
		err := filepath.WalkDir(root.dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, err := filepath.Rel(root.dir, p)
			if err != nil {
				return err
			}
			rel = root.prefix + filepath.ToSlash(rel)
			if _, ok := want[rel]; !ok && !isState(rel) && (!skipGuard || !isGuard(rel)) {
				t.Errorf("%s: produced %s, which is not in the golden tree", step, rel)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// normalizeDesign turns the Go text of the design item (its skill and the sections the actions
// render) back into the text the TypeScript goldens hold: it strips what ACG-28 added (the
// migration paragraph and block, MigrationLine, the compat views of Schema) and maps the design_
// table names to their figma_ names. Every other file is returned as it is.
func normalizeDesign(rel, text string) string {
	if !strings.Contains(rel, "/skills/"+design.DesignSkill+"/") && !strings.Contains(text, design.SectionHeading) {
		return text
	}
	const lead = "A store made before the rename"
	if i := strings.Index(text, lead); i >= 0 {
		block := design.MigrationSQL() + "\n```\n\n"
		if j := strings.Index(text[i:], block); j >= 0 {
			text = text[:i] + text[i+j+len(block):]
		}
	}
	text = strings.ReplaceAll(text, design.MigrationLine+"\n", "")
	// ACG-76 renamed the Figma labels; the TypeScript text keeps the old ones.
	text = strings.NewReplacer(
		"(or its `Design:` line, or the older `Figma:` line)", "(or its `Figma:` line)",
		"the line `Design: record", "the line `Figma: record",
		"or origin 'not_in_design' (a store where `"+design.OriginCheck+"` returns 0 takes 'not_in_figma') with decided_by",
		"or origin 'not_in_figma' with decided_by",
	).Replace(text)
	var names []string
	for _, t := range design.Tables() {
		text = strings.ReplaceAll(text, "\nCREATE VIEW IF NOT EXISTS "+t.Legacy+" AS SELECT * FROM "+t.Name+";", "")
		names = append(names, t.Name, t.Legacy)
	}
	text = strings.ReplaceAll(text, "\nCREATE VIEW IF NOT EXISTS "+design.LegacyCoverageView+" AS SELECT * FROM "+design.CoverageView+";", "")
	names = append(names, design.CoverageView, design.LegacyCoverageView)
	return strings.NewReplacer(names...).Replace(text)
}

// jsonPath escapes the backslashes of a Windows path for a JSON string; it is the identity for
// the forward-slash paths of Linux and macOS.
func jsonPath(p string) string { return strings.ReplaceAll(p, `\`, `\\`) }

func firstDiff(got, want string) string {
	i := 0
	for i < len(got) && i < len(want) && got[i] == want[i] {
		i++
	}
	ctx := func(s string) string { return s[max(i-30, 0):min(i+30, len(s))] }
	return fmt.Sprintf("first difference at byte %d (got %d bytes, want %d):\n  golden: %q\n  go:     %q", i, len(got), len(want), ctx(want), ctx(got))
}

func newApp(home string) *app.App {
	p := paths.New(map[string]string{"HOME": home}, paths.Posix(), func() string { return home })
	return app.New(p)
}

func parseConfig(t *testing.T, file, project string) config.Config {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Parse([]byte(strings.ReplaceAll(string(raw), "<PROJECT>", jsonPath(project))), catalog.ConfigOptions())
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func install(t *testing.T, a *app.App, cfg config.Config) {
	t.Helper()
	plan, err := a.BuildPlan(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := a.Apply(cfg, plan)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) != 0 {
		t.Fatalf("apply errors: %v", res.Errors)
	}
}

func TestGolden(t *testing.T) {
	for _, sc := range goldenScenarios {
		t.Run(sc.name, func(t *testing.T) {
			dir := filepath.Join(goldenBase, sc.name)
			home := t.TempDir()
			project := ""
			if sc.project {
				project = t.TempDir()
			}
			cfg := parseConfig(t, filepath.Join(dir, "01-apply", "config.json"), project)
			a := newApp(home)
			install(t, a, cfg)
			checkTree(t, baseBlobs, "apply", filepath.Join(dir, "01-apply", "tree.txt"), home, project, false)

			plan, err := a.BuildPlan(cfg, nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, o := range plan.Ops {
				if o.Action != ops.ActionUnchanged {
					t.Errorf("reapply: %s is %v, want unchanged", o.Op.Path, o.Action)
				}
			}

			if _, err := a.UninstallSelection(app.Selection{Key: catalog.EntryKey(design.DesignItem, project)}, false); err != nil {
				t.Fatal(err)
			}
			checkTree(t, baseBlobs, "uninstall", filepath.Join(dir, "08-uninstall", "tree.txt"), home, project, false)
		})
	}
}

const comboDir = "../../../testdata/golden/seeded/combo-figma-on-off"

func TestComboFigmaOnOff(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows gap: the user-scope brief and continue skill text names the briefs folder as the absolute C:\\... path, not ~/.local/state/agent-config/briefs, because briefDirText (internal/items/brief/brief.go) abbreviates only a path under home+\"/\" (RIG-110)")
	}
	home := t.TempDir()
	a := newApp(home)
	steps := []struct {
		dir       string
		uninstall string
	}{
		{"01-install-continue", ""},
		{"02-install-brief", ""},
		{"03-install-planning", ""},
		{"04-install-figma-defaults", ""},
		{"05-install-figma-all-off", ""},
		{"06-install-figma-frontend-required", ""},
		{"07-reapply-figma-frontend-required", ""},
		{"08-uninstall-figma-source-of-truth", design.DesignItem},
		{"09-uninstall-continue", "continue"},
		{"10-uninstall-brief", "brief"},
		{"11-uninstall-planning", "planning"},
	}
	for _, st := range steps {
		dir := filepath.Join(comboDir, st.dir)
		if st.uninstall == "" {
			install(t, a, parseConfig(t, filepath.Join(dir, "config.json"), ""))
		} else if _, err := a.UninstallSelection(app.Selection{Key: catalog.EntryKey(st.uninstall, "")}, false); err != nil {
			t.Fatal(err)
		}
		checkTree(t, "../../../testdata/golden/seeded/_blobs", st.dir, filepath.Join(dir, "tree.txt"), home, "", true)
	}
}
