package ops

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/jsonc"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/textedit"
)

// orders is every order of 0..n-1.
func orders(n int) [][]int {
	if n == 0 {
		return [][]int{nil}
	}
	var out [][]int
	for _, o := range orders(n - 1) {
		for i := 0; i <= len(o); i++ {
			out = append(out, slices.Insert(slices.Clone(o), i, n-1))
		}
	}
	return out
}

// snapshot is every file with its text and every folder under home, agent-config's state aside.
func snapshot(t *testing.T, home string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(home, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(home, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel == ".local" {
				return fs.SkipDir
			}
			out[rel+"/"] = ""
			return nil
		}
		out[rel] = read(t, p)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func uninstallItem(t *testing.T, e *Engine, item string) {
	t.Helper()
	if _, err := e.Uninstall(func(r *manifest.Record) bool { return *r.Item == item }, false); err != nil {
		t.Fatal(err)
	}
}

// Four items share files, folders and JSON containers in every way the kinds allow. Whatever goes
// first, the last one leaves exactly what the user has.
func TestUninstallEveryOrder(t *testing.T) {
	names := []string{"a", "b", "c", "d"}
	items := func(t *testing.T, home string) [][]manifest.Op {
		at := func(p ...string) string { return filepath.Join(append([]string{home, ".tool"}, p...)...) }
		settings, conf := at("settings.json"), at("deep", "conf.json")
		otherEvent := hookOp(settings, "Bash", "hook-d")
		otherEvent.Event = "PostToolUse"
		out := [][]manifest.Op{
			{fileOp(at("skills", "a", "SKILL.md"), "a\n"), hookOp(settings, "Bash", "hook-a"), setOp(t, conf, []string{"x", "y", "a"}, `1`)},
			{fileOp(at("skills", "b", "SKILL.md"), "b\n"), hookOp(settings, "Bash", "hook-b"), setOp(t, conf, []string{"x", "y", "b"}, `1`)},
			{fileOp(at("skills", "c.md"), "c\n"), hookOp(settings, "Edit", "hook-c"), setOp(t, conf, []string{"x", "c"}, `1`)},
			{setOp(t, settings, []string{"line"}, `"d"`), otherEvent, setOp(t, conf, []string{"d"}, `1`)},
		}
		for i, name := range names {
			block := blockOp(at("RULES.md"), "rule "+name)
			block.Markers = manifest.Markers{{"<!-- BEGIN agent-config:" + name + " -->", "<!-- END agent-config:" + name + " -->"}}
			out[i] = append(out[i], block)
			for j := range out[i] {
				out[i][j].Item = name
			}
		}
		return out
	}
	files := func(texts ...string) func(*testing.T, string) {
		return func(t *testing.T, home string) {
			for i := 0; i < len(texts); i += 2 {
				put(t, filepath.Join(home, filepath.FromSlash(texts[i])), texts[i+1])
			}
		}
	}
	cases := map[string]struct {
		before, after func(*testing.T, string)
		// want is what the user should have at the end when after changed files; nil is what
		// there was before.
		want map[string]string
	}{
		"nothing of the user's": {},
		"files from before": {before: files(
			".tool/RULES.md", "Mine.\n", ".tool/settings.json", "{\n  \"mine\": true\n}\n", ".tool/skills/mine/SKILL.md", "mine\n")},
		"no newline at the end":   {before: files(".tool/RULES.md", "Mine.")},
		"empty files from before": {before: files(".tool/RULES.md", "", ".tool/deep/conf.json", "{\n}\n", ".tool/settings.json", "{\n}\n")},
		"empty folder from before": {before: func(t *testing.T, home string) {
			if err := os.MkdirAll(filepath.Join(home, ".tool", "skills"), 0o755); err != nil {
				t.Fatal(err)
			}
		}},
		"files added after": {
			after: func(t *testing.T, home string) {
				files(".tool/skills/mine/SKILL.md", "mine\n", ".tool/deep/mine", "")(t, home)
				rules := filepath.Join(home, ".tool", "RULES.md")
				put(t, rules, read(t, rules)+"\nMine.\n")
				if err := os.Mkdir(filepath.Join(home, ".tool", "empty"), 0o755); err != nil {
					t.Fatal(err)
				}
			},
			want: map[string]string{"./": "", ".tool/": "", ".tool/skills/": "", ".tool/skills/mine/": "", ".tool/skills/mine/SKILL.md": "mine\n",
				".tool/deep/": "", ".tool/deep/mine": "", ".tool/empty/": "", ".tool/RULES.md": "Mine.\n"},
		},
		"blank lines added after": {
			after: func(t *testing.T, home string) {
				for _, p := range []string{"RULES.md", "settings.json"} {
					p = filepath.Join(home, ".tool", p)
					put(t, p, read(t, p)+"\n\n")
				}
			},
			want: map[string]string{"./": "", ".tool/": "", ".tool/RULES.md": "\n\n", ".tool/settings.json": "{\n}\n\n\n"},
		},
		"a comment added after": {
			after: func(t *testing.T, home string) {
				p := filepath.Join(home, ".tool", "settings.json")
				put(t, p, read(t, p)+"// mine\n")
			},
			want: map[string]string{"./": "", ".tool/": "", ".tool/settings.json": "{\n}\n// mine\n"},
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			for _, installed := range [][]int{{0, 1, 2, 3}, {3, 2, 1, 0}} {
				for _, order := range orders(len(names)) {
					e, home := newEngine(t)
					if c.before != nil {
						c.before(t, home)
					}
					want := snapshot(t, home)
					ops := items(t, home)
					for _, i := range installed {
						apply(t, e, ops[i]...)
					}
					if c.after != nil {
						c.after(t, home)
						want = c.want
					}
					for _, i := range order {
						uninstallItem(t, e, names[i])
					}
					if got := snapshot(t, home); !maps.Equal(got, want) {
						t.Fatalf("installed %v, uninstalled %v:\n got %q\nwant %q", installed, order, got, want)
					}
					if left := records(t, e); len(left) != 0 {
						t.Fatalf("%d records left", len(left))
					}
				}
			}
		})
	}
}

// Containers and folders no record says agent-config created stay, even when only it is left in them.
func TestUninstallKeepsWhatNoRecordProves(t *testing.T) {
	e, home := newEngine(t)
	settings, rules := filepath.Join(home, ".tool", "settings.json"), filepath.Join(home, ".tool", "RULES.md")
	a, b := hookOp(settings, "Bash", "hook-a"), hookOp(settings, "Bash", "hook-b")
	block := blockOp(rules, "b")
	a.Item, b.Item, block.Item = "a", "b", "b"
	apply(t, e, a)
	put(t, rules, "")
	apply(t, e, b, block)
	// As an older version left it: the creator is gone and nobody took over.
	m := records(t, e)
	if err := e.save(m[1:]); err != nil {
		t.Fatal(err)
	}
	uninstallItem(t, e, "b")
	if read(t, rules) != "" {
		t.Error("the user's empty file changed")
	}
	if got := read(t, settings); !strings.Contains(got, "hook-a") {
		t.Errorf("settings = %q", got)
	}
}

// A file the user made in the place of the one agent-config created is not proven by the old record.
func TestUninstallRecreatedFileStays(t *testing.T) {
	for _, order := range [][]string{{"a", "b"}, {"b", "a"}} {
		for _, again := range []bool{false, true} {
			testRecreatedFileStays(t, order, again)
		}
	}
}

func testRecreatedFileStays(t *testing.T, order []string, again bool) {
	e, home := newEngine(t)
	rules := filepath.Join(home, "RULES.md")
	a, b := blockOp(rules, "a"), blockOp(rules, "b")
	a.Item, b.Item = "a", "b"
	a.Markers, b.Markers = manifest.Markers{{"<a>", "</a>"}}, manifest.Markers{{"<b>", "</b>"}}
	apply(t, e, a)
	put(t, rules, "")
	if again {
		apply(t, e, a)
	}
	apply(t, e, b)
	for _, item := range order {
		uninstallItem(t, e, item)
	}
	if !exists(rules) {
		t.Errorf("%v, a applied again %v: the user's file was removed", order, again)
	}
}

// The same for a folder.
func TestUninstallRecreatedFolderStays(t *testing.T) {
	for _, again := range []bool{false, true} {
		e, home := newEngine(t)
		skills := filepath.Join(home, "skills")
		a, b := fileOp(filepath.Join(skills, "a", "SKILL.md"), "a\n"), fileOp(filepath.Join(skills, "b", "SKILL.md"), "b\n")
		a.Item, b.Item = "a", "b"
		apply(t, e, a)
		if err := os.RemoveAll(skills); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(skills, 0o755); err != nil {
			t.Fatal(err)
		}
		if again {
			apply(t, e, a)
		}
		apply(t, e, b)
		uninstallItem(t, e, "a")
		uninstallItem(t, e, "b")
		if !exists(skills) {
			t.Errorf("a applied again %v: the user's folder was removed", again)
		}
	}
}

// A comment in a container agent-config created is the user's.
func TestUninstallKeepsCommentsInContainers(t *testing.T) {
	const note = "// my note"
	for _, order := range [][]string{{"a", "b"}, {"b", "a"}} {
		for _, at := range []string{`"hooks": {`, `"PreToolUse": [`, `"matcher": "Bash",`} {
			e, home := newEngine(t)
			settings := filepath.Join(home, "settings.json")
			put(t, settings, "{\n  \"mine\": true\n}\n")
			ha, hb := hookOp(settings, "Bash", "a"), hookOp(settings, "Bash", "b")
			sa, sb := setOp(t, settings, []string{"x", "a"}, `1`), setOp(t, settings, []string{"x", "b"}, `1`)
			ha.Item, sa.Item, hb.Item, sb.Item = "a", "a", "b", "b"
			apply(t, e, ha, sa)
			// Compact groups from an append have no line of their own, so space it out first.
			text := strings.Replace(strings.ReplaceAll(read(t, settings), `"matcher":"Bash",`, `"matcher": "Bash",`), at, at+" "+note+"\n", 1)
			if !strings.Contains(text, note) {
				t.Fatalf("no %s in %s", at, text)
			}
			put(t, settings, text)
			apply(t, e, hb, sb)
			for _, item := range order {
				uninstallItem(t, e, item)
			}
			if got := read(t, settings); !strings.Contains(got, note) {
				t.Errorf("%v, %s: comment lost: %s", order, at, got)
			}
		}
	}
}

func TestUninstallKeepsCommentsInParents(t *testing.T) {
	for _, order := range [][]string{{"a", "b"}, {"b", "a"}} {
		e, home := newEngine(t)
		conf := filepath.Join(home, "conf.json")
		put(t, conf, "{\n  \"mine\": true\n}\n")
		a, b := setOp(t, conf, []string{"x", "a"}, `1`), setOp(t, conf, []string{"x", "b"}, `2`)
		a.Item, b.Item = "a", "b"
		apply(t, e, a, b)
		put(t, conf, strings.Replace(read(t, conf), "\"b\": 2", "\"b\": 2 // my note", 1))
		for _, item := range order {
			uninstallItem(t, e, item)
		}
		if got := read(t, conf); !strings.Contains(got, "// my note") {
			t.Errorf("%v: comment lost: %s", order, got)
		}
	}
}

// A proof does not outlive the change it came with, however the record is undone.
func TestUninstallStaleProof(t *testing.T) {
	type step = func(t *testing.T, e *Engine, home string)
	force := func(t *testing.T, e *Engine, item string) {
		if _, err := e.Uninstall(func(r *manifest.Record) bool { return *r.Item == item }, true); err != nil {
			t.Fatal(err)
		}
	}
	conf := func(home string) string { return filepath.Join(home, "conf.json") }
	set := func(t *testing.T, home, item string) manifest.Op {
		op := setOp(t, conf(home), []string{"x", item}, `1`)
		op.Item = item
		return op
	}
	hook := func(home, item, command string) manifest.Op {
		op := hookOp(conf(home), "Bash", command)
		op.Item = item
		return op
	}
	for name, run := range map[string]step{
		"swapped hook": func(t *testing.T, e *Engine, home string) {
			apply(t, e, hook(home, "a", "old"))
			put(t, conf(home), "{\n}\n")
			apply(t, e, hook(home, "b", "b"))
			if _, err := e.ApplyPlan([]Planned{mustPlan(t, e, hook(home, "a", "new"), nil), PlanRemoval(records(t, e)[0])}); err != nil {
				t.Fatal(err)
			}
		},
		"forced value": func(t *testing.T, e *Engine, home string) {
			apply(t, e, set(t, home, "a"))
			put(t, conf(home), "{\n}\n")
			apply(t, e, set(t, home, "b"))
		},
		"parent": func(t *testing.T, e *Engine, home string) {
			apply(t, e, set(t, home, "a"))
			put(t, conf(home), "{\n  \"x\": {}\n}\n")
			apply(t, e, set(t, home, "b"))
		},
	} {
		for _, order := range [][]string{{"a", "b"}, {"b", "a"}} {
			e, home := newEngine(t)
			run(t, e, home)
			for _, item := range order {
				force(t, e, item)
			}
			if !exists(conf(home)) {
				t.Errorf("%s, %v: the user's file was removed", name, order)
			} else if got := read(t, conf(home)); name == "parent" && !strings.Contains(got, `"x"`) {
				t.Errorf("%v: the user's object was removed: %s", order, got)
			}
		}
	}

	t.Run("folder of a missing file", func(t *testing.T) {
		e, home := newEngine(t)
		skills := filepath.Join(home, "skills")
		apply(t, e, fileOp(filepath.Join(skills, "a.md"), "a\n"))
		if err := os.RemoveAll(skills); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(skills, 0o755); err != nil {
			t.Fatal(err)
		}
		uninstallAll(t, e, false)
		if !exists(skills) {
			t.Error("the user's folder was removed")
		}
	})
}

// Deleting one of an item's changes by hand does not lose what the others still prove, whether or
// not a re-apply brings it back.
func TestUninstallAfterDeletingOneChange(t *testing.T) {
	for _, again := range []bool{false, true} {
		for lost := range 2 {
			e, home := newEngine(t)
			settings, conf := filepath.Join(home, ".tool", "settings.json"), filepath.Join(home, ".tool", "conf.json")
			ops := []manifest.Op{
				fileOp(filepath.Join(home, "skills", "a", "SKILL.md"), "a\n"), fileOp(filepath.Join(home, "skills", "a", "more.md"), "a\n"),
				hookOp(settings, "Bash", "one"), hookOp(settings, "Bash", "two"),
				setOp(t, conf, []string{"x", "one"}, `1`), setOp(t, conf, []string{"x", "two"}, `2`),
			}
			apply(t, e, ops...)
			if err := os.Remove(ops[lost].Path); err != nil {
				t.Fatal(err)
			}
			text, err := removeHook(read(t, settings), "PreToolUse", ops[2+lost].Command, nil, manifest.HookCreatedEntry)
			if err != nil {
				t.Fatal(err)
			}
			put(t, settings, text)
			if text, err = jsonc.SetJSON(read(t, conf), pathAny(ops[4+lost].Pointer), nil); err != nil {
				t.Fatal(err)
			}
			put(t, conf, text)
			if again {
				apply(t, e, ops...)
			}
			uninstallAll(t, e, true)
			if got := snapshot(t, home); len(got) != 1 {
				t.Errorf("deleted %d, applied again %v, left: %q", lost, again, got)
			}
		}
	}
}

// Proof is settled for the whole item before a plan writes anything.
func TestPartialPlanSettlesTheItem(t *testing.T) {
	t.Run("the user's file, part of the item written", func(t *testing.T) {
		e, home := newEngine(t)
		conf := filepath.Join(home, "conf.json")
		set, hook := setOp(t, conf, []string{"k"}, `1`), hookOp(conf, "Bash", "h")
		apply(t, e, set, hook)
		put(t, conf, "{\n}\n")
		apply(t, e, hook)
		uninstallAll(t, e, true)
		if !exists(conf) {
			t.Error("the user's file was removed")
		}
	})
	t.Run("the user's folder, part of the item failing", func(t *testing.T) {
		e, home := newEngine(t)
		tool := filepath.Join(home, ".tool")
		skill, conf := fileOp(filepath.Join(tool, "skills", "a.md"), "a\n"), setOp(t, filepath.Join(tool, "conf.json"), []string{"k"}, `1`)
		apply(t, e, skill, conf)
		if err := os.RemoveAll(tool); err != nil {
			t.Fatal(err)
		}
		put(t, filepath.Join(tool, "skills"), "in the way\n")
		var plan []Planned
		for _, op := range []manifest.Op{skill, conf} {
			plan = append(plan, Planned{Op: op, Action: ActionCreate})
		}
		if res, err := e.ApplyPlan(plan); err != nil || len(res.Errors) != 1 {
			t.Fatal(res.Errors, err)
		}
		if err := os.Remove(filepath.Join(tool, "skills")); err != nil {
			t.Fatal(err)
		}
		uninstallAll(t, e, true)
		if !exists(tool) {
			t.Error("the user's folder was removed")
		}
	})
	t.Run("changes deleted in turn", func(t *testing.T) {
		e, home := newEngine(t)
		settings, conf := filepath.Join(home, "settings.json"), filepath.Join(home, "conf.json")
		ops := []manifest.Op{
			setOp(t, conf, []string{"x", "one"}, `1`), setOp(t, conf, []string{"x", "two"}, `2`),
			hookOp(settings, "Bash", "one"), hookOp(settings, "Bash", "two"),
		}
		apply(t, e, ops...)
		for i := range 4 {
			text, err := removeHook(read(t, settings), "PreToolUse", ops[2+i%2].Command, nil, manifest.HookCreatedEntry)
			if err != nil {
				t.Fatal(err)
			}
			put(t, settings, text)
			if text, err = jsonc.SetJSON(read(t, conf), pathAny(ops[i%2].Pointer), nil); err != nil {
				t.Fatal(err)
			}
			put(t, conf, text)
			apply(t, e, ops...)
		}
		uninstallAll(t, e, false)
		if got := snapshot(t, home); len(got) != 1 {
			t.Errorf("left: %q", got)
		}
	})
}

// A folder's proof goes to a record that is really in it.
func TestUninstallHandsFoldersToWhatIsThere(t *testing.T) {
	for _, order := range orders(3) {
		e, home := newEngine(t)
		names := []string{"a", "b", "c"}
		for _, item := range names {
			op := fileOp(filepath.Join(home, "skills", item, "SKILL.md"), item)
			op.Item = item
			apply(t, e, op)
		}
		if err := os.RemoveAll(filepath.Join(home, "skills", "b")); err != nil {
			t.Fatal(err)
		}
		for _, i := range order {
			uninstallItem(t, e, names[i])
		}
		if exists(filepath.Join(home, "skills")) {
			t.Errorf("%v: an empty folder stays", order)
		}
	}
}

// A kept record that is gone from its file does not take its folder's proof with it.
func TestKeptGoneRecordPassesItsFolderOn(t *testing.T) {
	for _, planned := range []bool{false, true} {
		e, home := newEngine(t)
		settings := filepath.Join(home, ".tool", "settings.json")
		set, skill, other := setOp(t, settings, []string{"k"}, `1`), fileOp(filepath.Join(home, ".tool", "a.md"), "a\n"), fileOp(filepath.Join(home, ".tool", "b.md"), "b\n")
		set.Item, skill.Item, other.Item = "a", "a", "b"
		apply(t, e, set, skill, other)
		put(t, settings, "{\n}\n")
		if planned {
			if _, err := e.ApplyPlan([]Planned{PlanRemoval(records(t, e)[0]), PlanRemoval(records(t, e)[1])}); err != nil {
				t.Fatal(err)
			}
		} else {
			uninstallItem(t, e, "a")
		}
		if err := os.Remove(settings); err != nil {
			t.Fatal(err)
		}
		uninstallItem(t, e, "b")
		uninstallItem(t, e, "a")
		if got := snapshot(t, home); len(got) != 1 {
			t.Errorf("planned %v, left: %q", planned, got)
		}
	}
}

// A failed write leaves the saved folders alone.
func TestFailedWriteKeepsFolderProof(t *testing.T) {
	r := &manifest.Record{Path: filepath.Join(t.TempDir(), "missing", "f"), CreatedDirs: make([]string, 2, 8)}
	r.CreatedDirs[0], r.CreatedDirs[1] = "/a/b", "/a"
	again := *r
	addMissingDirs(&again)
	if !slices.Equal(r.CreatedDirs, []string{"/a/b", "/a"}) || !slices.Equal(r.CreatedDirs[:3], []string{"/a/b", "/a", ""}) || len(again.CreatedDirs) != 3 {
		t.Errorf("dirs = %q, again %q", r.CreatedDirs, again.CreatedDirs)
	}
}

func TestUninstallTrimsTheEndOnceInThree(t *testing.T) {
	e, home := newEngine(t)
	rules := filepath.Join(home, "RULES.md")
	put(t, rules, "Mine.")
	for _, item := range []string{"a", "b", "c"} {
		op := blockOp(rules, item)
		op.Item, op.Markers = item, manifest.Markers{textedit.BlockMarkers(item, textedit.HTML)}
		apply(t, e, op)
	}
	uninstallItem(t, e, "a")
	put(t, rules, read(t, rules)+"\nMore.\n\n\n")
	uninstallItem(t, e, "b")
	uninstallItem(t, e, "c")
	if got := read(t, rules); got != "Mine.\n\nMore.\n\n" {
		t.Errorf("file = %q", got)
	}
}

// A newline is taken off the end once, not again for text the user added since.
func TestUninstallTrimsTheEndOnce(t *testing.T) {
	e, home := newEngine(t)
	rules := filepath.Join(home, "RULES.md")
	put(t, rules, "Mine.")
	a, b := blockOp(rules, "a"), blockOp(rules, "b")
	a.Item, b.Item = "a", "b"
	a.Markers = manifest.Markers{textedit.BlockMarkers("a", textedit.HTML)}
	b.Markers = manifest.Markers{textedit.BlockMarkers("b", textedit.HTML)}
	apply(t, e, a, b)
	put(t, rules, read(t, rules)+"\nMore.\n\n\n")
	uninstallItem(t, e, "a")
	uninstallItem(t, e, "b")
	if got := read(t, rules); got != "Mine.\n\nMore.\n\n" {
		t.Errorf("file = %q", got)
	}
}

func TestUninstallKeepsTheUsersLinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs symlinks")
	}
	e, home := newEngine(t)
	rules, real := filepath.Join(home, ".tool", "RULES.md"), filepath.Join(home, "dotfiles", "RULES.md")
	apply(t, e, blockOp(rules, "a"))
	put(t, real, read(t, rules))
	if err := os.Remove(rules); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, rules); err != nil {
		t.Fatal(err)
	}
	uninstallAll(t, e, false)
	if st, err := os.Lstat(rules); err != nil || st.Mode()&os.ModeSymlink == 0 || read(t, real) != "" {
		t.Errorf("link = %v, %v; its file = %q", st, err, read(t, real))
	}
}

