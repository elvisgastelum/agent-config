package cli

import (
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
	"github.com/elvisgastelum/agent-config/internal/guide"
	"github.com/elvisgastelum/agent-config/internal/guide/card"
	"github.com/elvisgastelum/agent-config/internal/guide/cards"
	"github.com/elvisgastelum/agent-config/internal/guide/workflows"
)

func TestGuideOverview(t *testing.T) {
	contentEnv(t)
	code, out, errs := run("guide")
	if code != ExitOK || errs != "" || out != guide.Text() {
		t.Errorf("code=%d stderr=%q stdout=%q", code, errs, out)
	}
}

func TestGuideChangesNothing(t *testing.T) {
	calls := [][]string{{"guide"}, {"guide", "list"}, {"guide", "run", "query"}}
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
		"query": "query", "run query": "query", "plan new": "plan", "kaneo": "kaneo",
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
		if !slices.Contains(cmds, name) || name == commands.Guide {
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
		{cmds: []string{"guide"}, items: []string{"guide"}, want: []string{"guide"}},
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
			if strings.Contains(m[1], "<") {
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
