package cli

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/commands"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/guide"
	"github.com/elvisgastelum/agent-config/internal/guide/book"
	"github.com/elvisgastelum/agent-config/internal/guide/card"
	"github.com/elvisgastelum/agent-config/internal/guide/cards"
	"github.com/elvisgastelum/agent-config/internal/guide/serve"
	"github.com/elvisgastelum/agent-config/internal/guide/web"
	"github.com/elvisgastelum/agent-config/internal/guide/workflows"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

func TestGuideOverview(t *testing.T) {
	contentEnv(t)
	code, out, errs := run("guide")
	if code != ExitOK || errs != "" || out != guide.Text() {
		t.Errorf("code=%d stderr=%q stdout=%q", code, errs, out)
	}
}

func TestGuideChangesNothing(t *testing.T) {
	fakeServer(t)
	calls := [][]string{{"guide"}, {"guide", "list"}, {"guide", "run", "query"}, {"guide", "--serve"},
		{"guide", "--epub=" + filepath.Join(t.TempDir(), "guide.epub"), "--force"}}
	check := func(t *testing.T, home string) {
		t.Helper()
		before := treeState(t, home)
		for _, args := range calls {
			if code, out, errs := run(args...); code != ExitOK || out == "" || errs != "" {
				t.Errorf("%q: code=%d stderr=%q", args, code, errs)
			}
		}
		if after := treeState(t, home); !reflect.DeepEqual(before, after) {
			t.Error("the home folder changed")
		}
	}
	t.Run("after an upgrade", func(t *testing.T) {
		home, _ := seedGoInstall(t)
		check(t, home)
	})
	t.Run("older layout", func(t *testing.T) {
		home := contentEnv(t)
		if err := os.MkdirAll(filepath.Join(home, ".config", "model-ladder"), 0o755); err != nil {
			t.Fatal(err)
		}
		check(t, home)
	})
}

// fakeServer replaces the server and gives the options of each call of it.
func fakeServer(t *testing.T) *[]serve.Options {
	t.Helper()
	var calls []serve.Options
	old := runServer
	t.Cleanup(func() { runServer = old })
	runServer = func(_ context.Context, o serve.Options) error {
		calls = append(calls, o)
		_, err := io.WriteString(o.Out, "served\n")
		return err
	}
	return &calls
}

func TestGuideServe(t *testing.T) {
	contentEnv(t)
	t.Chdir(t.TempDir())
	calls := fakeServer(t)
	want := map[string]string{}
	for _, lang := range guideLangs() {
		file := filepath.Join(t.TempDir(), "guide.epub")
		runWant(t, ExitOK, "guide", "--epub="+file, "--lang="+lang)
		want[web.EPUBName(book.Lang(lang))] = readFile(t, file)
	}
	for _, tt := range []struct {
		args []string
		port int
		path string
	}{
		{[]string{"--serve"}, 0, ""},
		{[]string{"--serve", "--port=8080"}, 8080, ""},
		{[]string{"--serve", "--port", "8080"}, 8080, ""},
		{[]string{"--serve", "--lang=en-US"}, 0, ""},
		{[]string{"--serve", "--lang=es-MX"}, 0, "es-MX/"},
		{[]string{"--lang", "ES-mx", "--serve", "--port=8080"}, 8080, "es-MX/"},
	} {
		*calls = nil
		out := guideOutput(t, tt.args...)
		if len(*calls) != 1 {
			t.Fatalf("%q: %d calls of the server", tt.args, len(*calls))
		}
		o := (*calls)[0]
		if o.Port != tt.port || o.Path != tt.path || o.Terminal || o.Open != nil || out != "served\n" {
			t.Errorf("%q: port %d, path %q, terminal %v, open set %v, stdout %q", tt.args, o.Port, o.Path, o.Terminal, o.Open != nil, out)
		}
		if _, err := fs.ReadFile(o.Files, o.Path+"index.html"); err != nil {
			t.Errorf("%q: %v", tt.args, err)
		}
		for name, data := range want {
			if got, err := fs.ReadFile(o.Files, name); err != nil || string(got) != data {
				t.Errorf("%q: %s of the site differs from that of --epub: %v", tt.args, name, err)
			}
		}
	}
}

