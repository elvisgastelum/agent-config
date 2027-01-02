package browsertest

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
	"github.com/elvisgastelum/agent-config/internal/guide/web"
)

// walkPages are the home page and one page of each section of the guide.
var walkPages = []string{
	home,
	"start/quick-start.html",
	"workflows/delegation.html",
	"items/brief.html",
	"concepts/guards.html",
	"commands/find.html", // a command with an argument
}

func TestWalkCoversEverySection(t *testing.T) {
	for _, section := range book.Sections() {
		if !slices.ContainsFunc(walkPages, func(path string) bool {
			name, found := strings.CutPrefix(path, string(section)+"/")
			return found && name != "index.html"
		}) {
			t.Errorf("walkPages has no page of the section %s", section)
		}
	}
}

// eachPage runs the test in parallel for every page of the walk in each view.
func eachPage(t *testing.T, views []view, test func(t *testing.T, path string, v view)) {
	for _, path := range walkPages {
		for _, v := range views {
			t.Run(fmt.Sprintf("%s/%s/dark=%v/%d", path, v.Lang, v.Dark, v.Width), func(t *testing.T) {
				t.Parallel()
				test(t, path, v)
			})
		}
	}
}

// walkViews are every language at every one of the widths, in the light theme.
func walkViews(widths ...int64) (views []view) {
	for _, lang := range book.Langs() {
		for _, width := range widths {
			views = append(views, view{Lang: lang, Width: width})
		}
	}
	return views
}

// oneTitle checks that one heading of the first level is visible.
func oneTitle(p *page) {
	p.t.Helper()
	if got := value[int](p, `[...document.querySelectorAll('h1')].filter(e => e.checkVisibility()).length`); got != 1 {
		p.t.Errorf("%d visible h1, want 1", got)
	}
}

// atAddress checks that the page is the one at path in the language.
func atAddress(p *page, lang book.Lang, path string) {
	p.t.Helper()
	want := "/" + web.Folder(lang) + path
	if got := value[string](p, `location.pathname`); got != want {
		p.t.Errorf("the address is %s, want %s", got, want)
	}
}

func TestWalk(t *testing.T) {
	var views []view
	for _, v := range walkViews(narrow, wide) {
		dark := v
		dark.Dark = true
		views = append(views, v, dark)
	}
	eachPage(t, views, func(t *testing.T, path string, v view) {
		p := open(t, path, v)
		if got := value[string](p, `document.documentElement.lang`); got != string(v.Lang) {
			t.Errorf("lang = %q", got)
		}
		if got := matches(p, "(prefers-color-scheme: dark)"); got != v.Dark {
			t.Errorf("dark = %v", got)
		}
		if got := value[int64](p, `innerWidth`); got != v.Width {
			t.Errorf("innerWidth = %d", got)
		}
		oneTitle(p)
		atAddress(p, v.Lang, path)
		p.noSidewaysScroll()
		p.checkAxe()
	})
}

func TestWalkNoScript(t *testing.T) {
	eachPage(t, walkViews(narrow, wide), func(t *testing.T, path string, v view) {
		v.NoScript = true
		p := open(t, path, v)
		oneTitle(p)
		check(p, "nothing that needs JavaScript is visible", `!`+visible(".js-only"))
		p.noSidewaysScroll()
		hidden := value[[]string](p, `[...document.querySelectorAll('main > :not(.js-only)')]
			.filter(e => !e.checkVisibility()).map(e => e.tagName + '.' + e.className)`)
		if len(hidden) > 0 {
			t.Errorf("not visible in main: %q", hidden)
		}
		// The header of a wide window has the link to the other language.
		if path == beginPath && v.Width == wide {
			other := book.Langs()[0]
			if other == v.Lang {
				other = book.Langs()[1]
			}
			p.run(chromedp.Click("header .languages a"), chromedp.WaitVisible(fmt.Sprintf(`html[lang="%s"] h1`, other)))
			atAddress(p, other, path)
		}
	})
}

func TestWalkPrint(t *testing.T) {
	views := walkViews(wide)
	for i := range views {
		views[i].Print, views[i].Dark = true, true
	}
	eachPage(t, views, func(t *testing.T, path string, v view) {
		p := open(t, path, v)
		for _, selector := range []string{"header", "footer", "#_panel", "#_contents", ".turn"} {
			check(p, selector+" is not on paper", `!`+visible(selector))
		}
		oneTitle(p)
		if path == home {
			check(p, "every section is visible", allVisible("main section"))
			check(p, "every section is opaque", opaque("main section"))
		}
		p.checkAxe()
	})
}

// In Spanish, because the tests of each effect with reduced motion are in English.
func TestWalkReducedMotion(t *testing.T) {
	var views []view
	for _, width := range []int64{narrow, wide} {
		views = append(views, view{Lang: book.Spanish, Width: width, ReducedMotion: true})
	}
	eachPage(t, views, func(t *testing.T, path string, v view) {
		p := open(t, path, v)
		frames(p)
		check(p, "nothing animates", `document.getAnimations().length === 0`)
		faded := value[[]string](p, `[...document.querySelectorAll('main, main *')]
			.filter(e => e.textContent.trim() && +getComputedStyle(e).opacity < 1)
			.map(e => e.tagName + '.' + e.getAttribute('class') + ' ' + getComputedStyle(e).opacity)`)
		if len(faded) > 0 {
			t.Errorf("text is not opaque: %q", faded)
		}
		p.checkAxe()
	})
}

