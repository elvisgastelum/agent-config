package browsertest

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

const (
	inField     = `document.activeElement.id === '_words'`
	hintShown   = `(h => h.checkVisibility() && h.textContent === %q)(document.querySelector('dialog .hint'))`
	focusedLink = `document.activeElement === document.querySelectorAll('dialog .pages a')[%d]`
)

// grouping is how the dialog groups the results of a query, against what the ranking of the page says.
type grouping struct {
	Groups int      `json:"groups"`
	Wrong  []string `json:"wrong"`
}

func TestSearchGroups(t *testing.T) {
	several := false
	for lang, queries := range map[book.Lang][]string{book.English: {"guard", "install"}, book.Spanish: {"protecciones"}} {
		p := openSearch(t, home, lang)
		for _, query := range queries {
			search(p, query)
			typed, err := json.Marshal(query)
			if err != nil {
				t.Fatal(err)
			}
			got, err := chromedp.Run(p.ctx, chromedp.Evaluate[grouping](fmt.Sprintf(`fetch(new URL('search.json', site))
			.then(answer => answer.json()).then(pages => {
				const results = ranker(pages)(%s).results.slice(0, 20);
				const href = ({ page, heading }) => new URL(page.path + (heading ? '#' + heading.id : ''), site).href;
				const sections = [...new Set(results.map(r => r.page.section))];
				const titles = [...document.querySelectorAll('dialog .pages h2')];
				const wrong = [];
				const same = (what, got, want) => {
					if (JSON.stringify(got) !== JSON.stringify(want)) wrong.push(what + ': ' + JSON.stringify(got) + ', want ' + JSON.stringify(want));
				};
				same('the groups', titles.map(h => h.textContent), sections);
				titles.forEach(title => {
					const list = title.nextElementSibling;
					same('the label of the list', list.getAttribute('aria-labelledby'), title.id);
					const under = results.filter(r => r.page.section === title.textContent);
					const links = [...list.querySelectorAll('a')];
					same('the results of ' + title.textContent, links.map(a => a.href), under.map(href));
					same('the texts of ' + title.textContent, links.map(a => a.textContent),
						under.map(({ page, heading }) => page.title + (heading ? ' › ' + heading.text : '')));
				});
				same('the first link', document.querySelector('dialog .pages a')?.href, results.length ? href(results[0]) : undefined);
				return { groups: titles.length, wrong };
			})`, typed), chromedp.EvalAwaitPromise))
			if err != nil {
				t.Fatalf("%s: %q: %v", lang, query, err)
			}
			for _, wrong := range got.Wrong {
				t.Errorf("%s: %q: %s", lang, query, wrong)
			}
			several = several || got.Groups > 1
		}
	}
	if !several {
		t.Error("no query has more than one group")
	}
}

func TestSearchOpen(t *testing.T) {
	queries := map[book.Lang]string{book.English: "guard", book.Spanish: "protecciones"}
	for _, lang := range []book.Lang{book.English, book.Spanish} {
		for _, from := range []struct {
			name, opener string
			key          chromedp.Modifier // 0 for a click
		}{
			{"header", "header [data-search]", chromedp.ModifierNone},
			{"hero", heroSearch, chromedp.ModifierNone},
			{"Control+K", ".brand", chromedp.ModifierCtrl},
			{"Meta+K", ".brand", chromedp.ModifierMeta},
		} {
			t.Run(string(lang)+"/"+from.name, func(t *testing.T) {
				p := open(t, home, view{Lang: lang})
				if from.key == chromedp.ModifierNone {
					p.run(chromedp.Click(from.opener), chromedp.WaitVisible("dialog"))
				} else {
					value[bool](p, `(document.querySelector('.brand').focus(), true)`)
					p.run(chromedp.KeyEvent("k", chromedp.KeyModifiers(from.key)), chromedp.WaitVisible("dialog"))
				}
				check(p, "the focus is in the field", inField)
				search(p, queries[lang])
				p.run(chromedp.KeyEvent(kb.ArrowDown))
				check(p, "ArrowDown focuses the first link", fmt.Sprintf(focusedLink, 0))
				p.run(chromedp.KeyEvent(kb.ArrowDown))
				check(p, "ArrowDown focuses the second link", fmt.Sprintf(focusedLink, 1))
				p.run(chromedp.KeyEvent(kb.ArrowUp), chromedp.KeyEvent(kb.ArrowUp))
				check(p, "ArrowUp returns to the field", inField)
				p.run(chromedp.KeyEvent(kb.ArrowDown), chromedp.KeyEvent("k", chromedp.KeyModifiers(chromedp.ModifierCtrl)))
				check(p, "Control+K returns from a result to the field", inField)
				p.run(chromedp.KeyEvent(kb.Escape))
				check(p, "Escape closes the search", `!document.querySelector('dialog').open`)
				check(p, "the focus is back on the opener", fmt.Sprintf(`document.activeElement.matches(%q)`, from.opener))
			})
		}
	}
}

