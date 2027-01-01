package browsertest

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

const (
	heroSearch = `.hero [data-search]`
	// homeParts are what every reader of the home page sees.
	homeParts = `.hero h1, .features, .how, .sections .pages, .epub a`
)

// allVisible says whether there are elements for the selector and each of them is visible.
func allVisible(selector string) string {
	return fmt.Sprintf(`(all => all.length > 0 && all.every(e => e.checkVisibility()))([...document.querySelectorAll(%q)])`, selector)
}

func TestHomePage(t *testing.T) {
	for _, lang := range []book.Lang{book.English, book.Spanish} {
		for _, dark := range []bool{false, true} {
			for _, width := range []int64{narrow, wide} {
				t.Run(fmt.Sprintf("%s/dark=%v/%d", lang, dark, width), func(t *testing.T) {
					p := open(t, home, view{Lang: lang, Dark: dark, Width: width})
					p.noSidewaysScroll()
					p.checkAxe()
					outside := value[int](p, `[...document.querySelectorAll('main *')].filter(e => {
					const box = e.getBoundingClientRect();
					return box.left < 0 || box.right > document.documentElement.clientWidth;
				}).length`)
					if outside != 0 {
						t.Errorf("%d elements of main reach outside of the window", outside)
					}
					for selector, want := range map[string]int{"h1": 1, ".hero": 1, ".feature-list .card": 6, ".steps li": 4, ".sections .pages": 1, ".epub a": 1} {
						got := value[int](p, fmt.Sprintf(`[...document.querySelectorAll(%q)].filter(e => e.checkVisibility()).length`, selector))
						if got != want {
							t.Errorf("%d visible %s, want %d", got, selector, want)
						}
					}
					columns := 1
					if width == wide {
						columns = 3
						check(p, "the buttons and the search are on the first screen", fmt.Sprintf(
							`[...document.querySelectorAll('.actions .button, %s')].filter(e => e.checkVisibility() &&
						e.getBoundingClientRect().bottom <= 800).length === 3`, heroSearch))
					}
					if got := value[int](p, `new Set([...document.querySelectorAll('.feature-list .card')]
					.map(e => e.getBoundingClientRect().left)).size`); got != columns {
						t.Errorf("the features have %d columns, want %d", got, columns)
					}
					check(p, "the bands are as wide as the window", `['.hero', '.how'].every(s =>
					document.querySelector(s).getBoundingClientRect().width === document.documentElement.clientWidth)`)
					check(p, "the bands hold their content in the page column", `['.hero-inner', '.how-inner'].every(s =>
					Math.abs(document.querySelector(s).getBoundingClientRect().left -
						document.querySelector('.features').getBoundingClientRect().left) < 1)`)
				})
			}
		}
	}
}

func TestHomeSearch(t *testing.T) {
	for _, lang := range []book.Lang{book.English, book.Spanish} {
		p := open(t, home, view{Lang: lang})
		p.run(chromedp.Click(heroSearch), chromedp.WaitVisible("dialog"))
		check(p, "the focus is in the field", `document.activeElement.id === '_words'`)
		p.run(chromedp.KeyEvent(kb.Escape))
		check(p, "Escape closes the search", `!document.querySelector('dialog').open`)
		check(p, "the focus is back on the button of the hero", fmt.Sprintf(`document.activeElement.matches(%q)`, heroSearch))
	}
}

func TestHomeKeyboard(t *testing.T) {
	p := open(t, home, view{})
	value[bool](p, `(document.querySelector('.hero .primary').focus(), true)`)
	for i, selector := range []string{".hero .primary", `.hero [href*="github.com"]`, heroSearch} {
		if i > 0 {
			p.run(chromedp.KeyEvent("\t"))
		}
		got := value[[3]string](p, fmt.Sprintf(`(e => [String(e.matches(%q)), getComputedStyle(e).outlineStyle,
			getComputedStyle(e).outlineWidth])(document.activeElement)`, selector))
		if got != [3]string{"true", "solid", "4px"} {
			t.Errorf("%s: focus, style and width of the ring = %q", selector, got)
		}
	}
}

func TestHomeNoScript(t *testing.T) {
	for _, lang := range []book.Lang{book.English, book.Spanish} {
		for _, width := range []int64{narrow, wide} {
			p := open(t, home, view{Lang: lang, Width: width, NoScript: true})
			check(p, "every section is visible", allVisible(homeParts))
			check(p, "no search button", `!`+visible(heroSearch))
			p.run(chromedp.Click(".hero .primary"), chromedp.WaitVisible("body:not(.home) h1"))
			if got := value[string](p, `location.pathname`); !strings.HasSuffix(got, "/start/quick-start.html") {
				t.Errorf("%s/%d: the button leads to %s", lang, width, got)
			}
		}
	}
}

func TestHomePrint(t *testing.T) {
	for _, lang := range []book.Lang{book.English, book.Spanish} {
		p := open(t, home, view{Lang: lang, Print: true, Dark: true})
		check(p, "every section is visible", allVisible(homeParts))
		check(p, "no search button", `!`+visible(heroSearch))
		if got := value[string](p, `getComputedStyle(document.querySelector('.steps li'), '::before').color`); got != "rgb(20, 25, 39)" {
			t.Errorf("%s: the number of a step has the color %s on paper", lang, got)
		}
	}
}

func TestHomeReducedMotion(t *testing.T) {
	p := open(t, home, view{ReducedMotion: true})
	check(p, "nothing animates", `document.getAnimations().length === 0`)
	check(p, "every section is opaque", `[...document.querySelectorAll('main section')].every(e => getComputedStyle(e).opacity === '1')`)
}

// What the browser computes is on the grid of 4px too, also where a default of the browser applies.
func TestHomeGrid(t *testing.T) {
	for _, width := range []int64{narrow, wide} {
		p := open(t, home, view{Width: width})
		got := value[[]string](p, `[...document.querySelectorAll('main, main *')]
			.filter(e => !e.parentElement.closest('svg'))
			.flatMap(e => {
				const style = getComputedStyle(e);
				const names = ['row-gap', 'column-gap', 'font-size', 'line-height'];
				for (const side of ['top', 'right', 'bottom', 'left']) {
					names.push('padding-' + side);
					// An auto margin has no length of its own.
					if (String(e.computedStyleMap().get('margin-' + side)) !== 'auto') names.push('margin-' + side);
				}
				for (const corner of ['top-left', 'top-right', 'bottom-right', 'bottom-left']) names.push('border-' + corner + '-radius');
				return names.flatMap(name => style.getPropertyValue(name).split(' ')
					.filter(v => v.endsWith('px') && parseFloat(v) % 4 !== 0)
					.map(v => e.tagName.toLowerCase() + '.' + e.getAttribute('class') + ' ' + name + ': ' + v));
			})`)
		if len(got) > 0 {
			t.Errorf("%d: off the grid of 4px: %q", width, got)
		}
		check(p, "code does not stretch the lines of a step", `[...document.querySelectorAll('.steps p')]
			.every(e => e.getBoundingClientRect().height % 24 === 0)`)
	}
}
