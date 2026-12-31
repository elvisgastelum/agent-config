package book_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

// english are the files of a small English guide.
func english() map[string]string {
	return map[string]string{
		"items/a.md":             page("2", "## Set up\n\n`agi install` [x](../items/b.md#use) [y](https://x.y)\n\n![d](a.svg)\n\n## Set up\n\nz\n"),
		"items/a.questions.yaml": questions,
		"items/a.svg":            goodSVG,
		"items/b.md":             page("1", "## Use\n\nx\n"),
		"items/d.md":             draft,
	}
}

// translation are its files in Spanish. SOURCE stands for the name of the English page.
func translation() map[string]string {
	return map[string]string{
		"es-MX/items/a.md": "---\ntitle: Tt\nsummary: Ss\nsource: SOURCE\n---\n" +
			"## Otra {#set-up-1}\n\nz\n\n## Instalar {#set-up}\n\n[y](https://x.y) [x](../items/b.md#use) `agi install`\n\n![dd](a.svg)\n",
		"es-MX/items/a.questions.yaml": strings.Replace(questions, "Q?", "¿P?", 1),
		"es-MX/items/a.svg":            strings.Replace(goodSVG, ">t<", ">tt<", 1),
		"es-MX/items/b.md":             "---\ntitle: Tb\nsummary: Sb\nsource: SOURCE\n---\n## Usar {#use}\n\nx\n",
	}
}

func generatedEnglish() []book.Generated {
	return []book.Generated{generated(book.Items, "a", "## Facts\n\nf\n"), generated(book.Commands, "install", "x\n")}
}

func generatedSpanish() []book.Generated {
	command := generated(book.Commands, "install", "equis\n")
	command.Title = "Gg"
	return []book.Generated{generated(book.Items, "a", "## Datos {#facts}\n\nd\n"), command}
}

// translate builds the Spanish book. It writes the name of each English page for SOURCE, which it gets
// from the faults of a book without it.
func translate(t *testing.T, en, es map[string]string) (*book.Book, error) {
	t.Helper()
	b := build(t, en, generatedEnglish()...)
	files := map[string]string{}
	for name, text := range es {
		files[name] = text
	}
	named := regexp.MustCompile("^es-MX/(\\S+): .*`source: ([0-9a-f]{12})`")
	first, err := book.Translate(b, book.Spanish, folder(files), generatedSpanish()...)
	if err != nil {
		return nil, err
	}
	for _, fault := range book.Check(first) {
		if m := named.FindStringSubmatch(fault); m != nil {
			files["es-MX/"+m[1]] = strings.Replace(files["es-MX/"+m[1]], "SOURCE", m[2], 1)
		}
	}
	return book.Translate(b, book.Spanish, folder(files), generatedSpanish()...)
}

func TestTranslate(t *testing.T) {
	b, err := translate(t, english(), translation())
	if err != nil {
		t.Fatal(err)
	}
	if faults := book.Check(b); len(faults) > 0 {
		t.Errorf("Check = %q, want none", faults)
	}
	if b.Lang != book.Spanish || len(b.Pages) != 4 {
		t.Fatalf("%s with %d pages", b.Lang, len(b.Pages))
	}
	var order []string
	for _, p := range b.Pages {
		order = append(order, p.Name)
	}
	if got := strings.Join(order, " "); got != "b d a install" {
		t.Errorf("order = %s, want that of the English pages", got)
	}
	a := find(t, b, book.Items, "a")
	if a.Title != "Tt" || a.Summary != "Ss" || a.Lang != book.Spanish || a.Outdated || a.Questions[0].Question != "¿P?" ||
		!strings.Contains(string(a.Files[0].Data), ">tt<") {
		t.Errorf("a = %+v", a)
	}
	for _, want := range []string{`<h2 id="set-up">Instalar</h2>`, `<h2 id="facts">Datos</h2>`} {
		if !strings.Contains(a.XHTML, want) {
			t.Errorf("a has no %s: %s", want, a.XHTML)
		}
	}
	if d := find(t, b, book.Items, "d"); d.Lang != book.English || !d.Draft {
		t.Errorf("the draft = %+v, want the English one", d)
	}
	if c := find(t, b, book.Commands, "install"); c.Title != "Gg" || c.XHTML != "<p>equis</p>\n" || c.Draft {
		t.Errorf("install = %+v", c)
	}
}

