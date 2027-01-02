package browsertest

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

const (
	panelOpen = `document.querySelector('#_panel').matches(':popover-open')`
	// panelInside says whether the panel is within the window.
	panelInside = `(box => box.width > 0 && box.left >= 0 && box.right <= document.documentElement.clientWidth)(
		document.querySelector('#_panel').getBoundingClientRect())`
	// sidebarBeside says whether the contents are visible and left of the text.
	sidebarBeside = `(nav => nav.checkVisibility() &&
		nav.getBoundingClientRect().right <= document.querySelector('main').getBoundingClientRect().left)(
		document.querySelector('#_nav'))`
	mainInside = `(box => box.left >= 0 && box.right <= document.documentElement.clientWidth)(
		document.querySelector('main').getBoundingClientRect())`
)

func visible(selector string) string {
	return fmt.Sprintf(`[...document.querySelectorAll(%q)].some(e => e.checkVisibility())`, selector)
}

// check reports what of the expressions does not hold on the page.
func check(p *page, what string, js string) {
	p.t.Helper()
	if !value[bool](p, js) {
		p.t.Errorf("not true: %s", what)
	}
}

// The header fits the window, and the keyboard reaches each of its controls in order.
func TestHeader(t *testing.T) {
	for _, lang := range []book.Lang{book.English, book.Spanish} {
		for _, dark := range []bool{false, true} {
			for _, width := range []int64{narrow, wide} {
				t.Run(fmt.Sprintf("%s/dark=%v/%d", lang, dark, width), func(t *testing.T) {
					for _, path := range []string{home, "start/why.html"} {
						p := open(t, path, view{Lang: lang, Dark: dark, Width: width})
						p.noSidewaysScroll()
						p.checkAxe()
						outside := value[int](p, `[...document.querySelectorAll('header *')].filter(e => {
							const box = e.getBoundingClientRect();
							return box.left < 0 || box.right > document.documentElement.clientWidth;
						}).length`)
						if outside != 0 {
							t.Errorf("%s: %d elements of the header reach outside of the window", path, outside)
						}

						want := []string{"brand", "_search", "github", "theme", "language"}
						if width == narrow {
							want = []string{"brand", "_search", "_menu"}
						} else if path == home {
							want = append(want, "_menu")
						}
						const name = `(e => e.matches('.brand') ? 'brand' : e.id ? e.id : e.matches('[data-theme-toggle]') ? 'theme' :
							e.lang ? 'language' : e.matches('[href*="github.com"]') ? 'github' : e.outerHTML)`
						got := value[[]string](p, `[...document.querySelectorAll('header a[href], header button')]
							.filter(e => e.checkVisibility()).map(`+name+`)`)
						if !slices.Equal(got, want) {
							t.Errorf("%s: the controls of the header are %q, want %q", path, got, want)
						}
						if width == wide {
							check(p, path+": the key and the word of the search are visible",
								visible("#_search kbd")+` && document.querySelector('#_search span').getBoundingClientRect().width > 4`)
						} else {
							check(p, path+": the search is only its icon", `!`+visible("#_search kbd")+
								` && document.querySelector('#_search span').getBoundingClientRect().width <= 4 && `+visible("#_search svg"))
						}

						p.run(chromedp.KeyEvent("\t"), chromedp.KeyEvent("\t"))
						for i, control := range want {
							if i > 0 {
								p.run(chromedp.KeyEvent("\t"))
							}
							got := value[[3]string](p, `(e => [`+name+`(e), getComputedStyle(e).outlineStyle,
								getComputedStyle(e).outlineWidth])(document.activeElement)`)
							if got != [3]string{control, "solid", "4px"} {
								t.Errorf("%s: focus, style and width of the ring = %q, want %s", path, got, control)
							}
						}
						p.run(chromedp.KeyEvent("\t"))
						check(p, path+": the next Tab leaves the header", `!document.activeElement.closest('header')`)
					}
				})
			}
		}
	}
}

// The home page has no sidebar, and a wide guide page has one.
func TestShell(t *testing.T) {
	for _, lang := range []book.Lang{book.English, book.Spanish} {
		p := open(t, home, view{Lang: lang})
		check(p, "the panel of the home page is hidden", `!`+visible("#_panel"))
		check(p, "main is as wide as the window",
			`document.querySelector('main').getBoundingClientRect().width === document.documentElement.clientWidth`)
		p.run(chromedp.Click("#_menu"))
		check(p, "the menu opens with the contents", panelOpen+` && `+visible("#_nav a"))

		for _, path := range []string{"start/why.html", "items/index.html"} {
			p = open(t, path, view{Lang: lang})
			check(p, path+": the sidebar is left of the text", sidebarBeside)
			check(p, path+": no menu button", `!`+visible("#_menu"))

			p = open(t, path, view{Lang: lang, Width: narrow})
			check(p, path+": the narrow panel is hidden", `!`+visible("#_panel"))
			check(p, path+": main is inside of the window", mainInside)
		}
	}
}

func TestMenu(t *testing.T) {
	for _, lang := range []book.Lang{book.English, book.Spanish} {
		for _, dark := range []bool{false, true} {
			for _, width := range []int64{narrow, wide} {
				t.Run(fmt.Sprintf("%s/dark=%v/%d", lang, dark, width), func(t *testing.T) {
					path := "start/why.html"
					if width == wide {
						path = home
					}
					p := open(t, path, view{Lang: lang, Dark: dark, Width: width})
					p.run(chromedp.Click("#_menu"))
					check(p, "the panel is open", panelOpen)
					check(p, "the focus is on Close", `document.activeElement.matches('#_panel [popovertargetaction="hide"]')`)
					p.checkAxe()
					p.noSidewaysScroll()
					check(p, "the panel is inside of the window", panelInside)
					if width == narrow {
						check(p, "the theme and the language are inside",
							visible("#_panel [data-theme-toggle]")+` && `+visible("#_panel .languages a"))
					}
					p.run(chromedp.KeyEvent(kb.Escape))
					check(p, "Escape closes the panel", `!`+panelOpen)
					check(p, "the focus is back on the menu button", `document.activeElement.id === '_menu'`)
				})
			}
		}
	}
}