func TestGuideOptionsRefused(t *testing.T) {
	contentEnv(t)
	t.Chdir(t.TempDir())
	calls := fakeServer(t)
	const (
		serveIt = "`agi guide --serve`"
		epubIt  = "`agi guide --epub=<file>`"
		portIt  = "`agi guide --serve --port=<n>`"
		forceIt = "`agi guide --epub --force`"
		number  = "`agi guide --serve --port=8080`"
		langIt  = "`agi guide --serve --lang=<language>`"
		langs   = "en-US or es-MX"
	)
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"--serve", "--epub"}, serveIt},
		{[]string{"query", "--serve"}, serveIt},
		{[]string{"list", "--serve"}, "`agi guide list`"},
		{[]string{"query", "--epub"}, epubIt},
		{[]string{"--epub", "book.epub"}, epubIt},
		{[]string{"--port=80"}, portIt},
		{[]string{"--epub", "--port=80"}, portIt},
		{[]string{"--force"}, forceIt},
		{[]string{"--serve", "--force"}, forceIt},
		{[]string{"--epub="}, epubIt},
		{[]string{"--serve", "--port=0"}, number},
		{[]string{"--serve", "--port=65536"}, number},
		{[]string{"--serve", "--port=-1"}, number},
		{[]string{"--serve", "--port=abc"}, number},
		{[]string{"--serve", "--port="}, number},
		{[]string{"--lang=es-MX"}, langIt},
		{[]string{"list", "--lang=es-MX"}, langIt},
		{[]string{"query", "--lang=es"}, langIt},
		{[]string{"--serve", "--lang=es"}, langs},
		{[]string{"--serve", "--lang="}, langs},
		{[]string{"--epub", "--lang=fr-FR"}, langs},
	} {
		code, out, errs := run(append([]string{"guide"}, tt.args...)...)
		if code != ExitUsage || out != "" {
			t.Errorf("%q: code=%d stdout=%q", tt.args, code, out)
		}
		wants(t, strings.Join(tt.args, " "), errs, tt.want)
	}
	if len(*calls) != 0 {
		t.Errorf("%d calls of the server", len(*calls))
	}
	if left := treeState(t, "."); len(left) > 1 {
		t.Errorf("the folder is not empty: %v", left)
	}
}

func TestGuideHelpWins(t *testing.T) {
	contentEnv(t)
	t.Chdir(t.TempDir())
	calls := fakeServer(t)
	all := [][]string{{"guide", "--serve", "--port", "--help"}, {"--help", "guide", "--epub"},
		{"guide", "--serve", "--port", "--help", "--port", "4999"}, {"guide", "--serve", "--port", "-h", "--port=4999"},
		{"guide", "--serve", "--lang", "--help"}, {"guide", "--epub", "--lang", "-h", "--lang=es-MX"}}
	for _, help := range []string{"--help", "-h"} {
		for _, option := range [][]string{{"--serve"}, {"--epub"}, {"--port", "80"}, {"--force"}, {"--lang", "es"}} {
			all = append(all, slices.Concat([]string{"guide", help}, option), slices.Concat([]string{"guide"}, option, []string{help}))
		}
	}
	for _, args := range all {
		if code, out, errs := run(args...); code != ExitOK || out != helpText()+"\n" || errs != "" {
			t.Errorf("%q: code=%d stderr=%q stdout=%.80q", args, code, errs, out)
		}
	}
	if len(*calls) != 0 {
		t.Errorf("%d calls of the server", len(*calls))
	}
	if left := treeState(t, "."); len(left) > 1 {
		t.Errorf("the folder is not empty: %v", left)
	}
}

// guideOutput is the stdout of a call of `agi guide` that works.
func guideOutput(t *testing.T, words ...string) string {
	t.Helper()
	out, errs := runWant(t, ExitOK, append([]string{commands.Guide}, words...)...)
	if errs != "" {
		t.Errorf("%q: stderr = %q", words, errs)
	}
	return out
}

func pageNamesOfGuide(t *testing.T) []string {
	t.Helper()
	names, err := guidePageNames()
	if err != nil {
		t.Fatal(err)
	}
	return names
}

func TestGuideList(t *testing.T) {
	contentEnv(t)
	lines := map[string][]string{}
	for line := range strings.SplitSeq(guideOutput(t, "list"), "\n") {
		if !strings.HasPrefix(line, "- ") {
			continue
		}
		name, _, ok := strings.Cut(strings.TrimPrefix(line, "- `"), "`: ")
		if !ok {
			t.Errorf("bad line %q", line)
		}
		lines[name] = append(lines[name], line)
	}
	want := pageNamesOfGuide(t)
	slices.Sort(want)
	if got := slices.Sorted(maps.Keys(lines)); !slices.Equal(got, want) {
		t.Errorf("listed %q, want %q", got, want)
	}
	var run []string
	for name, l := range lines {
		if len(l) != 1 {
			t.Errorf("%s: %d lines", name, len(l))
		}
		if strings.Contains(l[0], "a runtime runs it") {
			run = append(run, name)
		}
	}
	slices.Sort(run)
	if want := []string{"hook", "mcp", "statusline"}; !slices.Equal(run, want) {
		t.Errorf("run by a runtime = %v, want %v", run, want)
	}
}

