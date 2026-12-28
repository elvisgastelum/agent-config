package all_test

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/commands"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/jsonc"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

// pendingCommandTexts are the items whose texts still name item commands without `run`; IPT-45
// updates them. Remove an id when its texts are done, and delete the list when it is empty. Only
// old names are excused: an unknown or foreign command always fails.
var pendingCommandTexts = []string{
	"model-ladder", "kaneo", "prd", "sprint", "t3-code-integration", "fix-claude-code-permissions",
}

// The kinds of problem a command in a text can have.
const (
	unknownCommand = "unknown"
	oldName        = "old name"
	foreignCommand = "foreign"
)

// mention is one command found in a text. A kind of "" means the command is right as written,
// though it may still be foreign to the item that says it, which only the caller knows.
type mention struct {
	kind, detail string
	written      string
	owners       []string // nil for core commands, which every item may name
	line         string
}

// problem is what is wrong with the mention in a text of the owners, with its kind; both are ""
// for a fine one.
func (m mention) problem(owners []string) (kind, text string) {
	if m.kind != "" {
		return m.kind, fmt.Sprintf("%s: %q%s", m.kind, m.written, m.detail)
	}
	if m.owners != nil && !slices.ContainsFunc(m.owners, func(o string) bool { return slices.Contains(owners, o) }) {
		return foreignCommand, fmt.Sprintf("%s: %q belongs to %s", foreignCommand, m.written, strings.Join(m.owners, ", "))
	}
	return "", ""
}

// checkCommands returns one problem for each bad command in text, a text of the owners.
func checkCommands(text string, owners []string) []string {
	var out []string
	for _, m := range scanCommands(text) {
		if _, p := m.problem(owners); p != "" {
			out = append(out, p)
		}
	}
	return out
}

var (
	// programName also matches after a path, and before the quote that closes a quoted path.
	programName = regexp.MustCompile(`(?:^|[^A-Za-z0-9_.-])((?:agi|agent-config|model-ladder)(?:\.exe)?["']?[ \t]+)`)
	backticks   = regexp.MustCompile("`+")
	commandEnd  = regexp.MustCompile(`\n| \| |&&|;`)
	plainWord   = regexp.MustCompile(`^[a-z][a-z-]*$`)
)

// scanCommands finds the commands a markdown text names. Fence lines and inline code spans are
// code; the rest is prose, where a program name is often just the product's name.
func scanCommands(text string) []mention {
	var out []mention
	fenced := false
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fenced = !fenced
			continue
		}
		parts := []string{line}
		if !fenced {
			parts = backticks.Split(line, -1)
		}
		for i, part := range parts {
			// `\|` is how a markdown table writes a pipe.
			part = strings.ReplaceAll(part, `\|`, "|")
			code := fenced || i%2 == 1
			var found []mention
			for _, at := range programName.FindAllStringSubmatchIndex(part, -1) {
				found = append(found, judge(part[at[2]:], commandWords(part[at[3]:]), code)...)
			}
			if code {
				found = append(found, judgeBare(commandWords(strings.TrimSpace(part)))...)
			}
			for _, m := range found {
				m.line = line
				out = append(out, m)
			}
		}
	}
	return out
}

// commandWords splits the first command of s into words. A word that ends a clause ends the
// command too, so that the prose after it is not read as a subcommand.
func commandWords(s string) []string {
	if at := commandEnd.FindStringIndex(s); at != nil {
		s = s[:at[0]]
	}
	var out []string
	for _, w := range strings.Fields(s) {
		clean := strings.TrimRight(w, `.,:;!?)]}*"'`)
		if strings.HasPrefix(w, `"`) || strings.HasPrefix(w, "'") {
			clean = w // a quoted value is an argument, keep its quote to say so
		}
		if clean == "" {
			break
		}
		out = append(out, clean)
		if clean != w && strings.ContainsAny(w[len(w)-1:], ".,:!?)") {
			break
		}
	}
	return out
}

// skipOptions drops the options before a command, with the value of those that take one.
func skipOptions(words []string) []string {
	for len(words) > 0 && strings.HasPrefix(words[0], "-") {
		takesValue := words[0] == "--project" || words[0] == "--plan"
		words = words[1:]
		if !takesValue || len(words) == 0 {
			continue
		}
		// A placeholder or a quoted value may hold blanks.
		end := map[byte]string{'<': ">", '"': `"`, '\'': "'"}[words[0][0]]
		for end != "" && len(words) > 1 && !strings.HasSuffix(words[0][1:], end) {
			words = words[1:]
		}
		words = words[1:]
	}
	return words
}