func TestMenuKeyboard(t *testing.T) {
	p := open(t, "start/why.html", view{Width: narrow})
	openMenu := func() {
		t.Helper()
		value[bool](p, `(document.querySelector('#_menu').focus(), true)`)
		p.run(chromedp.KeyEvent("\r"))
		check(p, "Enter opens the panel", panelOpen)
	}

	openMenu()
	p.run(chromedp.KeyEvent("\t", chromedp.KeyModifiers(chromedp.ModifierShift)))
	check(p, "Shift+Tab out of the panel closes it", `!`+panelOpen)

	openMenu()
	value[bool](p, `([...document.querySelectorAll('#_panel a[href]')].filter(e => e.checkVisibility()).at(-1).focus(), true)`)
	p.run(chromedp.KeyEvent("\t"))
	check(p, "Tab after the last link closes the panel", `!`+panelOpen)
	check(p, "the focus is outside of the panel",
		`document.activeElement !== document.body && !document.querySelector('#_panel').contains(document.activeElement)`)

	openMenu()
	p.run(chromedp.KeyEvent("k", chromedp.KeyModifiers(chromedp.ModifierCtrl)), chromedp.WaitVisible("dialog"))
	check(p, "Control+K closes the menu and opens the search", `!`+panelOpen+` && document.querySelector('dialog').open`)
	p.run(chromedp.KeyEvent(kb.Escape))
	check(p, "Escape leaves the focus on a visible element", `!document.querySelector('dialog').open &&
		document.activeElement !== document.body && document.activeElement.checkVisibility()`)
}

func TestMenuTheme(t *testing.T) {
	p := open(t, "start/why.html", view{Width: narrow})
	p.run(chromedp.Click("#_menu"), chromedp.Click("#_panel [data-theme-toggle]"))
	got := value[[]string](p, `[document.documentElement.dataset.theme ?? '',
		...[...document.querySelectorAll('[data-theme-toggle]')].map(e => e.getAttribute('aria-pressed'))]`)
	if want := []string{"dark", "true", "true"}; !slices.Equal(got, want) {
		t.Errorf("data-theme and aria-pressed = %q, want %q", got, want)
	}
}

// A click beside the menu only closes it, also over a link.
func TestMenuOutside(t *testing.T) {
	p := open(t, "start/why.html", view{Width: narrow})
	at := value[[2]float64](p, `(box => [box.left + 8, box.top + box.height / 2])(
		document.querySelector('.brand').getBoundingClientRect())`)
	p.run(chromedp.Click("#_menu"))
	check(p, "the point is left of the panel", fmt.Sprintf(
		`%v < document.querySelector('#_panel').getBoundingClientRect().left`, at[0]))
	p.run(chromedp.MouseClickXY(at[0], at[1]), chromedp.Sleep(500*time.Millisecond))
	check(p, "the click closes the panel", `!`+panelOpen)
	if got := value[string](p, `location.pathname`); !strings.HasSuffix(got, "/start/why.html") {
		t.Errorf("the click leads to %s", got)
	}
}

func TestMenuResize(t *testing.T) {
	p := open(t, "start/why.html", view{Width: narrow})
	p.run(
		chromedp.Click("#_menu"),
		set(emulation.SetDeviceMetricsOverride, emulation.SetDeviceMetricsOverrideParams{
			Width: wide, Height: 800, DeviceScaleFactor: 1,
		}),
		// The page hears of the new width only with its next frame.
		chromedp.Sleep(500*time.Millisecond),
	)
	check(p, "the panel is no popover any more", `!`+panelOpen)
	check(p, "it is the sidebar", sidebarBeside)
}

// The menu, and the link to the other language in it, need no JavaScript.
func TestHeaderNoScript(t *testing.T) {
	for _, tt := range []struct{ lang, other book.Lang }{{book.English, book.Spanish}, {book.Spanish, book.English}} {
		p := open(t, "start/why.html", view{Lang: tt.lang, Width: narrow, NoScript: true})
		check(p, "no search and no theme button", `!`+visible("[data-search], [data-theme-toggle]"))
		p.run(chromedp.Click("#_menu"))
		check(p, "the panel opens", panelOpen)
		p.run(chromedp.Click("#_panel .languages a"), chromedp.WaitVisible(fmt.Sprintf(`html[lang="%s"] h1`, tt.other)))

		p = open(t, home, view{Lang: tt.lang, NoScript: true})
		p.run(chromedp.Click("#_menu"))
		check(p, "the menu of the home page opens", panelOpen+` && `+visible("#_nav a"))
	}
}

func TestHeaderPrint(t *testing.T) {
	for _, path := range []string{home, "start/why.html"} {
		p := open(t, path, view{Print: true})
		got := value[[]string](p, `['header', '#_panel'].map(s => getComputedStyle(document.querySelector(s)).display)`)
		if want := []string{"none", "none"}; !slices.Equal(got, want) {
			t.Errorf("%s: header and panel have display %q on paper", path, got)
		}
	}
}
