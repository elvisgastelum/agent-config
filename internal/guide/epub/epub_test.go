package epub_test

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"image/png"
	"io"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
	"github.com/elvisgastelum/agent-config/internal/guide/epub"
)

const (
	draft = "---\ntitle: Draft\nsummary: S\norder: 2\ndraft: true\n---\n"
	svg   = `<svg xmlns="http://www.w3.org/2000/svg"><title>t</title><desc>d</desc></svg>` + "\n"
	intro = `---
title: 'A & B < "C"'
summary: S
order: 1
---
## Here

| n | m |
|---|---|
| 1 | 2 |

` + "```sh\nagi install\n\nagi status\n```" + `

![The flow](intro.svg)

[item](../items/planning.md) [alias](../commands/plans.md) [head](../items/planning.md#an-example)
[own](#here) [gone](../items/empty.md) [web](https://example.com/x)
`
	questions = `- question: ZQUESTION
  answers:
    - {text: ZRIGHT, correct: true, explanation: ZWHY}
    - {text: ZWRONG, explanation: ZWHYNOT}
`
)

var options = epub.Options{Version: "1.2.3", Date: time.Date(2026, 12, 30, 1, 0, 0, 0, time.UTC)}

// files is the pages folder of the small book.
func files() map[string]string {
	return map[string]string{
		"start/intro.md":             intro,
		"start/intro.questions.yaml": questions,
		"start/intro.svg":            svg,
		"items/planning.md":          "---\ntitle: Planning\nsummary: S\norder: 1\n---\n## An example\n\nx\n",
		"items/facts.md":             draft,
		"items/empty.md":             draft,
		"concepts/unwritten.md":      draft,
	}
}

func build(t *testing.T, files map[string]string, gen ...book.Generated) *book.Book {
	t.Helper()
	folder := fstest.MapFS{}
	for name, text := range files {
		folder[name] = &fstest.MapFile{Data: []byte(text)}
	}
	b, err := book.New(folder, gen...)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func small(t *testing.T, files map[string]string) *book.Book {
	t.Helper()
	return build(t, files,
		book.Generated{Section: book.Items, Name: "facts", Title: "G", Summary: "H", Markdown: "ZFACTS\n"},
		book.Generated{Section: book.Commands, Name: "planning", Title: "Plan", Summary: "H", Markdown: "x\n", Aliases: []string{"plans"}})
}

func write(t *testing.T, b *book.Book, o epub.Options) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := epub.Write(&out, b, o); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func open(t *testing.T, data []byte) *zip.Reader {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	return z
}

// unzip returns the files of the zip by name.
func unzip(t *testing.T, data []byte) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, f := range open(t, data).File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		text, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name] = string(text)
	}
	return out
}

func unmarshal(t *testing.T, text string, out any) {
	t.Helper()
	if err := xml.Unmarshal([]byte(text), out); err != nil {
		t.Fatal(err)
	}
}

type opf struct {
	Items []struct {
		ID         string `xml:"id,attr"`
		Href       string `xml:"href,attr"`
		MediaType  string `xml:"media-type,attr"`
		Properties string `xml:"properties,attr"`
	} `xml:"manifest>item"`
	Spine []struct {
		IDRef string `xml:"idref,attr"`
	} `xml:"spine>itemref"`
}

// ownURL starts a reference to a part of the same file, such as url(#a) or url('#a').
var ownURL = regexp.MustCompile(`url\(\s*(["']|&quot;|&apos;|&#34;|&#39;)?#`)

