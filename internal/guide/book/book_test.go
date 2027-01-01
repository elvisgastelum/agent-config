package book_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/elvisgastelum/agent-config/internal/catalog"
	"github.com/elvisgastelum/agent-config/internal/guide/book"
	"github.com/elvisgastelum/agent-config/internal/guide/cards"
	"github.com/elvisgastelum/agent-config/internal/guide/workflows"
	_ "github.com/elvisgastelum/agent-config/internal/items/all"
)

// folder is a pages folder of made-up files, by path.
func folder(files map[string]string) fstest.MapFS {
	out := fstest.MapFS{}
	for name, text := range files {
		out[name] = &fstest.MapFile{Data: []byte(text)}
	}
	return out
}

// page is the file of a page with the order and the text.
func page(order, text string) string {
	return "---\ntitle: T\nsummary: S\norder: " + order + "\n---\n" + text
}

const (
	draft     = "---\ntitle: T\nsummary: S\norder: 1\ndraft: true\n---\n"
	goodSVG   = `<svg xmlns="http://www.w3.org/2000/svg"><title>t</title><desc>d</desc></svg>`
	questions = `- question: Q?
  answers:
    - {text: a, correct: true, explanation: e}
    - {text: b, explanation: e}
`
)

func generated(s book.Section, name, markdown string) book.Generated {
	return book.Generated{Section: s, Name: name, Title: "G", Summary: "H", Markdown: markdown}
}

