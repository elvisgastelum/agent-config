package browsertest

import (
	"fmt"
	"slices"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

const (
	barScale = `new DOMMatrix(getComputedStyle(document.querySelector('#_progress')).transform).a`
	// mostScroll is the scrollY of the end of the page.
	mostScroll  = `(document.documentElement.scrollHeight - innerHeight)`
	noneCurrent = `document.querySelector('#_contents a[aria-current]') === null`
	noBar       = `document.querySelector('#_progress') === null`
	// headingHashes are those of the list, in its order.
	headingHashes = `[...document.querySelectorAll('#_contents > div a')].map(a => a.getAttribute('href'))`
)

// isCurrent says whether both links of the hash, and no others, are marked.
func isCurrent(hash string) string {
	return fmt.Sprintf(`(all => all.length === 2 && all.every(a => a.getAttribute('href') === %q &&
		a.getAttribute('aria-current') === 'location'))([...document.querySelectorAll('#_contents a[aria-current]')])`, hash)
}

func scaleNear(want float64) string {
	return fmt.Sprintf(`Math.abs(%s - %v) < 0.01`, barScale, want)
}

func scrollToY(p *page, y string) {
	p.t.Helper()
	value[bool](p, fmt.Sprintf(`(scrollTo(0, %s), true)`, y))
}

// await is what the promise of the expression js gives on the page.
func await[T any](p *page, js string) T {
	p.t.Helper()
	v, err := chromedp.Run(p.ctx, chromedp.Evaluate[T](js, chromedp.EvalAwaitPromise))
	if err != nil {
		p.t.Fatalf("%s: %v", js, err)
	}
	return v
}

// frames waits until the page has drawn a few times.
func frames(p *page) {
	p.t.Helper()
	await[bool](p, `new Promise(done => {
		let left = 4;
		const next = () => left-- ? requestAnimationFrame(next) : done(true);
		next();
	})`)
}

// eachView runs the test with both themes at both widths.
func eachView(t *testing.T, test func(t *testing.T, v view)) {
	for _, dark := range []bool{false, true} {
		for _, width := range []int64{narrow, wide} {
			t.Run(fmt.Sprintf("dark=%v/%d", dark, width), func(t *testing.T) {
				test(t, view{Dark: dark, Width: width})
			})
		}
	}
}

// The bar grows with the scroll, and the list marks the current heading.
func TestProgress(t *testing.T) {
	eachView(t, func(t *testing.T, v view) {
		p := open(t, "start/why.html", v)
		eventually(p, "the bar is visible", visible("#_progress"))
		check(p, "the bar is 4px high and as wide as the window", `(bar => bar.offsetHeight === 4 &&
			bar.offsetWidth === document.documentElement.clientWidth)(document.querySelector('#_progress'))`)
		eventually(p, "the bar is empty at the top", scaleNear(0))
		check(p, "no heading is current at the top", noneCurrent)

		scrollToY(p, mostScroll+" / 2")
		eventually(p, "the bar is half full", scaleNear(0.5))

		hashes := value[[]string](p, headingHashes)
		scrollToY(p, fmt.Sprintf(`(h => h.getBoundingClientRect().top + scrollY - parseFloat(getComputedStyle(h).scrollMarginTop))(
			document.getElementById(decodeURIComponent(%q.slice(1))))`, hashes[1]))
		eventually(p, "the second heading is current", isCurrent(hashes[1]))
		p.checkAxe()
		p.noSidewaysScroll()

		scrollToY(p, mostScroll)
		eventually(p, "the bar is full at the end", scaleNear(1))
		eventually(p, "the last heading is current", isCurrent(hashes[len(hashes)-1]))

		scrollToY(p, "0")
		eventually(p, "no heading is current back at the top", noneCurrent)
		eventually(p, "the bar is empty again", scaleNear(0))
	})
}

// cutEnd ends the page at its last heading, so that the last headings cannot reach the top of the window.
func cutEnd(p *page) {
	p.t.Helper()
	check(p, "more than one heading cannot reach the top", `(() => {
		const headings = [...document.querySelectorAll('main :is(h2, h3)[id]')];
		while (headings.at(-1).nextElementSibling) headings.at(-1).nextElementSibling.remove();
		document.querySelectorAll('footer, .turn').forEach(e => e.remove());
		return headings.filter(h => h.getBoundingClientRect().top + scrollY - 16 > `+mostScroll+`).length > 1;
	})()`)
}

// A slow scroll marks every heading once, also those that cannot reach the top of the window.
func TestProgressSteps(t *testing.T) {
	for width, lang := range map[int64]book.Lang{narrow: book.Spanish, wide: book.English} {
		p := open(t, "start/why.html", view{Lang: lang, Width: width})
		cutEnd(p)
		want := value[[]string](p, headingHashes)
		// A step is less than the way between two headings.
		got := await[[]string](p, `(async () => {
			const frame = () => new Promise(requestAnimationFrame), seen = [];
			for (let y = 0; ; y += 24) {
				scrollTo(0, y);
				await frame();
				await frame();
				const hash = document.querySelector('#_contents a[aria-current]')?.getAttribute('href');
				if (hash && hash !== seen.at(-1)) seen.push(hash);
				if (y >= `+mostScroll+`) return seen;
			}
		})()`)
		if !slices.Equal(got, want) {
			t.Errorf("%s at %d: the headings marked are %q, want %q", lang, width, got, want)
		}
	}
}

// A link of the list makes its heading current, also when the heading cannot reach the top of the window.
func TestProgressJump(t *testing.T) {
	eachView(t, func(t *testing.T, v view) {
		p := open(t, "start/why.html", v)
		cutEnd(p)
		list := "#_contents > div"
		if v.Width == narrow {
			list = "#_contents > details"
			p.run(chromedp.Click("#_contents summary"))
		}
		hashes := value[[]string](p, headingHashes)
		click := func(hash string) {
			t.Helper()
			p.run(chromedp.Click(fmt.Sprintf(`%s a[href=%q]`, list, hash)))
			eventually(p, hash+" is current after its click", isCurrent(hash))
			frames(p)
			check(p, hash+" stays current", isCurrent(hash))
		}
		for _, hash := range hashes {
			click(hash)
		}

		again := hashes[len(hashes)-2]
		click(again)
		scrollToY(p, "0")
		eventually(p, "no heading is current at the top", noneCurrent)
		click(again)

		scrollToY(p, mostScroll)
		last := hashes[len(hashes)-1]
		click(last)
		value[bool](p, fmt.Sprintf(`(addEventListener('click', e => e.preventDefault()),
			document.querySelector('%s a[href=%q]').dispatchEvent(new MouseEvent('click',
				{ bubbles: true, cancelable: true, ctrlKey: true })), true)`, list, again))
		frames(p)
		check(p, "a click that opens a tab changes nothing", isCurrent(last))

		p = open(t, "start/why.html"+again, v)
		eventually(p, again+" of the address is current", isCurrent(again))
		frames(p)
		check(p, again+" of the address stays current", isCurrent(again))
	})
}

// A page that does not scroll has no bar and no current heading.
func TestProgressShort(t *testing.T) {
	eachView(t, func(t *testing.T, v view) {
		p := open(t, "start/why.html", v)
		scrollToY(p, mostScroll)
		eventually(p, "a heading is current", `!(`+noneCurrent+`)`)
		// No page with headings is short, so this one loses most of itself.
		value[bool](p, `(() => {
			const first = document.querySelector('main h2');
			document.querySelector('main').replaceChildren(first);
			document.querySelectorAll('#_panel, footer, .turn').forEach(e => e.remove());
			return true;
		})()`)
		check(p, "the page does not scroll", mostScroll+` < 1`)
		eventually(p, "the bar hides", `document.querySelector('#_progress').hidden && !`+visible("#_progress"))
		eventually(p, "no heading is current", noneCurrent)
	})
}

// With less motion the bar follows the scroll at once.
func TestProgressReducedMotion(t *testing.T) {
	const transition = `(s => s.transitionProperty + ' ' + s.transitionDuration)(
		getComputedStyle(document.querySelector('#_progress')))`
	for _, reduced := range []bool{false, true} {
		p := open(t, "start/why.html", view{ReducedMotion: reduced})
		got := value[string](p, transition)
		if want := map[bool]string{false: "transform 0.1s", true: "all 0s"}[reduced]; got != want {
			t.Errorf("reduced=%v: the transition is %q, want %q", reduced, got, want)
		}
		scrollToY(p, mostScroll+" / 2")
		eventually(p, "the bar is half full", scaleNear(0.5))
	}
}

func TestProgressAbsent(t *testing.T) {
	for _, width := range []int64{narrow, wide} {
		p := open(t, "start/why.html", view{Width: width, NoScript: true})
		check(p, "no bar and no current heading without JavaScript", noBar+` && `+noneCurrent)

		p = open(t, "start/why.html", view{Width: width, Print: true})
		check(p, "no bar on paper", `getComputedStyle(document.querySelector('#_progress')).display === 'none'`)

		p = open(t, home, view{Width: width})
		check(p, "no bar on the home page", noBar)
	}
}

// Only the bar and the list follow the scroll: the scrolled page has none of the other effects.
func TestProgressOnly(t *testing.T) {
	for _, width := range []int64{narrow, wide} {
		t.Run(fmt.Sprintf("%d", width), func(t *testing.T) {
			p := open(t, "start/why.html", view{Width: width})
			scrollToY(p, mostScroll+" / 2")
			frames(p)
			check(p, "not the bar of the home page", `document.querySelector('#_scrolled') === null`)
			check(p, "no reveal", `document.querySelector('.reveal') === null`)
			check(p, "no pinned section", `document.querySelector('.pinned') === null`)
			check(p, "no layer of depth", `document.querySelector('[data-depth]') === null`)
			check(p, "no transform in main", `[...document.querySelectorAll('main *')].every(e => getComputedStyle(e).transform === 'none')`)
		})
	}
}

// A list that scrolls by itself shows its current link.
func TestProgressColumn(t *testing.T) {
	p := open(t, "start/why.html", view{})
	check(p, "the list is low", `(nav => (nav.style.maxHeight = '160px', nav.scrollHeight > nav.clientHeight))(
		document.querySelector('#_contents'))`)
	scrollToY(p, mostScroll)
	eventually(p, "the current link is inside of the list", `(box => [...document.querySelectorAll('#_contents > div a[aria-current]')]
		.some(a => a.getBoundingClientRect().top >= box.top - 1 && a.getBoundingClientRect().bottom <= box.bottom + 1))(
		document.querySelector('#_contents').getBoundingClientRect())`)
	check(p, "the list has scrolled", `document.querySelector('#_contents').scrollTop > 0`)
}