// verify checks that data, the EPUB of b with options, needs no other file and has no script and no question.
func verify(t *testing.T, data []byte, b *book.Book) {
	t.Helper()
	all := unzip(t, data)
	type address struct {
		file, element, value string
		plain                bool // in no namespace
	}
	var addresses []address
	ids := map[string]bool{} // by file#id
	for name, text := range all {
		if strings.Contains(text, "Download as EPUB") { // only the website offers the file
			t.Errorf("%s: offers the EPUB", name)
		}
		if ext := path.Ext(name); ext == ".css" || ext == ".svg" {
			if strings.Contains(ownURL.ReplaceAllString(text, ""), "url(") || strings.Contains(text, "@import") {
				t.Errorf("%s: loads a file with url( or @import", name)
			}
		}
		if !slices.Contains([]string{".xhtml", ".opf", ".ncx", ".svg", ".xml"}, path.Ext(name)) {
			continue
		}
		d := xml.NewDecoder(strings.NewReader(text))
		for {
			token, err := d.Token()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Errorf("%s: %v", name, err)
				break
			}
			e, ok := token.(xml.StartElement)
			if !ok {
				continue
			}
			if e.Name.Local == "script" || e.Name.Local == "style" && path.Ext(name) == ".xhtml" {
				t.Errorf("%s: the element %s", name, e.Name.Local)
			}
			for _, a := range e.Attr {
				switch {
				case strings.HasPrefix(a.Name.Local, "on"):
					t.Errorf("%s: the attribute %s", name, a.Name.Local)
				case a.Name.Local == "id" && a.Name.Space == "":
					ids[name+"#"+a.Value] = true
				case a.Name.Local == "href" || a.Name.Local == "src":
					addresses = append(addresses, address{name, e.Name.Local, a.Value, a.Name.Space == ""})
				}
			}
		}
	}
	for _, a := range addresses {
		if a.element == "a" && a.plain && strings.HasPrefix(a.value, "https://") {
			continue
		}
		u, err := url.Parse(a.value)
		if err != nil || u.Scheme != "" || u.Host != "" {
			t.Errorf("%s: the address %q leaves the file", a.file, a.value)
			continue
		}
		file, id, hasID := strings.Cut(a.value, "#")
		target := a.file
		if file != "" {
			target = path.Join(path.Dir(a.file), file)
		}
		if _, ok := all[target]; !ok || hasID && !ids[target+"#"+id] {
			t.Errorf("%s: the address %q has no target", a.file, a.value)
		}
	}
	unasked := &book.Book{Lang: b.Lang, Pages: slices.Clone(b.Pages)}
	for i := range unasked.Pages {
		unasked.Pages[i].Questions = nil
	}
	if !bytes.Equal(data, write(t, unasked, options)) {
		t.Error("the questions change the file")
	}
	var container struct {
		Root struct {
			Path string `xml:"full-path,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	unmarshal(t, all["META-INF/container.xml"], &container)
	var pack opf
	unmarshal(t, all[container.Root.Path], &pack)
	var listed, there []string
	for _, i := range pack.Items {
		listed = append(listed, "EPUB/"+i.Href)
	}
	for name := range all {
		if strings.HasPrefix(name, "EPUB/") && name != "EPUB/package.opf" {
			there = append(there, name)
		}
	}
	slices.Sort(listed)
	slices.Sort(there)
	if !slices.Equal(listed, there) {
		t.Errorf("manifest = %v, want %v", listed, there)
	}
}

func TestContainer(t *testing.T) {
	data := write(t, small(t, files()), options)
	z := open(t, data)
	var names []string
	for _, f := range z.File {
		names = append(names, f.Name)
		if !f.Modified.Equal(time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)) {
			t.Errorf("%s: time %v", f.Name, f.Modified)
		}
		method := zip.Deflate
		if f.Name == "mimetype" {
			method = zip.Store
		}
		if f.Method != method {
			t.Errorf("%s: method %d", f.Name, f.Method)
		}
	}
	want := []string{"mimetype", "META-INF/container.xml", "EPUB/package.opf", "EPUB/nav.xhtml", "EPUB/toc.ncx",
		"EPUB/style.css", "EPUB/cover.png", "EPUB/cover.xhtml", "EPUB/introduction.xhtml", "EPUB/start-intro.xhtml", "EPUB/intro.svg", "EPUB/items-planning.xhtml",
		"EPUB/items-facts.xhtml", "EPUB/commands-planning.xhtml"}
	if !slices.Equal(names, want) {
		t.Errorf("files = %v, want %v", names, want)
	}
	const start = "mimetypeapplication/epub+zip"
	if got := string(data[30 : 30+len(start)]); got != start || len(z.File[0].Extra) != 0 || z.File[0].Flags&0x8 != 0 {
		t.Errorf("mimetype = %q, extra %v, flags %x", got, z.File[0].Extra, z.File[0].Flags)
	}
}

func TestPages(t *testing.T) {
	all := unzip(t, write(t, small(t, files()), options))
	for name, want := range map[string][]string{
		"EPUB/cover.xhtml":        {`<body class="cover">`, "<title>The Agent Config Guide</title>\n<image ", `xlink:href="cover.png"`},
		"EPUB/introduction.xhtml": {"<h1>Introduction</h1>", `<p class="edition">Version 1.2.3, 2026-12-30</p>`},
		"EPUB/start-intro.xhtml": {
			`<p class="section">Start here</p>`, `<h1>A &amp; B &lt; &#34;C&#34;</h1>`, `<p class="summary">S</p>`,
			`<a href="items-planning.xhtml">item</a>`, `<a href="commands-planning.xhtml">alias</a>`,
			`<a href="items-planning.xhtml#an-example">head</a>`, `<a href="#here">own</a>`, `<a>gone</a>`,
			`<a href="https://example.com/x">web</a>`, `<img src="intro.svg" alt="The flow" />`,
			"<span class=\"line\">agi install\n</span><span class=\"line\">\n</span><span class=\"line\">agi status\n</span></code></pre>",
		},
		"EPUB/items-facts.xhtml": {"<p>ZFACTS</p>"},
	} {
		for _, part := range want {
			if !strings.Contains(all[name], part) {
				t.Errorf("%s: no %q in %s", name, part, all[name])
			}
		}
	}
	var pack opf
	unmarshal(t, all["EPUB/package.opf"], &pack)
	types := map[string]string{".png": "image/png", ".xhtml": "application/xhtml+xml", ".svg": "image/svg+xml", ".css": "text/css", ".ncx": "application/x-dtbncx+xml"}
	for _, i := range pack.Items {
		properties := map[string]string{"nav.xhtml": "nav", "cover.png": "cover-image", "cover.xhtml": "svg"}[i.Href]
		if i.ID != i.Href || i.MediaType != types[path.Ext(i.Href)] || i.Properties != properties {
			t.Errorf("item = %+v", i)
		}
	}
}

