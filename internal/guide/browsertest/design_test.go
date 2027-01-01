package browsertest

import (
	"fmt"
	"slices"
	"strings"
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
		p.run(chromedp.Click("header [data-theme-toggle]"))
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

// The text and the code are in the fonts of the site, also the signs of Spanish.
func TestFonts(t *testing.T) {
	const signs = "áéíóúüñÁÉÍÓÚÜÑ¿¡«»“”‘’—–…·ºª€"
	for _, lang := range []book.Lang{book.English, book.Spanish} {
		// A page in a folder, so that the address of a font must be right from there too.
		p := open(t, "start/quick-start.html", view{Lang: lang})
		faces := value[[]string](p, `[...document.fonts].map(f => f.family.replace(/["']/g, '') + ': ' + f.status).sort()`)
		if want := []string{"Inter: loaded", "JetBrains Mono: loaded"}; !slices.Equal(faces, want) {
			t.Errorf("%s: the fonts are %q, want %q", lang, faces, want)
		}
		for selector, family := range map[string]string{"body": "Inter", "code": "JetBrains Mono"} {
			got := value[string](p, fmt.Sprintf(`getComputedStyle(document.querySelector(%q)).fontFamily.replace(/["']/g, '')`, selector))
			if !strings.HasPrefix(got, family) {
				t.Errorf("%s: %s has the fonts %q, want %s first", lang, selector, got, family)
			}
		}
		// A sign that a font has not comes from the fallback, and two fallbacks differ in width. No
		// font of the site has the control.
		for _, family := range []string{"Inter", "JetBrains Mono"} {
			got := value[[2]string](p, fmt.Sprintf(`(() => {
				const canvas = document.createElement('canvas').getContext('2d');
				const width = (fallback, sign) => {
					canvas.font = '16px "%s", ' + fallback;
					return canvas.measureText(sign).width;
				};
				return [%q, 'Ж'].map(signs => [...signs].filter(s => width('monospace', s) !== width('serif', s)).join(''));
			})()`, family, signs))
			if got != [2]string{"", "Ж"} {
				t.Errorf("%s: %s: the signs from a fallback are %q, and of the control %q", lang, family, got[0], got[1])
			}
		}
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
