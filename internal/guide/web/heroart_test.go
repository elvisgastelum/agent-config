package web

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

var (
	svgText = regexp.MustCompile(`<text[^>]*>([^<]*)</text>`)
	svgRef  = regexp.MustCompile(`url\(#([^)]*)\)|\shref="#([^"]*)"`)
)

func TestHeroArt(t *testing.T) {
	pages := pagesOf(t, bilingual(t))
	for name, labels := range map[string][]string{
		"index.html":       {"wave 1", "wave 2", "ship"},
		"es-MX/index.html": {"ola 1", "ola 2", "entrega"},
	} {
		svg := partOf(t, pages[name], `<svg class="hero-art-svg"`, "</svg>")
		var got []string
		for _, m := range svgText.FindAllStringSubmatch(svg, -1) {
			got = append(got, m[1])
		}
		if !slices.Equal(got, labels) {
			t.Errorf("%s: the labels are %q, want %q", name, got, labels)
		}
		if tag, _, _ := strings.Cut(svg, ">"); !strings.Contains(tag, `aria-hidden="true"`) {
			t.Errorf("%s: the art is not hidden from screen readers", name)
		}
		if strings.Contains(svg, "style=") {
			t.Errorf("%s: the art has a style attribute", name)
		}
		for part, want := range map[string]int{
			`class="hero-art-ticket"`: 5, `class="hero-art-line"`: 6,
			`class="hero-art-done-card"`: 1, `class="hero-art-check"`: 1,
		} {
			if n := strings.Count(svg, part); n != want {
				t.Errorf("%s: %d of %s, want %d", name, n, part, want)
			}
		}
		refs := svgRef.FindAllStringSubmatch(svg, -1)
		if len(refs) == 0 {
			t.Errorf("%s: the art refers to nothing", name)
		}
		for _, m := range refs {
			if id := m[1] + m[2]; !strings.Contains(svg, ` id="`+id+`"`) {
				t.Errorf("%s: the art has no id %q", name, id)
			}
		}
	}
}
