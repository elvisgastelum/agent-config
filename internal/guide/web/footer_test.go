package web

import (
	"path"
	"regexp"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

// footerOf is the footer of the page.
func footerOf(page string) string {
	_, footer, _ := strings.Cut(page, "<footer>")
	footer, _, _ = strings.Cut(footer, "</footer>")
	return footer
}

// Each page has the version of agi, the download and the links to the code and to each section.
func TestFooter(t *testing.T) {
	pages := pagesOf(t, build(t, testBook(t)))
	download := regexp.MustCompile(`href="(\.\./)?` + regexp.QuoteMeta(EPUBName(book.English)) + `" download`)
	for p, text := range pages {
		footer := footerOf(text)
		if !strings.Contains(footer, version) || !download.MatchString(footer) {
			t.Errorf("%s: no version or no download of the EPUB", p)
		}
		if !strings.Contains(footer, `<a href="https://github.com/elvisgastelum/agent-config">`) {
			t.Errorf("%s: no link to GitHub", p)
		}
		for to := range pages {
			if path.Base(to) == "index.html" && !strings.Contains(footer, `<a href="`+href(p, to)+`"`) {
				t.Errorf("%s: no link to %s", p, to)
			}
		}
		// Only the home page and the page of a section are in the list, so only they are current.
		current := 0
		if path.Base(p) == "index.html" {
			current = 1
			if !strings.Contains(footer, `<a href="index.html" aria-current="page">`) {
				t.Errorf("%s: its link is not current", p)
			}
		}
		if got := strings.Count(footer, `aria-current="page"`); got != current {
			t.Errorf("%s: %d current links, want %d", p, got, current)
		}
	}
}

// The footer of a nested page, in both languages.
func TestFooterLanguages(t *testing.T) {
	pages := pagesOf(t, bilingual(t))
	for name, want := range map[string]struct {
		site, version, epub, download, links, github string
		titles                                       []string
	}{
		"start/why.html": {"agi guide", "This guide is for agi", "../agi-guide.epub", "Download as EPUB", "Site links", "Code on GitHub",
			[]string{"Home", "Start here", "Workflows", "Items", "Commands"}},
		"es-MX/start/why.html": {"Guía de agi", "Esta guía es para agi", "../../agi-guide.es-MX.epub", "Descargar en EPUB", "Enlaces del sitio", "Código en GitHub",
			[]string{"Inicio", "Empieza aquí", "Flujos de trabajo", "Elementos", "Comandos"}},
	} {
		footer := "\n<div>\n<p class=\"site\">" + want.site + "</p>\n<p>" + want.version + " " + version + ".</p>\n" +
			`<a class="button" href="` + want.epub + `" download>` + want.download + "</a>\n</div>\n" +
			`<nav aria-label="` + want.links + `">` + "\n<ul>\n"
		for i, to := range []string{"../index.html", "index.html", "../workflows/index.html", "../items/index.html", "../commands/index.html"} {
			footer += `<li><a href="` + to + `">` + want.titles[i] + "</a></li>\n"
		}
		footer += `<li><a href="https://github.com/elvisgastelum/agent-config">` + want.github + "</a></li>\n</ul>\n</nav>\n"
		if got := footerOf(pages[name]); got != footer {
			t.Errorf("%s: the footer is %q, want %q", name, got, footer)
		}
	}
}
