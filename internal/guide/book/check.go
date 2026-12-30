package book

import (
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
		for _, s := range p.texts {
			for _, m := range commandtext.Scan(s.markdown) {
				if m.Kind != "" {
					_, problem := m.Problem(nil)
					out = append(out, fmt.Sprintf("%s:%d: %s", s.file, m.Num, problem))
				}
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
		if err := checkXHTML(p.XHTML); err != nil {
			out = append(out, fmt.Sprintf("%s: the XHTML is not well formed: %v", p.file, err))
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
	if err := xml.Unmarshal(data, &svg); err != nil {
		return err
	}
	if strings.TrimSpace(svg.Title) == "" || strings.TrimSpace(svg.Desc) == "" {
		return errors.New("the svg element needs a title and a desc directly in it, both not empty")
	}
	return nil
}

func checkXHTML(xhtml string) error {
	d := xml.NewDecoder(strings.NewReader("<div>" + xhtml + "</div>"))
	for {
		if _, err := d.Token(); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
}
