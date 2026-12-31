// Package book loads the guide for people, the pages of a website and an EPUB, and checks them.
// README.md describes the format of a page.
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

// Title is the heading of the section.
func (s Section) Title() string {
	return map[Section]string{Start: "Start here", Workflows: "Workflows", Items: "Items", Concepts: "Concepts", Commands: "Commands"}[s]
}

// Page is one page of the guide.
type Page struct {
	Section        Section
	Name           string // the file name without .md
	Title, Summary string // plain text
	Draft          bool
	XHTML          string // the text below the title, without the title; "" for a draft without facts
	Questions      []Question
	Files          []File // the diagrams, sorted by name

	file    string // the file of the page in messages
	order   int
	aliases []string
	texts   []source
	ids     map[string]bool // the ids of the headings shown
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
}

// Book is the whole guide.
type Book struct {
	Pages []Page // in reading order: by section, order, name
}

//go:embed pages
var embedded embed.FS

// Pages returns the embedded pages folder, rooted at it.
func Pages() fs.FS {
	sub, err := fs.Sub(embedded, "pages")
	if err != nil {
		panic(err) // "pages" is a valid path, so this cannot happen
	}
	return sub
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
// that the book does not have loses its address and stays as text.
func (b *Book) RewriteLinks(xhtml string, to func(target Page) string) string {
	// A match is always a link: raw HTML is refused and goldmark escapes all text.
	return pageHref.ReplaceAllStringFunc(xhtml, func(a string) string {
		m := pageHref.FindStringSubmatch(a)
		target, ok := b.Find(Section(m[1]), m[2])
		if !ok {
			return "<a"
		}
		return `<a href="` + html.EscapeString(to(target)) + m[3] + `"`
	})
}
