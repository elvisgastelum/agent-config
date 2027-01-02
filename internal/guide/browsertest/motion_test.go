package browsertest

import (
	"context"
	"fmt"
	"testing"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/domdebugger"
	"github.com/chromedp/cdproto/emulation"
	cdppage "github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
)

const (
	// artParts are the parts of the hero art that animate.
	artParts = `.hero-art-glow, .hero-art-line, .hero-art-ticket, .hero-art-done-card, .hero-art-check`
	// shifts are the vertical offsets of the three layers of the hero.
	shifts = `[...document.querySelectorAll('.hero [data-depth]')].map(e => new DOMMatrix(getComputedStyle(e).transform).f)`
	// still says that no layer of the hero has a transform.
	still  = `[...document.querySelectorAll('.hero [data-depth]')].every(e => getComputedStyle(e).transform === 'none')`
	pinned = `document.querySelector('.how').classList.contains('pinned')`
	// currentSteps are the places of the current steps.
	currentSteps = `[...document.querySelectorAll('.steps li')].flatMap((e, i) => e.classList.contains('current') ? [i] : []).join()`
	paneTop      = `document.querySelector('.how-inner').getBoundingClientRect().top`
	// intoSteps scrolls into the section of the steps.
	intoSteps = `(scrollTo(0, document.querySelector('.how').getBoundingClientRect().top + scrollY + 200), true)`
	scrolled  = `new DOMMatrix(getComputedStyle(document.querySelector('#_scrolled')).transform).a`
	// track is the scrollY at which the steps stick, how far they stay, and their distance from the top.
	track = `(() => {
		const how = document.querySelector('.how'), pane = how.querySelector('.how-inner'), style = getComputedStyle(how);
		const padding = parseFloat(style.paddingTop);
		const top = Math.floor((document.documentElement.clientHeight - pane.offsetHeight) / 2);
		return [how.getBoundingClientRect().top + scrollY + how.clientTop + padding - top,
			how.clientHeight - padding - parseFloat(style.paddingBottom) - pane.offsetHeight, top];
	})()`
	// effectsOn and effectsOff are the two states of the effects that follow the scroll.
	effectsOn = `document.querySelector('.how').classList.contains('pinned') &&
		document.querySelectorAll('.steps li.current').length === 1 && document.querySelector('.how-inner').style.top !== '' &&
		[...document.querySelectorAll('.hero [data-depth]')].every(e => e.style.transform !== '')`
	effectsOff = `!document.querySelector('.how').classList.contains('pinned') &&
		!document.querySelector('.current, .reveal') && document.querySelector('.how-inner').style.top === '' &&
		[...document.querySelectorAll('.hero [data-depth]')].every(e => e.style.transform === '')`
)

// opaque says whether there are elements for the selector and each of them is opaque.
func opaque(selector string) string {
	return fmt.Sprintf(`(all => all.length > 0 && all.every(e => getComputedStyle(e).opacity === '1'))([...document.querySelectorAll(%q)])`, selector)
}

// resize changes the height of the window.
func resize(p *page, width, height int64) {
	p.t.Helper()
	p.run(set(emulation.SetDeviceMetricsOverride, emulation.SetDeviceMetricsOverrideParams{
		Width: width, Height: height, DeviceScaleFactor: 1,
	}))
	frames(p)
}

// tall makes the window high enough for the steps to stick.
func tall(p *page, v view) {
	p.t.Helper()
	resize(p, v.Width, max(800, value[int64](p, `document.querySelector('.how-inner').offsetHeight`)+200))
}

// emulate changes the media and the wish for motion of an open page.
func emulate(p *page, v view, media, motion string) {
	p.t.Helper()
	scheme := "light"
	if v.Dark {
		scheme = "dark"
	}
	p.run(set(emulation.SetEmulatedMedia, emulation.SetEmulatedMediaParams{Media: media, Features: []*emulation.MediaFeature{
		{Name: "prefers-color-scheme", Value: scheme},
		{Name: "prefers-reduced-motion", Value: motion},
	}}))
}

// finish ends what is animating, after the page has followed the last change.
func finish(p *page) {
	p.t.Helper()
	frames(p)
	value[bool](p, `(document.getAnimations().forEach(a => a.finish()), true)`)
	frames(p)
}