func TestSearchEnter(t *testing.T) {
	for i, keys := range [][]string{{"\r"}, {kb.ArrowDown, kb.ArrowDown, "\r"}} {
		p := openSearch(t, home, book.English)
		search(p, "guard")
		want := value[string](p, fmt.Sprintf(`document.querySelectorAll('dialog .pages a')[%d].href`, i))
		for _, key := range keys {
			p.run(chromedp.KeyEvent(key))
		}
		p.run(chromedp.WaitVisible("body:not(.home) h1"))
		eventually(p, "Enter opens "+want, fmt.Sprintf(`location.href === %q`, want))
	}
}

// Typing while the index loads starts one load only, and a failed one is tried again.
func TestSearchLoad(t *testing.T) {
	p := open(t, home, view{})
	value[bool](p, `(() => {
		const real = fetch;
		window.loads = [];
		window.fetch = (...args) => new Promise((done, failed) => loads.push({ done: () => done(real(...args)), failed }));
		document.querySelector('header [data-search]').click();
		const input = document.querySelector('#_words');
		for (input.value of ['gua', 'guard']) input.dispatchEvent(new Event('input'));
		return true;
	})()`)
	check(p, "one load for three searches", `loads.length === 1`)
	value[bool](p, `(loads[0].failed(new Error('offline')), true)`)
	eventually(p, "the failure is told", `document.querySelector('dialog .count').textContent === texts.failed`)
	value[bool](p, `(document.querySelector('#_words').dispatchEvent(new Event('input')), loads[1].done(), true)`)
	eventually(p, "the next search loads again", `document.querySelectorAll('dialog .pages a').length > 0`)
	check(p, "with one more load", `loads.length === 2`)
}

// In a low window the arrow keys show the whole row, with its snippet.
func TestSearchLowWindow(t *testing.T) {
	p := openSearch(t, home, book.English)
	p.run(set(emulation.SetDeviceMetricsOverride, emulation.SetDeviceMetricsOverrideParams{
		Width: narrow, Height: 400, DeviceScaleFactor: 1,
	}))
	search(p, "planning")
	for i := range 20 {
		p.run(chromedp.KeyEvent(kb.ArrowDown))
		check(p, fmt.Sprintf("row %d is in view", i), `((row, found) => row.bottom <= found.bottom + 1 || row.top <= found.top + 1)(
			document.activeElement.closest('li').getBoundingClientRect(), document.querySelector('.found').getBoundingClientRect())`)
	}
}

func TestSearchStates(t *testing.T) {
	for _, c := range []struct {
		lang            book.Lang
		hint, none, tip string
	}{
		{book.English, "Find pages and their headings. Move with the arrow keys and open with Enter.",
			"No results found", "Check the spelling, or try fewer or other words."},
		{book.Spanish, "Encuentra páginas y sus apartados. Muévete con las flechas y abre con Enter.",
			"No se encontraron resultados", "Revisa la ortografía o prueba con menos palabras o con otras."},
	} {
		p := openSearch(t, home, c.lang)
		eventually(p, "the hint of the empty field", fmt.Sprintf(hintShown, c.hint))
		if got := search(p, "qwz").Said; got != c.none {
			t.Errorf("%s: %q, want %q", c.lang, got, c.none)
		}
		check(p, "the tip without results", fmt.Sprintf(hintShown, c.tip))
		search(p, "plan")
		check(p, "no hint with results", `document.querySelector('dialog .hint').hidden`)
	}
}

// searchFits checks the open dialog in one of its states.
func searchFits(p *page) {
	p.t.Helper()
	p.noSidewaysScroll()
	check(p, "the dialog is inside the window", `(b => b.left >= 0 && b.top >= 0 &&
		b.right <= innerWidth && b.bottom <= innerHeight)(document.querySelector('dialog').getBoundingClientRect())`)
	check(p, "the results do not scroll sideways", `(f => f.scrollWidth <= f.clientWidth)(document.querySelector('dialog .found'))`)
	p.checkAxe()
}

func TestSearchLook(t *testing.T) {
	for _, lang := range []book.Lang{book.English, book.Spanish} {
		for _, dark := range []bool{false, true} {
			for _, width := range []int64{narrow, wide} {
				t.Run(fmt.Sprintf("%s/dark=%v/%d", lang, dark, width), func(t *testing.T) {
					p := open(t, "start/why.html", view{Lang: lang, Dark: dark, Width: width})
					p.run(chromedp.Click("#_search"), chromedp.WaitVisible("dialog .hint"))
					searchFits(p)
					search(p, "qwz")
					searchFits(p)
					search(p, "plan")
					searchFits(p)
				})
			}
		}
	}
}

func TestSearchMotion(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		p := open(t, home, view{ReducedMotion: reduced})
		p.run(chromedp.Click("header [data-search]"), chromedp.WaitVisible("dialog"))
		want := "search-in"
		if reduced {
			want = "none"
		}
		if got := value[string](p, `getComputedStyle(document.querySelector('dialog')).animationName`); got != want {
			t.Errorf("reduced motion %v: the animation is %q, want %q", reduced, got, want)
		}
	}
}
