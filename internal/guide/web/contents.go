package web

import (
	"html/template"
	"regexp"
)

// heading is a heading of a page in the list On this page.
type heading struct {
	ID    string
	Text  template.HTML
	Below []heading // the h3 under an h2
	level string    // "2" or "3", of a heading at the top
}

var headingTag = regexp.MustCompile(`(?s)<h([23]) id="([^"]*)">(.*?)</h[23]>`)

// linkHeadings makes the text of each h2 and h3 a link to itself, and returns these headings in their order.
func linkHeadings(xhtml string) (string, []heading) {
	var out []heading
	linked := headingTag.ReplaceAllStringFunc(xhtml, func(tag string) string {
		m := headingTag.FindStringSubmatch(tag)
		level, id, inner := m[1], m[2], m[3]
		h := heading{ID: id, Text: template.HTML(inner)}
		// An h3 before the first h2 has nothing to stand under.
		if level == "3" && len(out) > 0 && out[len(out)-1].level == "2" {
			out[len(out)-1].Below = append(out[len(out)-1].Below, h)
		} else {
			h.level = level
			out = append(out, h)
		}
		return "<h" + level + ` id="` + id + `"><a class="anchor" href="#` + id + `">` + inner + "</a></h" + level + ">"
	})
	return linked, out
}