// navigate runs source in every new document of the tab before the scripts of the page, and then loads the
// page at path, relative to the one that is open.
func navigate(p *page, source, path string) {
	p.t.Helper()
	p.run(set(cdppage.AddScriptToEvaluateOnNewDocument, cdppage.AddScriptToEvaluateOnNewDocumentParams{Source: source}))
	url := value[string](p, fmt.Sprintf(`new URL(%q, location.href).href`, path))
	if _, err := chromedp.Run(p.ctx, chromedp.NavigateResponse(url)); err != nil {
		p.t.Fatal(err)
	}
	await[bool](p, `document.fonts.ready.then(() => true)`)
}

// fades keeps in window.faded every element that gets the class of a fade, however short.
const fades = `window.faded = new Set();
	new MutationObserver(records => {
		for (const { target } of records) if (target.classList.contains('reveal')) faded.add(target);
	}).observe(document, { subtree: true, attributes: true, attributeFilter: ['class'] });`

// reach is a function that scrolls in small steps until the function until holds.
const reach = `(async until => {
	const frame = () => new Promise(requestAnimationFrame);
	for (let y = scrollY; !until(); ) {
		if (y >= ` + mostScroll + `) return false;
		y += Math.floor(innerHeight * 0.4);
		scrollTo(0, y);
		await frame();
		await frame();
	}
	return true;
})`

// fading is the part that the tests of the fade watch.
const fading = `document.querySelector('.sections')`

// catchFade scrolls until the part fades in, and pauses the animation at its start, in window.caught.
func catchFade(p *page) {
	p.t.Helper()
	// The observer runs before the paint.
	value[bool](p, `(window.caught = new Map(), new MutationObserver(records => {
		for (const { target } of records) {
			if (!target.classList.contains('reveal') || caught.has(target)) continue;
			const animation = target.getAnimations()[0];
			animation.pause();
			caught.set(target, animation);
		}
	}).observe(document.body, { subtree: true, attributes: true, attributeFilter: ['class'] }), true)`)
	if !await[bool](p, reach+`(() => caught.has(`+fading+`))`) {
		p.t.Fatal("the part did not fade in")
	}
}

// The layers of the hero move at their own speeds.
func TestMotionParallax(t *testing.T) {
	eachView(t, func(t *testing.T, v view) {
		p := open(t, home, v)
		eventually(p, "the layers are in place at the top", shifts+`.join() === '0,0,0'`)
		scrollToY(p, `(document.querySelector('.hero').getBoundingClientRect().bottom + scrollY) / 2`)
		eventually(p, "the three layers have moved apart", `(([art, wave, done]) =>
			art > 0 && wave < 0 && done > 0 && art !== done && -wave < art)(`+shifts+`)`)
		scrollToY(p, "0")
		eventually(p, "the layers are back", shifts+`.join() === '0,0,0'`)
	})
}

// The steps stay in the window while their track passes, one after the other current.
func TestMotionPin(t *testing.T) {
	eachView(t, func(t *testing.T, v view) {
		p := open(t, home, v)
		tall(p, v)
		eventually(p, "the steps are pinned", pinned)
		at := value[[3]float64](p, track)
		start, travel, top := at[0], at[1], at[2]
		scroll := func(y float64) {
			t.Helper()
			scrollToY(p, fmt.Sprint(y))
			finish(p)
		}

		scroll(start - 100)
		check(p, "the steps are lower before the track", fmt.Sprintf(`%s > %v`, paneTop, top+50))
		for i := range 4 {
			scroll(start + travel*(float64(i)+0.5)/4)
			eventually(p, fmt.Sprintf("step %d alone is current", i), fmt.Sprintf(`%s === '%d'`, currentSteps, i))
			check(p, "the steps stay in place", fmt.Sprintf(`Math.abs(%s - %v) <= 1`, paneTop, top))
		}
		p.checkAxe()
		p.noSidewaysScroll()
		scroll(start + travel + 100)
		check(p, "the steps leave after the track", fmt.Sprintf(`%s < %v`, paneTop, top-50))

		resize(p, v.Width, 300)
		eventually(p, "a low window pins nothing", `!`+pinned)
		eventually(p, "no step is current", currentSteps+` === ''`)
		check(p, "the steps do not stick", `getComputedStyle(document.querySelector('.how-inner')).position !== 'sticky'`)
		check(p, "every step is visible", allVisible(".steps li")+` && `+opaque(".steps li"))
	})
}

