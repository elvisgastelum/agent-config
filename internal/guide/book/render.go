package book

import (
	"bytes"
	"fmt"
	"strings"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/renderer/html"
)

// source is a text of a page, with what Check needs of it.
type source struct {
	file, markdown string
	links          []link
}

// link is the address of a link or an image.
type link struct {
	address string
	line    int
	image   bool
}

var (
	markdownParser = parser.New(parser.WithAutoHeadingID(), parser.WithExtensions(extension.NewTableParser()))
	// No alignment of table cells: an align attribute is no valid XHTML5 for an EPUB, and a content
	// security policy blocks a style attribute.
	xhtmlRenderer = html.New(html.WithXHTML(), html.WithExtensions(
		extension.NewTableHTMLRenderer(extension.WithTableCellAlignMethod(extension.TableCellAlignNone))))
)

// render returns the XHTML of the markdown of the file, and adds its links and heading ids to p.
// A heading gets no id that p has already.
func (l *loader) render(p *Page, file, markdown string) string {
	src := []byte(markdown)
	context := parser.NewContext()
	for id := range p.ids {
		context.IDs().Put([]byte(id))
	}
	doc := markdownParser.Parse(src, parser.WithContext(context))
	s := source{file: file, markdown: markdown}
	line := func(n ast.Node) int { return 1 + strings.Count(markdown[:n.Pos()], "\n") }
	err := ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.Link:
			s.links = append(s.links, link{address: n.Destination.Value(src), line: line(n)})
		case *ast.AutoLink:
			s.links = append(s.links, link{address: n.Destination.Value(src), line: line(n)})
		case *ast.Image:
			s.links = append(s.links, link{address: n.Destination.Value(src), line: line(n), image: true})
		case *ast.RawHTML, *ast.HTMLBlock:
			l.fault(fmt.Sprintf("%s:%d", file, line(n)), "raw HTML is not allowed, also no comment: write `<name>` as code")
		case *ast.Heading:
			if n.Level == 1 {
				l.fault(fmt.Sprintf("%s:%d", file, line(n)), "a heading of level 1: the title is heading 1, start at ##")
			}
			if id, ok := n.Attribute("id"); ok {
				p.ids[id.Value(src)] = true
			}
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
