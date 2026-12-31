package cli

import (
	"html"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/commands"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/guide/book"
	_ "github.com/elvisgastelum/agent-config/internal/items/all"
	"github.com/elvisgastelum/agent-config/internal/tiers"
	"github.com/elvisgastelum/agent-config/internal/version"
)

func guideBookOf(t *testing.T, lang book.Lang) *book.Book {
	t.Helper()
	b, err := GuideBook(lang)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// generatedPages is the generated Markdown by section and name.
func generatedPages(t *testing.T) map[string]book.Generated {
	t.Helper()
	list, err := guideGenerated(catalog.All())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]book.Generated{}
	for _, g := range list {
		out[string(g.Section)+"/"+g.Name] = g
	}
	return out
}

// part is the text under the "## " heading, "" when there is none.
func part(markdown, heading string) string {
	_, rest, _ := strings.Cut(markdown, "\n## "+heading+"\n")
	body, _, _ := strings.Cut(rest, "\n## ")
	return body
}

// tableRows is the cells of the table rows of text whose first cell is code.
func tableRows(text string) [][]string {
	var rows [][]string
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "| `") {
			rows = append(rows, strings.Split(strings.TrimSuffix(strings.TrimPrefix(line, "| "), " |"), " | "))
		}
	}
	return rows
}

func TestGuideBookIsSound(t *testing.T) {
	for _, fault := range book.Check(guideBookOf(t, book.English)) {
		t.Error(fault)
	}
}

func TestGuideBookCommands(t *testing.T) {
	b, pages := guideBookOf(t, book.English), generatedPages(t)
	access := map[commands.Access]string{
		commands.Reads:       "It only reads.",
		commands.WritesPlans: "It may write plans",
		commands.WritesPages: "It writes pages",
		commands.Writes:      "It may write",
	}
	for _, c := range commands.All() {
		p, ok := b.Find(book.Commands, c.Name)
		if !ok {
			t.Errorf("%s: no page", c.Name)
			continue
		}
		if c.RuntimeRun {
			wants(t, c.Name, p.XHTML, "You never run these commands by hand", "<code>"+agiPrefix(c)+c.Name+"</code>")
			continue
		}
		if p.Name != c.Name {
			t.Errorf("%s: shares the page %s", c.Name, p.Name)
		}
		g := pages["commands/"+c.Name]
		md := g.Markdown
		// The site and the EPUB show the summary above the text, so the text does not start with it.
		summary := plain(c.Summary)
		if c.Name == "install" {
			summary = "Add an item, or write the files of your installed ones again."
		}
		if g.Summary != summary {
			t.Errorf("%s: summary %q, want %q", c.Name, g.Summary, summary)
		}
		if intro, _, _ := strings.Cut("\n"+md, "\n## "); strings.Contains(intro, sentence(c.Summary)) {
			t.Errorf("%s: the text repeats the summary", c.Name)
		}
		wants(t, c.Name, md, "**When to use it:** "+sentence(c.When))
		for _, l := range usageLines(registry[c.Name]) {
			wants(t, c.Name, md, "```text\n"+agiPrefix(c)+l.form+"\n```")
		}
		line := lineWith(md, "**Reads or writes:**")
		switch {
		case slices.ContainsFunc(c.Subs, func(s commands.Command) bool { return !s.Gone }):
			wants(t, c.Name, line, "depends on the subcommand")
		case c.Name == commands.Run:
			wants(t, c.Name, line, "Alone it only lists.")
		default:
			wants(t, c.Name, line, access[c.Access])
		}
		line = lineWith(md, "**Dry run:**")
		var with []string
		commands.Walk(func(path string, sub commands.Command) {
			words := strings.Fields(strings.TrimPrefix(path, "run "))
			if len(words) > 1 && words[0] == c.Name && sub.DryRun && !sub.Gone {
				with = append(with, "`"+strings.Join(words[1:], " ")+"`")
			}
		})
		switch {
		case c.DryRun:
			wants(t, c.Name, line, "`--dry-run` shows what it would do")
		case len(with) > 0:
			wants(t, c.Name, line, append(with, "Only for ")...)
		default:
			wants(t, c.Name, line, "None.")
		}
		line = lineWith(md, "**Needs:**")
		if c.Core() {
			wants(t, c.Name, line, "part of agi")
		}
		for _, o := range c.Owners {
			wants(t, c.Name, line, "[`"+o+"`](../items/"+o+".md)")
		}
	}
}

