package cli

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

// TestGuideTexts keeps the translations of the generated pages in step with what agi generates.
func TestGuideTexts(t *testing.T) {
	generated, err := guideGenerated(catalog.All())
	if err != nil {
		t.Fatal(err)
	}
	english := guideBookOf(t, book.English)
	for _, lang := range book.Langs()[1:] {
		c, err := loadGuideCatalog(lang)
		if err != nil {
			t.Fatal(err)
		}
		c.translate(english, generated)
		file := "internal/cli/guide." + string(lang) + ".yaml"
		for _, text := range c.missing {
			t.Errorf("%s has no translation of this text. Add it, or add the text with an empty `to` when you do not speak the language:\n%s", file, text)
		}
		for text, to := range c.texts {
			if !c.used[text] {
				t.Errorf("%s: agi does not use this text anymore, remove it:\n%s", file, text)
			}
			if to != "" && !reflect.DeepEqual(codeOf(text), codeOf(to)) {
				t.Errorf("%s: the translation has other code or links than the English text:\n%s\n%s", file, text, to)
			}
			// A text can be a cell of a table, which these end.
			if strings.ContainsAny(strings.ReplaceAll(to, `\|`, ""), "|\n") {
				t.Errorf("%s: write a | as \\| and no line break in a translation:\n%s", file, to)
			}
		}
	}
}

// codeOf is the code and the link targets of a text, sorted.
func codeOf(text string) []string {
	return slices.Sorted(slices.Values(codeOrTarget.FindAllString(text, -1)))
}

func TestGuideBookInEachLanguage(t *testing.T) {
	english := guideBookOf(t, book.English)
	for _, lang := range book.Langs() {
		b := guideBookOf(t, lang)
		if b.Lang != lang || len(b.Pages) != len(english.Pages) {
			t.Errorf("%s: a book in %s with %d pages, want %d", lang, b.Lang, len(b.Pages), len(english.Pages))
		}
		for _, fault := range book.Check(b) {
			t.Errorf("%s: %s", lang, fault)
		}
	}
	if _, err := GuideBook("fr-FR"); err == nil {
		t.Error("no error for a language without texts")
	}
}

func TestGuideCatalogTranslates(t *testing.T) {
	c, err := parseGuideCatalog("texts", []byte(`
- {en: Usage, to: Uso}
- {en: "Works with", to: "Funciona con"}
- {en: "Needs:", to: "Necesita:"}
- {en: "nothing", to: "nada"}
- {en: "Reads `+"`x`"+`.", to: "Lee `+"`x`"+`."}
- {en: Marked, to: ""}
- {en: Never used, to: Nunca}
`))
	if err != nil {
		t.Fatal(err)
	}
	english := &book.Book{Pages: []book.Page{{Section: book.Items, Name: "own", Title: "O"}, {Section: book.Items, Name: "draft", Draft: true}}}
	got := c.translate(english, []book.Generated{
		{Section: book.Items, Name: "own", Title: "Usage", Summary: "Never used", Markdown: "Usage\n"},
		{Section: book.Items, Name: "draft", Title: "Usage", Summary: "Usage", Markdown: "Marked\n"},
		{Section: book.Commands, Name: "x", Title: "agi run x", Summary: "Usage", Aliases: []string{"y"},
			Markdown: "## Works with\n\nUsage\n\n| Usage | `x` |\n|---|---|\n| — | Reads `x`. |\n\n- **Needs:** nothing\n- Marked\n- **Needs:** New text\n\n```sh\nUsage\n```\n"}})
	want := []book.Generated{
		{Section: book.Items, Name: "own", Title: "Usage", Summary: "Never used", Markdown: "Uso\n"},
		{Section: book.Items, Name: "draft", Title: "Uso", Summary: "Uso", Markdown: "Marked\n", Outdated: true},
		{Section: book.Commands, Name: "x", Title: "agi run x", Summary: "Uso", Aliases: []string{"y"}, Outdated: true,
			Markdown: "## Funciona con {#works-with}\n\nUso\n\n| Uso | `x` |\n|---|---|\n| — | Lee `x`. |\n\n- **Necesita:** nada\n- Marked\n- **Necesita:** New text\n\n```sh\nUsage\n```\n"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if !slices.Equal(c.missing, []string{"New text"}) || c.used["Never used"] || !c.used["Marked"] {
		t.Errorf("missing %q, used %v", c.missing, c.used)
	}
}

func TestGuideCatalogRefused(t *testing.T) {
	for name, tt := range map[string]struct{ text, want string }{
		"no YAML":       {"- {", "texts: "},
		"another field": {"- {en: a, es: b}", "field es not found"},
		"twice":         {"- {en: a, to: b}\n- {en: a, to: c}", `"a" stands twice`},
		"no English":    {"- {to: b}", "is empty"},
	} {
		if _, err := parseGuideCatalog("texts", []byte(tt.text)); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: error %v, want %q", name, err, tt.want)
		}
	}
}
