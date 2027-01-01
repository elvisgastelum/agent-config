package web

import (
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

func TestHome(t *testing.T) {
	home := read(t, build(t, books(t)["guide"]...), "index.html")
	_, main, _ := strings.Cut(home, "<main")
	top, rest, found := strings.Cut(main, "<h2>Where to start</h2>")
	list, _, _ := strings.Cut(rest, "</ul>")
	want := []string{"start/why.html", "start/quick-start.html", "start/zero-to-hero.html", "start/choose.html"}
	if got := targets("index.html", list); !found || !slices.Equal(got, want) {
		t.Errorf("where to start = %v, want %v", got, want)
	}
	if button := `<a class="button primary" href="` + EPUBName(book.English) + `" download>`; !strings.Contains(top, button) {
		t.Errorf("no %s above where to start", button)
	}
}

func TestHomeLanguages(t *testing.T) {
	es := textsOf[book.Spanish]
	hasAll(t, pagesOf(t, bilingual(t)), map[string][]string{
		"es-MX/index.html": {es.Home.Title, `href="../agi-guide.es-MX.epub" download`, `href="start/why.html"`},
	})
}