// A bar of its own shows how far the home page is.
func TestMotionBar(t *testing.T) {
	eachView(t, func(t *testing.T, v view) {
		p := open(t, home, v)
		near := func(want float64) string { return fmt.Sprintf(`Math.abs(%s - %v) < 0.01`, scrolled, want) }
		eventually(p, "the bar is visible", visible("#_scrolled"))
		check(p, "the bar is 4px high", `document.querySelector('#_scrolled').offsetHeight === 4`)
		check(p, "there is one bar", `document.querySelectorAll('#_scrolled').length === 1 && `+noBar)
		eventually(p, "the bar is empty at the top", near(0))
		scrollToY(p, mostScroll+" / 2")
		eventually(p, "the bar is half full", near(0.5))
		scrollToY(p, mostScroll)
		eventually(p, "the bar is full at the end", near(1))

		p = open(t, "start/why.html", v)
		eventually(p, "the reading bar is visible", visible("#_progress"))
		check(p, "no second bar", `!document.querySelector('#_scrolled')`)
	})
}

// A part below the window fades in when a scroll reaches it, once.
func TestMotionReveal(t *testing.T) {
	const part = fading
	eachView(t, func(t *testing.T, v view) {
		p := open(t, home, v)
		frames(p)
		check(p, "the part is below the window and does not animate", part+`.getBoundingClientRect().top > innerHeight && `+
			part+`.getAnimations().length === 0`)
		catchFade(p)
		at := func(time int) [2]float64 {
			t.Helper()
			return value[[2]float64](p, fmt.Sprintf(`(e => (caught.get(e).currentTime = %d,
				[+getComputedStyle(e).opacity, new DOMMatrix(getComputedStyle(e).transform).f]))(%s)`, time, part))
		}
		if got := at(0); got != [2]float64{0, 32} {
			t.Errorf("opacity and offset at the start = %v", got)
		}
		if got := at(300); got[0] <= 0 || got[0] >= 1 || got[1] <= 0 || got[1] >= 32 {
			t.Errorf("opacity and offset in the middle = %v", got)
		}
		check(p, "only opacity and transform change", `caught.get(`+part+`).effect.getKeyframes().every(frame => Object.keys(frame)
			.every(name => ['offset', 'computedOffset', 'easing', 'composite', 'opacity', 'transform'].includes(name)))`)
		value[bool](p, `(caught.get(`+part+`).finish(), true)`)
		eventually(p, "the part is as without the fade", `(e => !e.classList.contains('reveal') &&
			getComputedStyle(e).opacity === '1' && getComputedStyle(e).transform === 'none')(`+part+`)`)

		scrollToY(p, "0")
		frames(p)
		value[bool](p, `(caught.clear(), true)`)
		await[bool](p, reach+`(() => false)`)
		check(p, "the part does not fade in again", `!caught.has(`+part+`)`)
	})
}

// The art of the hero plays once, from the load of the page.
func TestMotionHeroArt(t *testing.T) {
	const art = `document.querySelector('.hero-art-svg')`
	// counter counts the events of the animations of the art by element. window.over settles at the last end.
	const counter = `(() => {
		window.starts = new Map();
		window.ends = new Map();
		let over;
		window.over = new Promise(done => over = done);
		for (const [type, counts] of [['animationstart', starts], ['animationend', ends]]) {
			document.addEventListener(type, ({ target, animationName }) => {
				if (!animationName.startsWith('hero-')) return;
				counts.set(target, (counts.get(target) ?? 0) + 1);
				if (ends.size === document.querySelectorAll('` + artParts + `').length) over(true);
			}, true);
		}
	})()`
	const once = `(all => starts.size === all.length && ends.size === all.length &&
		all.every(e => starts.get(e) === 1 && ends.get(e) === 1))([...document.querySelectorAll('` + artParts + `')])`
	const animations = art + `.getAnimations({ subtree: true })`
	eachView(t, func(t *testing.T, v view) {
		p := open(t, home, v)
		navigate(p, counter, "index.html")
		await[bool](p, `over`)
		eventually(p, "the art has played", art+`.classList.contains('played')`)
		// A class that comes too early cancels the rest, which then never ends.
		check(p, "each part has started and ended once", once)
		check(p, "every part is opaque", opaque(artParts))
		check(p, "nothing of the art animates", animations+`.length === 0`)

		emulate(p, v, "screen", "reduce")
		eventually(p, "the effects are off", effectsOff)
		emulate(p, v, "screen", "no-preference")
		eventually(p, "the effects are on", `document.querySelector('.hero-art').style.transform !== ''`)
		frames(p)
		check(p, "the art does not play again", once+` && `+animations+`.length === 0`)

		// Without the class the style sheet gives the animations again, which start at once.
		check(p, "each part has one short animation of opacity and transform", `(all =>
			all.length === document.querySelectorAll('`+artParts+`').length && all.every(a => {
				const { endTime, iterations } = a.effect.getComputedTiming();
				return endTime > 0 && endTime < 5000 && iterations === 1 && a.effect.getKeyframes().every(frame => Object.keys(frame)
					.every(name => ['offset', 'computedOffset', 'easing', 'composite', 'opacity', 'transform'].includes(name)));
			}))((`+art+`.classList.remove('played'), `+animations+`))`)
	})
}

