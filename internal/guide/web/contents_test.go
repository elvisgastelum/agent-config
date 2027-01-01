package web

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

var (
	headingOf = regexp.MustCompile(`(?s)<h[23]\b[^>]*>.*?</h[23]>`)
	linkedTo  = regexp.MustCompile(`(?s)^<h[23] id="([^"]*)"><a class="anchor" href="#([^"]*)">(.*)</a></h[23]>$`)
	listedIn  = regexp.MustCompile(`<a href="#([^"]*)">`)
	region    = regexp.MustCompile(`<pre\b[^>]*>|<div class="table"[^>]*>`)
)

// mainOf returns what stands in main of the page.
func mainOf(page string) string {
	_, rest, _ := strings.Cut(page, `<main id="_main">`)
	main, _, _ := strings.Cut(rest, "</main>")
	return main
}

// Each heading of an inner page is a link to itself, and On this page lists them in their order.
func TestContents(t *testing.T) {
	for name, b := range books(t) {
		for p, page := range pagesOf(t, build(t, b...)) {
			if strings.Contains(page, `<body class="home">`) {
				continue
			}
			var ids []string
			for _, h := range headingOf.FindAllString(mainOf(page), -1) {
				m := linkedTo.FindStringSubmatch(h)
				if m == nil || m[1] != m[2] || strings.Contains(m[3], "<a ") {
					t.Errorf("%s: %s: the heading is not one link to itself: %s", name, p, h)
					continue
				}
				ids = append(ids, m[1])
			}
			_, list, found := strings.Cut(page, `<nav id="_contents"`)
			if found != (len(ids) > 0) {
				t.Errorf("%s: %s: On this page is there: %t, with the headings %v", name, p, found, ids)
				continue
			}
			if !found {
				continue
			}
			list, _, _ = strings.Cut(list, "</nav>")
			folded, beside, _ := strings.Cut(list, "</details>")
			for _, copied := range []string{folded, beside} {
				var got []string
				for _, m := range listedIn.FindAllStringSubmatch(copied, -1) {
					got = append(got, m[1])
				}
				if !slices.Equal(got, ids) {
					t.Errorf("%s: %s: On this page lists %v, want %v", name, p, got, ids)
				}
			}
		}
	}
}

// The keyboard reaches each box that scrolls sideways, and it has a name.
func TestScrollRegions(t *testing.T) {
	for name, b := range books(t) {
		for p, page := range pagesOf(t, build(t, b...)) {
			for _, tag := range region.FindAllString(mainOf(page), -1) {
				if !strings.Contains(tag, ` role="group" aria-label="`) || !strings.Contains(tag, ` tabindex="0"`) {
					t.Errorf("%s: %s: %s", name, p, tag)
				}
			}
		}
	}
}

func TestContentsOfTestBook(t *testing.T) {
	pages := pagesOf(t, bilingual(t))
	es := textsOf[book.Spanish]
	hasAll(t, pages, map[string][]string{
		"start/why.html":      {`<a href="#when-you-do-not-need-it">When you do not need it</a>` + "\n<ul>\n" + `<li><a href="#a-small-note">A small note</a></li>`},
		"items/planning.html": {`<a href="#_questions">` + textsOf[book.English].Quiz.Questions + "</a>"},
		// Not in Spanish yet: the words around the text are Spanish, those of the text English.
		"es-MX/items/planning.html": {`aria-label="` + es.Reading.Contents + `"`, `<ul lang="en-US">`, `aria-label="Table"`, `aria-label="Code"`},
	})
	hasNone(t, pages, map[string]string{"es-MX/items/planning.html": `aria-label="` + es.Reading.Code + `"`})
}