func TestLanguage(t *testing.T) {
	english := small(t, files())
	b, err := book.Translate(english, book.Spanish, fstest.MapFS{
		"es-MX/items/planning.md": {Data: []byte("---\ntitle: Planeación\nsummary: S\nsource: x\n---\n## Un ejemplo {#an-example}\n\nx\n")},
	}, book.Generated{Section: book.Commands, Name: "planning", Title: "Planea", Summary: "H", Markdown: "equis\n", Aliases: []string{"plans"}})
	if err != nil {
		t.Fatal(err)
	}
	data := write(t, b, options)
	verify(t, data, b)
	all := unzip(t, data)
	for name, want := range map[string][]string{
		"EPUB/package.opf":             {`xml:lang="es-MX"`, "<dc:language>es-MX</dc:language>", "<dc:title>La guía de Agent Config</dc:title>"},
		"EPUB/cover.xhtml":             {"<title>La guía de Agent Config</title>\n<image "},
		"EPUB/introduction.xhtml":      {"<h1>Introducción</h1>", `<p class="edition">Versión 1.2.3, 2026-12-30</p>`},
		"EPUB/nav.xhtml":               {`lang="es-MX" xml:lang="es-MX"`, "<h1>Contenido</h1>", "<span>Empieza aquí</span>"},
		"EPUB/toc.ncx":                 {`xml:lang="es-MX"`, "<text>Elementos</text>"},
		"EPUB/items-planning.xhtml":    {`<p class="note">La página en inglés cambió después de esta traducción.</p>` + "\n<h1>Planeación</h1>"},
		"EPUB/start-intro.xhtml":       {"en español. Aquí está en inglés.</p>\n<div lang=\"en-US\" xml:lang=\"en-US\">\n<h1>", "</div>\n</body>"},
		"EPUB/commands-planning.xhtml": {"<p>equis</p>"},
	} {
		for _, part := range want {
			if !strings.Contains(all[name], part) {
				t.Errorf("%s: no %q in %s", name, part, all[name])
			}
		}
	}
	if text := all["EPUB/commands-planning.xhtml"]; strings.Contains(text, "note") || strings.Contains(text, "<div") {
		t.Errorf("a page that is translated has a note: %s", text)
	}
	if text := unzip(t, write(t, english, options))["EPUB/package.opf"]; !strings.Contains(text, "<dc:language>en-US</dc:language>") {
		t.Errorf("the English package has another language: %s", text)
	}
}