// A plan that removes the creator and then the other items cleans up like an uninstall.
func TestPlanRemovalsHandOver(t *testing.T) {
	e, home := newEngine(t)
	settings := filepath.Join(home, ".tool", "settings.json")
	apply(t, e, fileOp(filepath.Join(home, ".tool", "skills", "a", "SKILL.md"), "a\n"), hookOp(settings, "Bash", "a"),
		fileOp(filepath.Join(home, ".tool", "skills", "b", "SKILL.md"), "b\n"), hookOp(settings, "Bash", "b"))
	var plan []Planned
	for _, r := range records(t, e) {
		plan = append(plan, PlanRemoval(r))
	}
	if res, err := e.ApplyPlan(plan); err != nil || len(res.Errors) > 0 {
		t.Fatal(res.Errors, err)
	}
	if got := snapshot(t, home); len(got) != 1 {
		t.Errorf("left: %q", got)
	}
}

// A swapped hook that moves to another group leaves its old group to the hook still in it.
func TestHookSwapHandsOverItsGroup(t *testing.T) {
	e, home := newEngine(t)
	settings := filepath.Join(home, "settings.json")
	a, b := hookOp(settings, "Bash", "old"), hookOp(settings, "Bash", "b")
	a.Item, b.Item = "a", "b"
	apply(t, e, a, b)
	moved := hookOp(settings, "Edit", "new")
	moved.Item = "a"
	old := records(t, e)[0]
	if res, err := e.ApplyPlan([]Planned{mustPlan(t, e, moved, nil), PlanRemoval(old)}); err != nil || len(res.Errors) > 0 {
		t.Fatal(res.Errors, err)
	}
	uninstallItem(t, e, "b")
	if got := read(t, settings); strings.Contains(got, "Bash") || !strings.Contains(got, "new") {
		t.Errorf("settings = %s", got)
	}
	uninstallItem(t, e, "a")
	if exists(settings) {
		t.Errorf("settings remain: %s", read(t, settings))
	}
}

