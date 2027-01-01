package web

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestSearchIndex(t *testing.T) {
	var index []indexPage
	if err := json.Unmarshal([]byte(read(t, build(t, testBook(t)), "search.json")), &index); err != nil {
		t.Fatal(err)
	}
	byPath := map[string]indexPage{}
	for _, p := range index {
		byPath[p.Path] = p
	}
	want := indexPage{
		Path: "start/glossary.html", Section: "Start here", Title: "Glossary", Summary: "The words used in this guide, one line each",
		Headings: []indexHeading{
			{ID: "item", Text: "Item", Body: "Something agi installs, such as planning."},
			{ID: "main", Text: "Main", Body: "A heading whose id could be the same as one of the site."},
		},
	}
	if got := byPath[want.Path]; !reflect.DeepEqual(got, want) {
		t.Errorf("glossary = %+v, want %+v", got, want)
	}
	if got := byPath["commands/install.html"].Title; got != "agi install" {
		t.Errorf("the title of the command = %q", got)
	}
}

// A draft without text is not in the search, a draft with facts is.
func TestSearchDrafts(t *testing.T) {
	index := read(t, build(t, testBook(t)), "search.json")
	if strings.Contains(index, "choose") || !strings.Contains(index, `"items/kaneo.html"`) {
		t.Errorf("search.json = %s", index)
	}
}

func TestSearchSpanish(t *testing.T) {
	site := bilingual(t)
	var index []indexPage
	if err := json.Unmarshal([]byte(read(t, site, "es-MX/search.json")), &index); err != nil {
		t.Fatal(err)
	}
	if first := index[0]; first.Path != "start/why.html" || first.Title != "Por qué" || first.Section != "Empieza aquí" {
		t.Errorf("the first page of the Spanish search = %+v", first)
	}
}

// guide.js finds the button by its attribute, so that another element can open the search too.
func TestSearchButton(t *testing.T) {
	for name, b := range books(t) {
		site := build(t, b...)
		for p, text := range pagesOf(t, site) {
			if got := strings.Count(text, `<button id="_search" data-search `); got != 1 {
				t.Errorf("%s: %s: %d buttons of the search, want 1", name, p, got)
			}
		}
		js := read(t, site, "guide.js")
		if !strings.Contains(js, "closest('[data-search]')") || strings.Contains(js, "'#_search'") {
			t.Errorf("%s: guide.js does not find the button by data-search", name)
		}
	}
}
