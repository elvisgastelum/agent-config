package browsertest

import (
	"fmt"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

// The pages with headings, and so with a list of them.
var readingPages = []string{"start/why.html", "workflows/idea-to-tickets.html"}

const (
	detailsOpen = `document.querySelector('#_contents > details').open`
	// listBeside says whether the list is right of the text, inside of the window.
	listBeside = `(box => box.left >= document.querySelector('main').getBoundingClientRect().right &&
		box.right <= document.documentElement.clientWidth)(
		document.querySelector('#_contents > div').getBoundingClientRect())`
	columnsLevel = `(tops => Math.max(...tops) - Math.min(...tops) < 1)(
		['#_panel', '#_contents', 'main'].map(s => document.querySelector(s).getBoundingClientRect().top))`
	detailsAbove = `document.querySelector('#_contents > details').getBoundingClientRect().bottom <=
		document.querySelector('main').getBoundingClientRect().top`
	// offGrid names the boxes of the list that are off the grid of 4px. A link of one line is 32px
	// high. The width is not on the grid, because the details have a border of 1px.
	offGrid = `[...document.querySelectorAll('#_contents, #_contents :is(details, summary, div, ul, ol, li, a)')]
		.filter(e => e.checkVisibility()).flatMap(e => {
			const style = getComputedStyle(e), bad = [];
			for (const side of ['Top', 'Right', 'Bottom', 'Left']) {
				for (const name of ['padding' + side, 'margin' + side]) {
					if (parseFloat(style[name]) % 4 !== 0) bad.push(name + ' ' + style[name]);
				}
			}
			if (e.matches('a, summary')) {
				const box = e.getBoundingClientRect(), text = document.createRange();
				text.selectNodeContents(e);
				const lines = new Set([...text.getClientRects()].map(r => Math.round(r.top))).size;
				if (box.height % 4 !== 0 || e.matches('a') && lines === 1 && box.height !== 32) {
					bad.push(box.width + 'x' + box.height);
				}
			}
			return bad.map(b => e.tagName + ' "' + e.textContent.trim().slice(0, 24) + '": ' + b);
		})`
	// nearTop says whether the heading of the hash is in the window.
	nearTop = `(top => top >= 0 && top < innerHeight)(
		document.getElementById(decodeURIComponent(location.hash.slice(1))).getBoundingClientRect().top)`
)

// eventually checks that the expression holds within two seconds, as after a scroll or a transition.
func eventually(p *page, what string, js string) {
	p.t.Helper()
	for deadline := time.Now().Add(2 * time.Second); !value[bool](p, js); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			p.t.Errorf("not true: %s", what)
			return
		}
	}
}

func checkGrid(p *page, path string) {
	p.t.Helper()
	if bad := value[[]string](p, offGrid); len(bad) != 0 {
		p.t.Errorf("%s: off the grid of 4px: %q", path, bad)
	}
}

// followLink clicks the last link of the list and checks that the page goes to its heading.
func followLink(p *page, list string) {
	p.t.Helper()
	want := value[string](p, fmt.Sprintf(`(a => (a.setAttribute('data-test', ''), a.getAttribute('href')))(
		[...document.querySelectorAll(%q)].at(-1))`, list+" a"))
	p.run(chromedp.Click("[data-test]"))
	eventually(p, "the hash is "+want, fmt.Sprintf(`location.hash === %q`, want))
	eventually(p, "the heading of "+want+" is in the window", nearTop)
}

// The list of the headings is a column beside a wide text, and closed above a narrow one.
func TestReading(t *testing.T) {
	for _, lang := range []book.Lang{book.English, book.Spanish} {
		for _, dark := range []bool{false, true} {
			for _, width := range []int64{narrow, wide} {
				t.Run(fmt.Sprintf("%s/dark=%v/%d", lang, dark, width), func(t *testing.T) {
					for _, path := range readingPages {
						p := open(t, path, view{Lang: lang, Dark: dark, Width: width})
						p.noSidewaysScroll()
						p.checkAxe()
						if width == wide {
							check(p, path+": the sidebar is left of the text", sidebarBeside)
							check(p, path+": only the list of the column is visible",
								visible("#_contents > div")+` && !`+visible("#_contents > details"))
							check(p, path+": the list is right of the text", listBeside)
							check(p, path+": the columns start level", columnsLevel)
							checkGrid(p, path)
							continue
						}
						check(p, path+": the details are visible and closed",
							visible("#_contents > details")+` && !`+detailsOpen)
						check(p, path+": the details are above the text", detailsAbove)
						check(p, path+": no sidebar, but the menu button", `!`+visible("#_panel")+` && `+visible("#_menu"))
						checkGrid(p, path)
						p.run(chromedp.Click("#_contents summary"))
						check(p, path+": a link is visible", visible("#_contents > details a"))
						p.noSidewaysScroll()
						p.checkAxe()
						checkGrid(p, path)
					}
				})
			}
		}
	}
}

