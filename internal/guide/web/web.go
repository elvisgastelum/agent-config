// Package web turns the guide for people into a website of static files.
package web

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"path"
	"regexp"
	"strings"
	"testing/fstest"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

// EPUBName is the name of the EPUB in the language, in the root of the site.
func EPUBName(l book.Lang) string {
	if l == book.English {
		return "agi-guide.epub"
	}
	return "agi-guide." + string(l) + ".epub"
}

// Folder is the folder of the pages in the language: "" for English, else such as "es-MX/".
func Folder(l book.Lang) string {
	if l == book.English {
		return ""
	}
	return string(l) + "/"
}

// Edition is the guide in one language.
type Edition struct {
	Book *book.Book
	EPUB []byte // the download
}

// edition is an Edition with what its pages share.
type edition struct {
	Edition
	folder  string // of its pages in the site, see Folder
	entries []entry
	texts   texts
}

// entry is a page of the site: the home page, the page of a section or a page of the book.
type entry struct {
	path           string // in the site, such as "items/planning.html" or "es-MX/items/planning.html"
	Title, Summary string
	section        book.Section // "" for the home page
	page           book.Page    // only for a page of the book
	listed         bool         // in the navigation, the lists and the search
}

// isPage reports whether e is a page of the book.
func (e entry) isPage() bool { return e.page.Name != "" }

// link is a link to an entry, as seen from one page.
type link struct {
	Href, Title, Summary string
	Current              bool
	Pages                []link // of the open section in the navigation
}

// question is a question with the key its answer is saved under, which changes with its texts.
type question struct {
	book.Question
	Key string
}

// view is what the template shows on one page. A field that does not apply is empty.
type view struct {
	entry
	T                   texts
	Lang                book.Lang
	Home                *home // only on the home page
	Draft               bool
	Untranslated        book.Lang // the language of a page that is not in Lang yet
	English             string    // the address of the English page, on an older translation of it
	Languages           []language
	Root, HomeHref      string // the folder of the files that all languages share, and the home page
	EPUB, Version       string
	Nav                 []link
	Prev, Next, Section *link
	List                []link // the pages below this one, on the page of a section
	Body                template.HTML
	Contents            []heading // the headings of the page, for On this page
	PageKey             string
	Questions           []question
}

// language is a link to the same page in another language.
type language struct {
	Lang book.Lang
	Href string
}

// Site returns the files of the website of the guide for that version of agi, with the pages of each edition in the
// Folder of its language. All links are relative, so it works in any folder of a server.
func Site(agiVersion string, editions ...Edition) (fs.FS, error) {
	if len(editions) == 0 || strings.TrimSpace(agiVersion) == "" {
		return nil, errors.New("the site needs a book and the version of agi")
	}
	// The files of a MapFS have no time, so a server sends no Last-Modified and a browser never keeps
	// the page of an older agi.
	files := fstest.MapFS{}
	var errs []error
	add := func(name string, data []byte, err error) {
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
		} else if _, ok := files[name]; ok {
			errs = append(errs, fmt.Errorf("%s: two files of the site have this name", name))
		}
		files[name] = &fstest.MapFile{Data: data, Mode: 0o644}
	}
	sharedFiles(add)

	all := make([]edition, len(editions))
	for i, given := range editions {
		if len(given.EPUB) == 0 {
			return nil, fmt.Errorf("the site needs the EPUB in %s", given.Book.Lang)
		}
		add(EPUBName(given.Book.Lang), given.EPUB, nil)
		folder, t := Folder(given.Book.Lang), textsOf[given.Book.Lang]
		all[i] = edition{Edition: given, folder: folder, entries: entriesOf(given.Book, folder, t), texts: t}
	}
	for n, ed := range all {
		for i, e := range ed.entries {
			if !e.isPage() && !e.listed {
				continue // a section without a listed page
			}
			var out bytes.Buffer
			err := pageTemplate.Execute(&out, newView(agiVersion, all, n, i))
			add(e.path, out.Bytes(), err)
			for _, f := range e.page.Files {
				add(path.Join(path.Dir(e.path), f.Name), f.Data, nil)
			}
		}
		index, err := searchIndex(ed)
		add(ed.folder+"search.json", index, err)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return files, nil
}

// entriesOf returns the pages of the book in the folder of the site, in reading order.
func entriesOf(b *book.Book, folder string, t texts) []entry {
	out := []entry{{path: folder + "index.html", Title: t.Home.Name, Summary: t.Home.Summary, listed: true}}
	for _, s := range book.Sections() {
		head := len(out)
		out = append(out, entry{path: folder + string(s) + "/index.html", Title: s.Title(b.Lang), Summary: t.Sections[s], section: s})
		for _, p := range b.Pages {
			if p.Section != s {
				continue
			}
			listed := !p.Draft || p.XHTML != ""
			out[head].listed = out[head].listed || listed
			out = append(out, entry{path: folder + pagePath(p), Title: p.Title, Summary: p.Summary, section: s, page: p, listed: listed})
		}
	}
	return out
}

