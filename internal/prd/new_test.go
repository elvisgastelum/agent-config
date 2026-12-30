package prd

import (
	"strings"
	"testing"
	"time"
)

func TestNewText(t *testing.T) {
	now := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	for _, title := range []string{`Say "hi": now # not a comment`, "Título", "null"} {
		text, err := NewText("PRD-WEB-001", "web", title, now)
		if err != nil {
			t.Fatal(err)
		}
		fm, ok, err := ParseFrontmatter(text)
		if err != nil || !ok || fm.ID != "PRD-WEB-001" || fm.Product != "web" || fm.Title != title || fm.Created != "2026-03-04" || fm.Updated != "2026-03-04" {
			t.Errorf("%q: got %+v, %v, %v", title, fm, ok, err)
		}
		if !strings.Contains(string(text), "\n# "+title+"\n") || !strings.HasSuffix(string(text), "\n") {
			t.Errorf("%q: no heading:\n%s", title, text)
		}
	}
	text, err := NewText("PRD-WEB-001", "web", "", now)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"\ntitle: <Título>\n", "\n# <Título>\n"} {
		if !strings.Contains(string(text), line) {
			t.Errorf("%q is missing:\n%s", line, text)
		}
	}
}

func TestBadTitle(t *testing.T) {
	for title, want := range map[string]bool{"": false, "A title: ñ 1": false, "a\nb": true, "a\tb": true, "a\u200bb": true} {
		if got := BadTitle(title); got != want {
			t.Errorf("%q: got %v", title, got)
		}
	}
}
