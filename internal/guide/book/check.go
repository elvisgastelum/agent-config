package book

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/commands"
	"github.com/elvisgastelum/agent-config/internal/commandtext"
)

var addressOfPage = regexp.MustCompile(`^` + pageAddress + `$`)

// Check returns every fault of the commands, links, diagrams and XHTML of the book, each starting
// with its file. It is for tests.
func Check(b *Book) []string {
	var out []string
	for _, p := range b.Pages {
		plain := func(at, text string) {
			for i, part := range strings.Split(text, "`") {
				out = append(out, commandFaults(at, part, i%2 == 1)...)
			}
		}
		plain(p.file+": the title", p.Title)
		plain(p.file+": the summary", p.Summary)
		for i, q := range p.Questions {
			at := fmt.Sprintf("%s: question %d", path.Join(string(p.Section), p.Name+questionsSuffix), i+1)
			plain(at, q.Question)
			for _, a := range q.Answers {
				plain(at, a.Text)
				plain(at, a.Explanation)
			}
		}
		for _, s := range p.texts {
			for _, t := range s.lines {
				out = append(out, commandFaults(fmt.Sprintf("%s:%d", s.file, t.line), t.text, t.code)...)
			}
			for _, k := range s.links {
				if fault := b.checkLink(p, k); fault != "" {
					out = append(out, fmt.Sprintf("%s:%d: %s", s.file, k.line, fault))
				}
			}
		}
		for _, f := range p.Files {
			if err := checkSVG(f.Data); err != nil {
				out = append(out, fmt.Sprintf("%s: %v", path.Join(string(p.Section), f.Name), err))
			}
		}
		if err := wellFormed("<div>" + p.XHTML + "</div>"); err != nil {
			out = append(out, fmt.Sprintf("%s: the XHTML is not well formed: %v", p.file, err))
		}
	}
	return out
}

// commandFaults returns the faults of the commands in a text, which is all code or all prose, each
// after at.
func commandFaults(at, text string, code bool) []string {
	// Scan gets one line without a backtick, so it cannot take code for prose or prose for code.
	text = strings.NewReplacer("\n", " ", "`", " ").Replace(text)
	if code {
		text = "```\n" + text
	}
	var out []string
	for _, m := range commandtext.Scan(text) {
		if m.Kind != "" {
			_, problem := m.Problem(nil)
			out = append(out, at+": "+problem)
		}
	}
	return out
}

// checkLink returns the fault of a link or an image of p, or "".
func (b *Book) checkLink(p Page, k link) string {
	if k.image {
		if slices.ContainsFunc(p.Files, func(f File) bool { return f.Name == k.address }) {
			return ""
		}
		return fmt.Sprintf("image %q: write the name of a diagram of the page, such as %s.svg", k.address, p.Name)
	}
	if strings.HasPrefix(k.address, "https://") {
		return ""
	}
	if id, ok := strings.CutPrefix(k.address, "#"); ok {
		if p.ids[id] {
			return ""
		}
		return fmt.Sprintf("link %q: no heading of the page has this id", k.address)
	}
	m := addressOfPage.FindStringSubmatch(k.address)
	if m == nil {
		return fmt.Sprintf("link %q: write `../<section>/<name>.md`, `#<heading id>` or an https:// address", k.address)
	}
	target, ok := b.Find(Section(m[1]), m[2])
	switch {
	case !ok && Section(m[1]) == Commands && slices.ContainsFunc(commands.All(), func(c commands.Command) bool { return c.Name == m[2] }):
		return ""
	case !ok:
		return fmt.Sprintf("link %q: the book has no such page", k.address)
	case m[3] != "" && !target.ids[m[3][1:]]:
		return fmt.Sprintf("link %q: the page shows no heading with this id", k.address)
	}
	return ""
}

// checkSVG refuses a diagram that is no SVG with a title and a description.
func checkSVG(data []byte) error {
	var svg struct {
		XMLName xml.Name `xml:"http://www.w3.org/2000/svg svg"`
		Title   string   `xml:"http://www.w3.org/2000/svg title"`
		Desc    string   `xml:"http://www.w3.org/2000/svg desc"`
	}
	// Unmarshal stops at the end of the root element and takes any prefix.
	if err := wellFormed(string(data)); err != nil {
		return err
	}
	if err := xml.Unmarshal(data, &svg); err != nil {
		return err
	}
	if strings.TrimSpace(svg.Title) == "" || strings.TrimSpace(svg.Desc) == "" {
		return errors.New("the svg element needs a title and a desc directly in it, both not empty")
	}
	return nil
}

// wellFormed refuses text that is no XML document with namespaces, as far as encoding/xml tells:
// it takes some faults a browser refuses, such as two attributes without a blank between them.
func wellFormed(text string) error {
	text = strings.TrimPrefix(text, "\ufeff")
	if strings.Index(text, "<?xml ") > 0 {
		return errors.New("<?xml must be the very start of the file")
	}
	d := xml.NewDecoder(strings.NewReader(text))
	depth, roots := 0, 0
	for {
		token, err := d.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		switch t := token.(type) {
		case xml.StartElement:
			if depth == 0 {
				roots++
			}
			depth++
			if roots > 1 {
				return errors.New("a second root element")
			}
			var names []xml.Name
			for _, a := range t.Attr {
				if slices.Contains(names, a.Name) {
					return fmt.Errorf("the attribute %q stands twice in %q", a.Name.Local, t.Name.Local)
				}
				names = append(names, a.Name)
			}
			for _, n := range append(names, t.Name) {
				// A declared prefix is its URL here, an undeclared one stays as written.
				if n.Space != "" && n.Space != "xmlns" && !strings.Contains(n.Space, ":") {
					return fmt.Errorf("the prefix %q of %q is not declared", n.Space, n.Local)
				}
			}
		case xml.EndElement:
			depth--
		case xml.CharData:
			if depth == 0 && len(bytes.TrimSpace(t)) > 0 {
				return errors.New("text outside the root element")
			}
		}
	}
}
