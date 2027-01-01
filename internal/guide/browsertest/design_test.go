package browsertest

import (
	"fmt"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

// The colors of the page in both themes, as the browser computes them.
const (
	lightPage = "rgb(248, 249, 253)"
	darkPage  = "rgb(6, 8, 12)"
)

const pageColor = `getComputedStyle(document.body).backgroundColor`

// The theme is that of the system until a person picks one with the button.
func TestThemeColors(t *testing.T) {
	for _, tt := range []struct {
		dark          bool
		first, picked string
	}{{true, darkPage, lightPage}, {false, lightPage, darkPage}} {
		p := open(t, home, view{Dark: tt.dark})
		if got := value[string](p, pageColor); got != tt.first {
			t.Errorf("dark=%v: the page is %s, want %s", tt.dark, got, tt.first)
		}
		p.run(chromedp.Click("#_theme"))
		if got := value[string](p, pageColor); got != tt.picked {
			t.Errorf("dark=%v: after the button the page is %s, want %s", tt.dark, got, tt.picked)
		}
	}
}

func TestTextAndFocusRing(t *testing.T) {
	p := open(t, home, view{})
	got := value[[2]string](p, `(({fontSize, lineHeight}) => [fontSize, lineHeight])(getComputedStyle(document.body))`)
	if got != [2]string{"16px", "24px"} {
		t.Errorf("font size and line height = %q", got)
	}
	p.run(chromedp.KeyEvent("\t"))
	got = value[[2]string](p, `[document.activeElement.className, getComputedStyle(document.activeElement).outlineWidth]`)
	if got != [2]string{"skip", "4px"} {
		t.Errorf("the element with the focus and the width of its ring = %q", got)
	}
}

// A background is not printed, so a text must not need one.
func TestPrintGradient(t *testing.T) {
	p := open(t, home, view{Print: true, Dark: true})
	for _, selector := range []string{".gradient-text", ".primary"} {
		if got := value[string](p, fmt.Sprintf(`getComputedStyle(document.querySelector(%q)).color`, selector)); got != "rgb(20, 25, 39)" {
			t.Errorf("%s has the color %s on paper", selector, got)
		}
	}
}

// A page with cards and answered questions, and the open search.
func TestComponentsAxe(t *testing.T) {
	for _, lang := range []book.Lang{book.English, book.Spanish} {
		for _, dark := range []bool{false, true} {
			for _, width := range []int64{narrow, wide} {
				t.Run(fmt.Sprintf("%s/dark=%v/%d", lang, dark, width), func(t *testing.T) {
					v := view{Lang: lang, Dark: dark, Width: width}
					p := open(t, "start/why.html", v)
					value[bool](p, `(() => {
						document.querySelectorAll('.quiz form').forEach((form, i) => {
							form.querySelectorAll('input')[i % 2].click();
							form.querySelector('button').click();
						});
						return true;
					})()`)
					p.noSidewaysScroll()
					p.checkAxe()

					p = open(t, "items/index.html", v)
					p.noSidewaysScroll()
					p.checkAxe()
					p.run(chromedp.Click("#_search"), chromedp.SendKeys("#_words", "plan"), chromedp.WaitVisible("dialog .pages a"))
					p.checkAxe()
				})
			}
		}
	}
}
