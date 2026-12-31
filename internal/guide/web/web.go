// Package web turns the guide for people into a website of static files.
package web

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing/fstest"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

//go:embed assets
var assets embed.FS

var pageTemplate = template.Must(template.New("page.html").
	Funcs(template.FuncMap{"parts": parts, "plain": plain}).
	ParseFS(assets, "assets/page.html"))

// EPUBName is the name of the EPUB in the root of the site.
const EPUBName = "agi-guide.epub"

// Options is what the site shows besides the book.
type Options struct {
	EPUB    []byte // the download
	Version string // the version of agi the guide is for
}

// sectionTexts says what each section is for.
var sectionTexts = map[book.Section]string{
	book.Start:     "What agi is for, and your first steps with it.",
	book.Workflows: "Ways to work with coding agents. Each page says when the workflow fits and what you do.",
	book.Items:     "What agi can install. Each page says what the item adds, which settings it has and how to remove it.",
	book.Concepts:  "Ideas that many pages use, explained once.",
	book.Commands:  "Every command, with its arguments and what it changes.",
}

// firstPages are the ways into the guide that the home page leads with.
var firstPages = []string{"why", "quick-start", "zero-to-hero", "choose"}

// entry is a page of the site: the home page, the page of a section or a page of the book.
type entry struct {
	path           string // in the site, such as "items/planning.html"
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
	Home, Draft         bool
	Root, EPUB, Version string
	Nav                 []link
	Prev, Next, Section *link
	First, List         []link // the ways in on the home page, and the sections or the pages below this one
	Body                template.HTML
	PageKey             string
	Questions           []question
}

// Site returns the files of the website of b. All its links are relative, so it works in any folder
// of a server.
func Site(b *book.Book, o Options) (fs.FS, error) {
	if len(o.EPUB) == 0 || strings.TrimSpace(o.Version) == "" {
		return nil, errors.New("the site needs the EPUB and the version of agi")
	}
	// The files of a MapFS have no time, so a server sends no Last-Modified and a browser never keeps
	// the page of an older agi.
	files := fstest.MapFS{EPUBName: {Data: o.EPUB, Mode: 0o644}}
	var errs []error
	add := func(name string, data []byte, err error) {
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", name, err))
		} else if _, ok := files[name]; ok {
			errs = append(errs, fmt.Errorf("%s: two files of the site have this name", name))
		}
		files[name] = &fstest.MapFile{Data: data, Mode: 0o644}
	}
	for _, name := range []string{"guide.css", "guide.js", "theme.js", "icon.svg"} {
		data, err := assets.ReadFile("assets/" + name)
		add(name, data, err)
	}

	entries := entriesOf(b)
	for i, e := range entries {
		if !e.isPage() && !e.listed {
			continue // a section without a listed page
		}
		var out bytes.Buffer
		err := pageTemplate.Execute(&out, newView(b, o, entries, i))
		add(e.path, out.Bytes(), err)
		for _, f := range e.page.Files {
			add(path.Join(string(e.section), f.Name), f.Data, nil)
		}
	}
	index, err := searchIndex(entries)
	add("search.json", index, err)
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return files, nil
}

// entriesOf returns the pages of the site in reading order.
func entriesOf(b *book.Book) []entry {
	out := []entry{{path: "index.html", Title: "Home", Summary: "What agi does, how to start, and every item and command.", listed: true}}
	for _, s := range book.Sections() {
		head := len(out)
		out = append(out, entry{path: string(s) + "/index.html", Title: s.Title(), Summary: sectionTexts[s], section: s})
		for _, p := range b.Pages {
			if p.Section != s {
				continue
			}
			listed := !p.Draft || p.XHTML != ""
			out[head].listed = out[head].listed || listed
			out = append(out, entry{path: pagePath(p), Title: p.Title, Summary: p.Summary, section: s, page: p, listed: listed})
		}
	}
	return out
}

func pagePath(p book.Page) string { return path.Join(string(p.Section), p.Name+".html") }

// href is the relative address of the file to on the page from. No page is deeper than one folder.
func href(from, to string) string {
	folder, _ := path.Split(from)
	if rest, ok := strings.CutPrefix(to, folder); ok {
		return rest
	}
	return "../" + to
}

// newView returns what the template shows for the entry at the index i.
func newView(b *book.Book, o Options, entries []entry, i int) view {
	e := entries[i]
	to := func(target entry) link {
		return link{Href: href(e.path, target.path), Title: target.Title, Summary: target.Summary, Current: target.path == e.path}
	}
	v := view{
		entry: e, Home: e.section == "", Draft: e.page.Draft,
		Root: strings.TrimSuffix(href(e.path, "index.html"), "index.html"), EPUB: href(e.path, EPUBName), Version: o.Version,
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
			if v.Home && other.section != "" {
				v.List = append(v.List, l)
			}
		case open:
			// The section of a listed page is listed too, and stands before it.
			last := &v.Nav[len(v.Nav)-1]
			last.Pages = append(last.Pages, l)
			if !e.isPage() {
				v.List = append(v.List, l)
			}
		case v.Home && other.section == book.Start && slices.Contains(firstPages, other.page.Name):
			v.First = append(v.First, l)
		}
	}
	v.PageKey = path.Join(string(e.section), e.page.Name)
	v.Body = body(b.RewriteLinks(e.page.XHTML, func(target book.Page) string { return href(e.path, pagePath(target)) }))
	for _, q := range e.page.Questions {
		v.Questions = append(v.Questions, question{Question: q, Key: fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "%#v", q)))[:12]})
	}
	return v
}

var (
	inlineCode = regexp.MustCompile(`<code>[^<]*</code>`)
	optionName = regexp.MustCompile(`--[a-z][a-z-]*`)
	tableBox   = strings.NewReplacer("<table>", `<div class="table"><table>`, "</table>", "</table></div>")
)

// body is the text of a page of the book as HTML. The book refuses raw HTML and escapes all text,
// so a tag here is always one of its own.
func body(xhtml string) template.HTML {
	xhtml = tableBox.Replace(xhtml) // a wide table scrolls in its box, not with the page
	// A browser may break a line after a hyphen, and a lone -- means something else.
	return template.HTML(inlineCode.ReplaceAllStringFunc(xhtml, func(code string) string {
		return optionName.ReplaceAllString(code, "<span>$0</span>")
	}))
}
