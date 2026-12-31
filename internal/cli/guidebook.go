package cli

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/commands"
	"github.com/elvisgastelum/agent-config/internal/guide/book"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// GuideBook is the whole guide for people in the language: the embedded pages and what agi generates. It reads
// static data only, so every machine gets the same book.
func GuideBook(lang book.Lang) (*book.Book, error) {
	english, err := guideBook(catalog.All())
	if err != nil || lang == book.English {
		return english, err
	}
	generated, err := guideGenerated(catalog.All())
	if err != nil {
		return nil, err
	}
	texts, err := loadGuideCatalog(lang)
	if err != nil {
		return nil, err
	}
	return book.Translate(english, lang, book.Translations(), texts.translate(english, generated)...)
}

func guideBook(items []catalog.Item) (*book.Book, error) {
	if len(items) == 0 {
		return nil, errors.New("the catalog is empty: import internal/items/all")
	}
	generated, err := guideGenerated(items)
	if err != nil {
		return nil, err
	}
	return book.New(book.Pages(), generated...)
}

// guideGenerated is one page for each command a person runs, one for those a runtime runs, and the
// facts of each item.
func guideGenerated(items []catalog.Item) ([]book.Generated, error) {
	var out []book.Generated
	var runtimeRun []commands.Command
	all := commandOrder()
	for i, c := range all {
		if c.RuntimeRun {
			runtimeRun = append(runtimeRun, c)
			continue
		}
		markdown, err := commandMarkdown(c, registry[c.Name], items)
		if err != nil {
			return nil, err
		}
		summary := plain(c.Summary)
		if c.Name == "install" { // the text of the table is about the command without an item
			summary = "Add an item, or write the files of your installed ones again."
		}
		out = append(out, book.Generated{
			Section: book.Commands, Name: c.Name, Title: agiPrefix(c) + c.Name,
			Summary: summary, Order: i + 1, Markdown: markdown,
		})
	}
	if len(runtimeRun) > 0 {
		out = append(out, runtimePage(runtimeRun, len(all)+1))
	}
	for _, it := range items {
		out = append(out, book.Generated{
			Section: book.Items, Name: it.ID, Title: it.Title,
			Summary: plain(it.Description), Markdown: itemFacts(it),
		})
	}
	return out, nil
}

// commandOrder is the commands as the menu of the guide lists them: those of agi, `agi run`, and those
// under it, each group in the order of the table.
func commandOrder() []commands.Command {
	group := func(c commands.Command) int {
		switch {
		case c.Name == commands.Run:
			return 1
		case !c.Core():
			return 2
		}
		return 0
	}
	all := commands.All()
	slices.SortStableFunc(all, func(a, b commands.Command) int { return group(a) - group(b) })
	return all
}

// forPeople rewords the texts that speak to an agent. Each from reads as after unwrap.
var forPeople = []struct{ from, to string }{
	{"when no loaded skill tells how to do it with agi", "to look something up about agi in the terminal"},
	{"when you cannot start a ladder agent yourself", "to hand one task to a ladder agent from a terminal or a script"},
	{"; for agents that cannot spawn subagents (", " ("},
	{"when the user wants a PRD gone", "when you no longer want a PRD"},
	{"when the user wants a sprint page gone", "when you no longer want a sprint page"},
	{"only when the user asks", "when the plan repo holds many old event files of a plan"},
	{"never yourself: a person runs it", "when the secret scan stops a text that is no secret"},
	{"before an agi command that no loaded skill gives", "you want your coding agent to know the commands of agi"},
	{"the session runs in T3 Code: delegate, ask and show with its tools", "your sessions run in T3 Code and should use its tools to delegate, ask and show"},
	{"remove it and restore what it replaced", "remove everything that agi installed and restore what it replaced"},
	{"re-apply the saved catalog items", "write the files of all your installed items again"},
	// The guide calls the program agi everywhere.
	{"what agent-config installed", "what agi installed"},
	{"all of agent-config", "everything that agi installed"},
	{"update agent-config itself", "update agi itself"},
	{"needs agent-config and", "needs agi and"},
	// Short forms that agi takes but its command check does not know, so they are not written as code.
	{"`agi i`", "agi i"},
	{"`agent-config update` and `agi u`", "agent-config update and agi u"},
	// Below the table, "either flag" would point at nothing.
	{"Without either flag, `remote", "Without a password option, `remote"},
}