// Each heading is a link to itself, which the keyboard reaches.
func TestAnchors(t *testing.T) {
	p := open(t, "start/why.html", view{})
	check(p, "each heading of the text starts with its anchor",
		`[...document.querySelectorAll('main :is(h2, h3)')].every(h => h.firstElementChild?.matches('a.anchor') &&
			h.firstElementChild.getAttribute('href') === '#' + h.id)`)
	check(p, "each anchor is in the order of Tab",
		`[...document.querySelectorAll('.anchor')].every(a => a.tabIndex === 0)`)

	const focused = `document.activeElement.matches('main h2 a.anchor')`
	for range 300 {
		p.run(chromedp.KeyEvent("\t"))
		if value[bool](p, focused) {
			break
		}
	}
	if !value[bool](p, focused) {
		t.Fatal("Tab does not reach an anchor")
	}
	got := value[[2]string](p, `(s => [s.outlineStyle, s.outlineWidth])(getComputedStyle(document.activeElement))`)
	if got != [2]string{"solid", "4px"} {
		t.Errorf("style and width of the ring = %q", got)
	}
	eventually(p, "the sign of the anchor shows", `getComputedStyle(document.activeElement, '::after').opacity === '1'`)
	want := value[string](p, `'#' + document.activeElement.closest('h2').id`)
	p.run(chromedp.KeyEvent("\r"))
	eventually(p, "the hash is that of the heading", fmt.Sprintf(`location.hash === %q`, want))

	followLink(p, "#_contents > div")
}

// The list needs no JavaScript.
func TestReadingNoScript(t *testing.T) {
	for _, width := range []int64{narrow, wide} {
		p := open(t, "start/why.html", view{Width: width, NoScript: true})
		list := "#_contents > div"
		if width == narrow {
			list = "#_contents > details"
			p.run(chromedp.Click("#_contents summary"))
			check(p, "the details open", detailsOpen)
		}
		followLink(p, list)
	}
}

func TestReadingPrint(t *testing.T) {
	for _, width := range []int64{narrow, wide} {
		for _, path := range readingPages {
			p := open(t, path, view{Width: width, Print: true})
			check(p, path+": the page has a list", `document.querySelector('#_contents') !== null`)
			for _, selector := range []string{"#_contents", "#_panel", ".turn", ".quiz", "header"} {
				check(p, path+": "+selector+" is not on paper", `!`+visible(selector))
			}
			check(p, path+": the title is on paper", visible("main h1"))
		}
	}
}

// The keyboard scrolls the code and the tables that are wider than the text.
func TestScrollRegions(t *testing.T) {
	p := open(t, "workflows/idea-to-tickets.html", view{Width: narrow})
	count := value[int](p, `[...document.querySelectorAll('main pre, main .table')]
		.filter(e => e.scrollWidth > e.clientWidth).map((e, i) => e.dataset.test = i).length`)
	if count == 0 {
		t.Fatal("nothing is wider than the text")
	}
	for i := range count {
		region := fmt.Sprintf(`document.querySelector('[data-test="%d"]')`, i)
		check(p, fmt.Sprintf("region %d is a named group that takes the focus", i), fmt.Sprintf(
			`(e => (e.focus(), document.activeElement === e && e.tabIndex === 0 &&
				e.getAttribute('role') === 'group' && !!e.getAttribute('aria-label')))(%s)`, region))
		p.run(chromedp.KeyEvent(kb.ArrowRight), chromedp.KeyEvent(kb.ArrowRight), chromedp.KeyEvent(kb.ArrowRight))
		eventually(p, fmt.Sprintf("the arrow scrolls region %d", i), region+`.scrollLeft > 0`)
	}
}

func TestNoHeadings(t *testing.T) {
	for _, width := range []int64{narrow, wide} {
		p := open(t, "items/index.html", view{Width: width})
		check(p, "a page without headings has no list", `document.querySelector('#_contents') === null`)
	}
}

// Between the widths, the sidebar is there and the list is above the text. The tall sidebar must not
// stretch the row of the list.
func TestReadingBetween(t *testing.T) {
	for _, path := range readingPages {
		p := open(t, path, view{Width: 1000})
		p.noSidewaysScroll()
		check(p, path+": the sidebar is left of the text", sidebarBeside)
		check(p, path+": only the details are visible",
			visible("#_contents > details")+` && !`+visible("#_contents > div"))
		check(p, path+": the details are above the text", detailsAbove)
		check(p, path+": the text follows the list closely", `document.querySelector('main').getBoundingClientRect().top -
			document.querySelector('#_contents').getBoundingClientRect().bottom <= 32`)
	}
}