func TestGuidePrintsPages(t *testing.T) {
	contentEnv(t)
	concepts, err := cards.Load()
	if err != nil {
		t.Fatal(err)
	}
	flows, err := workflows.Cards()
	if err != nil {
		t.Fatal(err)
	}
	for words, name := range map[string]string{
		"query": "query", "run query": "query", "plan new": "plan", "track": "track",
		"run plan repo create": "plan",
	} {
		if got := guideOutput(t, strings.Fields(words)...); got != page(t, name) {
			t.Errorf("%q: not the page %s", words, name)
		}
	}
	scopes := slices.IndexFunc(concepts, func(c card.Card) bool { return c.Name == "scopes" })
	if scopes < 0 || guideOutput(t, "scopes") != concepts[scopes].Text {
		t.Error("scopes: not the card")
	}
	for _, e := range workflows.Index() {
		i := slices.IndexFunc(flows, func(c card.Card) bool { return c.Name == e.Page })
		if i < 0 || guideOutput(t, e.Page) != flows[i].Text {
			t.Errorf("%s: not the card", e.Page)
		}
	}
	commands.Walk(func(path string, _ commands.Command) {
		words := strings.Fields(path)
		if words[0] == commands.Run && len(words) > 1 {
			words = words[1:]
		}
		if len(words) < 2 {
			return
		}
		want := page(t, words[0])
		forms := [][]string{words}
		// `run` is only a way to an item command.
		if strings.HasPrefix(path, commands.Run+" ") {
			forms = append(forms, strings.Fields(path))
		}
		for _, form := range forms {
			if got := guideOutput(t, form...); got != want {
				t.Errorf("%q: not the page %s", form, words[0])
			}
		}
	})
}

func TestGuideRefuses(t *testing.T) {
	contentEnv(t)
	names := pageNamesOfGuide(t)
	for _, words := range [][]string{{"nosuch"}, {"query", "nosuch"}, {"list", "x"}, {"run", "catalog"}, {""}} {
		code, out, errs := run(append([]string{"guide"}, words...)...)
		if code != ExitUsage || out != "" {
			t.Errorf("%q: code=%d stdout=%q", words, code, out)
		}
		wants(t, strings.Join(words, " "), errs, "`agi guide list`")
		for _, name := range names {
			wants(t, strings.Join(words, " "), errs, name)
		}
	}
	for _, args := range [][]string{{"guide", "--json"}, {"--json", "guide"}, {"guide", "query", "--json"}} {
		if code, out, _ := run(args...); code != ExitUsage || out != "" {
			t.Errorf("%q: code=%d stdout=%q", args, code, out)
		}
	}
}