func build(t *testing.T, files map[string]string, gen ...book.Generated) *book.Book {
	t.Helper()
	b, err := book.New(folder(files), gen...)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func find(t *testing.T, b *book.Book, s book.Section, name string) book.Page {
	t.Helper()
	p, ok := b.Find(s, name)
	if !ok {
		t.Fatalf("no page %s/%s", s, name)
	}
	return p
}

func TestNewFaults(t *testing.T) {
	one := func(text string) map[string]string { return map[string]string{"items/a.md": text} }
	with := func(name, text string) map[string]string {
		return map[string]string{"items/a.md": page("1", "x"), name: text}
	}
	asked := func(text string) map[string]string { return with("items/a.questions.yaml", text) }
	gen := func(g book.Generated) []book.Generated { return []book.Generated{g} }
	alias := generated(book.Commands, "b", "")
	alias.Aliases = []string{"a"}
	badAlias := generated(book.Commands, "a", "")
	badAlias.Aliases = []string{"B"}
	untitled := generated(book.Commands, "a", "")
	untitled.Title = " "
	for _, c := range []struct {
		name  string
		files map[string]string
		gen   []book.Generated
		want  string // a part of the error
	}{
		{name: "root file", files: map[string]string{"x.md": ""}, want: "x.md: only the folders"},
		{name: "commands folder", files: map[string]string{"commands/a.md": ""}, want: "commands: only the folders"},
		{name: "sub folder", files: with("items/sub/x.md", ""), want: "items/sub: this is no page"},
		{name: "other file", files: with("items/a.txt", ""), want: "items/a.txt: this is no page"},
		{name: "questions alone", files: with("items/b.questions.yaml", questions), want: "items/b.questions.yaml: this is no page"},
		{name: "svg alone", files: with("items/b.svg", goodSVG), want: "items/b.svg: this is no page"},
		{name: "svg label", files: with("items/a.B.svg", goodSVG), want: "items/a.B.svg: this is no page"},
		{name: "page name", files: map[string]string{"items/1a.md": page("1", "x")}, want: "items/1a.md: the name must be"},
		{name: "no front matter", files: one("x"), want: "items/a.md:1: the front matter"},
		{name: "open front matter", files: one("---\ntitle: T\n"), want: "items/a.md:1: the front matter"},
		{name: "unknown key", files: one("---\ntitle: T\nfoo: 1\n---\nx"), want: "items/a.md:3: field foo"},
		{name: "repeated key", files: one("---\ntitle: T\ntitle: T\n---\nx"), want: `items/a.md:3: mapping key "title"`},
		{name: "yaml syntax", files: one("---\ntitle: [\n---\nx"), want: "items/a.md"},
		{name: "no title", files: one("---\nsummary: S\norder: 1\n---\nx"), want: "items/a.md: the title"},
		{name: "blank summary", files: one("---\ntitle: T\nsummary: ' '\norder: 1\n---\nx"), want: "items/a.md: the summary"},
		{name: "order", files: one(page("0", "x")), want: "items/a.md: the order"},
		{name: "no text", files: one(page("1", "\n")), want: "items/a.md: the page has no text: write it, or add `draft: true`"},
		{name: "raw html", files: one(page("1", "a <br> b")), want: "items/a.md:6: raw HTML"},
		{name: "html block", files: one(page("1", "x\n\n<!-- c -->")), want: "items/a.md:8: raw HTML"},
		{name: "no image text", files: one(page("1", "![](a.svg)")), want: "items/a.md:6: the text of an image"},
		{name: "blank image text", files: one(page("1", "![ ](a.svg)")), want: "items/a.md:6: the text of an image"},
		{name: "code in image text", files: one(page("1", "![`agi nope`](a.svg)")), want: "items/a.md:6: the text of an image"},
		{name: "second document", files: asked(questions + "---\n" + questions), want: "items/a.questions.yaml: only one YAML document"},
		{name: "heading 1", files: one(page("1", "x\n\n# H")), want: "items/a.md:8: a heading of level 1"},
		{name: "link in heading", files: one(page("1", "x\n\n## [a](#b)")), want: "items/a.md:8: a heading has no link"},
		{name: "address in heading", files: one(page("1", "x\n\n## At <https://example.com/>")), want: "items/a.md:8: a heading has no link"},
		{name: "questions key", files: asked("- question: Q\n  hint: h\n"), want: "items/a.questions.yaml:2: field hint"},
		{name: "no question", files: asked(""), want: "items/a.questions.yaml: the file needs"},
		{name: "blank question", files: asked(strings.Replace(questions, "Q?", "' '", 1)), want: "items/a.questions.yaml: question 1: the question"},
		{name: "blank explanation", files: asked(strings.Replace(questions, "b, explanation: e", "b", 1)), want: "question 1: an answer has a blank"},
		{name: "one answer", files: asked("- question: Q\n  answers: [{text: a, correct: true, explanation: e}]\n"), want: "question 1: it needs two to four"},
		{name: "two correct", files: asked(strings.Replace(questions, "text: b,", "text: b, correct: true,", 1)), want: "question 1: exactly one"},
		{name: "repeated name", files: with("concepts/a.md", page("1", "x")), want: `items/a.md: the name "a" is also that of concepts/a.md`},
		{name: "repeated alias", gen: []book.Generated{generated(book.Commands, "a", ""), alias},
			want: `commands/b.md (generated): the name "a" is also that of commands/a.md (generated)`},
		{name: "two generated", gen: []book.Generated{generated(book.Commands, "a", ""), generated(book.Commands, "a", "")},
			want: "commands/a.md (generated): the name is repeated"},
		{name: "unknown section", gen: gen(generated("x", "a", "")), want: "x/a.md (generated): unknown section"},
		{name: "bad name", gen: gen(generated(book.Commands, "A", "")), want: "commands/A.md (generated): the name"},
		{name: "bad alias", gen: gen(badAlias), want: `commands/a.md (generated): the name "B"`},
		{name: "blank generated title", gen: gen(untitled), want: "commands/a.md (generated): the title"},
		{name: "generated html", gen: gen(generated(book.Commands, "a", "<br>")), want: "commands/a.md (generated):1: raw HTML"},
	} {
		b, err := book.New(folder(c.files), c.gen...)
		if b != nil || err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: New = %v, %v, want an error with %q", c.name, b, err, c.want)
		}
	}
}

func TestRender(t *testing.T) {
	b := build(t, map[string]string{
		"items/a.md": page("1", "## Set up\n\n| n | m |\n|--:|:-:|\n| 1 | 2 |\n\n```sh\nagi install\n```\n\n"+
			"## Set up\n\n![The flow](a.svg)\n"),
		"items/a.questions.yaml": questions,
		"items/a.svg":            goodSVG,
		"items/a.more.svg":       goodSVG,
	})
	p := find(t, b, book.Items, "a")
	want := `<h2 id="set-up">Set up</h2>
<table>
<thead>
<tr>
<th>n</th>
<th>m</th>
</tr>
</thead>
<tbody>
<tr>
<td>1</td>
<td>2</td>
</tr>
</tbody>
</table>
<pre><code class="language-sh">agi install
</code></pre>
<h2 id="set-up-1">Set up</h2>
<p><img src="a.svg" alt="The flow" /></p>
`
	if p.XHTML != want {
		t.Errorf("XHTML = %q, want %q", p.XHTML, want)
	}
	asked := []book.Question{{Question: "Q?", Answers: []book.Answer{{Text: "a", Correct: true, Explanation: "e"}, {Text: "b", Explanation: "e"}}}}
	if !reflect.DeepEqual(p.Questions, asked) {
		t.Errorf("Questions = %v", p.Questions)
	}
	if len(p.Files) != 2 || p.Files[0].Name != "a.more.svg" || p.Files[1].Name != "a.svg" {
		t.Errorf("Files = %v", p.Files)
	}
	if p.Title != "T" || p.Summary != "S" || p.Draft || p.Section.Title(book.English) != "Items" {
		t.Errorf("page = %q, %q, %v", p.Title, p.Summary, p.Draft)
	}
}

