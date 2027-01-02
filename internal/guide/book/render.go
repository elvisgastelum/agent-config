package book

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/renderer/html"
)

// source is a text of a page, with what Check needs of it.
type source struct {
	file  string
	lines []textLine
	links []link
}

// textLine is a line of code or a piece of prose.
type textLine struct {
	text string
	line int
	code bool
}

// link is the address of a link or an image.
type link struct {
	address string
	line    int
	image   bool
}

var (
	markdownParser = parser.New(parser.WithAutoHeadingID(), parser.WithExtensions(extension.NewTableParser()))
	// A translation names the English id of each heading, as in `## Uso {#usage}`, so a link works in every language.
	translationParser = parser.New(parser.WithAutoHeadingID(), parser.WithAttribute(), parser.WithExtensions(extension.NewTableParser()))
	// No alignment of table cells: an align attribute is no valid XHTML5 for an EPUB, and a content
	// security policy blocks a style attribute.
	xhtmlRenderer = html.New(html.WithXHTML(), html.WithExtensions(
		extension.NewTableHTMLRenderer(extension.WithTableCellAlignMethod(extension.TableCellAlignNone))))
)

// shellComment starts a comment in a code block: its text is prose.
var shellComment = regexp.MustCompile(`(^|\s)#+\s`)

// render returns the XHTML of the markdown of the file, and adds its links and headings to p.
// A heading gets no id that p has already.
func (l *loader) render(p *Page, file, markdown string) string {
	src := []byte(markdown)
	context := parser.NewContext()
	for _, h := range p.headings {
		context.IDs().Put([]byte(h.id))
	}
	markdownParser := markdownParser
	if l.english != nil {
		markdownParser = translationParser
	}
	doc := markdownParser.Parse(src, parser.WithContext(context))
	s := source{file: file}
	line := func(n ast.Node) int {
		// Code with a `\|` in a table cell has no position, its cell has one.
		for n.Pos() < 0 && n.Parent() != nil {
			n = n.Parent()
		}
		return 1 + strings.Count(markdown[:max(n.Pos(), 0)], "\n")
	}
	err := ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n.(type) {
		case *ast.Link, *ast.AutoLink:
			for up := n.Parent(); up != nil; up = up.Parent() {
				if _, ok := up.(*ast.Heading); ok {
					l.fault(fmt.Sprintf("%s:%d", file, line(n)), "a heading has no link: on the website the heading is a link to itself")
				}
			}
		}
		switch n := n.(type) {
		case *ast.Link:
			s.links = append(s.links, link{address: n.Destination.Value(src), line: line(n)})
		case *ast.AutoLink:
			s.links = append(s.links, link{address: n.Destination.Value(src), line: line(n)})
		case *ast.Image:
			s.links = append(s.links, link{address: n.Destination.Value(src), line: line(n), image: true})
			words, plain := "", true
			for c := range n.Children() {
				t, ok := c.(*ast.Text)
				if plain = plain && ok; plain {
					words += t.Value.Value(src)
				}
			}
			if !plain || strings.TrimSpace(words) == "" {
				l.fault(fmt.Sprintf("%s:%d", file, line(n)), "the text of an image must be plain words, no code or other markup")
			}
		case *ast.CodeBlock:
			if language, _ := n.Language(src); language == "output" {
				break // what a command prints, not commands
			}
			first := line(n)
			if n.CodeBlockKind == ast.CodeBlockKindFenced {
				first++
			}
			for i, text := range strings.Split(n.Value.Str(src), "\n") {
				if at := shellComment.FindStringIndex(text); at != nil {
					s.lines = append(s.lines, textLine{text: text[at[1]:], line: first + i})
					text = text[:at[0]]
				}
				s.lines = append(s.lines, textLine{text: text, line: first + i, code: true})
			}
		case *ast.CodeSpan:
			s.lines = append(s.lines, textLine{text: n.Value.Str(src), line: line(n), code: true})
		case *ast.Text:
			s.lines = append(s.lines, textLine{text: n.Value.Value(src), line: line(n)})
		case *ast.RawHTML, *ast.HTMLBlock:
			l.fault(fmt.Sprintf("%s:%d", file, line(n)), "raw HTML is not allowed, also no comment: write `<name>` as code")
		case *ast.Heading:
			if n.Level == 1 {
				l.fault(fmt.Sprintf("%s:%d", file, line(n)), "a heading of level 1: the title is heading 1, start at ##")
			}
			for _, a := range n.Attributes() {
				if a.Name != "id" {
					l.fault(fmt.Sprintf("%s:%d", file, line(n)), "a heading takes an id and nothing else between { and }")
				}
			}
			id, _ := n.Attribute("id")
			p.headings = append(p.headings, heading{level: n.Level, id: id.Value(src)})
		}
		return ast.WalkContinue, nil
	})
	var out bytes.Buffer
	if err == nil {
		err = xhtmlRenderer.Render(&out, src, doc)
	}
	if err != nil {
		l.fault(file, "%w", err)
	}
	p.texts = append(p.texts, s)
	return out.String()
}
