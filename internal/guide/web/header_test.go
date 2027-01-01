package web

import (
	"path"
	"regexp"
	"strings"
	"testing"
)

// Each page leads to the same one in the other language, also one that is not translated.
func TestHeaderLanguages(t *testing.T) {
	switches := regexp.MustCompile(`<a class="button" href="([^"]+)" lang="([^"]+)" hreflang="([^"]+)">([^<]+)</a>`)
	for p, text := range pagesOf(t, bilingual(t)) {
		to, lang, name := "es-MX/"+p, "es-MX", "Español"
		if rest, ok := strings.CutPrefix(p, "es-MX/"); ok {
			to, lang, name = rest, "en-US", "English"
		}
		found := switches.FindAllStringSubmatch(text, -1)
		// One in the navbar and one in the menu.
		right := len(found) == 2
		for _, link := range found {
			right = right && path.Join(path.Dir(p), link[1]) == to && link[2] == lang && link[3] == lang && link[4] == name
		}
		if !right {
			t.Errorf("%s: the links to other languages are %q, want two to %s", p, found, to)
		}
	}
}

// Each page has the menu panel with the contents, the button that opens it, and the tools twice: in the navbar and
// in the menu. Only the home page of each language is marked as one.
func TestHeaderShell(t *testing.T) {
	for p, text := range pagesOf(t, bilingual(t)) {
		_, panel, _ := strings.Cut(text, `<div id="_panel" popover>`)
		panel, _, _ = strings.Cut(panel, "<main ")
		if strings.Count(text, `<div id="_panel" popover>`) != 1 || !strings.Contains(panel, `<nav id="_nav"`) {
			t.Errorf("%s: want one menu panel with the contents", p)
		}
		// Without main, because the home page links to the code there too.
		before, after, _ := strings.Cut(text, "<main ")
		_, after, _ = strings.Cut(after, "</main>")
		shell := before + after
		for want, count := range map[string]int{
			`popovertarget="_panel">`: 1,
			`data-theme-toggle`:       2,
			`<a class="button" href="https://github.com/elvisgastelum/agent-config">`: 2,
		} {
			if got := strings.Count(shell, want); got != count {
				t.Errorf("%s: %d of %s, want %d", p, got, want, count)
			}
		}
		body := "<body>"
		if p == "index.html" || p == "es-MX/index.html" {
			body = `<body class="home">`
		}
		if !strings.Contains(text, body) {
			t.Errorf("%s: no %s", p, body)
		}
	}
}