// TestCover: an e-reader finds the cover by its property, an old one by the meta element that names its id.
func TestCover(t *testing.T) {
	seen := map[string]book.Lang{}
	for _, lang := range book.Langs() {
		b := small(t, files())
		b.Lang = lang
		all := unzip(t, write(t, b, options))
		if !strings.Contains(all["EPUB/package.opf"], `<meta name="cover" content="cover.png"/>`) {
			t.Errorf("%s: the package does not name the cover: %s", lang, all["EPUB/package.opf"])
		}
		data := all["EPUB/cover.png"]
		size, err := png.DecodeConfig(strings.NewReader(data))
		if err != nil || size.Width != 1600 || size.Height != 2560 {
			t.Errorf("%s: the cover is %d by %d, %v", lang, size.Width, size.Height, err)
		}
		if other, twice := seen[data]; twice {
			t.Errorf("%s has the cover of %s", lang, other)
		}
		seen[data] = lang
		if source, err := os.ReadFile("cover." + string(lang) + ".svg"); err != nil || !strings.Contains(string(source), "<text ") {
			t.Errorf("%s: no source of the cover: %v", lang, err)
		}
	}
}

// TestIntroduction: it names each part of the book, and every link of it leads to a page, the same in all languages.
func TestIntroduction(t *testing.T) {
	english, err := book.New(book.Pages())
	if err != nil {
		t.Fatal(err)
	}
	links := map[book.Lang][]string{}
	for _, lang := range book.Langs() {
		b := *english
		b.Lang = lang
		text := unzip(t, write(t, &b, options))["EPUB/introduction.xhtml"]
		for _, s := range book.Sections() {
			if !strings.Contains(text, "<li><strong>"+s.Title(lang)+"</strong> ") {
				t.Errorf("%s: the introduction does not name the part %q", lang, s.Title(lang))
			}
		}
		if strings.Contains(text, "<a>") {
			t.Errorf("%s: a link of the introduction has no page: %s", lang, text)
		}
		for _, m := range regexp.MustCompile(`<a href="([^"]*\.xhtml)"`).FindAllStringSubmatch(text, -1) {
			links[lang] = append(links[lang], m[1])
		}
		slices.Sort(links[lang])
		if len(links[lang]) == 0 || !slices.Equal(links[lang], links[book.English]) {
			t.Errorf("%s: links = %v, want %v", lang, links[lang], links[book.English])
		}
	}
}

type navPoint struct {
	Label   string `xml:"navLabel>text"`
	Order   int    `xml:"playOrder,attr"`
	Content struct {
		Src string `xml:"src,attr"`
	} `xml:"content"`
	Points []navPoint `xml:"navPoint"`
}

func TestContents(t *testing.T) {
	all := unzip(t, write(t, small(t, files()), options))
	var nav struct {
		Sections []struct {
			Link struct {
				Href string `xml:"href,attr"`
			} `xml:"a"`
			Title string `xml:"span"`
			Pages []struct {
				Href string `xml:"href,attr"`
			} `xml:"ol>li>a"`
		} `xml:"body>nav>ol>li"`
	}
	unmarshal(t, all["EPUB/nav.xhtml"], &nav)
	var ncx struct {
		Points []navPoint `xml:"navMap>navPoint"`
	}
	unmarshal(t, all["EPUB/toc.ncx"], &ncx)
	var pack opf
	unmarshal(t, all["EPUB/package.opf"], &pack)

	var inNav, inNCX, inSpine []string
	if len(nav.Sections) == 0 || nav.Sections[0].Link.Href != "introduction.xhtml" || len(ncx.Points) == 0 || ncx.Points[0].Content.Src != "introduction.xhtml" || ncx.Points[0].Order != 1 {
		t.Fatalf("the contents do not start with the introduction: %+v, %+v", nav.Sections, ncx.Points)
	}
	for _, s := range nav.Sections[1:] {
		inNav = append(inNav, s.Title)
		for _, p := range s.Pages {
			inNav = append(inNav, p.Href)
		}
	}
	order := 1
	for _, s := range ncx.Points[1:] {
		inNCX = append(inNCX, s.Label)
		if len(s.Points) == 0 || s.Order != s.Points[0].Order || s.Content.Src != s.Points[0].Content.Src {
			t.Errorf("section = %+v", s)
		}
		for _, p := range s.Points {
			inNCX = append(inNCX, p.Content.Src)
			if order++; p.Order != order {
				t.Errorf("playOrder of %s = %d, want %d", p.Content.Src, p.Order, order)
			}
		}
	}
	for _, i := range pack.Spine {
		inSpine = append(inSpine, i.IDRef)
	}
	want := []string{"Start here", "start-intro.xhtml", "Items", "items-planning.xhtml", "items-facts.xhtml", "Commands", "commands-planning.xhtml"}
	if !slices.Equal(inNav, want) || !slices.Equal(inNCX, want) {
		t.Errorf("nav = %v, ncx = %v, want %v", inNav, inNCX, want)
	}
	spine := []string{"cover.xhtml", "introduction.xhtml", "nav.xhtml", "start-intro.xhtml", "items-planning.xhtml", "items-facts.xhtml", "commands-planning.xhtml"}
	if !slices.Equal(inSpine, spine) {
		t.Errorf("spine = %v, want %v", inSpine, spine)
	}
}

