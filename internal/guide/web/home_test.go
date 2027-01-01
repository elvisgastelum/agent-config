package web

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

// partOf is the part of text from start up to end.
func partOf(t *testing.T, text, start, end string) string {
	t.Helper()
	_, rest, found := strings.Cut(text, start)
	part, _, ended := strings.Cut(rest, end)
	if !found || !ended {
		t.Fatalf("no part from %q to %q", start, end)
	}
	return part
}

var featureTitle = regexp.MustCompile(`<h3>(?:<a href="([^"]*)">)?`)

// featureLinks are the addresses of the features, "" for one without a link.
func featureLinks(t *testing.T, page string) []string {
	t.Helper()
	var out []string
	for _, m := range featureTitle.FindAllStringSubmatch(partOf(t, page, `<ul class="feature-list">`, "</ul>"), -1) {
		out = append(out, m[1])
	}
	return out
}

func TestHome(t *testing.T) {
	guide := books(t)["guide"]
	page := read(t, build(t, guide...), "index.html")
	main := partOf(t, page, "<main", "</main>")
	hasAll(t, map[string]string{"index.html": main}, map[string][]string{"index.html": {
		`<a class="button primary" href="start/quick-start.html">`,
		`<a class="button" href="https://github.com/elvisgastelum/agent-config">`,
		`<a class="button" href="` + EPUBName(book.English) + `" download>`,
	}})
	want := []string{
		"items/planning.html", "items/continue.html", "items/model-ladder.html",
		"workflows/parallel-waves.html", "concepts/guards.html", "items/track.html",
	}
	if got := featureLinks(t, main); !slices.Equal(got, want) {
		t.Errorf("the features lead to %q, want %q", got, want)
	}
	var sections []string
	for _, s := range book.Sections() {
		if len(listedOf(guide[0], s)) > 0 {
			sections = append(sections, string(s)+"/index.html")
		}
	}
	if got := targets("index.html", partOf(t, main, `<ul class="pages">`, "</ul>")); !slices.Equal(got, sections) {
		t.Errorf("the sections are %q, want %q", got, sections)
	}
	if got := strings.Count(main, "data-search"); got != 1 {
		t.Errorf("main has %d search buttons", got)
	}
}

// A feature whose page the book does not have has no link.
func TestHomeMissingPages(t *testing.T) {
	page := read(t, build(t, testBook(t)), "index.html")
	want := []string{"items/planning.html", "", "", "", "", ""} // the guards page is a draft without text
	if got := featureLinks(t, page); !slices.Equal(got, want) {
		t.Errorf("the features lead to %q, want %q", got, want)
	}
}

func TestHomeLanguages(t *testing.T) {
	en, es := textsOf[book.English].Home, textsOf[book.Spanish].Home
	hasAll(t, pagesOf(t, bilingual(t)), map[string][]string{
		"index.html": {en.Title, en.TitleRest, `href="start/quick-start.html"`, `href="agi-guide.epub" download`},
		"es-MX/index.html": {es.Title, es.TitleRest, `href="start/quick-start.html"`, `href="items/planning.html"`,
			`href="../agi-guide.es-MX.epub" download`},
	})
}