func TestGenerated(t *testing.T) {
	ofDraft := generated(book.Items, "d", "facts\n")
	ofDraft.Summary = "a < b"
	install := generated(book.Commands, "install", "x\n")
	install.Aliases = []string{"update"}
	files := map[string]string{
		"items/a.md":             page("2", "## Use\n\nown\n"),
		"items/d.md":             draft + "# <br>\n",
		"items/d.questions.yaml": "nonsense",
		"items/d.svg":            "nonsense",
		"items/b.md":             page("2", "x"),
		"items/z.md":             page("3", "x"),
		"concepts/c.md":          page("1", "x"),
		"start/s.md":             page("9", "x"),
	}
	b := build(t, files, generated(book.Items, "a", "## Use\n\nfacts\n"), ofDraft, install, generated(book.Items, "e", "e\n"))

	a := find(t, b, book.Items, "a")
	want := "<h2 id=\"use\">Use</h2>\n<p>own</p>\n<h2 id=\"use-1\">Use</h2>\n<p>facts</p>\n"
	if a.XHTML != want || a.Title != "T" {
		t.Errorf("a = %q, %q, want %q", a.Title, a.XHTML, want)
	}
	if d := find(t, b, book.Items, "d"); d.XHTML != "<p>a &lt; b</p>\n<p>facts</p>\n" || !d.Draft || d.Questions != nil || d.Files != nil {
		t.Errorf("d = %+v", d)
	}
	if e := find(t, b, book.Items, "e"); !e.Draft || e.Title != "G" || e.Summary != "H" || e.XHTML != "<p>e</p>\n" {
		t.Errorf("e = %+v", e)
	}
	if c := find(t, b, book.Commands, "update"); c.Name != "install" || c.Draft {
		t.Errorf("update = %+v", c)
	}
	var order []string
	for _, p := range b.Pages {
		order = append(order, p.Name)
	}
	if want := []string{"s", "d", "a", "b", "z", "e", "c", "install"}; !slices.Equal(order, want) {
		t.Errorf("order = %v, want %v", order, want)
	}
}

func TestRewriteLinks(t *testing.T) {
	install := generated(book.Commands, "install", "## H\n\nx\n")
	install.Aliases = []string{"update"}
	b := build(t, map[string]string{"items/a.md": page("1",
		"[p](../items/a.md) [al](../commands/update.md#h) [gone](../commands/install.md#gone) [no](../items/b.md \"t\") [w](https://x.y/items/a.md)\n\n"+
			"```\n<a href=\"../items/a.md\">\n```\n")}, install)
	got := b.RewriteLinks(find(t, b, book.Items, "a").XHTML, func(p book.Page) string { return p.Name + "&.html" })
	want := `<p><a href="a&amp;.html">p</a> <a href="install&amp;.html#h">al</a> <a href="install&amp;.html">gone</a> <a title="t">no</a> <a href="https://x.y/items/a.md">w</a></p>
<pre><code>&lt;a href=&quot;../items/a.md&quot;&gt;
</code></pre>
`
	if got != want {
		t.Errorf("RewriteLinks = %q, want %q", got, want)
	}
}