// The menu has the commands of agi, `agi run`, the item commands, then those a runtime runs.
func TestGuideBookCommandOrder(t *testing.T) {
	var core, items []string
	for _, c := range commands.All() {
		switch {
		case c.RuntimeRun || c.Name == commands.Run:
		case c.Core():
			core = append(core, c.Name)
		default:
			items = append(items, c.Name)
		}
	}
	want := slices.Concat(core, []string{commands.Run}, items, []string{"runtime"})
	var got []string
	for _, p := range guideBookOf(t, book.English).Pages {
		if p.Section == book.Commands {
			got = append(got, p.Name)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("command pages = %q, want %q", got, want)
	}
	md := generatedPages(t)["commands/"+commands.Guide].Markdown
	wants(t, commands.Guide, lineWith(md, "**Reads or writes:**"), "`--epub`")
}

// A page may move a part of a usage text to its table, but may not lose it.
func TestGuideBookKeepsUsageTexts(t *testing.T) {
	word := regexp.MustCompile(`[a-z0-9]+`)
	// Only the words, without the "or" that a list gets.
	words := func(text string) string {
		list := word.FindAllString(strings.ToLower(text), -1)
		return " " + strings.Join(slices.DeleteFunc(list, func(w string) bool { return w == "or" }), " ") + " "
	}
	clauses := regexp.MustCompile(`[;\n]`)
	pages := generatedPages(t)
	for _, c := range commands.All() {
		if c.RuntimeRun {
			continue
		}
		have := words(pages["commands/"+c.Name].Markdown)
		for _, l := range registry[c.Name].usage {
			text := releaseInText.ReplaceAllString(people(l.text), "agent-config")
			for _, clause := range clauses.Split(text, -1) {
				clause = strings.TrimSpace(clause)
				option, _, _ := strings.Cut(clause, " ")
				if _, own := optionTexts[c.Name+" "+option]; !own && clause != "" && !strings.Contains(have, words(clause)) {
					t.Errorf("%s: the page lost %q", c.Name, clause)
				}
			}
		}
	}
}

// requiredOptions is every option that the page of the command must have, read apart from the builder.
func requiredOptions(c commands.Command) []string {
	r := registry[c.Name]
	text := r.flags
	for _, l := range r.usage {
		text += "\n" + l.form + "\n" + l.text
	}
	names := regexp.MustCompile(`--[a-z][a-z0-9-]*`).FindAllString(text, -1)
	if r.ownArgs {
		var walk func(cmd *cobra.Command)
		walk = func(cmd *cobra.Command) {
			cmd.LocalFlags().VisitAll(func(f *pflag.Flag) { names = append(names, "--"+f.Name) })
			for _, sub := range cmd.Commands() {
				walk(sub)
			}
		}
		walk(r.build())
	}
	lists := map[string][]string{"self-update": updateOnlyFlags, "delegate": delegateOnlyFlags, "fix-claude-code": fixOnlyFlags}
	for _, n := range lists[c.Name] {
		names = append(names, "--"+n)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

func TestGuideBookOptions(t *testing.T) {
	pages := generatedPages(t)
	for _, c := range commands.All() {
		if c.RuntimeRun {
			continue
		}
		rows := tableRows(part(pages["commands/"+c.Name].Markdown, "Options"))
		for _, name := range append(requiredOptions(c), "--help") {
			found := 0
			for _, row := range rows {
				if strings.Contains(row[0], "`"+name+"`") {
					found++
					if len(row) != 3 || strings.TrimSpace(row[2]) == "" {
						t.Errorf("%s: %s has no text: %q", c.Name, name, row)
					}
				}
			}
			if found != 1 {
				t.Errorf("%s: %d rows for %s", c.Name, found, name)
			}
		}
	}
}

func TestGuideBookSubcommands(t *testing.T) {
	pages := generatedPages(t)
	commands.Walk(func(path string, c commands.Command) {
		words := strings.Fields(strings.TrimPrefix(path, "run "))
		if len(words) < 2 {
			return
		}
		section := part(pages["commands/"+words[0]].Markdown, "Subcommands")
		line := lineWith(section, "| `"+strings.Join(words[1:], " ")+"` |")
		switch {
		case c.Gone && line != "":
			t.Errorf("%s is gone, but its page lists it", path)
		case !c.Gone && line == "":
			t.Errorf("%s: no row", path)
		case !c.Gone:
			wants(t, path, line, sentence(c.Summary), sentence(c.When))
			// The page shows the arguments too, except where one form stands for several subcommands.
			if registry[words[0]].ownArgs && len(c.Subs) == 0 {
				wants(t, path, pages["commands/"+words[0]].Markdown, "```text\nagi "+path)
			}
		}
	})
}

// TestGuideBookOnlyWith looks at the settings that apply only beside a value of another one.
func TestGuideBookOnlyWith(t *testing.T) {
	pages := generatedPages(t)
	found := false
	for _, it := range catalog.All() {
		for _, s := range it.Settings {
			for page, line := range map[string]string{
				"items/" + it.ID:   lineWith(pages["items/"+it.ID].Markdown, "| `--"+s.Flag+"` |"),
				"commands/install": lineWith(part(pages["commands/install"].Markdown, "Options"), "| `--"+s.Flag+"` |"),
			} {
				if s.OnlyWith == nil {
					if strings.Contains(line, "Only with") {
						t.Errorf("%s: --%s needs no other option: %s", page, s.Flag, line)
					}
					continue
				}
				found = true
				wants(t, page, line, " Only with `--"+s.OnlyWith.Key+" "+s.OnlyWith.Value+"`.")
			}
		}
	}
	if !found {
		t.Error("no item has such a setting: the test checks nothing")
	}
	named := catalog.Item{Settings: []catalog.Setting{{Key: "mode", Flag: "set-mode"}}}
	if got := onlyWith(named, catalog.Setting{OnlyWith: &config.Setting{Key: "mode", Value: "x"}}); got != " Only with `--set-mode x`." {
		t.Errorf("onlyWith names the key instead of the option: %q", got)
	}
}

func TestGuideBookItems(t *testing.T) {
	b, pages := guideBookOf(t, book.English), generatedPages(t)
	for _, it := range catalog.All() {
		g := pages["items/"+it.ID]
		md := g.Markdown
		scope := "`--project <dir>`"
		if it.UserOnly {
			scope = "It cannot be installed for one repository."
		}
		if !strings.HasPrefix(md, "## Facts and how to install it\n") || strings.Contains(md, sentence(it.Description)) {
			t.Errorf("%s: the facts do not start with their heading, or hold the description", it.ID)
		}
		wants(t, it.ID, md, "**When to use it:** "+sentence(it.WhenToUse),
			"\nagi install "+it.ID+"\n", "\nagi uninstall "+it.ID+"\n")
		wants(t, it.ID, lineWith(md, "**Scope:**"), scope)
		runtimes := it.Runtimes
		if runtimes == nil {
			runtimes = tiers.Runtimes
		}
		for _, r := range runtimes {
			wants(t, it.ID, lineWith(md, "**Runtimes:**"), tiers.RuntimeLabels[r])
		}
		for _, s := range it.Settings {
			line := lineWith(md, "| `--"+s.Flag+"` |")
			wants(t, it.ID, line, sentence(s.Message))
			if s.Default != "" {
				wants(t, it.ID, line, "| `"+s.Default+"` |")
			}
			for _, choice := range s.Choices {
				wants(t, it.ID, line, "`"+choice+"`")
			}
		}
		if it.ID == config.LadderItem { // it has flags of its own instead of Settings
			for _, name := range app.LadderFlags {
				wants(t, it.ID, md, "| `--"+name+"` | `<")
			}
			wants(t, it.ID, lineWith(md, "| `--min-lines` |"), "default 350")
		}
		owns := lineWith(md, "**Commands:**")
		for _, c := range commands.All() {
			if slices.Contains(c.Owners, it.ID) {
				wants(t, it.ID, owns, "[`"+agiPrefix(c)+c.Name+"`](../commands/"+c.Name+".md)")
			}
		}
		p, ok := b.Find(book.Items, it.ID)
		if !ok {
			t.Errorf("%s: no page", it.ID)
			continue
		}
		alone, err := book.New(fstest.MapFS{}, g)
		if err != nil {
			t.Fatal(err)
		}
		facts, summary := alone.Pages[0].XHTML, html.EscapeString(plain(it.Description))
		if p.Draft {
			if p.XHTML != "<p>"+summary+"</p>\n"+facts {
				t.Errorf("%s: the draft is not its summary and then the facts", it.ID)
			}
			continue
		}
		// The same ids as alone: no heading of the page collides with one of the facts.
		if own, ok := strings.CutSuffix(p.XHTML, facts); !ok || own == "" || strings.Contains(p.XHTML, summary) {
			t.Errorf("%s: the page is not its own text and then the facts", it.ID)
		}
	}
	if p, ok := b.Find(book.Items, "bypass-permissions"); !ok || !strings.HasPrefix(p.XHTML, `<h2 id="the-risk">`) {
		t.Error("bypass-permissions does not start with the risk")
	}
}

func TestGuideBookWords(t *testing.T) {
	agent := regexp.MustCompile(`(?i)the user\b|yourself|loaded skill|run it freely|skill says|an agent does not|do not run`)
	for name, g := range generatedPages(t) {
		if found := agent.FindString(g.Title + "\n" + g.Summary + "\n" + g.Markdown); found != "" {
			t.Errorf("%s: says %q", name, found)
		}
	}

	var sources []string
	commands.Walk(func(_ string, c commands.Command) { sources = append(sources, c.Summary, c.When) })
	for _, c := range commands.All() {
		r := registry[c.Name]
		sources = append(sources, r.flags)
		for _, l := range r.usage {
			sources = append(sources, unwrap(l.text))
		}
		if r.ownArgs {
			options, _, _ := cobraOptions(r.build())
			for _, o := range options {
				sources = append(sources, o.texts...)
			}
		}
	}
	for _, it := range catalog.All() {
		sources = append(sources, it.Title, it.Description, it.WhenToUse)
		for _, s := range it.Settings {
			sources = append(sources, s.Message)
			for _, h := range s.Hints {
				sources = append(sources, h)
			}
		}
	}
	for _, r := range forPeople {
		if !slices.ContainsFunc(sources, func(s string) bool { return strings.Contains(unwrap(s), r.from) }) {
			t.Errorf("no text has %q", r.from)
		}
	}

	for key := range optionTexts {
		command, option, ok := strings.Cut(key, " ")
		if !ok {
			command, option = "", key
		}
		if option == "--version" || option == "--help" {
			continue
		}
		at := slices.IndexFunc(commands.All(), func(c commands.Command) bool { return c.Name == command })
		if at < 0 || !slices.Contains(requiredOptions(commands.All()[at]), option) {
			t.Errorf("%q names no option of a command", key)
		}
	}
}

func TestGuideBookSubcommandWithoutUsage(t *testing.T) {
	md := generatedPages(t)["commands/plan"].Markdown
	wants(t, "plan", md, "```text\nagi run plan repo allow-secret <file>\n```")
}

func TestGuideBookEmptyCatalog(t *testing.T) {
	if _, err := guideBook(nil); err == nil {
		t.Error("no error without items")
	}
}

func TestGuideBookStatic(t *testing.T) {
	contentEnv(t)
	empty := guideBookOf(t, book.English)
	home := contentEnv(t)
	t.Setenv("XDG_CONFIG_HOME", home)
	saveInstalls(t, "", "prd", "statusline")
	if !reflect.DeepEqual(empty, guideBookOf(t, book.English)) {
		t.Error("the book depends on the saved configuration")
	}
	for _, p := range empty.Pages {
		if strings.Contains(p.Title+p.Summary+p.XHTML, version.Version) {
			t.Errorf("%s/%s: has the version of agi", p.Section, p.Name)
		}
	}
}

func TestGuideBookProse(t *testing.T) {
	for in, want := range map[string]string{
		"role is read | explore | ux; done":   "role is `read`, `explore` or `ux`; done",
		"(--product <id>=<name> repeats)":     "(`--product <id>=<name>` repeats)",
		"in .plans/<MM-yyyy>/<name>: a plan":  "in `.plans/<MM-yyyy>/<name>`: a plan",
		"asks (or takes --to) if":             "asks (or takes `--to`) if",
		"keep `<a> | b` and saas_scope [x]":   "keep `<a> | b` and saas\\_scope \\[x\\]",
		"an agent-config 0.26 install.":       "an agent-config install.",
		"a PRD (PRD-<PRODUCT>-NNN).":          "a PRD (`PRD-<PRODUCT>-NNN`).",
		"push to --to upstream|origin, later": "push to `--to upstream|origin`, later",
	} {
		if got := prose(in); got != want {
			t.Errorf("prose(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"to add": "To add.", "`x` runs": "`x` runs.", "macOS: ok": "macOS: ok.", "where?": "Where?"} {
		if got := sentence(in); got != want {
			t.Errorf("sentence(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGuideBookFlagSection(t *testing.T) {
	options, notes := parseFlagSection("Flags:\n" +
		"  --tracks <tracks> a | b\n" +
		"  --verify \"<command>\"  one command\n" +
		"                        and more\n" +
		"  -v, --version / -h, --help\n" +
		"  Without it, a note\n" +
		"  on two lines.")
	want := []guideOption{
		{names: []string{"--tracks"}, value: "<tracks>", text: "a | b"},
		{names: []string{"--verify"}, value: `"<command>"`, text: "one command and more"},
		{names: []string{"-v", "--version"}},
		{names: []string{"-h", "--help"}},
	}
	if !reflect.DeepEqual(options, want) {
		t.Errorf("options = %q", options)
	}
	if !slices.Equal(notes, []string{"Without it, a note on two lines."}) {
		t.Errorf("notes = %q", notes)
	}
}

func TestGuideBookOptionValue(t *testing.T) {
	for _, tc := range []struct{ name, text, want string }{
		{"--port", "serve --port=<n>", "<n>"},
		{"--epub", "guide [--epub[=<file>]]", "<file>"},
		{"--to", "publish [--to upstream|origin]", "upstream|origin"},
		{"--model", "--model <runtime>:<tier>=<id>, for", "<runtime>:<tier>=<id>"},
		{"--plan", "--plans <x> --plan; no value", ""},
	} {
		if got := optionValue(tc.name, tc.text); got != tc.want {
			t.Errorf("optionValue(%s, %q) = %q, want %q", tc.name, tc.text, got, tc.want)
		}
	}
}

func TestGuideBookOptionWithoutText(t *testing.T) {
	r := registration{usage: []usageLine{{form: "nope [--odd]"}}}
	_, _, err := commandOptions(commands.Command{Name: "nope"}, r, nil)
	if err == nil {
		t.Fatal("no error")
	}
	wants(t, "nope", err.Error(), "nope", "--odd", "optionTexts")
}
