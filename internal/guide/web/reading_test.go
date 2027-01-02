package web

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

func TestDrafts(t *testing.T) {
	site := build(t, testBook(t))
	pages := pagesOf(t, site)
	const note = "This page is still being written"

	// Without text: the page is there for an old address, and nothing leads to it.
	if !strings.Contains(pages["start/choose.html"], note) {
		t.Errorf("start/choose.html = %q", pages["start/choose.html"])
	}
	for p, text := range pages {
		for _, to := range targets(p, text) {
			if to == "start/choose.html" || to == "concepts/index.html" {
				t.Errorf("%s links to %s", p, to)
			}
		}
	}
	if _, ok := pages["concepts/index.html"]; ok {
		t.Error("a section with only a draft without text has a page")
	}

	// With facts: a page like any other, with the note.
	kaneo := pages["items/kaneo.html"]
	if !strings.Contains(kaneo, note) || !strings.Contains(kaneo, "Asks you about the work") {
		t.Errorf("items/kaneo.html = %q", kaneo)
	}
	_, list, _ := strings.Cut(pages["items/index.html"], `<ul class="pages">`)
	if !strings.Contains(list, `href="kaneo.html"`) {
		t.Errorf("items/kaneo.html is not in the list of its section")
	}
}

// The links to the next and the previous page go through all pages in reading order.
func TestReadingTurn(t *testing.T) {
	b := testBook(t)
	pages := pagesOf(t, build(t, b))
	want := []string{"index.html"}
	for _, s := range book.Sections() {
		if listed := listedOf(b, s); len(listed) > 0 {
			want = append(append(want, string(s)+"/index.html"), listed...)
		}
	}
	for _, rel := range []string{"next", "prev"} {
		turn := regexp.MustCompile(`<a rel="` + rel + `" href="[^"]*"`)
		got := []string{want[0]}
		for len(got) <= len(want) {
			from := got[len(got)-1]
			to := targets(from, turn.FindString(pages[from]))
			if len(to) == 0 {
				break
			}
			got = append(got, to[0])
		}
		if !slices.Equal(got, want) {
			t.Errorf("rel=%s from %s: %v, want %v", rel, got[0], got, want)
		}
		slices.Reverse(want)
	}
}

func TestReadingLanguages(t *testing.T) {
	pages := pagesOf(t, bilingual(t))
	es := textsOf[book.Spanish]
	hasAll(t, pages, map[string][]string{
		"es-MX/start/why.html": {"<h1>Por qué</h1>", es.Reading.Outdated + ` <a href="../../start/why.html">` + es.Reading.ReadEnglish,
			`href="glossary.html"`, `href="../items/planning.html"`, "Empieza aquí"},
		"es-MX/start/quick-start.html": {es.Reading.Untranslated + "</p>\n<div lang=\"en-US\">", "</div>"},
		"es-MX/items/planning.html":    {es.Reading.Untranslated},
		"es-MX/commands/install.html":  {"<p>Instala.</p>"},
		"es-MX/workflows/index.html":   {es.Sections[book.Workflows]},
		"es-MX/start/choose.html":      {es.Reading.DraftEmpty},
		"start/why.html":               {`href="glossary.html"`},
	})
	hasNone(t, pages, map[string]string{
		"es-MX/start/why.html": es.Reading.Untranslated, "es-MX/start/quick-start.html": es.Reading.Outdated, "es-MX/commands/install.html": es.Reading.Untranslated,
		"es-MX/start/choose.html": es.Reading.Untranslated,
	})
}