// A frontmatter record holds a folder only while its key is in the file: without it, the user made
// the file, and maybe the folder, again.
func TestFrontmatterThatIsGoneProvesNoFolder(t *testing.T) {
	e, home := newEngine(t)
	dir := filepath.Join(home, "ag")
	mine := filepath.Join(dir, "u.md")
	const text = "---\nname: u\n---\nmine\n"
	item := func(op manifest.Op, name string) manifest.Op {
		op.Item = name
		return op
	}
	apply(t, e, item(fileOp(filepath.Join(dir, "a.md"), "a\n"), "a"))
	put(t, mine, text)
	apply(t, e, item(fmOp(mine, "model", "x"), "f"))
	uninstallItem(t, e, "a")
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	put(t, mine, text)
	apply(t, e, item(fmOp(mine, "model", "x"), "f"))
	apply(t, e, item(fileOp(filepath.Join(dir, "c.md"), "c\n"), "c"))
	uninstallItem(t, e, "f")
	if err := os.Remove(mine); err != nil {
		t.Fatal(err)
	}
	uninstallItem(t, e, "c")
	if !exists(dir) {
		t.Error("the user's folder was removed")
	}
}

// A replaced link moves to a record that stays, but not with a folder that is gone already.
func TestReplacedLinkHandsOverNoRemovedFolder(t *testing.T) {
	e, home := newEngine(t)
	link := filepath.Join(home, "sk")
	if err := os.Symlink(filepath.Join(home, "nowhere"), link); err != nil {
		t.Skip(err)
	}
	for _, name := range []string{"a", "c"} {
		op := fileOp(filepath.Join(link, name, "S.md"), name+"\n")
		op.Item = name
		apply(t, e, op)
	}
	uninstallItem(t, e, "a")
	mine := filepath.Join(link, "a")
	if err := os.Mkdir(mine, 0o755); err != nil {
		t.Fatal(err)
	}
	uninstallItem(t, e, "c")
	if !exists(mine) {
		t.Error("the user's folder was removed")
	}
}