// A page that is not translated, or is older than the English one, never breaks the guide of a reader.
func TestTranslateBehind(t *testing.T) {
	const alone = "---\noutdated: true\n---\n"
	marked := strings.Replace(translation()["es-MX/items/b.md"], "source: SOURCE", "source: aaaaaaaaaaaa\noutdated: true", 1)
	for _, c := range []struct {
		name, text     string // of es-MX/items/b.md, "" for no file
		lang           book.Lang
		outdated       bool
		title, problem string // a part of the one fault, "" for none
	}{
		{"no file", "", book.English, false, "T", "es-MX/items/b.md: the page is not translated: write it, or add"},
		{"marked without a text", alone, book.English, false, "T", ""},
		{"older", strings.Replace(translation()["es-MX/items/b.md"], "SOURCE", "aaaaaaaaaaaa", 1), book.Spanish, true, "Tb", "es-MX/items/b.md: the English page is not"},
		{"marked as older", marked, book.Spanish, true, "Tb", ""},
		{"marked and other headings", strings.Replace(marked, "## Usar {#use}", "## Usar", 1), book.Spanish, true, "Tb", ""},
		{"up to date and marked", strings.Replace(translation()["es-MX/items/b.md"], "source:", "outdated: true\nsource:", 1), book.Spanish, true, "Tb", "remove `outdated: true`"},
	} {
		t.Run(c.name, func(t *testing.T) {
			es := translation()
			delete(es, "es-MX/items/a.md") // it links to the heading
			delete(es, "es-MX/items/a.questions.yaml")
			delete(es, "es-MX/items/a.svg")
			es["es-MX/items/a.md"] = alone
			es["es-MX/items/b.md"] = c.text
			if c.text == "" {
				delete(es, "es-MX/items/b.md")
			}
			en := build(t, english(), generatedEnglish()...)
			if c.name == "up to date and marked" {
				es["es-MX/items/b.md"] = strings.Replace(c.text, "SOURCE", sourceOf(t, en), 1)
			}
			b, err := book.Translate(en, book.Spanish, folder(es), generatedSpanish()...)
			if err != nil {
				t.Fatal(err)
			}
			if p := find(t, b, book.Items, "b"); p.Lang != c.lang || p.Outdated != c.outdated || p.Title != c.title || p.XHTML == "" {
				t.Errorf("b = %+v", p)
			}
			got := book.Check(b)
			if c.problem == "" && len(got) > 0 || c.problem != "" && (len(got) != 1 || !strings.Contains(got[0], c.problem)) {
				t.Errorf("Check = %q, want %q", got, c.problem)
			}
		})
	}
}

// sourceOf is what a translation of items/b.md names.
func sourceOf(t *testing.T, en *book.Book) string {
	t.Helper()
	b, err := book.Translate(en, book.Spanish, folder(map[string]string{
		"es-MX/items/a.md": "---\noutdated: true\n---\n", "es-MX/items/b.md": translation()["es-MX/items/b.md"]}), generatedSpanish()...)
	if err != nil {
		t.Fatal(err)
	}
	return regexp.MustCompile("[0-9a-f]{12}").FindString(strings.Join(book.Check(b), " "))
}