// alternatives are the words that `new|import` or `<read|edit>` stands for, and the word itself
// otherwise. Anything that is no plain word, such as a placeholder or a value, is left out.
func alternatives(word string) []string {
	if strings.Contains(word, "|") {
		word = strings.Trim(word, "<>{}()[]")
	}
	return slices.DeleteFunc(strings.Split(word, "|"), func(w string) bool { return !plainWord.MatchString(w) })
}

func isItemCommand(name string) bool {
	_, c, _, ok := commands.Find([]string{name})
	return ok && !c.Core() && name != commands.Run
}

// judge checks the words after a program name. written is the text from the program on.
func judge(written string, words []string, code bool) []mention {
	words = skipOptions(words)
	if len(words) == 0 {
		return nil
	}
	if !code && words[0] != commands.Run && !slices.ContainsFunc(alternatives(words[0]), isItemCommand) {
		return nil
	}
	return judgeCommand(shorten(written), words)
}

// judgeBare checks code that starts with a command without the program name. A lone word such as
// `plan` is a table or a skill, not a command.
func judgeBare(words []string) []mention {
	if len(words) < 2 {
		return nil
	}
	if words[0] == commands.Run {
		if !slices.ContainsFunc(alternatives(words[1]), isItemCommand) {
			return nil // such as `run make`
		}
		return judgeCommand(strings.Join(words, " "), words)
	}
	if !isItemCommand(words[0]) {
		return nil
	}
	_, c, _, _ := commands.Find(words[:1])
	isSub := func(w string) bool {
		return slices.ContainsFunc(c.Subs, func(s commands.Command) bool { return s.Name == w })
	}
	if len(c.Subs) > 0 && !slices.ContainsFunc(alternatives(words[1]), isSub) {
		return nil
	}
	return judgeCommand(strings.Join(words, " "), words)
}

// judgeCommand checks a command line that starts at the command or at `run`.
func judgeCommand(written string, words []string) []mention {
	under := words[0] == commands.Run
	if under {
		words = skipOptions(words[1:])
	}
	if len(words) == 0 {
		return nil
	}
	var out []mention
	for _, name := range alternatives(words[0]) {
		args := []string{name}
		if under {
			args = []string{commands.Run, name}
		}
		// Find answers `run` itself, with the word left over, for what is no item command.
		path, c, _, ok := commands.Find(args)
		if !ok || under && path == commands.Run {
			out = append(out, mention{kind: unknownCommand, detail: ", no such command", written: written})
			continue
		}
		m := mention{written: written, owners: c.Owners}
		if !under && !c.Core() {
			// Find takes the short form, which the cli only knows to refuse.
			out = append(out, mention{kind: oldName, detail: ", write it under `run`", written: written})
		}
		out = append(out, m)
		if len(c.Subs) == 0 || len(words) < 2 {
			continue
		}
		for _, sub := range alternatives(words[1]) {
			if !slices.ContainsFunc(c.Subs, func(s commands.Command) bool { return s.Name == sub }) {
				out = append(out, mention{kind: unknownCommand, detail: ", no subcommand " + sub, written: written})
			}
		}
	}
	return out
}

// shorten cuts a command as written to where it ends, for messages.
func shorten(s string) string {
	if at := commandEnd.FindStringIndex(s); at != nil {
		s = s[:at[0]]
	}
	if words := strings.Fields(s); len(words) > 4 {
		s = strings.Join(words[:4], " ")
	}
	return strings.TrimSpace(s)
}

// renderedText is one text of an item, and where it comes from.
type renderedText struct{ where, text string }

