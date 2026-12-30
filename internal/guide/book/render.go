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
	line := func(n ast.Node) int { return 1 + strings.Count(markdown[:max(n.Pos(), 0)], "\n") }
	// commandtext.Scan, which finds the commands, takes every fence line as the start or the end of
	// a code block, so the lines and the blocks must agree.
	isFence := func(line string) bool { return strings.HasPrefix(strings.TrimSpace(line), "```") }
	fences := 0
	for text := range strings.SplitSeq(markdown, "\n") {
		if isFence(text) {
			fences++
		}
	}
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
			plain := n.FirstChild() != nil
			for c := n.FirstChild(); c != nil; c = c.NextSibling() {
				plain = plain && c.Kind() == ast.KindText
			}
			if !plain {
				l.fault(fmt.Sprintf("%s:%d", file, line(n)), "the text of an image must be plain words, no code or other markup")
			}
		case *ast.CodeBlock:
			if isFence(strings.Split(markdown, "\n")[line(n)-1]) {
				fences -= 2
			} else {
				l.fault(fmt.Sprintf("%s:%d", file, line(n)), "a code block must stand between lines ``` of its own")
			}
		case *ast.CodeSpan:
			if strings.Contains(n.Value.Str(src), "\n") {
				l.fault(fmt.Sprintf("%s:%d", file, line(n)), "code must stand on one line")
			}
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
	if fences != 0 {
		l.fault(file, "a line that starts with ``` must open or close a code block: is one not closed?")
	}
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