// A value the user changed may be in a file they made again: writing over it proves nothing.
func TestReapplyOverAChangedValueProvesNothing(t *testing.T) {
	e, home := newEngine(t)
	dir := filepath.Join(home, "d")
	conf := filepath.Join(dir, "c.json")
	apply(t, e, setOp(t, conf, []string{"x", "model"}, `"agi"`))
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	put(t, conf, "{\n  \"x\": {\n    \"model\": \"mine\"\n  }\n}\n")
	apply(t, e, setOp(t, conf, []string{"x", "model"}, `"agi"`))
	uninstallAll(t, e, false)
	if !exists(conf) {
		t.Error("the user's file was removed")
	}
}

// With another value of the item still as written, the file is the one it created.
func TestReapplyOverOneChangedValueKeepsTheProof(t *testing.T) {
	e, home := newEngine(t)
	conf := filepath.Join(home, "d", "c.json")
	a, b := setOp(t, conf, []string{"x", "a"}, `1`), setOp(t, conf, []string{"x", "b"}, `1`)
	apply(t, e, a, b)
	put(t, conf, strings.Replace(read(t, conf), "\"a\": 1", "\"a\": 2", 1))
	apply(t, e, a, b)
	uninstallAll(t, e, false)
	if exists(filepath.Dir(conf)) {
		t.Error("the folder agent-config created stays")
	}
}