// opTexts are the texts an op writes that may name a command.
func opTexts(op manifest.Op) []renderedText {
	var out []renderedText
	add := func(field, text string) {
		if strings.HasSuffix(op.Path, ".toml") {
			text = strings.NewReplacer(`\\`, `\`, `\n`, "\n", `\"`, `"`).Replace(text)
		}
		if text != "" {
			out = append(out, renderedText{op.Path + " " + field, text})
		}
	}
	add("content", op.Content)
	add("label", op.Label)
	add("frontmatter", op.FrontmatterValue)
	add("conflict", op.Conflict)
	var walk func(v *jsonc.Value)
	walk = func(v *jsonc.Value) {
		if v == nil {
			return
		}
		add("value", v.Str)
		for _, item := range v.Items {
			walk(item)
		}
		for _, member := range v.Members {
			walk(member.Value)
		}
	}
	walk(op.Value)
	if op.Command != "" {
		line := strings.Join(append([]string{op.Command}, op.Args...), " ")
		// An exec-form entry may run a shim, whose arguments are what follows `agi`.
		base := strings.TrimSuffix(op.Command[strings.LastIndexAny(op.Command, `/\`)+1:], ".exe")
		if op.Args != nil && base == "agi" {
			line = "agi " + strings.Join(op.Args, " ")
		}
		add("command", "`"+line+"`")
	}
	return out
}

// settingVariants are the settings to render an item with: its defaults, then one for every other
// choice of every setting.
func settingVariants(t *testing.T, item catalog.Item) []config.Settings {
	var base config.Settings
	for _, s := range item.Settings {
		value := s.Default
		if value == "" && s.Choices != nil {
			value = s.Choices[0]
		}
		if value == "" {
			// A URL is the only kind of setting without a default or choices so far.
			var ok bool
			if value, ok = s.Normalize("https://kaneo.example.com"); !ok {
				t.Fatalf("%s: no valid value for the setting %s", item.ID, s.Key)
			}
		}
		base.Set(s.Key, value)
	}
	out := []config.Settings{base}
	for _, s := range item.Settings {
		for _, choice := range s.Choices {
			if current, _ := base.Get(s.Key); choice != current {
				variant := slices.Clone(base)
				variant.Set(s.Key, choice)
				out = append(out, variant)
			}
		}
	}
	return out
}

// commandFailure is one bad command in the texts of an item.
type commandFailure struct{ item, kind, message string }

// commandTexts renders every text of the items, alone and together, and returns their bad
// commands, each line once per item. A line belongs to the item whose presence brings it up, so
// that a section composed into another item's text is the composer's.
func commandTexts(t *testing.T, items []catalog.Item) []commandFailure {
	home := t.TempDir()
	p := paths.New(map[string]string{"HOME": home, "USERPROFILE": home}, paths.Current(), nil)
	var every []string
	for _, item := range items {
		every = append(every, item.ID)
	}
	var out []commandFailure
	seen := map[string]bool{}
	scanned := map[string][]mention{}
	// check reports the text's bad commands; attribute says whose a line is, "" to skip it, and
	// which owners may be named there.
	check := func(runtime tiers.Runtime, r renderedText, attribute func(line string) (string, []string)) {
		mentions, ok := scanned[r.text]
		if !ok {
			mentions = scanCommands(r.text)
			scanned[r.text] = mentions
		}
		for _, m := range mentions {
			item, owners := attribute(m.line)
			if item == "" {
				continue
			}
			kind, p := m.problem(owners)
			key := item + "\x00" + p + "\x00" + m.line
			if p == "" || seen[key] {
				continue
			}
			seen[key] = true
			excerpt := []rune(strings.TrimSpace(m.line))
			if len(excerpt) > 160 {
				excerpt = append(excerpt[:160], '…')
			}
			out = append(out, commandFailure{item, kind, fmt.Sprintf("%s (%s) %s\n\t%s\n\t%s", item, runtime, r.where, p, string(excerpt))})
		}
	}

	variants := map[string][]config.Settings{}
	for _, x := range items {
		variants[x.ID] = settingVariants(t, x)
		own := func(string) (string, []string) { return x.ID, []string{x.ID} }
		texts := []renderedText{{"title", x.Title}, {"description", x.Description}}
		for _, s := range x.Settings {
			for _, text := range append([]string{s.Message, s.Placeholder, s.Default}, s.Choices...) {
				texts = append(texts, renderedText{"setting " + s.Key, text})
			}
		}
		for _, r := range texts {
			check("-", r, own)
		}
	}

	for _, project := range []string{"", t.TempDir()} {
		for _, runtime := range tiers.Runtimes {
			var here []catalog.Item
			for _, item := range items {
				if item.Supports(runtime) && (project == "" || !item.UserOnly) {
					here = append(here, item)
				}
			}
			entry := func(item catalog.Item, settings config.Settings) config.Entry {
				return config.Entry{Item: item.ID, Project: project, Runtimes: []tiers.Runtime{runtime}, Settings: settings}
			}
			// render returns x's texts with the entries installed, x's own first.
			render := func(x catalog.Item, entries ...config.Entry) []renderedText {
				cfg := config.Default()
				cfg.Catalog = entries
				var texts []renderedText
				for _, op := range x.Ops(catalog.Context{Paths: p, Config: cfg}, entries[0], runtime) {
					texts = append(texts, opTexts(op)...)
				}
				return texts
			}
			for _, x := range here {
				alone := map[string]bool{}
				for _, settings := range variants[x.ID] {
					for _, r := range render(x, entry(x, settings)) {
						for _, line := range strings.Split(r.text, "\n") {
							alone[line] = true
						}
						check(runtime, r, func(string) (string, []string) { return x.ID, []string{x.ID} })
					}
				}
				self := entry(x, variants[x.ID][0])
				together := []config.Entry{self}
				paired := map[string]bool{}
				for _, y := range here {
					if y.ID == x.ID {
						continue
					}
					together = append(together, entry(y, variants[y.ID][0]))
					for _, settings := range variants[y.ID] {
						for _, r := range render(x, self, entry(y, settings)) {
							for _, line := range strings.Split(r.text, "\n") {
								paired[line] = true
							}
							check(runtime, r, func(line string) (string, []string) {
								if alone[line] {
									return x.ID, []string{x.ID}
								}
								return y.ID, []string{x.ID, y.ID}
							})
						}
					}
				}
				for _, r := range render(x, together...) {
					check(runtime, r, func(line string) (string, []string) {
						// Lines of the smaller sets were judged there, with fewer owners.
						if alone[line] || paired[line] {
							return "", nil
						}
						return x.ID, every
					})
				}
			}
		}
	}
	return out
}

func TestCommandTexts(t *testing.T) {
	t.Cleanup(catalog.SetChannel("experimental"))
	items := catalog.All()
	old := map[string]bool{}
	for _, f := range commandTexts(t, items) {
		if f.kind == oldName && slices.Contains(pendingCommandTexts, f.item) {
			old[f.item] = true
			continue
		}
		t.Error(f.message)
	}
	for _, id := range pendingCommandTexts {
		if !slices.ContainsFunc(items, func(i catalog.Item) bool { return i.ID == id }) {
			t.Errorf("pending entry %q is not in the catalog", id)
		} else if !old[id] {
			t.Errorf("stale pending entry %q, remove it", id)
		}
	}
}

// TestCommandTextsReportsAnItem runs the whole check on made-up items: planning names a command
// that does not exist and one of the sprint item, and brief composes an old name into its text.
func TestCommandTextsReportsAnItem(t *testing.T) {
	planning := catalog.Item{ID: "planning", Ops: func(ctx catalog.Context, _ config.Entry, _ tiers.Runtime) []manifest.Op {
		text := "Run `agi run nosuch`.\nRun `agi run sprint next`.\nRun `agi run plan progress`."
		if len(ctx.Config.Catalog) > 1 {
			text += "\nRun `agi run delegate read x` or `agi plan new`."
		}
		return []manifest.Op{{Kind: manifest.KindFile, Path: "SKILL.md", Content: text}}
	}}
	brief := catalog.Item{ID: "brief", Ops: func(catalog.Context, config.Entry, tiers.Runtime) []manifest.Op { return nil }}
	var got []string
	for _, f := range commandTexts(t, []catalog.Item{planning, brief}) {
		got = append(got, f.item+" "+f.kind)
	}
	want := []string{"planning " + unknownCommand, "planning " + foreignCommand, "brief " + oldName}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestCheckCommands(t *testing.T) {
	planningOwner := []string{"planning"}
	for _, c := range []struct {
		text string
		want []string // the kind of each problem
	}{
		{"`agi run plan new feature x \"r\"` and `agi run query --plan <id> \"SELECT 1\"`", nil},
		{"`agi run`, `agi run <command>`, `agi`, `agi --help`, `agi run plan`, `agi run plan ...`", nil},
		{"`agi catalog --json`, `agi --json status`, `/usr/local/bin/agi run plan progress`, `agi.exe doctor`", nil},
		{"agi adds the tables, and the agent-config picker does agi's work", nil},
		{"Read `plan`, `sprint`, `company.remote` and `run make`; run the agi catalog", nil},
		{"agi run plan, then go on", nil},
		{"git clone x/agent-config && cd agent-config && make", nil},

		{"`agi nosuch`", []string{unknownCommand}},
		{"`agent-config run nosuch`", []string{unknownCommand}},
		{"`agi run catalog`", []string{unknownCommand}},
		{"`agi run plan nosuch`", []string{unknownCommand}},
		{"`agi run plan new|nosuch`", []string{unknownCommand}},
		{`| agi run plan new\|nosuch |`, []string{unknownCommand}},
		{"`agi run <plan|nosuch>`", []string{unknownCommand}},
		{"`agi --json --project <main checkout root> run nosuch`", []string{unknownCommand}},
		{"`agi run sprint next`", []string{foreignCommand}},
		{"`agi plan new x`", []string{oldName}},
		{"`agent-config plan progress`", []string{oldName}},
		{"`model-ladder query \"x\"`", []string{oldName}},
		{"run agi plan new first", []string{oldName}},
		{`"/home/x/agi" plan progress`, []string{oldName}},
		{"```sh\ncd x && agi plan progress | head\n```", []string{oldName}},
		{"```\nplan import --plan x\n```", []string{oldName}},
		{"`query --plan x`, `hook planning-guard`", []string{oldName, oldName}},
		{"`delegate read`", []string{oldName, foreignCommand}},
		{"`run sprint next`", []string{foreignCommand}},
		{"`agi run plan new; agi plan new`", []string{oldName}},
	} {
		var got []string
		for _, p := range checkCommands(c.text, planningOwner) {
			kind, _, _ := strings.Cut(p, ":")
			got = append(got, kind)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("checkCommands(%q) = %v, want %v", c.text, checkCommands(c.text, planningOwner), c.want)
		}
	}
}
