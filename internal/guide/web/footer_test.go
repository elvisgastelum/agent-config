package web

import (
	"regexp"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

// Each page has the version of agi and the download.
func TestFooter(t *testing.T) {
	site := build(t, testBook(t))
	download := regexp.MustCompile(`href="(\.\./)?` + regexp.QuoteMeta(EPUBName(book.English)) + `" download`)
	for p, text := range pagesOf(t, site) {
		if !strings.Contains(text, version) || !download.MatchString(text) {
			t.Errorf("%s: no version or no download of the EPUB", p)
		}
	}
}

func TestFooterLanguages(t *testing.T) {
	hasAll(t, pagesOf(t, bilingual(t)), map[string][]string{"start/why.html": {`href="../agi-guide.epub" download`}})
}
