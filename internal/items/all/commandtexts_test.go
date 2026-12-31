package all_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/commandtext"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/jsonc"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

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
	scanned := map[string][]commandtext.Mention{}
	// check reports the text's bad commands; attribute says whose a line is, "" to skip it, and
	// which owners may be named there.
	check := func(runtime tiers.Runtime, r renderedText, attribute func(line string) (string, []string)) {
		mentions, ok := scanned[r.text]
		if !ok {
			mentions = commandtext.Scan(r.text)
			scanned[r.text] = mentions
		}
		for _, m := range mentions {
			item, owners := attribute(m.Line)
			if item == "" {
				continue
			}
			kind, p := m.Problem(owners)
			key := item + "\x00" + p + "\x00" + m.Line
			// The guide's skill lists the commands of every item on purpose.
			listing := item == config.GuideItem && kind == commandtext.ForeignCommand
			if p == "" || seen[key] || listing {
				continue
			}
			seen[key] = true
			excerpt := []rune(strings.TrimSpace(m.Line))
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
		texts := []renderedText{{"title", x.Title}, {"description", x.Description}, {"when to use", x.WhenToUse}}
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
				for _, e := range entries {
					item, _ := catalog.Lookup(e.Item)
					for _, s := range item.Settings { // those that are saved elsewhere than in the entry
						if value, ok := e.Settings.Get(s.Key); ok && s.Store != nil {
							s.Store(&cfg, e.Project, value)
						}
					}
				}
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
	for _, f := range commandTexts(t, catalog.All()) {
		t.Error(f.message)
	}
}

// TestCommandTextsReportsAnItem runs the whole check on made-up items: planning names a command
// that does not exist and one of the sprint item, brief composes an old name into its text, and
// commit says when to use it with a command that does not exist.
func TestCommandTextsReportsAnItem(t *testing.T) {
	planning := catalog.Item{ID: "planning", Ops: func(ctx catalog.Context, _ config.Entry, _ tiers.Runtime) []manifest.Op {
		text := "Run `agi run nosuch`.\nRun `agi run sprint next`.\nRun `agi run plan progress`."
		if slices.ContainsFunc(ctx.Config.Catalog, func(e config.Entry) bool { return e.Item == "brief" }) {
			text += "\nRun `agi run delegate read x` or `agi plan new`."
		}
		return []manifest.Op{{Kind: manifest.KindFile, Path: "SKILL.md", Content: text}}
	}}
	brief := catalog.Item{ID: "brief", Ops: func(catalog.Context, config.Entry, tiers.Runtime) []manifest.Op { return nil }}
	commit := catalog.Item{ID: "commit", WhenToUse: "Run `agi run nosuch`", Ops: brief.Ops}
	var got []string
	for _, f := range commandTexts(t, []catalog.Item{planning, brief, commit}) {
		got = append(got, f.item+" "+f.kind)
	}
	want := []string{"commit " + commandtext.UnknownCommand, "planning " + commandtext.UnknownCommand, "planning " + commandtext.ForeignCommand, "brief " + commandtext.OldName}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestCommandTextsExemptsTheGuide: the guide may name the commands of other items, but no unknown
// command or old name, and another item with the same foreign command is still reported.
func TestCommandTextsExemptsTheGuide(t *testing.T) {
	item := func(id, text string) catalog.Item {
		return catalog.Item{ID: id, Ops: func(catalog.Context, config.Entry, tiers.Runtime) []manifest.Op {
			return []manifest.Op{{Kind: manifest.KindFile, Path: id + ".md", Content: text}}
		}}
	}
	items := []catalog.Item{
		item(config.GuideItem, "Run `agi run nosuch`.\nRun `agi plan new`.\nRun `agi run sprint next`."),
		item("commit", "Run `agi run sprint next`."),
	}
	var got []string
	for _, f := range commandTexts(t, items) {
		got = append(got, f.item+" "+f.kind)
	}
	want := []string{config.GuideItem + " " + commandtext.UnknownCommand, config.GuideItem + " " + commandtext.OldName, "commit " + commandtext.ForeignCommand}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