func TestCheck(t *testing.T) {
	text := func(s string) map[string]string { return map[string]string{"items/a.md": page("1", s)} }
	drawn := func(svg string) map[string]string {
		return map[string]string{"items/a.md": page("1", "x"), "items/a.svg": svg}
	}
	for _, c := range []struct {
		name  string
		files map[string]string
		gen   []book.Generated
		want  string // a part of the one fault, "" for none
	}{
		{name: "fine", files: map[string]string{
			"items/a.md": page("1", "## H\n\n`agi install` [1](#h) [2](../items/a.md#h) [3](../items/d.md) [4](../commands/plan.md#x)\n"+
				"[5](../commands/install.md) <https://x.y> ![d](a.svg)\n"),
			"items/b.md": page("2", "```output\nagi nope\n```\n\n"+
				"```sh\n# agi writes nothing\n## agi writes nothing\n#\tagi writes nothing\nagi install --dry-run   # agi writes nothing\n```\n"),
			"items/a.svg":      goodSVG,
			"items/a.more.svg": strings.Replace(goodSVG, "<title>", `<use xmlns:xlink="http://www.w3.org/1999/xlink" xlink:href="#a"/><title>`, 1),
			"items/d.md":       draft + "`agi nope` [x](nope)\n",
		}},
		{name: "command in text", files: text("x\n`agi nope`"), want: "items/a.md:7: unknown"},
		{name: "command in a fence", files: text("```sh\nagi install\nagi nope\n```\n"), want: "items/a.md:8: unknown"},
		{name: "command before a comment", files: text("```sh\nagi nope # x\n```\n"), want: "items/a.md:7: unknown"},
		{name: "command in a comment", files: text("```sh\nagi install\n# agi run nope\n```\n"), want: "items/a.md:8: unknown"},
		{name: "command in a tilde fence", files: text("~~~\nagi nope\n~~~\n"), want: "items/a.md:7: unknown"},
		{name: "command in an open fence", files: text("- x\n  ```\n  y\n\nz `agi nope`"), want: "items/a.md:10: unknown"},
		{name: "command after a fence in code", files: text("````\n```\n````\n\n```\nagi nope\n```"), want: "items/a.md:11: unknown"},
		{name: "indented command", files: text("x\n\n    agi install\n    agi nope"), want: "items/a.md:9: unknown"},
		{name: "command on two lines", files: text("`agi\nnope`"), want: "items/a.md:6: unknown"},
		{name: "command after a backtick", files: text("a \\` b `agi nope`"), want: "items/a.md:6: unknown"},
		{name: "command between two backticks", files: text("`` `agi nope` ``"), want: "items/a.md:6: unknown"},
		{name: "command in a cell", files: text("| a |\n|---|\n| `agi run plan new\\|nope` |"), want: "items/a.md:8: unknown"},
		{name: "command in prose", files: text("x **y** agi run nope"), want: "items/a.md:6: unknown"},
		{name: "command in title", files: map[string]string{"items/a.md": draft + "x", "items/b.md": "---\ntitle: Run `agi nope`\nsummary: S\norder: 1\n---\nx"},
			want: "items/b.md: the title: unknown"},
		{name: "command in front matter", files: map[string]string{"items/a.md": "---\ntitle: T\nsummary: run `agi nope`\norder: 1\n---\nx"},
			want: "items/a.md: the summary: unknown"},
		{name: "command in questions", files: map[string]string{"items/a.md": page("1", "x"),
			"items/a.questions.yaml": strings.Replace(questions, "Q?", `"What does \x60agi nope\x60 do?"`, 1)}, want: "items/a.questions.yaml: question 1: unknown"},
		{name: "command in an answer", files: map[string]string{"items/a.md": page("1", "x"),
			"items/a.questions.yaml": strings.Replace(questions, "text: b", "text: '`agi nope`'", 1)}, want: "items/a.questions.yaml: question 1: unknown"},
		{name: "command in an explanation", files: map[string]string{"items/a.md": page("1", "x"),
			"items/a.questions.yaml": strings.Replace(questions, "b, explanation: e", "b, explanation: 'x `agi nope`'", 1)}, want: "items/a.questions.yaml: question 1: unknown"},
		{name: "command in facts", gen: []book.Generated{generated(book.Commands, "x", "`agi nope`")},
			want: "commands/x.md (generated):1: unknown"},
		{name: "own id", files: text("[x](#nope)"), want: `items/a.md:6: link "#nope"`},
		{name: "no page", files: text("[x](../items/b.md)"), want: "items/a.md:6: link \"../items/b.md\": the book has no"},
		{name: "no command", files: text("[x](../commands/nope.md)"), want: "the book has no such page"},
		{name: "page id", files: text("[x](../items/a.md#nope)"), want: "the page shows no heading"},
		{name: "draft id", files: map[string]string{"items/a.md": page("1", "[x](../items/d.md#h)"), "items/d.md": draft + "## H\n"},
			want: "the page shows no heading"},
		{name: "other address", files: text("[x](a.md)"), want: "write `../<section>/<name>.md`"},
		{name: "autolink", files: text("<http://x.y>"), want: `items/a.md:6: link "http://x.y"`},
		{name: "image", files: text("![x](b.svg)"), want: `items/a.md:6: image "b.svg"`},
		{name: "svg syntax", files: drawn("<svg"), want: "items/a.svg: "},
		{name: "svg namespace", files: drawn("<svg><title>t</title><desc>d</desc></svg>"), want: "items/a.svg: "},
		{name: "svg end tag", files: drawn(goodSVG + "</svg>"), want: "items/a.svg: "},
		{name: "svg text after", files: drawn(goodSVG + "x"), want: "items/a.svg: text outside"},
		{name: "svg attribute twice", files: drawn(strings.Replace(goodSVG, "<title>", `<g id="a" id="b"/><title>`, 1)),
			want: `items/a.svg: the attribute "id" stands twice`},
		{name: "svg late declaration", files: drawn("\n<?xml version=\"1.0\"?>" + goodSVG), want: "items/a.svg: <?xml must be"},
		{name: "svg two roots", files: drawn(goodSVG + goodSVG), want: "items/a.svg: a second root element"},
		{name: "svg prefix", files: drawn(strings.Replace(goodSVG, "<title>", `<use xlink:href="#a"/><title>`, 1)),
			want: `items/a.svg: the prefix "xlink"`},
		{name: "svg title", files: drawn(strings.Replace(goodSVG, ">t<", "> <", 1)), want: "items/a.svg: the svg element needs"},
		{name: "svg desc", files: drawn(strings.Replace(goodSVG, "<desc>d</desc>", "<g><desc>d</desc></g>", 1)),
			want: "items/a.svg: the svg element needs"},
		{name: "xhtml", files: text("a\x01b"), want: "items/a.md: the XHTML"},
	} {
		got := book.Check(build(t, c.files, c.gen...))
		if c.want == "" && len(got) != 0 || c.want != "" && (len(got) != 1 || !strings.Contains(got[0], c.want)) {
			t.Errorf("%s: Check = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestCRLF(t *testing.T) {
	files := map[string]string{
		"items/a.md":             page("1", "## H\n\nx\ny\n\n![d](a.svg)\n"),
		"items/a.questions.yaml": questions,
		"items/a.svg":            goodSVG + "\n",
	}
	crlf := map[string]string{}
	for name, text := range files {
		crlf[name] = strings.ReplaceAll(text, "\n", "\r\n")
	}
	if got, want := build(t, crlf), build(t, files); !reflect.DeepEqual(got, want) {
		t.Errorf("with CRLF %+v, want %+v", got, want)
	}
}

// realBook is the book of the embedded pages.
func realBook(t *testing.T) *book.Book {
	t.Helper()
	b, err := book.New(book.Pages())
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRealTranslations(t *testing.T) {
	for _, lang := range book.Langs()[1:] {
		b, err := book.Translate(realBook(t), lang, book.Translations())
		if err != nil {
			t.Fatal(err)
		}
		for _, fault := range book.Check(b) {
			t.Error("internal/guide/book/translations/" + fault)
		}
	}
}

func TestRealBook(t *testing.T) {
	b := realBook(t)
	for _, fault := range book.Check(b) {
		t.Error(fault)
	}
	for _, name := range []string{"why", "quick-start", "zero-to-hero", "choose", "changes", "before-after", "glossary"} {
		if _, ok := b.Find(book.Start, name); !ok {
			t.Errorf("add internal/guide/book/pages/start/%s.md", name)
		}
	}
}

// coverage returns what to add and remove so that the section has a page for each name and no other.
func coverage(b *book.Book, section book.Section, names []string) []string {
	const dir = "internal/guide/book/pages/"
	var out []string
	for _, name := range names {
		if _, ok := b.Find(section, name); !ok {
			out = append(out, "add "+dir+string(section)+"/"+name+".md: a draft is enough, see internal/guide/book/README.md")
		}
	}
	for _, p := range b.Pages {
		if p.Section == section && !slices.Contains(names, p.Name) {
			out = append(out, "remove "+dir+string(section)+"/"+p.Name+".md: nothing has this name")
		}
	}
	return out
}

func TestCoverage(t *testing.T) {
	b := build(t, map[string]string{"items/a.md": draft, "items/old.md": draft})
	want := []string{
		"add internal/guide/book/pages/items/b.md: a draft is enough, see internal/guide/book/README.md",
		"remove internal/guide/book/pages/items/old.md: nothing has this name",
	}
	if got := coverage(b, book.Items, []string{"a", "b"}); !slices.Equal(got, want) {
		t.Errorf("coverage = %q, want %q", got, want)
	}
}

func TestEveryPageThere(t *testing.T) {
	b := realBook(t)
	var items, flows, concepts []string
	for _, it := range catalog.All() {
		items = append(items, it.ID)
	}
	for _, e := range workflows.Index() {
		flows = append(flows, e.Page)
	}
	loaded, err := cards.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range loaded {
		concepts = append(concepts, c.Name)
	}
	for _, fault := range slices.Concat(coverage(b, book.Items, items), coverage(b, book.Workflows, flows), coverage(b, book.Concepts, concepts)) {
		t.Error(fault)
	}
}
