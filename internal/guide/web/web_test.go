package web

import (
	"html"
	"io/fs"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

const facts = `## What it does

Asks you about the work and writes the plan. Uninstall it with the command below.

| Setting | Default | What it does |
|---|---|---|
| ` + "`reviewModel`" + ` | ` + "`balanced`" + ` | The model that reviews a ticket |

` + "```sh\nagi install planning --dry-run\nagi uninstall planning\n```\n"

const usage = "```sh\nagi install [<item>...] [--project <dir>] [--runtime <runtime>] [--dry-run] [--yes]\n```\n\n" + `## Options

| Option | What it does |
|---|---|
| ` + "`--dry-run`" + ` | Shows what would change and writes nothing |
| ` + "`--runtime <runtime>`" + ` | Only this runtime, can be repeated |

It installs an [item](../items/planning.md).
`

// testBook is a small book with a page of every kind.
func testBook(t *testing.T) *book.Book {
	t.Helper()
	b, err := book.New(os.DirFS("testdata/pages"),
		book.Generated{Section: book.Items, Name: "planning", Title: "x", Summary: "x", Markdown: facts},
		book.Generated{Section: book.Items, Name: "kaneo", Title: "x", Summary: "x", Markdown: facts},
		book.Generated{Section: book.Commands, Name: "install", Title: "`agi install`", Summary: "Install items, or change where they are installed", Markdown: usage, Aliases: []string{"update"}},
		book.Generated{Section: book.Commands, Name: "status", Title: "`agi status`", Summary: "Show what is installed and what changed since", Markdown: "Changes nothing.\n"},
	)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

const (
	epub    = "PK\x03\x04"
	version = "1.2.3-test"
)

// The attributes of the template and of goldmark are always in double quotes, and a quote in a text
// is escaped, so these find no text that only looks like an attribute.
var (
	address = regexp.MustCompile(`\s(?:href|src)="([^"]*)"`)
	idOf    = regexp.MustCompile(`\sid="([^"]*)"`)
)

// build returns the site of the books, one for each language.
func build(t *testing.T, books ...*book.Book) fs.FS {
	t.Helper()
	var editions []Edition
	for _, b := range books {
		editions = append(editions, Edition{Book: b, EPUB: []byte(epub + string(b.Lang))})
	}
	site, err := Site(version, editions...)
	if err != nil {
		t.Fatal(err)
	}
	return site
}

func read(t *testing.T, site fs.FS, name string) string {
	t.Helper()
	data, err := fs.ReadFile(site, name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// pagesOf returns the text of each page of the site, by its path.
func pagesOf(t *testing.T, site fs.FS) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := fs.WalkDir(site, ".", func(name string, _ fs.DirEntry, err error) error {
		if err == nil && path.Ext(name) == ".html" {
			out[name] = read(t, site, name)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// targets returns the files of the site that text, a part of the page from, links to.
func targets(from, text string) []string {
	var out []string
	for _, m := range address.FindAllStringSubmatch(text, -1) {
		if ref, _, _ := strings.Cut(html.UnescapeString(m[1]), "#"); ref != "" && !strings.HasPrefix(ref, "https://") {
			out = append(out, path.Join(path.Dir(from), ref))
		}
	}
	return out
}

// spanish translates the test book, all but the pages with a text in English that TestLanguages looks at.
func spanish(t *testing.T, english *book.Book) *book.Book {
	t.Helper()
	file := func(text string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(text)} }
	b, err := book.Translate(english, book.Spanish, fstest.MapFS{
		"es-MX/start/why.md": file("---\ntitle: Por qué\nsummary: El porqué\nsource: x\noutdated: true\n---\n" +
			"Ve el [glosario](../start/glossary.md) y la [planeación](../items/planning.md).\n"),
		"es-MX/start/quick-start.md": file("---\noutdated: true\n---\n"),
	}, book.Generated{Section: book.Commands, Name: "install", Title: "`agi install`", Summary: "Instala elementos", Markdown: "Instala.\n", Aliases: []string{"update"}})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// books are the test book and the book of the real pages, each in every language.
func books(t *testing.T) map[string][]*book.Book {
	t.Helper()
	guide, err := book.New(book.Pages())
	if err != nil {
		t.Fatal(err)
	}
	test, all := testBook(t), []*book.Book{guide}
	for _, lang := range book.Langs()[1:] {
		b, err := book.Translate(guide, lang, book.Translations())
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, b)
	}
	return map[string][]*book.Book{"test": {test, spanish(t, test)}, "guide": all}
}

// listedOf returns the paths of the pages of the section that the site lists, in reading order.
func listedOf(b *book.Book, s book.Section) []string {
	var listed []string
	for _, p := range b.Pages {
		if p.Section == s && (!p.Draft || p.XHTML != "") {
			listed = append(listed, pagePath(p))
		}
	}
	return listed
}

// bilingual returns the site of the test book in English and in Spanish.
func bilingual(t *testing.T) fs.FS {
	t.Helper()
	english := testBook(t)
	return build(t, english, spanish(t, english))
}

// hasAll reports each text that its page does not have.
func hasAll(t *testing.T, pages map[string]string, wants map[string][]string) {
	t.Helper()
	for name, texts := range wants {
		for _, want := range texts {
			if !strings.Contains(pages[name], want) {
				t.Errorf("%s has no %q", name, want)
			}
		}
	}
}

// hasNone reports each text that its page has and must not have.
func hasNone(t *testing.T, pages map[string]string, unwanted map[string]string) {
	t.Helper()
	for name, text := range unwanted {
		if strings.Contains(pages[name], text) {
			t.Errorf("%s has %q", name, text)
		}
	}
}

func TestLinks(t *testing.T) {
	for name, b := range books(t) {
		site := build(t, b...)
		pages := pagesOf(t, site)
		ids := map[string]map[string]bool{}
		for p, text := range pages {
			ids[p] = map[string]bool{}
			for _, m := range idOf.FindAllStringSubmatch(text, -1) {
				if ids[p][m[1]] {
					t.Errorf("%s: %s: the id %q stands twice", name, p, m[1])
				}
				ids[p][m[1]] = true
			}
		}
		// A server may have the site in any folder.
		for _, mount := range []string{"/", "/agent-config/"} {
			found, queue := map[string]bool{"index.html": true}, []string{"index.html"}
			for len(queue) > 0 {
				from := queue[0]
				queue = queue[1:]
				base := &url.URL{Scheme: "http", Host: "h", Path: mount + from}
				for _, m := range address.FindAllStringSubmatch(pages[from], -1) {
					ref := html.UnescapeString(m[1])
					if strings.HasPrefix(ref, "https://") {
						continue
					}
					u, err := url.Parse(ref)
					if err != nil {
						t.Errorf("%s: %s%s: %v", name, mount, from, err)
						continue
					}
					u = base.ResolveReference(u)
					to, below := strings.CutPrefix(u.Path, mount)
					if _, err := fs.ReadFile(site, to); u.Scheme != "http" || u.Host != "h" || !below || err != nil {
						t.Errorf("%s: %s%s: %q is no file of the site", name, mount, from, ref)
						continue
					}
					if u.Fragment != "" && !ids[to][u.Fragment] {
						t.Errorf("%s: %s%s: %q has no element with this id", name, mount, from, ref)
					}
					if _, page := pages[to]; page && !found[to] {
						found[to], queue = true, append(queue, to)
					}
				}
			}
			for p, text := range pages {
				// Only the text of another page may lead to a draft without text, see TestDrafts.
				if !found[p] && !strings.Contains(text, textsOf[book.English].Reading.DraftEmpty) && !strings.Contains(text, textsOf[book.Spanish].Reading.DraftEmpty) {
					t.Errorf("%s: %s%s: no page leads to it", name, mount, p)
				}
			}
		}
	}
}

func TestEscapes(t *testing.T) {
	const bad = `<script>alert(1)</script> "><img src=x>`
	b, err := book.New(fstest.MapFS{
		"items/a.md": {Data: []byte("---\ntitle: '" + bad + "'\nsummary: '" + bad + "'\norder: 1\n---\nx\n")},
		"items/a.questions.yaml": {Data: []byte("- question: '" + bad + " `k` and ` alone'\n  answers:\n" +
			"    - {text: '" + bad + "', correct: true, explanation: e}\n" +
			"    - {text: b, explanation: '" + bad + "'}\n")},
	})
	if err != nil {
		t.Fatal(err)
	}
	pages := pagesOf(t, build(t, b))
	for p, text := range pages {
		if strings.Contains(text, "<script>") || strings.Contains(text, "<img src=x") {
			t.Errorf("%s: a text is markup", p)
		}
	}
	// The title element, the description, the navigation, h1, the lead, the legend, the answer
	// beside its radio button and in the list of answers, and one explanation.
	if got := strings.Count(pages["items/a.html"], "&lt;script&gt;"); got != 9 {
		t.Errorf("items/a.html shows the script tag %d times, want 9", got)
	}
	if want := "<code>k</code> and ` alone</legend>"; !strings.Contains(pages["items/a.html"], want) {
		t.Errorf("items/a.html has no %q", want)
	}
}

func TestSiteErrors(t *testing.T) {
	of := func(name, text string) *book.Book {
		b, err := book.New(fstest.MapFS{"items/" + name + ".md": {Data: []byte("---\ntitle: T\nsummary: S\norder: 1\n---\n" + text)}})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for _, c := range []struct {
		name          string
		b             *book.Book
		epub, version string
		want          string // a part of the error
	}{
		{"no EPUB", of("a", "x"), "", version, "EPUB in en-US"},
		{"blank version", of("a", "x"), epub, " ", "version"},
		{"page named index", of("index", "x"), epub, version, "items/index.html"},
		{"control character", of("a", "a\x01b"), epub, version, "items/a.html"},
	} {
		site, err := Site(c.version, Edition{Book: c.b, EPUB: []byte(c.epub)})
		if site != nil || err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Site = %v, %v, want an error with %q", c.name, site, err, c.want)
		}
	}
}

func TestFiles(t *testing.T) {
	site := build(t, testBook(t))
	if err := fstest.TestFS(site, "index.html", "guide.css", "guide.js", "theme.js", "icon.svg", "search.json", EPUBName(book.English),
		"items/planning.html", "workflows/idea-to-tickets.svg"); err != nil {
		t.Fatal(err)
	}
	if got := read(t, site, EPUBName(book.English)); got != epub+"en-US" {
		t.Errorf("%s = %q", EPUBName(book.English), got)
	}
	// With a time, a browser would keep the pages of an older agi.
	err := fs.WalkDir(site, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err == nil && !info.ModTime().IsZero() {
			t.Errorf("%s has the time %v", p, info.ModTime())
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestLanguages(t *testing.T) {
	english := testBook(t)
	site := build(t, english, spanish(t, english))
	pages := pagesOf(t, site)

	// The English pages stand where they stood before there was another language.
	for p, text := range pagesOf(t, build(t, english)) {
		other := pages[p]
		for _, link := range regexp.MustCompile(`(?m)^(<link rel="alternate"|<nav class="languages").*\n`).FindAllString(other, -1) {
			other = strings.Replace(other, link, "", 1)
		}
		if other != text {
			t.Errorf("%s is another page with a second language", p)
		}
	}

	for p, text := range pages {
		own := "en-US"
		if strings.HasPrefix(p, "es-MX/") {
			own = "es-MX"
		}
		if !strings.Contains(text, `<html lang="`+own+`"`) {
			t.Errorf("%s has not the language %s", p, own)
		}
	}

	// The files that all languages share have one address.
	hasAll(t, pages, map[string][]string{
		"es-MX/index.html":     {`href="../guide.css"`},
		"es-MX/start/why.html": {`src="../../guide.js"`},
	})
	if got := read(t, site, "agi-guide.es-MX.epub"); got != epub+"es-MX" {
		t.Errorf("the Spanish EPUB = %q", got)
	}
}

func TestHref(t *testing.T) {
	for _, c := range [][3]string{
		{"index.html", "guide.css", "guide.css"}, {"index.html", "es-MX/index.html", "es-MX/index.html"},
		{"items/a.html", "items/b.html", "b.html"}, {"items/a.html", "start/b.html", "../start/b.html"}, {"items/a.html", "", "../"},
		{"es-MX/items/a.html", "es-MX/items/b.html", "b.html"}, {"es-MX/items/a.html", "es-MX/index.html", "../index.html"},
		{"es-MX/items/a.html", "items/a.html", "../../items/a.html"}, {"items/a.html", "es-MX/items/a.html", "../es-MX/items/a.html"},
	} {
		if got := href(c[0], c[1]); got != c[2] {
			t.Errorf("href(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
}