// pagePath is the path of the page in the folder of its language.
func pagePath(p book.Page) string { return path.Join(string(p.Section), p.Name+".html") }

// href is the relative address of the file to on the page from.
func href(from, to string) string {
	for {
		folder, rest, below := strings.Cut(from, "/")
		inside, same := strings.CutPrefix(to, folder+"/")
		if !below || !same {
			return strings.Repeat("../", strings.Count(from, "/")) + to
		}
		from, to = rest, inside
	}
}

// languages are the links from the page to the same one in the other languages. Each has the pages of the English
// book, see book.Translate.
func languages(all []edition, n int, from entry) []language {
	var out []language
	for m, other := range all {
		if m == n {
			continue
		}
		to := other.folder + strings.TrimPrefix(from.path, all[n].folder)
		out = append(out, language{Lang: other.Book.Lang, Href: href(from.path, to)})
	}
	return out
}

// newView returns what the template shows for the entry at the index i of the edition at the index n.
func newView(agiVersion string, all []edition, n, i int) view {
	ed := all[n]
	b, entries := ed.Book, ed.entries
	e := entries[i]
	to := func(target entry) link {
		return link{Href: href(e.path, target.path), Title: target.Title, Summary: target.Summary, Current: target.path == e.path}
	}
	v := view{
		entry: e, T: ed.texts, Lang: b.Lang, Draft: e.page.Draft, Languages: languages(all, n, e),
		Root: href(e.path, ""), HomeHref: href(e.path, ed.folder+"index.html"),
		EPUB: href(e.path, EPUBName(b.Lang)), Version: agiVersion,
	}
	if e.section == "" {
		v.Home = homeOf(ed, to)
	}
	if e.isPage() && !e.page.Draft && e.page.Lang != b.Lang {
		v.Untranslated = e.page.Lang
	}
	for _, l := range v.Languages {
		if e.page.Outdated && l.Lang == book.English {
			v.English = l.Href
		}
	}
	for j, other := range entries {
		if !other.listed {
			continue
		}
		l := to(other)
		switch {
		case j < i:
			v.Prev = &l
		case j > i && v.Next == nil:
			v.Next = &l
		}
		open := other.section == e.section
		switch {
		case !other.isPage():
			v.Nav = append(v.Nav, l)
			if open && e.isPage() {
				v.Section = &l
			}
		case open:
			// The section of a listed page is listed too, and stands before it.
			last := &v.Nav[len(v.Nav)-1]
			last.Pages = append(last.Pages, l)
			if !e.isPage() {
				v.List = append(v.List, l)
			}
		}
	}
	v.PageKey = path.Join(string(e.section), e.page.Name)
	written := b.Lang // the language of the text of the page
	if v.Untranslated != "" {
		written = v.Untranslated
	}
	v.Body, v.Contents = body(b.RewriteLinks(e.page.XHTML, func(target book.Page) string { return href(e.path, ed.folder+pagePath(target)) }), textsOf[written])
	if v.Untranslated != "" {
		return v // the questions of the site are not in the language of the page
	}
	for _, q := range e.page.Questions {
		v.Questions = append(v.Questions, question{Question: q, Key: fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "%#v", q)))[:12]})
	}
	if len(v.Questions) > 0 {
		v.Contents = append(v.Contents, heading{ID: "_questions", Text: template.HTML(template.HTMLEscapeString(ed.texts.Quiz.Questions))})
	}
	return v
}

var (
	inlineCode = regexp.MustCompile(`<code>[^<]*</code>`)
	optionName = regexp.MustCompile(`--[a-z][a-z-]*`)
)

// body is the text of a page of the book as HTML, with its headings. The book refuses raw HTML and escapes all text,
// so a tag here is always one of its own. t has the words of the language of the text.
func body(xhtml string, t texts) (template.HTML, []heading) {
	// A wide table or code block scrolls in its box, and the keyboard needs to reach the box to scroll it.
	region := func(label string) string {
		return `role="group" aria-label="` + template.HTMLEscapeString(label) + `" tabindex="0"`
	}
	xhtml = strings.NewReplacer(
		"<table>", `<div class="table" `+region(t.Reading.Table)+`><table>`, "</table>", "</table></div>",
		"<pre>", `<pre `+region(t.Reading.Code)+`>`,
	).Replace(xhtml)
	// A browser may break a line after a hyphen, and a lone -- means something else.
	xhtml = inlineCode.ReplaceAllStringFunc(xhtml, func(code string) string {
		return optionName.ReplaceAllString(code, "<span>$0</span>")
	})
	xhtml, contents := linkHeadings(xhtml)
	return template.HTML(xhtml), contents
}