const (
	beginPath = "start/quick-start.html"
	// tabStops keeps in window.stops what Tab visits, in the order of the document. A group of radios is one stop.
	tabStops = `(() => {
		const all = [...document.querySelectorAll('a[href], button, input, select, textarea, summary, iframe, [tabindex], [contenteditable]')]
			.filter(e => e.tabIndex >= 0 && !e.disabled && !e.closest('[inert]') && e.checkVisibility({visibilityProperty: true}));
		const group = e => all.filter(o => o.type === 'radio' && o.name === e.name && o.form === e.form);
		window.stops = all.filter(e => e.type !== 'radio' || e === (group(e).find(o => o.checked) ?? group(e)[0]));
		return stops.length;
	})()`
	// atStop says what is wrong with the focus at the stop of the number, or "". The scroll of Chrome to a
	// focused element can stop 1px short, so the window has that much room.
	atStop = `(i => {
		const e = document.activeElement, want = stops[i];
		const name = x => x.tagName + ' ' + (x.id ? '#' + x.id : x.getAttribute('href') ?? x.textContent.trim().slice(0, 32));
		if (e !== want) return 'the focus is on ' + name(e) + ', want ' + name(want);
		const wrong = [];
		if (!e.checkVisibility({visibilityProperty: true, opacityProperty: true})) wrong.push('not visible');
		const box = e.getBoundingClientRect(), width = document.documentElement.clientWidth;
		if (box.left < -1 || box.top < -1 || box.right > width + 1 || box.bottom > innerHeight + 1) {
			wrong.push('outside of the window of ' + width + 'x' + innerHeight + ': ' +
				JSON.stringify([box.left, box.top, box.right, box.bottom]));
		}
		const parts = [0.1, 0.5, 0.9];
		const reached = [...e.getClientRects()].some(r => parts.some(x => parts.some(y => {
			const hit = document.elementFromPoint(r.left + r.width * x, r.top + r.height * y);
			return hit && (e.contains(hit) || hit.contains(e));
		})));
		if (!reached) wrong.push('covered');
		const style = getComputedStyle(e);
		if (style.outlineStyle !== 'solid' || style.outlineWidth !== '4px') {
			wrong.push('outline ' + style.outlineStyle + ' ' + style.outlineWidth);
		}
		return wrong.length ? name(e) + ': ' + wrong.join(', ') : '';
	})(%d)`
)

// lostFocus starts what atStop says when another element has the focus.
const lostFocus = "the focus is on"

// wrongAtStop is what atStop says. A part of the home page that the focus scrolls into the window fades in
// and moves for a moment, so it has two seconds to come to rest.
func wrongAtStop(p *page, i int) string {
	p.t.Helper()
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		wrong := value[string](p, fmt.Sprintf(atStop, i))
		if wrong == "" || strings.HasPrefix(wrong, lostFocus) || time.Now().After(deadline) {
			return wrong
		}
	}
}

// tabTo presses Tab until the focused element matches the selector.
func tabTo(p *page, selector string) {
	p.t.Helper()
	for range 100 {
		p.run(chromedp.KeyEvent("\t"))
		if value[bool](p, fmt.Sprintf(`document.activeElement.matches(%q)`, selector)) {
			return
		}
	}
	p.t.Fatalf("Tab does not reach %s", selector)
}

func TestWalkKeyboard(t *testing.T) {
	for _, path := range []string{home, beginPath} {
		for _, width := range []int64{narrow, wide} {
			t.Run(fmt.Sprintf("%s/%d", path, width), func(t *testing.T) {
				p := open(t, path, view{Width: width})
				p.run(chromedp.KeyEvent("\t"))
				check(p, "the first Tab focuses the skip link", `document.activeElement.matches('.skip')`)
				p.run(chromedp.KeyEvent("\r"))
				eventually(p, "Enter leads to the text", `location.hash === '#_main'`)
				p.run(chromedp.KeyEvent("\t"))
				check(p, "the next Tab is in the text", `!!document.activeElement.closest('#_main')`)

				p = open(t, path, view{Width: width})
				count := value[int](p, tabStops)
				if count == 0 {
					t.Fatal("nothing takes the focus")
				}
				for i := range count {
					p.run(chromedp.KeyEvent("\t"))
					if wrong := wrongAtStop(p, i); wrong != "" {
						t.Errorf("stop %d of %d: %s", i+1, count, wrong)
						if strings.HasPrefix(wrong, lostFocus) {
							return
						}
					}
				}
				p.run(chromedp.KeyEvent("\t"))
				check(p, "Tab after the last stop leaves the page or starts again",
					`document.activeElement === document.body || document.activeElement === stops[0]`)
			})
		}
	}

	t.Run("journey", func(t *testing.T) {
		p := open(t, home, view{Width: narrow})
		p.run(chromedp.KeyEvent("k", chromedp.KeyModifiers(chromedp.ModifierCtrl)), chromedp.WaitVisible("dialog"))
		p.run(chromedp.KeyEvent("guard"))
		eventually(p, "the search has results", `document.querySelectorAll('dialog .pages a').length > 0`)
		p.run(chromedp.KeyEvent(kb.ArrowDown))
		check(p, "ArrowDown focuses the first result", fmt.Sprintf(focusedLink, 0))
		want := value[string](p, `document.activeElement.href`)
		p.run(chromedp.KeyEvent("\r"), chromedp.WaitVisible("body:not(.home) h1"))
		eventually(p, "Enter opens "+want, fmt.Sprintf(`location.href === %q`, want))

		tabTo(p, "#_menu")
		p.run(chromedp.KeyEvent("\r"))
		eventually(p, "Enter opens the menu", panelOpen)
		tabTo(p, "#_nav a:not([aria-current])")
		want = value[string](p, `(document.documentElement.dataset.left = '', document.activeElement.href)`)
		p.run(chromedp.KeyEvent("\r"), chromedp.WaitVisible("html:not([data-left]) h1"))
		eventually(p, "Enter follows the link to "+want, fmt.Sprintf(`location.href === %q`, want))
	})
}