// duplicateNames is the page names that two pages claim. A command and an item may share a name;
// "list" is a word of the command and "guide" is the command itself.
func duplicateNames(flows, concepts, cmds, items []string) []string {
	// The reserved words count once, but the command guide is what reserves its own name.
	count := map[string]int{guideList: 1}
	if !slices.Contains(cmds, commands.Guide) {
		count[commands.Guide] = 1
	}
	for _, name := range slices.Concat(flows, concepts, cmds) {
		count[name]++
	}
	for _, name := range items {
		if !slices.Contains(cmds, name) {
			count[name]++
		}
	}
	var out []string
	for name, n := range count {
		if n > 1 {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// TestGuideOldItemNames: an item that got another id, or became a mode of another item, leads to the page of that one.
func TestGuideOldItemNames(t *testing.T) {
	contentEnv(t)
	for old, want := range map[string][2]string{
		"kaneo":                 {"track", " with `--tracking kaneo`"},
		"figma-source-of-truth": {"design-source-of-truth", ""},
	} {
		note := "The item `" + old + "` is now `" + want[0] + "`" + want[1] + ".\n\n"
		if got := guideOutput(t, old); got != note+guideOutput(t, want[0]) {
			t.Errorf("agi guide %s:\n%s", old, got)
		}
	}
}

func TestGuideNamesAreUnique(t *testing.T) {
	flows, concepts, err := guideCards()
	if err != nil {
		t.Fatal(err)
	}
	var f, c, cmds, items []string
	for _, x := range flows {
		f = append(f, x.Name)
	}
	for _, x := range concepts {
		c = append(c, x.Name)
	}
	for _, x := range commands.All() {
		cmds = append(cmds, x.Name)
	}
	for _, x := range catalog.All() {
		items = append(items, x.ID)
	}
	if got := duplicateNames(f, c, cmds, items); len(got) > 0 {
		t.Errorf("duplicate page names %q", got)
	}
	for _, tt := range []struct {
		flows, concepts, cmds, items []string
		want                         []string
	}{
		{cmds: []string{"a", "guide"}, items: []string{"a"}},
		{flows: []string{"a"}, concepts: []string{"a"}, want: []string{"a"}},
		{flows: []string{"a"}, cmds: []string{"a"}, want: []string{"a"}},
		{concepts: []string{"a"}, items: []string{"a"}, want: []string{"a"}},
		{cmds: []string{"list"}, want: []string{"list"}},
		{items: []string{"list"}, want: []string{"list"}},
		{flows: []string{"list"}, want: []string{"list"}},
		{cmds: []string{"guide"}, items: []string{"guide"}},
		{cmds: []string{"guide"}, concepts: []string{"guide"}, want: []string{"guide"}},
		{flows: []string{"guide"}, want: []string{"guide"}},
	} {
		if got := duplicateNames(tt.flows, tt.concepts, tt.cmds, tt.items); !slices.Equal(got, tt.want) {
			t.Errorf("%+v: got %q", tt, got)
		}
	}
}

// everyGuideText is the overview, the list and every page, by name.
func everyGuideText(t *testing.T) map[string]string {
	t.Helper()
	texts := map[string]string{"overview": guide.Text(), "list of pages": guideOutput(t, "list")}
	for _, name := range pageNamesOfGuide(t) {
		texts[name] = guideOutput(t, name)
	}
	return texts
}

func TestGuideEveryPageRenders(t *testing.T) {
	contentEnv(t)
	_, concepts, err := guideCards()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range pageNamesOfGuide(t) {
		limit := 4096
		if slices.ContainsFunc(concepts, func(c card.Card) bool { return c.Name == name }) {
			limit = cards.Limit
		}
		if p := guideOutput(t, name); p == "" || len(p) > limit {
			t.Errorf("%s: %d bytes, limit %d", name, len(p), limit)
		}
	}
}

func TestGuidePointersResolve(t *testing.T) {
	contentEnv(t)
	pointer := regexp.MustCompile("`agi guide ([^`]+)`")
	found := 0
	for where, text := range everyGuideText(t) {
		for _, m := range pointer.FindAllStringSubmatch(text, -1) {
			// The last two are options of guide, not pages.
			if strings.Contains(m[1], "<") || m[1] == "--serve" || m[1] == "--epub" {
				continue
			}
			found++
			if _, ok, err := resolveGuide(strings.Fields(m[1])); !ok || err != nil {
				t.Errorf("%s: %s does not resolve: %v", where, m[0], err)
			}
		}
	}
	if found == 0 {
		t.Error("no pointer to a page")
	}
}

func TestGuideItemInCatalog(t *testing.T) {
	contentEnv(t)
	row := regexp.MustCompile(`(?m)^guide +Guide to agi$`)
	for _, channel := range []string{"stable", "development", "experimental"} {
		t.Run(channel, func(t *testing.T) {
			t.Cleanup(catalog.SetChannel(channel))
			if out := runOK(t, "catalog"); !row.MatchString(out) {
				t.Errorf("catalog does not list guide:\n%s", out)
			}
			if _, ids := parseItems(t, runOK(t, "catalog", "--json")); !slices.Contains(ids, config.GuideItem) {
				t.Errorf("catalog --json lists %q, without guide", ids)
			}
		})
	}
}

// guideSkill is the path of the skill the guide item installs for the runtime.
func guideSkill(rt tiers.Runtime) string {
	return filepath.Join(catalog.LayoutFor(paths.FromOS(), rt, "").Skills, "agi", "SKILL.md")
}

func TestGuideInstallWritesTheGuideText(t *testing.T) {
	for _, rt := range tiers.Runtimes {
		t.Run(string(rt), func(t *testing.T) {
			contentEnv(t)
			runWant(t, ExitOK, "install", "guide", "--runtime", string(rt), "--yes")
			if got := readFile(t, guideSkill(rt)); got != guideOutput(t) {
				t.Errorf("the skill differs from `agi guide`:\n%s", got)
			}
		})
	}
}

func TestGuideInstallRefusesAProject(t *testing.T) {
	home, project := contentEnv(t), t.TempDir()
	beforeHome, beforeProject := treeState(t, home), treeState(t, project)
	runWant(t, ExitUsage, "install", "guide", "--project", project, "--runtime", "claude", "--yes")
	if !reflect.DeepEqual(beforeHome, treeState(t, home)) {
		t.Error("the home folder changed")
	}
	if !reflect.DeepEqual(beforeProject, treeState(t, project)) {
		t.Error("the project folder changed")
	}
}

func TestGuideOfTheGuide(t *testing.T) {
	contentEnv(t)
	p := guideOutput(t, commands.Guide)
	if n := strings.Count("\n"+p, "\n# "); n != 1 {
		t.Errorf("%d top headings", n)
	}
	wants(t, commands.Guide, p, "\n## Command ", "\n## Item ")
	// agi guide refuses every option but --help, so its page lists no other.
	if strings.Contains(p, "--version") {
		t.Error("the page lists --version, which agi guide refuses")
	}
	if len(p) > 4096 {
		t.Errorf("%d bytes, over 4096", len(p))
	}
}

func TestGuideInstallDryRun(t *testing.T) {
	home := contentEnv(t)
	before := treeState(t, home)
	runWant(t, ExitOK, "install", "guide", "--runtime", "claude", "--dry-run")
	if !reflect.DeepEqual(before, treeState(t, home)) {
		t.Error("the home folder changed")
	}
}

// guideRemoval is the runtimes config.json records the guide as removed from.
func guideRemoval(t *testing.T, home string) []string {
	t.Helper()
	var cfg map[string]json.RawMessage
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(home, ".config", "agent-config", "config.json"))), &cfg); err != nil {
		t.Fatal(err)
	}
	var out []string
	if raw, ok := cfg[config.GuideRemovedKey]; ok {
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func TestGuideUninstallRestoresAndRemembers(t *testing.T) {
	home := contentEnv(t)
	skill := guideSkill(tiers.Claude)
	notes := filepath.Join(filepath.Dir(skill), "notes.md")
	if err := os.MkdirAll(filepath.Dir(skill), 0o755); err != nil {
		t.Fatal(err)
	}
	mine := map[string]string{skill: "my own agi skill\n", notes: "my notes\n"}
	for path, text := range mine {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	install := []string{"install", "guide", "--runtime", "claude", "--yes"}

	runWant(t, ExitOK, install...)
	runWant(t, ExitOK, "uninstall", "guide", "--yes")
	for path, text := range mine {
		if got := readFile(t, path); got != text {
			t.Errorf("%s = %q, want %q", path, got, text)
		}
	}
	if got := guideRemoval(t, home); !slices.Equal(got, []string{"claude"}) {
		t.Errorf("removed from %q, want claude", got)
	}

	runWant(t, ExitOK, install...)
	if got := readFile(t, skill); got != guideOutput(t) {
		t.Errorf("the skill was not written again: %q", got)
	}
	if got := guideRemoval(t, home); len(got) != 0 {
		t.Errorf("still removed from %q", got)
	}
}

func TestBareInstallDoesNotAddTheGuide(t *testing.T) {
	home := contentEnv(t)
	before := treeState(t, home)
	_, errs := runWant(t, ExitUsage, "install", "--yes")
	wants(t, "install", errs, "nothing to install yet")
	if !reflect.DeepEqual(before, treeState(t, home)) {
		t.Error("the home folder changed")
	}
}

// TestScopesCardNamesTheUserOnlyItems: the card lists exactly the items a project cannot have.
func TestScopesCardNamesTheUserOnlyItems(t *testing.T) {
	contentEnv(t)
	_, section, _ := strings.Cut(guideOutput(t, "scopes"), "\n## User only\n")
	list, _, ok := strings.Cut(section, " exist")
	if !ok {
		t.Fatalf("no list of user-only items in %q", section)
	}
	for _, it := range catalog.All() {
		if got := strings.Contains(list, "`"+it.ID+"`"); got != it.UserOnly {
			t.Errorf("%s: listed = %v, user only = %v", it.ID, got, it.UserOnly)
		}
	}
}