// What a translation names changes with every text of the English page, and with nothing else.
func TestSourceOfAPage(t *testing.T) {
	fault := func(change func(en map[string]string)) string {
		en := english()
		change(en)
		b, err := book.Translate(build(t, en), book.Spanish, folder(translation()))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range book.Check(b) {
			if strings.HasPrefix(f, "es-MX/items/a.md: the English page is not") {
				return f
			}
		}
		t.Fatal("no fault names the source")
		return ""
	}
	edit := func(name, from, to string) func(map[string]string) {
		return func(en map[string]string) {
			if !strings.Contains(en[name], from) {
				t.Fatalf("%s has no %q", name, from)
			}
			en[name] = strings.Replace(en[name], from, to, 1)
		}
	}
	before := fault(func(map[string]string) {})
	for name, change := range map[string]func(map[string]string){
		"title":    edit("items/a.md", "title: T", "title: U"),
		"summary":  edit("items/a.md", "summary: S", "summary: U"),
		"text":     edit("items/a.md", "z\n", "y\n"),
		"question": edit("items/a.questions.yaml", "Q?", "R?"),
		"diagram":  edit("items/a.svg", ">t<", ">u<"),
	} {
		if fault(change) == before {
			t.Errorf("a change of the %s does not show", name)
		}
	}
	if fault(edit("items/a.md", "order: 2", "order: 3\n")) != before {
		t.Error("the order of the page shows")
	}
}

func TestTranslationFaults(t *testing.T) {
	for _, c := range []struct {
		name, file, from, to string
		want                 string // a part of the one fault of Check
	}{
		{"heading id", "a.md", "{#set-up}", "{#instalar}", "es-MX/items/a.md: the headings, as their level and id, are [2#facts 2#instalar 2#set-up-1], but [2#facts 2#set-up 2#set-up-1] in English"},
		{"heading level", "a.md", "## Instalar", "### Instalar", "es-MX/items/a.md: the headings"},
		{"link", "a.md", "[y](https://x.y) ", "", "es-MX/items/a.md: the links and images"},
		{"questions", "a.questions.yaml", "", "", "es-MX/items/a.md: the right answers of the questions are [], but [1/2] in English"},
		{"right answer", "a.questions.yaml", "{text: a, correct: true, explanation: e}\n    - {text: b, explanation: e}",
			"{text: b, explanation: e}\n    - {text: a, correct: true, explanation: e}", "the right answers of the questions are [2/2]"},
		{"command", "a.md", "`agi install`", "`agi nope`", "es-MX/items/a.md:12: unknown"},
		{"diagram title", "a.svg", ">tt<", "> <", "es-MX/items/a.svg: the svg element needs"},
	} {
		es := translation()
		name := "es-MX/items/" + c.file
		if c.from == "" {
			delete(es, name)
		} else if es[name] = strings.Replace(es[name], c.from, c.to, 1); es[name] == translation()[name] {
			t.Fatalf("%s: %s has no %q", c.name, name, c.from)
		}
		b, err := translate(t, english(), es)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got := book.Check(b); len(got) != 1 || !strings.Contains(got[0], c.want) {
			t.Errorf("%s: Check = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestTranslateErrors(t *testing.T) {
	const front = "---\ntitle: T\nsummary: S\nsource: x\n"
	for _, c := range []struct{ name, file, text, want string }{
		{"no English page", "items/z.md", front + "---\nx", "es-MX/items/z.md: the English guide has no page"},
		{"a page of a draft", "items/d.md", front + "---\nx", "es-MX/items/d.md: the English guide has no page"},
		{"order", "items/b.md", front + "order: 1\n---\nx", "es-MX/items/b.md:5: field order"},
		{"no text", "items/b.md", front + "---\n", "es-MX/items/b.md: the page has no text: write it, or add `outdated: true`"},
		{"no title", "items/b.md", "---\nsummary: S\nsource: x\n---\nx", "es-MX/items/b.md: the title"},
		{"a title without a text", "items/b.md", front + "outdated: true\n---\n", "a page without text takes only `outdated: true`"},
		{"more than an id", "items/b.md", front + "---\n## H {#use .big}\n", "es-MX/items/b.md:6: a heading takes an id"},
		{"commands", "commands/install.md", front + "---\nx", "es-MX/commands: only the folders"},
	} {
		b, err := book.Translate(build(t, english()), book.Spanish, folder(map[string]string{"es-MX/" + c.file: c.text}))
		if b != nil || err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Translate = %v, %v, want an error with %q", c.name, b, err, c.want)
		}
	}
	if _, err := book.Translate(build(t, english()), "xx", folder(translation())); err == nil {
		t.Error("a language without a folder gives no error")
	}
}