// A fade that print cancels does not play again.
func TestMotionRevealPrint(t *testing.T) {
	eachView(t, func(t *testing.T, v view) {
		p := open(t, home, v)
		frames(p)
		catchFade(p)
		value[bool](p, `(caught.get(`+fading+`).currentTime = 300, true)`)
		emulate(p, v, "print", "no-preference")
		// Nothing ends an animation on paper, so only the cancel can take the class away.
		eventually(p, "the class is gone", `!`+fading+`.classList.contains('reveal')`)
		emulate(p, v, "screen", "no-preference")
		frames(p)
		check(p, "the part is simply there", `(e => !e.classList.contains('reveal') &&
			getComputedStyle(e).opacity === '1' && e.getAnimations().length === 0)(`+fading+`)`)
	})
}

func TestMotionNoScript(t *testing.T) {
	eachView(t, func(t *testing.T, v view) {
		v.NoScript = true
		p := open(t, home, v)
		check(p, "nothing animates", `document.getAnimations().length === 0`)
		check(p, "everything is opaque", opaque(`main > section, .how-inner, .steps li, .feature-list .card, `+artParts))
		check(p, "no bar and nothing pinned", `!document.querySelector('#_scrolled, .pinned')`)
	})
}

func TestMotionPrint(t *testing.T) {
	eachView(t, func(t *testing.T, v view) {
		p := open(t, home, v)
		tall(p, v)
		value[bool](p, intoSteps)
		eventually(p, "the effects are on", effectsOn)

		emulate(p, v, "print", "no-preference")
		frames(p)
		check(p, "everything is opaque", opaque(`main > section, .how-inner, .steps li, .feature-list .card, `+artParts))
		check(p, "no layer has moved", still)
		check(p, "the steps do not stick", `getComputedStyle(document.querySelector('.how-inner')).position !== 'sticky'`)
		check(p, "no bar", `getComputedStyle(document.querySelector('#_scrolled')).display === 'none'`)
	})
}

// What a jump leads to is simply there.
func TestMotionAnchor(t *testing.T) {
	there := func(id string) string {
		return fmt.Sprintf(`(h => {
			const box = h.getBoundingClientRect();
			if (box.top < 0 || box.bottom > innerHeight) return false;
			for (let e = h; e !== document.body; e = e.parentElement) {
				if (getComputedStyle(e).opacity !== '1' || e.getAnimations().length) return false;
			}
			return true;
		})(document.getElementById(%q))`, id)
	}
	// unfaded says whether neither the target nor an ancestor of it ever had a fade.
	unfaded := func(id string) string {
		return fmt.Sprintf(`(h => {
			for (let e = h; e; e = e.parentElement) if (faded.has(e)) return false;
			return true;
		})(document.getElementById(%q))`, id)
	}
	eachView(t, func(t *testing.T, v view) {
		// Another page first: a hash alone would not load a new document.
		p := open(t, "start/why.html", v)
		navigate(p, fades, "../index.html#_sections")
		eventually(p, "the sections are there", there("_sections"))
		frames(p)
		check(p, "the sections stay there", there("_sections"))
		check(p, "the sections did not fade in", unfaded("_sections"))

		p = open(t, home, v)
		frames(p)
		value[bool](p, `(() => {`+fades+`location.hash = '_how'; return true; })()`)
		eventually(p, "the steps are there", there("_how"))
		frames(p)
		check(p, "the steps stay there", there("_how"))
		check(p, "the steps did not fade in", unfaded("_how"))
	})
}

