package browsertest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

// The footer fits the window, and the keyboard reaches each of its links.
func TestFooter(t *testing.T) {
	for _, lang := range []book.Lang{book.English, book.Spanish} {
		for _, dark := range []bool{false, true} {
			for _, width := range []int64{narrow, wide} {
				t.Run(fmt.Sprintf("%s/dark=%v/%d", lang, dark, width), func(t *testing.T) {
					v := view{Lang: lang, Dark: dark, Width: width}
					for _, path := range []string{home, "start/why.html", "items/index.html"} {
						p := open(t, path, v)
						p.noSidewaysScroll()
						p.checkAxe()
						outside := value[int](p, `[...document.querySelectorAll('footer *')].filter(e => {
							const box = e.getBoundingClientRect();
							return box.left < 0 || box.right > document.documentElement.clientWidth;
						}).length`)
						if outside != 0 {
							t.Errorf("%s: %d elements of the footer reach outside of the window", path, outside)
						}
					}

					p := open(t, "start/why.html", v)
					value[bool](p, `([...document.querySelectorAll('a[href], button, input, select, textarea, summary, [tabindex]')]
						.filter(e => !e.closest('footer') && !e.disabled && e.tabIndex >= 0 && e.checkVisibility())
						.at(-1).focus(), true)`)
					links := value[int](p, `document.querySelectorAll('footer a').length`)
					if links < 3 {
						t.Fatalf("the footer has %d links", links)
					}
					for i := range links {
						p.run(chromedp.KeyEvent("\t"))
						got := value[[3]string](p, fmt.Sprintf(`(e => [String(e === document.querySelectorAll('footer a')[%d]),
							getComputedStyle(e).outlineStyle, getComputedStyle(e).outlineWidth])(document.activeElement)`, i))
						if got != [3]string{"true", "solid", "4px"} {
							t.Errorf("link %d: focus, style and width of the ring = %q", i, got)
						}
					}
				})
			}
		}
	}
}

// The links of the footer need no JavaScript.
func TestFooterNoScript(t *testing.T) {
	for _, lang := range []book.Lang{book.English, book.Spanish} {
		p := open(t, "start/why.html", view{Lang: lang, NoScript: true})
		if !value[bool](p, `[...document.querySelectorAll('footer a')].every(a => a.checkVisibility() && a.getAttribute('href'))`) {
			t.Errorf("%s: a link of the footer is not visible or has no href", lang)
		}
		p.run(chromedp.Click(`footer a[href="../items/index.html"]`), chromedp.WaitVisible(`footer a[aria-current="page"]`))
		if got := value[string](p, `location.pathname`); !strings.HasSuffix(got, "/items/index.html") {
			t.Errorf("%s: the link leads to %s", lang, got)
		}
	}
}

func TestFooterPrint(t *testing.T) {
	p := open(t, home, view{Print: true})
	if got := value[string](p, `getComputedStyle(document.querySelector('footer')).display`); got != "none" {
		t.Errorf("the footer has display %q on paper", got)
	}
}