func TestClosed(t *testing.T) {
	b := small(t, files())
	verify(t, write(t, b, options), b)

	plain, err := book.New(book.Pages())
	if err != nil {
		t.Fatal(err)
	}
	var facts []book.Generated
	for _, p := range plain.Pages {
		facts = append(facts, book.Generated{Section: p.Section, Name: p.Name, Title: p.Title, Summary: p.Summary, Markdown: "Facts.\n"})
	}
	full, err := book.New(book.Pages(), facts...)
	if err != nil {
		t.Fatal(err)
	}
	verify(t, write(t, full, options), full)
}

func TestSameBytes(t *testing.T) {
	data := write(t, small(t, files()), options)
	later := options
	later.Date = time.Date(2026, 12, 29, 23, 0, 0, 0, time.FixedZone("west", -3*60*60))
	crlf := files()
	for name, text := range crlf {
		crlf[name] = strings.ReplaceAll(text, "\n", "\r\n")
	}
	for name, other := range map[string][]byte{
		"again":      write(t, small(t, files()), options),
		"other hour": write(t, small(t, files()), later),
		"CRLF":       write(t, small(t, crlf), options),
	} {
		if !bytes.Equal(data, other) {
			t.Errorf("%s: other bytes", name)
		}
	}

	uuid := regexp.MustCompile(`urn:uuid:[0-9a-f]{8}-[0-9a-f]{4}-8[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}`)
	identifier := func(data []byte) string { return uuid.FindString(unzip(t, data)["EPUB/package.opf"]) }
	version, day, changed := options, options, files()
	version.Version = "1.2.4"
	day.Date = day.Date.AddDate(0, 0, 1)
	changed["items/planning.md"] += "more\n"
	seen := []string{identifier(data)}
	for _, other := range [][]byte{
		write(t, small(t, files()), version),
		write(t, small(t, files()), day),
		write(t, small(t, changed), options),
	} {
		id := identifier(other)
		if id == "" || slices.Contains(seen, id) {
			t.Errorf("identifier = %q, after %v", id, seen)
		}
		seen = append(seen, id)
	}
}

// full is a writer that takes no byte.
type full struct{}

var errFull = errors.New("full")

func (full) Write([]byte) (int, error) { return 0, errFull }

func TestErrors(t *testing.T) {
	b := small(t, files())
	drafts := build(t, map[string]string{"items/a.md": draft})
	for _, c := range []struct {
		name string
		book *book.Book
		o    epub.Options
		want string // a part of the error
	}{
		{name: "blank version", book: b, o: epub.Options{Version: " ", Date: options.Date}, want: "version"},
		{name: "zero date", book: b, o: epub.Options{Version: "1"}, want: "date"},
		{name: "only drafts", book: drafts, o: options, want: "the book has no page with text"},
	} {
		if err := epub.Write(io.Discard, c.book, c.o); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Write = %v, want an error with %q", c.name, err, c.want)
		}
	}
	if err := epub.Write(full{}, b, options); !errors.Is(err, errFull) {
		t.Errorf("Write = %v, want %v", err, errFull)
	}
}

func TestStyle(t *testing.T) {
	style := unzip(t, write(t, small(t, files()), options))["EPUB/style.css"]
	sizes := regexp.MustCompile(`font-size:\s*([^;}]*)`).FindAllStringSubmatch(style, -1)
	if len(sizes) == 0 {
		t.Error("no font-size")
	}
	for _, m := range sizes {
		if !strings.HasSuffix(strings.TrimSpace(m[1]), "em") {
			t.Errorf("font-size %q is not in em", m[1])
		}
	}
	if !regexp.MustCompile(`(?m)^img \{[^}]*background-color: #fff;`).MatchString(style) {
		t.Error("img has no white ground")
	}
}