func people(text string) string {
	text = unwrap(text)
	for _, r := range forPeople {
		text = strings.ReplaceAll(text, r.from, r.to)
	}
	return text
}

var (
	codeSpan = regexp.MustCompile("`[^`]*`")
	// In running text: a list `a | b`, an option with its value, or a word that holds <...>.
	proseCode = regexp.MustCompile(`([A-Za-z0-9,.-]+(?: \| [A-Za-z0-9,.-]+)+)` +
		`|(--[a-z][a-z0-9-]*(?:[ =](?:<[^\s()\[\];,]*|[a-z0-9-]+(?:\|[a-z0-9-]+)+))?)` +
		`|([^\s()]*<[^<>\s]*>[^\s()]*)`)
	markdownEscape = strings.NewReplacer(`\`, `\\`, `*`, `\*`, `_`, `\_`, `[`, `\[`, `]`, `\]`, `<`, `\<`, `>`, `\>`)
)

// prose is the text as Markdown for running text.
func prose(text string) string {
	text = releaseInText.ReplaceAllString(people(text), "agent-config")
	var b strings.Builder
	at := 0
	for _, span := range codeSpan.FindAllStringIndex(text, -1) {
		b.WriteString(proseWords(text[at:span[0]]) + text[span[0]:span[1]])
		at = span[1]
	}
	b.WriteString(proseWords(text[at:]))
	return b.String()
}

// proseWords is prose for a text without backticks.
func proseWords(text string) string {
	var b strings.Builder
	at := 0
	for _, m := range proseCode.FindAllStringSubmatchIndex(text, -1) {
		start, end := m[0], m[1]
		word := text[start:end]
		// The punctuation around it stays outside the code.
		cut := strings.TrimRight(word, ",.;:)")
		core := strings.TrimLeft(cut, "(")
		start += len(cut) - len(core)
		end -= len(word) - len(cut)
		code := "`" + core + "`"
		if m[2] >= 0 {
			code = orList(quoted(strings.Split(core, " | ")))
		}
		b.WriteString(markdownEscape.Replace(text[at:start]) + code)
		at = end
	}
	b.WriteString(markdownEscape.Replace(text[at:]))
	return b.String()
}

// capital gives the text a capital first letter, unless the first word has one further on, as macOS does.
func capital(text string) string {
	r, n := utf8.DecodeRuneInString(text)
	first, _, _ := strings.Cut(text, " ")
	if n == 0 || strings.IndexFunc(first, unicode.IsUpper) > 0 {
		return text
	}
	return string(unicode.ToUpper(r)) + text[n:]
}

// stopped ends the text with one full stop, unless it asks or exclaims.
func stopped(text string) string {
	text = strings.TrimRight(strings.TrimSpace(text), ".")
	if text == "" || strings.HasSuffix(text, "?") || strings.HasSuffix(text, "!") {
		return text
	}
	return text + "."
}

func sentence(text string) string { return stopped(capital(prose(text))) }

// plain is the text as a sentence without Markdown, for a title or a summary.
func plain(text string) string {
	text = releaseInText.ReplaceAllString(people(text), "agent-config")
	return stopped(capital(strings.ReplaceAll(text, "`", "")))
}

func cell(text string) string { return strings.ReplaceAll(text, "|", `\|`) }

func tableRow(cells ...string) string {
	for i, c := range cells {
		cells[i] = cell(c)
	}
	return "| " + strings.Join(cells, " | ") + " |\n"
}

func tableHead(names ...string) string {
	return tableRow(names...) + strings.Repeat("| --- ", len(names)) + "|\n"
}

func code(text string) string {
	if text == "" {
		return ""
	}
	return "`" + text + "`"
}

func itemLink(id string) string { return "[`" + id + "`](../items/" + id + ".md)" }

func commandLink(c commands.Command) string {
	return "[`" + agiPrefix(c) + c.Name + "`](../commands/" + c.Name + ".md)"
}

func itemLinks(ids []string) string {
	links := make([]string, len(ids))
	for i, id := range ids {
		links[i] = itemLink(id)
	}
	return orList(links)
}

// guideOption is one row of an options table: the text is Markdown.
type guideOption struct {
	names       []string
	value, text string
}

// runtimeIDs is what --runtime takes.
var runtimeIDs = func() string {
	ids := make([]string, len(tiers.Runtimes))
	for i, r := range tiers.Runtimes {
		ids[i] = string(r)
	}
	return orList(quoted(ids))
}()

// optionTexts are our own texts, by "<command> --<option>", or by the option alone for every
// command. They win over every other source.
var optionTexts = map[string]struct{ value, text string }{
	"delegate --runtime": {"<id>", "The runtime that runs the agent: " + runtimeIDs + " (default: the one that `AGENT_CONFIG_RUNTIME` names, else Claude Code " +
		"when you run it there, else the first one of your model ladder, else the first one that agi finds on this computer)"},
	"install --runtime":      {"<id>", "Install the item only for this runtime: " + runtimeIDs + " (repeatable; default: the saved ones, else those that agi finds)"},
	"install --yes":          {"", "Apply without asking"},
	"uninstall --yes":        {"", "Uninstall without asking"},
	"uninstall --project":    {"<dir>", "Remove the copy that is installed in this repository, not the one of your user scope"},
	"uninstall --runtime":    {"<id>", "Remove it only from this runtime: " + runtimeIDs + " (repeatable; default: all)"},
	"finish-upgrade --yes":   {"", "Take over without asking"},
	"self-update --yes":      {"", "Update or restore without asking"},
	"self-update --checkout": {"<path>", "With `--branch`: takes the branch from a local git checkout"},
	"self-update --pre":      {"", "The same as `--channel development`"},
	"self-update --stable":   {"", "The same as `--channel stable`"},
	"--version":              {"", "Print the version of agi"},
	"--help":                 {"", "Show the help"},
}

var (
	optionName = regexp.MustCompile(`--[a-z][a-z0-9-]*`)
	// A line of a flag section that describes one option.
	flagLine = regexp.MustCompile(`^  (?:(-[a-z]), )?(--[a-z][a-z0-9-]*)(?: ([<"]\S*))?(?:\s+(.*))?$`)
	// An option that a usage text describes, with its text.
	usageOption = regexp.MustCompile(`(?m)(?:^|; )(--[a-z][a-z0-9-]*)(?: (<[^>]*>[^\s;]*|[a-z0-9-]+(?:\|[a-z0-9-]+)+))?[ \t]+([^;\n]*)`)
)

// optionValue is what is written after the option in the first text that has a value for it.
func optionValue(name string, texts ...string) string {
	re := regexp.MustCompile(regexp.QuoteMeta(name) + `(?:\[?=| )("<[^>]*>"|<[^>]*>[^\s\[\]);,]*|[a-z][a-z0-9-]*(?:\|[a-z][a-z0-9-]*)+)`)
	for _, t := range texts {
		if m := re.FindStringSubmatch(t); m != nil {
			return m[1]
		}
	}
	return ""
}

// parseFlagSection reads the options of a flag section, their texts as written, and its notes.
func parseFlagSection(section string) (options []guideOption, notes []string) {
	inOption, inNote := false, false
	for _, line := range strings.Split(section, "\n") {
		parts := []string{line}
		// `-v, --version / -h, --help` is two options on one line.
		if strings.HasPrefix(line, "  -") && strings.Contains(line, " / -") {
			parts = strings.Split(strings.TrimPrefix(line, "  "), " / ")
			for i := range parts {
				parts[i] = "  " + parts[i]
			}
		}
		for _, part := range parts {
			m := flagLine.FindStringSubmatch(part)
			switch {
			case m != nil:
				names := []string{m[2]}
				if m[1] != "" {
					names = []string{m[1], m[2]}
				}
				options = append(options, guideOption{names: names, value: m[3], text: m[4]})
				inOption, inNote = true, false
			case inOption && strings.HasPrefix(part, "   "):
				last := &options[len(options)-1]
				last.text += " " + strings.TrimSpace(part)
			case strings.HasPrefix(part, "  "):
				if inNote {
					notes[len(notes)-1] += " " + strings.TrimSpace(part)
				} else {
					notes = append(notes, strings.TrimSpace(part))
				}
				inOption, inNote = false, true
			default:
				inOption, inNote = false, false
			}
		}
	}
	return options, notes
}

// cobraOption is an option that a cobra command or its subcommands define.
type cobraOption struct {
	bool  bool
	paths []string // of the subcommands that have it, "" for the command itself
	texts []string // the usage of each
}

// cobraOptions walks the cobra tree of the command: its options, their names in the order found, and
// the Use of every command.
func cobraOptions(root *cobra.Command) (options map[string]*cobraOption, names, uses []string) {
	options = map[string]*cobraOption{}
	var walk func(path string, cmd *cobra.Command)
	walk = func(path string, cmd *cobra.Command) {
		uses = append(uses, cmd.Use)
		cmd.LocalFlags().VisitAll(func(f *pflag.Flag) {
			if f.Name == "help" {
				return
			}
			name := "--" + f.Name
			o := options[name]
			if o == nil {
				o = &cobraOption{bool: f.Value.Type() == "bool"}
				options[name], names = o, append(names, name)
			}
			o.paths, o.texts = append(o.paths, path), append(o.texts, f.Usage)
		})
		for _, sub := range cmd.Commands() {
			walk(strings.TrimSpace(path+" "+sub.Name()), sub)
		}
	}
	walk("", root)
	return options, names, uses
}

// text says what the option does, by subcommand when subcommands have it.
func (o *cobraOption) text(command string) string {
	if len(o.paths) == 1 && o.paths[0] == "" {
		return sentence(o.texts[0])
	}
	var usages []string
	paths := map[string][]string{}
	for i, u := range o.texts {
		if paths[u] == nil {
			usages = append(usages, u)
		}
		p := o.paths[i]
		if p == "" {
			p = command
		}
		paths[u] = append(paths[u], p)
	}
	groups := make([]string, len(usages))
	for i, u := range usages {
		groups[i] = "For " + andList(quoted(paths[u])) + ": " + stopped(prose(u))
	}
	return strings.Join(groups, " ")
}

func andList(words []string) string {
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}

// commandOptions is the rows of the options table of the command, and the notes of its flag section.
func commandOptions(c commands.Command, r registration, items []catalog.Item) ([]guideOption, []string, error) {
	var usage, texts []string
	for _, l := range r.usage {
		usage = append(usage, l.form, unwrap(l.text))
		texts = append(texts, unwrap(l.text))
	}
	cobraTree, cobraNames, uses := map[string]*cobraOption{}, []string(nil), []string(nil)
	// The other commands bind the global flags to every command, so their cobra flags say nothing.
	if r.ownArgs {
		cobraTree, cobraNames, uses = cobraOptions(r.build())
	}
	section, notes := parseFlagSection(r.flags)
	if c.Name == "install" {
		notes = append(notes, "Without an item, `--runtime` and the options of `model-ladder` install that item too, and agi then re-applies all saved items.")
	}

	// The names, in the order of the rows.
	names := optionName.FindAllString(r.flags, -1)
	for _, u := range usage {
		names = append(names, optionName.FindAllString(u, -1)...)
	}
	names = append(names, cobraNames...)
	only := map[string][]string{"self-update": updateOnlyFlags, "delegate": delegateOnlyFlags, "fix-claude-code": fixOnlyFlags}
	for _, n := range only[c.Name] {
		names = append(names, "--"+n)
	}

	sources := map[string]guideOption{}
	add := func(name, value, text string) {
		if _, ok := sources[name]; !ok && strings.TrimSpace(text) != "" {
			sources[name] = guideOption{value: value, text: text}
		}
	}
	valueTexts := append(append(slices.Clone(usage), uses...), installFlagSections())
	for _, name := range cobraNames {
		o := cobraTree[name]
		value := ""
		if !o.bool {
			value = optionValue(name, valueTexts...)
			if value == "" {
				value = "<value>"
			}
		}
		add(name, value, o.text(c.Name))
	}
	if c.Name == "install" {
		for _, it := range items {
			for _, s := range it.Settings {
				name := "--" + s.Flag
				value := optionValue(name, valueTexts...)
				if value == "" {
					value = "<value>"
				}
				unset := "else `" + s.Default + "`"
				if s.Default == "" {
					unset = "else one found on this computer, else agi asks in a terminal; outside one, you have to give the option"
				}
				add(name, value, "For the item "+itemLink(it.ID)+": "+sentence(s.Message)+onlyWith(it, s)+" "+
					stopped(settingValues(s))+" Default: the saved one, "+unset+".")
			}
		}
		ladder, _ := parseFlagSection(ladderFlagSection)
		for _, o := range ladder {
			add(o.names[0], o.value, "For the item "+itemLink("model-ladder")+": "+stopped(prose(o.text)))
		}
	}
	for _, o := range section {
		add(o.names[len(o.names)-1], o.value, sentence(o.text))
	}
	for _, t := range texts {
		for _, m := range usageOption.FindAllStringSubmatch(t, -1) {
			add(m[1], m[2], sentence(m[3]))
		}
	}
	json, _ := parseFlagSection(flagJSON)
	add(json[0].names[0], json[0].value, sentence(json[0].text))

	row := func(name string) (guideOption, error) {
		o, found := sources[name]
		own, ok := optionTexts[c.Name+" "+name]
		if !ok {
			own, ok = optionTexts[name]
		}
		if ok {
			o, found = guideOption{value: own.value, text: stopped(own.text)}, true
		}
		if !found {
			return o, fmt.Errorf("guide: the option %s of the command %s has no text: add it to optionTexts", name, c.Name)
		}
		o.names = []string{name}
		return o, nil
	}
	var rows []guideOption
	seen := map[string]bool{"--version": true, "--help": true}
	for _, name := range names {
		if seen[name] {
			continue
		}
		seen[name] = true
		o, err := row(name)
		if err != nil {
			return nil, nil, err
		}
		rows = append(rows, o)
	}
	last := []string{"--help"}
	if slices.Contains(names, "--version") {
		last = []string{"--version", "--help"}
	}
	for _, name := range last {
		o, err := row(name)
		if err != nil {
			return nil, nil, err
		}
		short := map[string]string{"--version": "-v", "--help": "-h"}[name]
		o.names = []string{short, name}
		rows = append(rows, o)
	}
	return rows, notes, nil
}

func optionTable(rows []guideOption) string {
	b := tableHead("Option", "Value", "What it does")
	for _, o := range rows {
		b += tableRow(strings.Join(quoted(o.names), ", "), code(o.value), o.text)
	}
	return b
}

// subcommand is a subcommand at any depth, by its words after the command.
type subcommand struct {
	path string
	commands.Command
}

// visibleSubs is the subcommands of the command that are not gone, with their owners.
func visibleSubs(c commands.Command) []subcommand {
	var out []subcommand
	commands.Walk(func(path string, sub commands.Command) {
		words := strings.Fields(strings.TrimPrefix(path, commands.Run+" "))
		if len(words) < 2 || words[0] != c.Name || sub.Gone {
			return
		}
		out = append(out, subcommand{strings.Join(words[1:], " "), sub})
	})
	return out
}

func readsOrWrites(c commands.Command, subs []subcommand) string {
	switch {
	case len(subs) > 0:
		return "It depends on the subcommand, see [Subcommands](#subcommands)."
	case c.Name == commands.Run:
		return "Alone it only lists. With a command after it, it does what that command does."
	case c.Name == commands.Guide:
		return "It only reads. With `--epub` it writes one file, the EPUB."
	case c.Access == commands.Reads:
		return "It only reads."
	case c.Access == commands.WritesPlans:
		return "It may write plans, in `.plans` or in the plan repo of your team."
	case c.Access == commands.WritesPages:
		return "It writes pages of the plan repo of your team and shares them."
	}
	return "It may write: files, settings or a git repository."
}

func dryRun(c commands.Command, subs []subcommand) string {
	if c.DryRun {
		return "`--dry-run` shows what it would do and changes nothing."
	}
	var with []string
	for _, s := range subs {
		if s.DryRun {
			with = append(with, s.path)
		}
	}
	if len(with) == 0 {
		return "None."
	}
	they := "they"
	if len(with) == 1 {
		they = "it"
	}
	return "Only for " + andList(quoted(with)) + ": `--dry-run` shows what " + they + " would do and changes nothing."
}

func needs(c commands.Command) string {
	if c.Core() {
		return "Nothing else: it is part of agi."
	}
	s := "The item " + itemLinks(c.Owners)
	if len(c.Owners) > 1 {
		s += "; one of them is enough"
	}
	return s + "."
}

// usageOfAll is the usage lines of the command, with one for each subcommand that only its cobra command describes.
func usageOfAll(c commands.Command, r registration, subs []subcommand) []usageLine {
	lines := usageLines(r)
	if !r.ownArgs {
		return lines
	}
	root := r.build()
	for _, s := range subs {
		cmd, rest, err := root.Find(strings.Fields(s.path))
		if err != nil || len(rest) > 0 || cmd.HasSubCommands() {
			continue
		}
		form := c.Name + " " + s.path
		if !slices.ContainsFunc(lines, func(l usageLine) bool { return strings.HasPrefix(l.form+" ", form+" ") }) {
			_, args, _ := strings.Cut(cmd.Use, " ")
			lines = append(slices.Clip(lines), usageLine{form: strings.TrimSpace(form + " " + args), text: s.Summary})
		}
	}
	return lines
}

func commandMarkdown(c commands.Command, r registration, items []catalog.Item) (string, error) {
	rows, notes, err := commandOptions(c, r, items)
	if err != nil {
		return "", err
	}
	subs := visibleSubs(c)
	// The site and the EPUB show the summary above this text.
	var b strings.Builder
	if c.Unavailable {
		b.WriteString("It is not available yet: this agi only says so.\n\n")
	}
	fmt.Fprintf(&b, "- **When to use it:** %s\n- **Reads or writes:** %s\n- **Dry run:** %s\n- **Needs:** %s\n",
		sentence(c.When), readsOrWrites(c, subs), dryRun(c, subs), needs(c))
	b.WriteString("\n## Usage\n\n")
	for _, l := range usageOfAll(c, r, subs) {
		b.WriteString(fenced(agiPrefix(c)+l.form) + "\n")
		text := unwrap(l.text)
		if r.ownArgs {
			// The table has the texts of the flags instead, so such a line is only prose that wraps there.
			text = strings.ReplaceAll(text, "\n", " ")
		} else if at := strings.Index("\n"+text, "\n--"); at >= 0 {
			text = text[:max(at-1, 0)] // the table has the lines of options
		}
		if text = strings.TrimRight(text, ";,"); text != "" {
			b.WriteString(sentence(text) + "\n\n")
		}
	}
	b.WriteString("## Options\n\n" + optionTable(rows))
	for _, n := range notes {
		b.WriteString("\n" + sentence(n) + "\n")
	}
	if len(subs) > 0 {
		b.WriteString("\n## Subcommands\n\n" + tableHead("Subcommand", "What it does", "When to use it", "Reads or writes"))
		for _, s := range subs {
			what := sentence(s.Summary)
			if len(s.Owners) < len(c.Owners) {
				what += " Needs the item " + itemLinks(s.Owners) + "."
			}
			if s.Unavailable {
				what += unavailableSuffix
			}
			b.WriteString(tableRow(code(s.path), what, sentence(s.When), subAccess(s.Command)))
		}
	}
	return b.String(), nil
}

// subAccess is the access of a subcommand in a table.
func subAccess(c commands.Command) string {
	if slices.ContainsFunc(c.Subs, func(s commands.Command) bool { return !s.Gone }) {
		return "depends on its subcommand"
	}
	s := "may write"
	switch c.Access {
	case commands.Reads:
		s = "only reads"
	case commands.WritesPlans:
		s = "writes plans"
	case commands.WritesPages:
		s = "writes the plan repo"
	}
	if c.DryRun {
		s += "; has `--dry-run`"
	}
	return s
}

// runtimePage is the one page of the commands that only a runtime runs.
func runtimePage(list []commands.Command, order int) book.Generated {
	labels := make([]string, len(tiers.Runtimes))
	for i, r := range tiers.Runtimes {
		labels[i] = tiers.RuntimeLabels[r]
	}
	markdown := "You never run these commands by hand. A runtime is the program your coding agent runs in: " + orList(labels) +
		". It starts them from a hook, a setting or an MCP entry that agi wrote when you installed an item.\n\n" +
		tableHead("Command", "What it does", "Who runs it", "Comes with")
	var names []string
	for _, c := range list {
		names = append(names, c.Name)
		markdown += tableRow(code(agiPrefix(c)+c.Name), sentence(c.Summary), sentence(c.When), itemLinks(c.Owners))
	}
	return book.Generated{
		Section: book.Commands, Name: "runtime", Aliases: names, Order: order, Markdown: markdown,
		Title: "Commands a runtime runs", Summary: "Commands that a coding agent program starts by itself",
	}
}

// settingValues says what the setting takes.
func settingValues(s catalog.Setting) string {
	switch {
	case s.Choices == nil:
		return "A value like " + code(s.Placeholder)
	case len(s.Hints) == 0:
		return orList(quoted(s.Choices))
	}
	values := make([]string, len(s.Choices))
	for i, c := range s.Choices {
		values[i] = code(c)
		if hint := s.Hints[c]; hint != "" {
			values[i] += ": " + prose(hint)
		}
	}
	return strings.Join(values, "; ")
}

// onlyWith says which other option of the item the setting needs, "" when it needs none.
func onlyWith(it catalog.Item, s catalog.Setting) string {
	if s.OnlyWith == nil {
		return ""
	}
	flag := s.OnlyWith.Key
	for _, other := range it.Settings {
		if other.Key == flag {
			flag = other.Flag
			break
		}
	}
	return " Only with `--" + flag + " " + s.OnlyWith.Value + "`."
}

func settingDefault(s catalog.Setting) string {
	if s.Default == "" {
		return "none"
	}
	return code(s.Default)
}

// itemFacts is what goes below the text of the page of the item. The description is not in it: agents
// read that one, and a page without a text of its own shows it as its summary.
func itemFacts(it catalog.Item) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## Facts and how to install it\n\nagi writes this part itself, so it always matches this version. "+
		"The [scope](../start/glossary.md#scope) is where the item counts, and a [runtime](../start/glossary.md#runtime) "+
		"is a coding agent it works in.\n\n- **Name in commands:** `%s`\n- **When to use it:** %s\n", it.ID, sentence(it.WhenToUse))
	if m := it.EffectiveMaturity(); m != catalog.MaturityStable {
		fmt.Fprintf(&b, "- **Channel:** It needs the %s channel.\n", m)
	}
	scope := "Your user scope, or one repository with `--project <dir>`."
	if it.UserOnly {
		scope = "Your user scope: it works in every project of yours. It cannot be installed for one repository."
	}
	runtimes := itemRuntimes(it)
	labels := make([]string, len(runtimes))
	for i, r := range runtimes {
		labels[i] = tiers.RuntimeLabels[r]
	}
	var owned []string
	for _, c := range commands.All() {
		if !slices.Contains(c.Owners, it.ID) {
			continue
		}
		link := commandLink(c)
		if c.RuntimeRun {
			link += " (a runtime runs it)"
		}
		if c.Unavailable {
			link += unavailableSuffix
		}
		owned = append(owned, link)
	}
	list := "None."
	if len(owned) > 0 {
		list = strings.Join(owned, ", ")
	}

	// The ladder has flags of its own instead of Settings.
	var table string
	if it.ID == "model-ladder" {
		ladder, _ := parseFlagSection(ladderFlagSection)
		for i := range ladder {
			ladder[i].text = sentence(ladder[i].text)
		}
		table = optionTable(ladder)
	} else if len(it.Settings) > 0 {
		table = tableHead("Option", "What it sets", "Values", "Default")
		for _, s := range it.Settings {
			table += tableRow(code("--"+s.Flag), sentence(s.Message)+onlyWith(it, s), settingValues(s), settingDefault(s))
		}
	}
	settings := "None."
	if table != "" {
		settings = "Give them to `agi install " + it.ID + "`. Without one, agi keeps the value it saved or finds on this computer, " +
			"and else takes the default."
		if slices.ContainsFunc(it.Settings, func(s catalog.Setting) bool { return s.Default == "" }) {
			settings += " With no default, it asks in a terminal; outside one, you have to give the option."
		}
	}
	fmt.Fprintf(&b, "- **Scope:** %s\n- **Runtimes:** %s.\n- **Commands:** %s\n- **Settings:** %s\n",
		scope, andList(labels), list, settings)
	if table != "" {
		b.WriteString("\n" + table)
	}
	fmt.Fprintf(&b, "\nInstall it, or remove it again:\n\n```sh\nagi install %s\nagi uninstall %s\n```\n\n", it.ID, it.ID)
	b.WriteString("In a terminal, `agi install` shows its plan and `agi uninstall` says how many changes it would undo, " +
		"and both ask before they go on. Outside a terminal both need `--yes`. With `--dry-run` they only show what they would do.")
	if len(runtimes) > 1 {
		b.WriteString(" `--runtime <id>` limits either to some runtimes.")
	}
	b.WriteString("\n")
	return b.String()
}
