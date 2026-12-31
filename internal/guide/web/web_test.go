package web

import (
	"encoding/json"
	"fmt"
	"html"
	"io/fs"
	"math"
	"net/url"
	"os"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strconv"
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
				if !found[p] && !strings.Contains(text, textsOf[book.English].DraftEmpty) && !strings.Contains(text, textsOf[book.Spanish].DraftEmpty) {
					t.Errorf("%s: %s%s: no page leads to it", name, mount, p)
				}
			}
		}
	}
}

func TestHome(t *testing.T) {
	home := read(t, build(t, books(t)["guide"]...), "index.html")
	_, main, _ := strings.Cut(home, "<main")
	top, rest, found := strings.Cut(main, "<h2>Where to start</h2>")
	list, _, _ := strings.Cut(rest, "</ul>")
	want := []string{"start/why.html", "start/quick-start.html", "start/zero-to-hero.html", "start/choose.html"}
	if got := targets("index.html", list); !found || !slices.Equal(got, want) {
		t.Errorf("where to start = %v, want %v", got, want)
	}
	if button := `<a class="button" href="` + EPUBName(book.English) + `" download>`; !strings.Contains(top, button) {
		t.Errorf("no %s above where to start", button)
	}
}

// The site loads nothing from elsewhere and runs only its own scripts, so it tells nobody who reads.
func TestOwnFilesOnly(t *testing.T) {
	const policy = `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'self'; style-src 'self'; ` +
		`img-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; require-trusted-types-for 'script'">`
	tag := regexp.MustCompile(`<[a-zA-Z][^>]*>`)
	value := regexp.MustCompile(`"[^"]*"`)
	inline := regexp.MustCompile(`\s(style|on[a-z]+)\s*=`)
	script := regexp.MustCompile(`<script src="[^"]+"( defer)?></script>`)
	away := regexp.MustCompile(`(href|src)\s*=\s*["']\s*(https?:|//)|url\(\s*["']?\s*(https?:|//)`)
	for name, b := range books(t) {
		site := build(t, b...)
		for p, text := range pagesOf(t, site) {
			for _, found := range tag.FindAllString(text, -1) {
				if inline.MatchString(value.ReplaceAllString(found, `""`)) || strings.HasPrefix(found, "<style") {
					t.Errorf("%s: %s: inline style or script in %s", name, p, found)
				}
				for _, m := range address.FindAllStringSubmatch(found, -1) {
					// A link of the text may go elsewhere: the reader follows it, the page does not load it.
					loaded := strings.HasPrefix(found, "<link") || strings.HasPrefix(m[0][1:], "src")
					if loaded && (strings.Contains(m[1], "//") || strings.Contains(m[1], ":")) {
						t.Errorf("%s: %s: %s is not relative", name, p, found)
					}
				}
			}
			if strings.Count(text, "Content-Security-Policy") != 1 || !strings.Contains(text, policy) {
				t.Errorf("%s: %s: not exactly the expected policy", name, p)
			}
			if strings.Count(text, "<script") != 2 || len(script.FindAllString(text, -1)) != 2 {
				t.Errorf("%s: %s: not two empty scripts with a src", name, p)
			}
		}
		err := fs.WalkDir(site, ".", func(p string, _ fs.DirEntry, err error) error {
			if err == nil && path.Ext(p) == ".svg" && away.MatchString(read(t, site, p)) {
				t.Errorf("%s: %s loads from elsewhere", name, p)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		for file, refused := range map[string][]string{
			"guide.css": {"url(", "@import"},
			"guide.js":  {"http:", "https:", "innerHTML", "outerHTML", "insertAdjacentHTML", "eval(", "document.write"},
			"theme.js":  {"http:", "https:", "innerHTML", "outerHTML", "insertAdjacentHTML", "eval(", "document.write"},
		} {
			text := read(t, site, file)
			for _, r := range refused {
				if strings.Contains(text, r) {
					t.Errorf("%s: %s has %q", name, file, r)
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
	for _, c := range []struct {
		text string
		want []part
	}{
		{"", nil},
		{"a `b` c", []part{{Text: "a "}, {Text: "b", Code: true}, {Text: " c"}}},
		{"`b`", []part{{Text: "b", Code: true}}},
		{"a ` b", []part{{Text: "a ` b"}}},
		{"`a` b ` c", []part{{Text: "a", Code: true}, {Text: " b ` c"}}},
	} {
		if got := parts(c.text); !reflect.DeepEqual(got, c.want) {
			t.Errorf("parts(%q) = %v, want %v", c.text, got, c.want)
		}
	}
}

func TestQuestions(t *testing.T) {
	b := testBook(t)
	p, _ := b.Find(book.Workflows, "idea-to-tickets")
	page := read(t, build(t, b), "workflows/idea-to-tickets.html")
	forms := regexp.MustCompile(`(?s)<form data-key="[^"]+".*?</form>`).FindAllString(page, -1)
	if len(forms) != len(p.Questions) || len(forms) == 0 {
		t.Fatalf("%d forms for %d questions", len(forms), len(p.Questions))
	}
	for i, form := range forms {
		n := len(p.Questions[i].Answers)
		_, details, _ := strings.Cut(form, "<details>")
		if strings.Count(form, "<fieldset>") != 1 || strings.Count(form, `type="radio"`) != n ||
			strings.Count(form, "data-correct") != 1 || strings.Count(details, `class="why"`) != n {
			t.Errorf("question %d: %s", i+1, form)
		}
	}
	key := regexp.MustCompile(`data-key="[^"]+"`)
	if first, again := key.FindAllString(page, -1), key.FindAllString(read(t, build(t, testBook(t)), "workflows/idea-to-tickets.html"), -1); !slices.Equal(first, again) {
		t.Errorf("the keys changed from %v to %v", first, again)
	}
	// A saved answer is a number, so it must not outlive a change of what it counts.
	keyOf := func(change func(q *book.Question)) string {
		q := book.Question{Question: "q", Answers: []book.Answer{{Text: "a", Correct: true, Explanation: "e"}, {Text: "b", Explanation: "f"}}}
		change(&q)
		return newView(version, []edition{{Edition: Edition{Book: &book.Book{}}, entries: []entry{{page: book.Page{Questions: []book.Question{q}}}}}}, 0, 0).Questions[0].Key
	}
	before := keyOf(func(*book.Question) {})
	for name, change := range map[string]func(q *book.Question){
		"question":    func(q *book.Question) { q.Question = "r" },
		"answer":      func(q *book.Question) { q.Answers[1].Text = "c" },
		"explanation": func(q *book.Question) { q.Answers[1].Explanation = "g" },
		"places":      func(q *book.Question) { slices.Reverse(q.Answers) },
	} {
		if keyOf(change) == before {
			t.Errorf("%s: the key stays the same", name)
		}
	}
}

func TestDrafts(t *testing.T) {
	site := build(t, testBook(t))
	pages, index := pagesOf(t, site), read(t, site, "search.json")
	const note = "This page is still being written"

	// Without text: the page is there for an old address, and nothing leads to it.
	if !strings.Contains(pages["start/choose.html"], note) || strings.Contains(index, "choose") {
		t.Errorf("start/choose.html = %q, search.json = %s", pages["start/choose.html"], index)
	}
	for p, text := range pages {
		for _, to := range targets(p, text) {
			if to == "start/choose.html" || to == "concepts/index.html" {
				t.Errorf("%s links to %s", p, to)
			}
		}
	}
	if _, ok := pages["concepts/index.html"]; ok {
		t.Error("a section with only a draft without text has a page")
	}

	// With facts: a page like any other, with the note.
	kaneo := pages["items/kaneo.html"]
	if !strings.Contains(kaneo, note) || !strings.Contains(kaneo, "Asks you about the work") {
		t.Errorf("items/kaneo.html = %q", kaneo)
	}
	_, list, _ := strings.Cut(pages["items/index.html"], `<ul class="pages">`)
	if !strings.Contains(list, `href="kaneo.html"`) || !strings.Contains(index, `"items/kaneo.html"`) {
		t.Errorf("items/kaneo.html is not in the list of its section and in search.json")
	}
}

func TestOrder(t *testing.T) {
	b := testBook(t)
	pages := pagesOf(t, build(t, b))
	want, sections := []string{"index.html"}, []string{}
	for _, s := range book.Sections() {
		var listed []string
		for _, p := range b.Pages {
			if p.Section == s && (!p.Draft || p.XHTML != "") {
				listed = append(listed, pagePath(p))
			}
		}
		if len(listed) > 0 {
			sections = append(sections, string(s)+"/index.html")
			want = append(append(want, string(s)+"/index.html"), listed...)
		}
	}
	for _, rel := range []string{"next", "prev"} {
		turn := regexp.MustCompile(`<a rel="` + rel + `" href="[^"]*"`)
		got := []string{want[0]}
		for len(got) <= len(want) {
			from := got[len(got)-1]
			to := targets(from, turn.FindString(pages[from]))
			if len(to) == 0 {
				break
			}
			got = append(got, to[0])
		}
		if !slices.Equal(got, want) {
			t.Errorf("rel=%s from %s: %v, want %v", rel, got[0], got, want)
		}
		slices.Reverse(want)
	}
	for p, text := range pages {
		_, nav, _ := strings.Cut(text, `<nav id="_nav"`)
		nav, _, _ = strings.Cut(nav, "</nav>")
		got := slices.DeleteFunc(targets(p, nav), func(to string) bool {
			return path.Base(to) != "index.html" || to == "index.html"
		})
		if !slices.Equal(got, sections) {
			t.Errorf("%s: the navigation has the sections %v, want %v", p, got, sections)
		}
	}
}

func TestSearchIndex(t *testing.T) {
	var index []indexPage
	if err := json.Unmarshal([]byte(read(t, build(t, testBook(t)), "search.json")), &index); err != nil {
		t.Fatal(err)
	}
	byPath := map[string]indexPage{}
	for _, p := range index {
		byPath[p.Path] = p
	}
	want := indexPage{
		Path: "start/glossary.html", Section: "Start here", Title: "Glossary", Summary: "The words used in this guide, one line each",
		Headings: []indexHeading{{ID: "item", Text: "Item"}, {ID: "main", Text: "Main"}},
		Text:     "Something agi installs, such as planning. A heading whose id could be the same as one of the site.",
	}
	if got := byPath[want.Path]; !reflect.DeepEqual(got, want) {
		t.Errorf("glossary = %+v, want %+v", got, want)
	}
	if got := byPath["commands/install.html"].Title; got != "agi install" {
		t.Errorf("the title of the command = %q", got)
	}
}

// contrast is the contrast ratio of WCAG 2 between two colors #rrggbb.
func contrast(t *testing.T, a, b string) float64 {
	t.Helper()
	luminance := func(color string) float64 {
		n, err := strconv.ParseUint(strings.TrimPrefix(color, "#"), 16, 32)
		if err != nil || len(color) != 7 {
			t.Fatalf("%q is no color #rrggbb", color)
		}
		sum := 0.0
		for i, weight := range []float64{0.2126, 0.7152, 0.0722} {
			c := float64(n>>(16-8*i)&0xff) / 255
			if c <= 0.04045 {
				c /= 12.92
			} else {
				c = math.Pow((c+0.055)/1.055, 2.4)
			}
			sum += weight * c
		}
		return sum
	}
	x, y := luminance(a), luminance(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

func TestContrast(t *testing.T) {
	css := read(t, build(t, testBook(t)), "guide.css")
	before, root, _ := strings.Cut(css, ":root {")
	root, after, _ := strings.Cut(root, "}")
	themes := []map[string]string{{}, {}} // light, dark
	for _, m := range regexp.MustCompile(`--([\w-]+): light-dark\((#[0-9a-f]+), (#[0-9a-f]+)\);`).FindAllStringSubmatch(root, -1) {
		themes[0][m[1]], themes[1][m[1]] = m[2], m[3]
	}
	backgrounds, texts := []string{"page", "panel"}, []string{"text", "muted", "link", "right", "wrong"}
	known := slices.Concat(backgrounds, texts, []string{"mark", "line", "shade"}) // line and shade are no text colors
	for _, m := range regexp.MustCompile(`--([\w-]+)\s*:`).FindAllStringSubmatch(css, -1) {
		if !slices.Contains(known, m[1]) || themes[0][m[1]] == "" {
			t.Errorf("--%s: sort it into a list of this test, and write it as light-dark() in the first :root", m[1])
		}
	}
	lowest := math.Inf(1)
	for i, theme := range themes {
		check := func(text, background string) {
			ratio := contrast(t, theme[text], theme[background])
			lowest = min(lowest, ratio)
			if ratio < 4.5 {
				t.Errorf("theme %d: %s on %s has a contrast of %.2f", i, text, background, ratio)
			}
		}
		for _, text := range texts {
			for _, background := range backgrounds {
				check(text, background)
			}
		}
		check("text", "mark")
	}
	t.Logf("lowest contrast: %.2f", lowest)

	// A color written elsewhere would be the same in both themes. Diagrams are drawn for white.
	rest := strings.Replace(before+after, "background: #ffffff", "", 1)
	if found := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b|\b(rgb|hsl)a?\(`).FindAllString(rest, -1); found != nil {
		t.Errorf("colors outside of the first :root: %v", found)
	}
}

// The site stays small enough to load fast. Until all pages are written, stand-ins take the place
// of the drafts: about the text, the questions and the diagram their ticket asks for.
func TestSize(t *testing.T) {
	// text is about kb KB of Markdown: mostly prose, with a heading, a list and a command now and then.
	text := func(kb int) string {
		section := "## A heading\n\n" +
			strings.Repeat("You ask the agent for the export, and it says what it will change before it does anything.\n", 6) +
			"\n- Read the plan.\n- Say what is missing.\n\n```sh\nagi install planning --dry-run\n```\n\n"
		return strings.Repeat(section, kb*1024/len(section))
	}
	var generated []book.Generated
	add := func(s book.Section, name string, kb int) {
		generated = append(generated, book.Generated{Section: s, Name: name, Title: "A page", Summary: "What the page is about, in one line", Markdown: text(kb)})
	}
	for _, p := range books(t)["guide"][0].Pages {
		kb := 0
		if p.Section == book.Items {
			kb = 2 // the facts, which internal/cli makes
		}
		if p.Draft {
			kb += 6
		}
		add(p.Section, p.Name, kb)
	}
	for i := range 25 {
		add(book.Commands, fmt.Sprintf("command-%d", i), 3)
	}
	full, err := book.New(book.Pages(), generated...)
	if err != nil {
		t.Fatal(err)
	}
	size := -len(epub)
	err = fs.WalkDir(build(t, full), ".", func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err == nil {
			size += int(info.Size())
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d pages, %d bytes without the EPUB", len(full.Pages), size)
	if size >= 1_000_000 {
		t.Errorf("the site has %d bytes, want less than 1,000,000", size)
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
	download := regexp.MustCompile(`href="(\.\./)?` + regexp.QuoteMeta(EPUBName(book.English)) + `" download`)
	for p, text := range pagesOf(t, site) {
		if !strings.Contains(text, version) || !download.MatchString(text) {
			t.Errorf("%s: no version or no download of the EPUB", p)
		}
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

	// Each page leads to the same one in the other language, also one that is not translated.
	switches := regexp.MustCompile(`<a class="button" href="([^"]+)" lang="([^"]+)" hreflang="([^"]+)">([^<]+)</a>`)
	for p, text := range pages {
		to, lang, name := "es-MX/"+p, "es-MX", "Español"
		if rest, ok := strings.CutPrefix(p, "es-MX/"); ok {
			to, lang, name = rest, "en-US", "English"
		}
		found := switches.FindAllStringSubmatch(text, -1)
		if len(found) != 1 || path.Join(path.Dir(p), found[0][1]) != to || found[0][2] != lang || found[0][3] != lang || found[0][4] != name {
			t.Errorf("%s: the links to other languages are %q, want one to %s", p, found, to)
		}
		if own := map[bool]string{true: "en-US", false: "es-MX"}[lang == "es-MX"]; !strings.Contains(text, `<html lang="`+own+`"`) {
			t.Errorf("%s has not the language %s", p, own)
		}
	}

	es := textsOf[book.Spanish]
	for name, wants := range map[string][]string{
		"es-MX/index.html": {es.HomeTitle, `href="../agi-guide.es-MX.epub" download`, `href="../guide.css"`, `href="start/why.html"`},
		"es-MX/start/why.html": {"<h1>Por qué</h1>", es.Outdated + ` <a href="../../start/why.html">` + es.ReadEnglish, `src="../../guide.js"`,
			`href="glossary.html"`, `href="../items/planning.html"`, "Empieza aquí"},
		"es-MX/start/quick-start.html":   {es.Untranslated + "</p>\n<div lang=\"en-US\">", "</div>"},
		"es-MX/items/planning.html":      {es.Untranslated},
		"es-MX/commands/install.html":    {"<p>Instala.</p>"},
		"es-MX/workflows/index.html":     {es.Sections[book.Workflows]},
		"es-MX/start/choose.html":        {es.DraftEmpty},
		"start/why.html":                 {`href="glossary.html"`, `href="../agi-guide.epub" download`},
		"workflows/idea-to-tickets.html": {`class="quiz"`},
	} {
		for _, want := range wants {
			if !strings.Contains(pages[name], want) {
				t.Errorf("%s has no %q", name, want)
			}
		}
	}
	for name, unwanted := range map[string]string{
		"es-MX/start/why.html": es.Untranslated, "es-MX/start/quick-start.html": es.Outdated, "es-MX/commands/install.html": es.Untranslated,
		"es-MX/workflows/idea-to-tickets.html": `class="quiz"`, "es-MX/start/choose.html": es.Untranslated,
	} {
		if strings.Contains(pages[name], unwanted) {
			t.Errorf("%s has %q", name, unwanted)
		}
	}
	if got := read(t, site, "agi-guide.es-MX.epub"); got != epub+"es-MX" {
		t.Errorf("the Spanish EPUB = %q", got)
	}

	var index []indexPage
	if err := json.Unmarshal([]byte(read(t, site, "es-MX/search.json")), &index); err != nil {
		t.Fatal(err)
	}
	if first := index[0]; first.Path != "start/why.html" || first.Title != "Por qué" || first.Section != "Empieza aquí" {
		t.Errorf("the first page of the Spanish search = %+v", first)
	}
}

// Every language has every word of the site.
// placeholders are the parts of a text that guide.js fills in, sorted.
func placeholders(text string) []string {
	return slices.Sorted(slices.Values(regexp.MustCompile(`\{\w+\}`).FindAllString(text, -1)))
}

func TestTexts(t *testing.T) {
	first := textsOf[book.English]
	english := map[reflect.Type]reflect.Value{
		reflect.TypeOf(first): reflect.ValueOf(first), reflect.TypeOf(first.script): reflect.ValueOf(first.script),
	}
	for _, lang := range book.Langs() {
		of := textsOf[lang]
		for _, v := range []reflect.Value{reflect.ValueOf(of), reflect.ValueOf(of.script)} {
			for i := range v.NumField() {
				name := v.Type().Field(i).Name
				note := lang == book.English && slices.Contains([]string{"Untranslated", "Outdated", "ReadEnglish"}, name)
				f := v.Field(i)
				if f.Kind() != reflect.String {
					continue
				}
				if (f.String() == "") != note {
					t.Errorf("%s: %s = %q", lang, name, f)
				}
				if got := placeholders(f.String()); !note && !slices.Equal(got, placeholders(english[v.Type()].Field(i).String())) {
					t.Errorf("%s: %s has the placeholders %q", lang, name, got)
				}
			}
		}
		if len(of.Sections) != len(book.Sections()) || lang.Name() == "" {
			t.Errorf("%s: %d sections, the name %q", lang, len(of.Sections), lang.Name())
		}
		for _, s := range book.Sections() {
			if s.Title(lang) == "" || of.Sections[s] == "" {
				t.Errorf("%s: the section %s has no title or no text", lang, s)
			}
		}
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
