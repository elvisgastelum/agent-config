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
		if len(found) != 1 || path.Join(path.Dir(p), found[0][1]) != to || found[0][2] != lang || found[0][3] != lang || found[0][4] != name {
			t.Errorf("%s: the links to other languages are %q, want one to %s", p, found, to)
		}
	}
}
