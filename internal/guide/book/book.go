// Package book loads the guide for people, the pages of a website and an EPUB, in each of its
// languages, and checks them. README.md describes the format of a page and of a translation.
package book

import (
	"embed"
	"html"
	"io/fs"
	"regexp"
	"slices"
)

// Section is a part of the guide, and the folder of its pages.
type Section string

// The sections of the guide.
const (
	Start     Section = "start"
	Workflows Section = "workflows"
	Items     Section = "items"
	Concepts  Section = "concepts"
	Commands  Section = "commands" // generated pages only
)

// Sections returns the sections in reading order, a fresh copy.
func Sections() []Section { return []Section{Start, Workflows, Items, Concepts, Commands} }

// Page is one page of the guide.
type Page struct {
	Section        Section
	Name           string // the file name without .md
	Title, Summary string // plain text
	Lang           Lang   // of the text: English for a page that is not translated yet
	Draft          bool
	Outdated       bool   // the English page changed after this translation of it
	XHTML          string // the text below the title, without the title; "" for a draft without facts
	Questions      []Question
	Files          []File // the diagrams, sorted by name

	file     string // the file of the page in messages
	order    int
	aliases  []string
	texts    []source
	headings []heading // those shown, in order
	source   string    // of an English page that has a file and is no draft: what a translation of it names
	fault    string    // what keeps a translation from being up to date, for Check
}

// heading is a heading of a page.
type heading struct {
	level int
	id    string
}

// File is a diagram of a page.
type File struct {
	Name string // as the page writes it, such as "planning.svg"
	Data []byte
}

// Question asks the reader about a page. Its texts are plain text, where only a part between
// backticks is code.
type Question struct {
	Question string
	Answers  []Answer // two to four, one of them correct
}

// Answer is one choice of a question.
type Answer struct {
	Text        string
	Correct     bool
	Explanation string
}

// Generated is Markdown made by agi. It goes below the text of the page of the same section and
// name, or is a page of its own.
type Generated struct {
	Section        Section
	Name           string
	Title, Summary string // used when it is a page of its own; the summary also opens a draft
	Order          int    // place in the section when it is a page of its own; 0 is last
	Markdown       string
	Aliases        []string // other names that links in the section may use, for a page that covers several commands
	Outdated       bool     // a translation that still has parts in English
}

// Book is the whole guide in one language.
type Book struct {
	Lang  Lang
	Pages []Page // in reading order: by section, order, name

	english *Book // the book this one translates, nil for the English one
}

//go:embed pages translations
var embedded embed.FS

// Pages returns the embedded folder of the English pages, rooted at it.
func Pages() fs.FS { return folder("pages") }

// Translations returns the embedded translations, one folder for each language but English.
func Translations() fs.FS { return folder("translations") }

func folder(name string) fs.FS {
	sub, err := fs.Sub(embedded, name)
	if err != nil {
		panic(err) // the names are valid paths, so this cannot happen
	}
	return sub
}

// page returns the page of the section with the name.
func (b *Book) page(section Section, name string) (Page, bool) {
	for _, p := range b.Pages {
		if p.Section == section && p.Name == name {
			return p, true
		}
	}
	return Page{}, false
}

// Find returns the page of the section with the name or alias.
func (b *Book) Find(section Section, name string) (Page, bool) {
	for _, p := range b.Pages {
		if p.Section == section && (p.Name == name || slices.Contains(p.aliases, name)) {
			return p, true
		}
	}
	return Page{}, false
}

// pageAddress is the address of a link to a page: section, name and fragment.
const pageAddress = `\.\./(start|workflows|items|concepts|commands)/([^"/#]+)\.md(#[^"]*)?`

var pageHref = regexp.MustCompile(`<a href="` + pageAddress + `"`)

// RewriteLinks puts the address that to gives in each link of xhtml to a page. A link to a page
// that the book does not have loses its address and stays as text. A link to a heading that the page does not
// have, as when only one of the two pages has a new translation, leads to the top of the page.
func (b *Book) RewriteLinks(xhtml string, to func(target Page) string) string {
	// A match is always a link: raw HTML is refused and goldmark escapes all text.
	return pageHref.ReplaceAllStringFunc(xhtml, func(a string) string {
		m := pageHref.FindStringSubmatch(a)
		target, ok := b.Find(Section(m[1]), m[2])
		if !ok {
			return "<a"
		}
		if m[3] != "" && !target.has(html.UnescapeString(m[3][1:])) {
			m[3] = ""
		}
		return `<a href="` + html.EscapeString(to(target)) + m[3] + `"`
	})
}