func TestMotionReduced(t *testing.T) {
	eachView(t, func(t *testing.T, v view) {
		v.ReducedMotion = true
		p := open(t, home, v)
		tall(p, v)
		value[bool](p, intoSteps)
		frames(p)
		check(p, "nothing animates", `document.getAnimations().length === 0`)
		check(p, "no layer has moved", still)
		check(p, "nothing is pinned or current", effectsOff)
		eventually(p, "the bar follows", fmt.Sprintf(`Math.abs(%s - scrollY / %s) < 0.01`, scrolled, mostScroll))
		check(p, "the bar has no transition", `getComputedStyle(document.querySelector('#_scrolled')).transitionDuration === '0s'`)
	})
}

// The effects turn off and on with the setting of the system.
func TestMotionSwitch(t *testing.T) {
	eachView(t, func(t *testing.T, v view) {
		p := open(t, home, v)
		tall(p, v)
		value[bool](p, intoSteps)
		eventually(p, "the effects are on", effectsOn)
		emulate(p, v, "screen", "reduce")
		eventually(p, "the effects are off", effectsOff)
		check(p, "no layer has moved", still)
		const duration = `getComputedStyle(document.querySelector('#_scrolled')).transitionDuration`
		eventually(p, "the bar has no transition", duration+` === '0s'`)
		scrollToY(p, mostScroll+" / 2")
		eventually(p, "the bar follows", fmt.Sprintf(`Math.abs(%s - 0.5) < 0.01`, scrolled))
		value[bool](p, intoSteps)
		emulate(p, v, "screen", "no-preference")
		eventually(p, "the effects are on again", effectsOn)
		eventually(p, "the bar has its transition again", duration+` === '0.1s'`)
	})
}

// windowListeners counts the listeners of the window for scroll and resize.
func windowListeners(p *page) (counts [2]int) {
	p.t.Helper()
	p.run(chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
		window, err := cdp.Call(ctx, target, runtime.Evaluate, runtime.EvaluateParams{Expression: "window"})
		if err != nil {
			return err
		}
		found, err := cdp.Call(ctx, target, domdebugger.GetEventListeners,
			domdebugger.GetEventListenersParams{ObjectID: window.Result.ObjectID})
		if err != nil {
			return err
		}
		for _, listener := range found.Listeners {
			switch listener.Type {
			case "scroll":
				counts[0]++
			case "resize":
				counts[1]++
			}
		}
		return nil
	}))
	return counts
}

// What the effects add goes away when they turn off.
func TestMotionCleanup(t *testing.T) {
	eachView(t, func(t *testing.T, v view) {
		p := open(t, home, v)
		tall(p, v)
		value[bool](p, intoSteps)
		eventually(p, "the effects are on", effectsOn)
		value[bool](p, `(() => {
			window.observers = [];
			window.ResizeObserver = class extends ResizeObserver {
				constructor(callback) { super(callback); observers.push(this); }
				disconnect() { this.stopped = true; super.disconnect(); }
			};
			return true;
		})()`)
		on := windowListeners(p)
		var off [2]int
		for i := range 2 {
			emulate(p, v, "screen", "reduce")
			eventually(p, "the effects are off", effectsOff)
			got := windowListeners(p)
			if i == 0 {
				off = got
			}
			if got != off || got[0] >= on[0] || got[1] >= on[1] {
				t.Errorf("round %d: scroll and resize listeners = %v off, were %v off and %v on", i, got, off, on)
			}
			emulate(p, v, "screen", "no-preference")
			eventually(p, "the effects are on again", effectsOn)
			if got := windowListeners(p); got != on {
				t.Errorf("round %d: scroll and resize listeners = %v on, want %v", i, got, on)
			}
		}
		emulate(p, v, "screen", "reduce")
		eventually(p, "the effects are off", effectsOff)
		check(p, "each new observer is disconnected", `observers.length === 2 && observers.every(o => o.stopped)`)
	})
}
