package guide_test

import (
	"fmt"
	"go/build"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/commands"
	"github.com/elvisgastelum/agent-config/internal/commandtext"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/guide"
	_ "github.com/elvisgastelum/agent-config/internal/items/all"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/tiers"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// section is the text from the heading to the next one of the same level.
func section(t *testing.T, text, heading string) string {
	t.Helper()
	_, rest, ok := strings.Cut(text, "\n## "+heading+"\n")
	if !ok {
		t.Fatalf("no section %s", heading)
	}
	body, _, _ := strings.Cut(rest, "\n## ")
	return strings.TrimRight(body, "\n") + "\n"
}

// count is the number of lines of text that start with prefix.
func count(text, prefix string) int {
	return strings.Count("\n"+text, "\n"+prefix)
}

func TestImports(t *testing.T) {
	const module = "github.com/elvisgastelum/agent-config/internal/"
	seen := map[string]bool{}
	var walk func(dir string) []string
	walk = func(dir string) []string {
		pkg, err := build.ImportDir(dir, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range pkg.Imports {
			if rest, ok := strings.CutPrefix(path, module); ok && !seen[rest] {
				seen[rest] = true
				walk(filepath.Join("..", filepath.FromSlash(rest)))
			}
		}
		return pkg.Imports
	}
	direct := walk(".")
	for _, want := range []string{"catalog", "commands"} {
		if !slices.Contains(direct, module+want) {
			t.Errorf("does not import %s", want)
		}
	}
	for _, path := range direct {
		if strings.HasPrefix(path, module+"items/") {
			t.Errorf("imports %s", path)
		}
	}
	for path := range seen {
		if first, _, _ := strings.Cut(path, "/"); first == "cli" || first == "app" {
			t.Errorf("depends on %s", path)
		}
	}
}

func TestFrontMatter(t *testing.T) {
	text := guide.Overview(nil)
	rest, ok := strings.CutPrefix(text, "---\nname: agi\ndescription: ")
	if !ok {
		t.Fatalf("front matter: %.80q", text)
	}
	description, after, _ := strings.Cut(rest, "\n")
	if description == "" || !strings.HasPrefix(after, "---\n\n# agi\n") {
		t.Error("the description is not one line that ends the front matter")
	}
	for _, bad := range []string{": ", " #"} {
		if strings.Contains(description, bad) {
			t.Errorf("the description holds %q, which plain YAML reads otherwise", bad)
		}
	}
	if !strings.HasSuffix(text, "\n") || strings.HasSuffix(text, "\n\n") {
		t.Error("the text does not end with one newline")
	}
	if regexp.MustCompile(`(?m)[ \t]$`).MatchString(text) {
		t.Error("trailing spaces")
	}
}

func TestSections(t *testing.T) {
	text := guide.Overview([]guide.Workflow{{Page: "first", Summary: "do one thing", Item: "planning"}, {Page: "second", Summary: "do another", Item: "brief"}})
	w, c, i := strings.Index(text, "\n## Workflows\n"), strings.Index(text, "\n## Commands\n"), strings.Index(text, "\n## Items\n")
	if w < 0 || c < w || i < c {
		t.Errorf("sections at %d, %d, %d", w, c, i)
	}
	want := "the item it needs.\n\n- `first`: do one thing (`planning`)\n- `second`: do another (`brief`)\n"
	if got := section(t, text, "Workflows"); !strings.HasSuffix(got, want) {
		t.Errorf("workflows: %q", got)
	}
}

func TestRealTables(t *testing.T) {
	text := guide.Overview(nil)
	cmds, items := section(t, text, "Commands"), section(t, text, "Items")
	lines := 0
	for _, c := range commands.All() {
		path, want := c.Name, 1
		if !c.Core() {
			path = commands.Run + " " + c.Name
		}
		if c.RuntimeRun || c.Unavailable {
			want = 0
		}
		lines += want
		prefix := "- `agi " + path + "`: "
		if got := count(cmds, prefix); got != want {
			t.Errorf("%s: %d lines, want %d", path, got, want)
		} else if want == 1 && !c.Core() {
			line, _, _ := strings.Cut(cmds[strings.Index(cmds, prefix):], "\n")
			if owners := " (" + strings.Join(c.Owners, ", ") + ")"; !strings.HasSuffix(line, owners) {
				t.Errorf("%s: no owners %s in %q", path, owners, line)
			}
		}
	}
	// The rules about `agi run` and the options of guide are list lines that start like a command line.
	if got := count(cmds, "- `agi ") - count(cmds, "- `agi run` alone") - count(cmds, "- `agi guide --serve`"); got != lines {
		t.Errorf("%d command lines, want %d", got, lines)
	}
	for _, it := range catalog.Items() {
		if got := count(items, "- `"+it.ID+"`: "+it.WhenToUse+"\n"); got != 1 {
			t.Errorf("%s: %d lines", it.ID, got)
		}
	}
	if got := count(items, "- "); got != len(catalog.Items()) {
		t.Errorf("%d item lines", got)
	}
	commands.Walk(func(path string, _ commands.Command) {
		if strings.Contains(strings.TrimPrefix(path, commands.Run+" "), " ") && strings.Contains(text, "agi "+path) {
			t.Errorf("names the subcommand %s", path)
		}
	})
	for _, line := range []string{
		"- `agi status`: list what agent-config installed and whether it changed [read-only]",
		"- `agi install`: re-apply the saved catalog items [writes, --dry-run]",
		"- `agi run plan`: start, list, import and export plans [writes*] (planning, continue, brief, track, mcp-server)",
		"- `agi run query`: run one SQL statement on a plan [writes plans] (planning, continue, brief, design-source-of-truth, track, mcp-server)",
	} {
		if count(cmds, line+"\n") != 1 {
			t.Errorf("no line %q", line)
		}
	}
}

func TestChannel(t *testing.T) {
	t.Cleanup(catalog.SetChannel("stable"))
	t.Cleanup(catalog.RegisterTemporary(catalog.Item{ID: "x-experimental", Maturity: catalog.MaturityExperimental,
		Ops: func(catalog.Context, config.Entry, tiers.Runtime) []manifest.Op { return nil }}))
	if strings.Contains(guide.Overview(nil), "x-experimental") {
		t.Error("lists an item more experimental than the channel")
	}
}

func TestMarks(t *testing.T) {
	sub := func(c commands.Command) []commands.Command { return []commands.Command{c} }
	read := sub(commands.Command{Access: commands.Reads})
	for _, tt := range []struct {
		c    commands.Command
		want string // "" for no line
	}{
		{commands.Command{Access: commands.Unmarked}, "[writes]"},
		{commands.Command{Access: commands.Reads}, "[read-only]"},
		{commands.Command{Access: commands.WritesPlans}, "[writes plans]"},
		{commands.Command{Access: commands.Writes}, "[writes]"},
		{commands.Command{Access: commands.Writes, DryRun: true}, "[writes, --dry-run]"},
		{commands.Command{Access: commands.Writes, Subs: read}, "[writes*]"},
		{commands.Command{Access: commands.Writes, DryRun: true, Subs: sub(commands.Command{Access: commands.Writes, Subs: read})}, "[writes*, --dry-run]"},
		{commands.Command{Access: commands.Writes, Subs: sub(commands.Command{Access: commands.Reads, Unavailable: true})}, "[writes]"},
		{commands.Command{Access: commands.Writes, Subs: sub(commands.Command{Access: commands.Reads, RuntimeRun: true})}, "[writes]"},
		{commands.Command{Access: commands.Writes, RuntimeRun: true}, ""},
		{commands.Command{Access: commands.Reads, Unavailable: true}, ""},
	} {
		tt.c.Name, tt.c.Summary = "x", "s"
		want := ""
		if tt.want != "" {
			want = "- `agi x`: s " + tt.want
		}
		_, got, _ := strings.Cut(guide.OverviewOf(nil, []commands.Command{tt.c}, nil), "lists the commands installed here.\n\n")
		got, _, _ = strings.Cut(got, "\n## Items\n")
		if got = strings.TrimRight(got, "\n"); got != want {
			t.Errorf("%+v: %q, want %q", tt.c, got, want)
		}
	}
}

func TestRules(t *testing.T) {
	text := guide.Overview(nil)
	for _, rule := range []string{
		"- [read-only]: run it freely.\n",
		"- [writes]: run it only when the user asked for it, or a skill the user started says so. With [writes, --dry-run], run it with `--dry-run` first and show the plan.\n",
		"- [writes*]: the same, but some subcommands only read, and those run freely; the page says which.\n",
		"- [writes plans]: changes only plans, in `.plans` or in the plan repo of the team, which agi then pushes. Reading a plan is free; change only the plan you are working on.\n",
		"- `agi run` alone only lists, so run it freely; with a command after it, the mark of that command counts.\n",
		"- Never run `agi uninstall` or `agi self-update` on your own, not even when a skill says so: the user must ask for it.\n",
		"- `agi guide --serve` and `agi guide --epub` are for people: run them only when the user asks for it. The first keeps a server running, the second writes a file.\n",
		"A command with items in parentheses works only when one of them is installed. `agi run` lists the commands installed here.\n",
	} {
		if !strings.Contains(text, rule) {
			t.Errorf("no rule %q", rule)
		}
	}
}

// TestSize: the overview with seven full workflow lines leaves room under 6 KiB.
func TestSize(t *testing.T) {
	longest := ""
	for _, it := range catalog.All() {
		if len(it.ID) > len(longest) {
			longest = it.ID
		}
	}
	var workflows []guide.Workflow
	for n := range 7 {
		workflows = append(workflows, guide.Workflow{Page: fmt.Sprintf("workflow-page-name-%d", n), Summary: strings.Repeat("s", 60), Item: longest})
	}
	text := guide.Overview(workflows)
	t.Logf("%d bytes", len(text))
	if limit := 6144 - 300; len(text) > limit {
		at := []int{0, strings.Index(text, "# agi\n"), strings.Index(text, "## Workflows"),
			strings.Index(text, "## Commands"), strings.Index(text, "## Items"), len(text)}
		for i, name := range []string{"front matter", "intro", "Workflows", "Commands", "Items"} {
			t.Logf("%s: %d bytes", name, at[i+1]-at[i])
		}
		t.Errorf("%d bytes, over %d", len(text), limit)
	}
}

func TestNoVersion(t *testing.T) {
	text := guide.Overview(nil)
	if m := regexp.MustCompile(`\d+\.\d+`).FindString(text); m != "" || strings.Contains(text, version.Version) {
		t.Errorf("shows a version: %q", m)
	}
}

func TestCommandsExist(t *testing.T) {
	for _, m := range commandtext.Scan(guide.Overview(nil)) {
		if m.Kind != "" {
			_, problem := m.Problem(nil)
			t.Errorf("line %d: %s", m.Num, problem)
		}
	}
}
