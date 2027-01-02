package web

import (
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

// The navigation of each page has every section with a listed page, in reading order.
func TestSidebarSections(t *testing.T) {
	b := testBook(t)
	pages := pagesOf(t, build(t, b))
	sections := []string{}
	for _, s := range book.Sections() {
		if len(listedOf(b, s)) > 0 {
			sections = append(sections, string(s)+"/index.html")
		}
	}
	for p, text := range pages {
		_, nav, _ := strings.Cut(text, `<nav id="_nav"`)
		nav, _, _ = strings.Cut(nav, "</nav>")
		got := slices.DeleteFunc(targets(p, nav), func(to string) bool {
			return path.Base(to) != "index.html" || to == "index.html"
		})
		if !slices.Equal(got, sections) {
			t.Errorf("%s: the navigation has the sections %v, want %v", p, got, sections)
		}
	}
}
