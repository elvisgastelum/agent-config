package browsertest

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

// answer is what the dialog of the search shows. The hrefs start at the folder of the edition.
type answer struct {
	Said  string   `json:"said"`
	Hrefs []string `json:"hrefs"`
}

// openSearch shows the page with the dialog of the search open.
func openSearch(t *testing.T, path string, lang book.Lang) *page {
	t.Helper()
	p := open(t, path, view{Lang: lang})
	p.run(chromedp.Click("header [data-search]"), chromedp.WaitVisible("dialog"))
	return p
}

// search types the query into the field and gives what the dialog shows when the search is done.
func search(p *page, query string) answer {
	p.t.Helper()
	typed, err := json.Marshal(query)
	if err != nil {
		p.t.Fatal(err)
	}
	got, err := chromedp.Run(p.ctx, chromedp.Evaluate[answer](fmt.Sprintf(`new Promise(done => {
		const dialog = document.querySelector('dialog'), input = dialog.querySelector('input');
		const count = dialog.querySelector('.count');
		const observer = new MutationObserver(() => read());
		const read = () => {
			if (!count.textContent || count.textContent === texts.loading) return;
			observer.disconnect();
			done({ said: count.textContent, hrefs: [...dialog.querySelectorAll('.pages a')].map(a => a.href.slice(site.href.length)) });
		};
		observer.observe(count, { childList: true, characterData: true, subtree: true });
		input.value = %s;
		input.dispatchEvent(new Event('input'));
		read();
	})`, typed), chromedp.EvalAwaitPromise))
	if err != nil {
		p.t.Fatalf("%q: %v", query, err)
	}
	return got
}

// ranked gives the hrefs of the results in the order of the ranking, which the dialog then groups by section:
// TestSearchGroups compares the two.
func ranked(p *page, query string) []string {
	p.t.Helper()
	typed, err := json.Marshal(query)
	if err != nil {
		p.t.Fatal(err)
	}
	got, err := chromedp.Run(p.ctx, chromedp.Evaluate[[]string](fmt.Sprintf(`fetch(new URL('search.json', site))
		.then(answer => answer.json()).then(pages => ranker(pages)(%s).results.slice(0, 20)
			.map(({ page, heading }) => page.path + (heading ? '#' + heading.id : '')))`, typed), chromedp.EvalAwaitPromise))
	if err != nil {
		p.t.Fatalf("%q: %v", query, err)
	}
	return got
}

// sections gives, for each href, the text of the page it leads to: of the whole text, or of the heading of
// its hash up to the next heading with an id. It gives "" when the page has no such id.
func sections(p *page, hrefs []string) []string {
	p.t.Helper()
	list, err := json.Marshal(hrefs)
	if err != nil {
		p.t.Fatal(err)
	}
	got, err := chromedp.Run(p.ctx, chromedp.Evaluate[[]string](fmt.Sprintf(`Promise.all(%s.map(async href => {
		const url = new URL(href, site);
		// Not DOMParser: the content security policy refuses HTML from a script.
		const doc = await new Promise((done, failed) => {
			const request = Object.assign(new XMLHttpRequest(), { responseType: 'document', onerror: failed });
			request.onload = () => done(request.response);
			request.open('GET', url);
			request.send();
		});
		if (!url.hash) return doc.querySelector('main').textContent;
		let node = doc.getElementById(decodeURIComponent(url.hash.slice(1)));
		if (!node) return '';
		let text = node.textContent;
		while ((node = node.nextElementSibling) && !node.matches(':is(h1, h2, h3, h4, h5, h6)[id]')) text += ' ' + node.textContent;
		return text;
	}))`, list), chromedp.EvalAwaitPromise))
	if err != nil {
		p.t.Fatalf("%q: %v", hrefs, err)
	}
	return got
}

func TestSearchQueries(t *testing.T) {
	const (
		planning = "items/planning.html"
		commit   = "items/commit.html"
		trouble  = "concepts/troubleshooting.html"
	)
	usual := []string{
		"workflows/idea-to-tickets.html#usual-mistakes", "workflows/delegation.html#usual-mistakes",
		"workflows/parallel-waves.html#usual-mistakes", "workflows/saving-context.html#usual-mistakes",
	}
	queries := []struct {
		lang     book.Lang
		query    string
		first    []string // the first results, in order
		contains []string // results that are shown too
		excluded []string // results that are not shown
		none     bool
	}{
		{lang: book.English, query: "planning", first: []string{planning}},
		{lang: book.English, query: "planning,", first: []string{planning}},
		{lang: book.Spanish, query: "¿planeación?", first: []string{planning}},
		{lang: book.English, query: "quick start", first: []string{"start/quick-start.html"}},
		{lang: book.English, query: "install", first: []string{"commands/install.html", "start/quick-start.html#install-agi", "start/quick-start.html#install-the-item"}},
		{lang: book.English, query: "usual mistakes", first: usual},
		{lang: book.English, query: "troubleshoting", first: []string{trouble}},
		{lang: book.English, query: "plannign", first: []string{planning}},
		{lang: book.English, query: "comit", first: []string{commit}},
		{lang: book.English, query: "gaurd", first: []string{"start/glossary.html#guard", "concepts/guards.html"}},
		{lang: book.English, query: "pretooluse", first: []string{"start/quick-start.html#look-first"}},
		{lang: book.English, query: "scriptblock", first: []string{"start/quick-start.html#install-agi"}},
		// One page with several of its headings.
		{lang: book.English, query: "guard", first: []string{"start/glossary.html#guard", "concepts/guards.html", "concepts/guards.html#which-guards-there-are", "concepts/guards.html#what-you-do"}},
		{lang: book.English, query: "--dry-run", first: []string{"start/quick-start.html#look-first"}},
		// A word of 3 letters has no typos. "agu" would not do here: it is inside "vague".
		{lang: book.English, query: "prx", none: true},
		// Two edits.
		{lang: book.English, query: "planninqq", none: true},
		{lang: book.English, query: "???", none: true},

		{lang: book.Spanish, query: "planeación", first: []string{planning}},
		{lang: book.Spanish, query: "planeacion", first: []string{planning}},
		{lang: book.Spanish, query: "solución", first: []string{trouble}},
		{lang: book.Spanish, query: "solucion", first: []string{trouble}},
		// Typed with the accent as a letter of its own.
		{lang: book.Spanish, query: "sesio\u0301n", contains: []string{"start/glossary.html#session"}},
		{lang: book.Spanish, query: "protecciones", first: []string{"concepts/guards.html", "concepts/guards.html#which-guards-there-are"}},
		{lang: book.Spanish, query: "actualizacoines", first: []string{"concepts/updates.html"}},
		{lang: book.Spanish, query: "configuralo", first: []string{"concepts/plan-repo.html#set-it-up"}, excluded: []string{trouble}},
		{lang: book.Spanish, query: "qwz", none: true},
		{lang: book.Spanish, query: "pln", none: true},
	}
	for _, lang := range []book.Lang{book.English, book.Spanish} {
		t.Run(string(lang), func(t *testing.T) {
			p := openSearch(t, home, lang)
			for _, q := range queries {
				if q.lang != lang {
					continue
				}
				got := ranked(p, q.query)
				if q.none && len(got) > 0 {
					t.Errorf("%q: %q, want none", q.query, got)
				}
				if !q.none && (len(got) < len(q.first) || !slices.Equal(got[:len(q.first)], q.first) || len(got) == 0) {
					t.Errorf("%q: %q, want first %q", q.query, got, q.first)
				}
				for _, href := range q.contains {
					if !slices.Contains(got, href) {
						t.Errorf("%q: %q, want %s too", q.query, got, href)
					}
				}
				for _, href := range q.excluded {
					if slices.Contains(got, href) {
						t.Errorf("%q: %q, want no %s", q.query, got, href)
					}
				}
			}
			if lang == book.Spanish {
				for _, pair := range [][2]string{{"planeación", "planeacion"}, {"solución", "solucion"}, {"sesio\u0301n", "sesion"}} {
					if a, b := search(p, pair[0]).Hrefs, search(p, pair[1]).Hrefs; !slices.Equal(a, b) {
						t.Errorf("%q and %q differ: %q, %q", pair[0], pair[1], a, b)
					}
				}
			}
		})
	}
}

// "from" is one swap from "form", and on far more pages. With results for the word as typed, none of them is there.
func TestSearchExactBeforeTypos(t *testing.T) {
	p := openSearch(t, home, book.English)
	got := search(p, "form").Hrefs
	if len(got) == 0 || len(search(p, "from").Hrefs) <= len(got) {
		t.Fatalf("form = %q, and from has no more", got)
	}
	if asked := search(p, "(form)?").Hrefs; !slices.Equal(asked, got) {
		t.Errorf("(form)? = %q, want the results of form, %q", asked, got)
	}
	// The typo in one word leaves the other one exact.
	both := search(p, "form comand").Hrefs
	if len(both) == 0 {
		t.Error("form comand: no results")
	}
	got = append(got, both...)
	for i, text := range sections(p, got) {
		if !strings.Contains(strings.ToLower(text), "form") {
			t.Errorf("%s: no \"form\" there", got[i])
		}
	}
}

// The punctuation that is part of a name stays: without it, each of these would be another word.
func TestSearchKeptPunctuation(t *testing.T) {
	p := openSearch(t, home, book.English)
	for _, pair := range [][2]string{{".plans", "plans"}, {"--help", "help"}} {
		if kept, bare := search(p, pair[0]).Hrefs, search(p, pair[1]).Hrefs; len(kept) == 0 || slices.Equal(kept, bare) {
			t.Errorf("%q = %q, want results other than those of %q, %q", pair[0], kept, pair[1], bare)
		}
	}
	if len(search(p, "c").Hrefs) == 0 {
		t.Fatal("c: no results")
	}
	for _, query := range []string{"C++", "C#", "(c++)?"} {
		if got := search(p, query).Hrefs; len(got) > 0 {
			t.Errorf("%q: %q, want none", query, got)
		}
	}
}

func TestSearchAnchors(t *testing.T) {
	for lang, queries := range map[book.Lang][]string{
		book.English: {"usual mistakes", "guard", "install"},
		book.Spanish: {"sesion", "protecciones", "configuralo"},
	} {
		p := openSearch(t, home, lang)
		for _, query := range queries {
			hashed := slices.DeleteFunc(search(p, query).Hrefs, func(href string) bool { return !strings.Contains(href, "#") })
			if len(hashed) == 0 {
				t.Errorf("%s: %q: no result has a hash", lang, query)
			}
			for i, text := range sections(p, hashed) {
				if text == "" {
					t.Errorf("%s: %q: %s leads to no heading", lang, query, hashed[i])
				}
			}
		}
	}
}

func TestSearchClick(t *testing.T) {
	const target = "workflows/idea-to-tickets.html"
	for _, from := range []string{"start/why.html", target} {
		p := openSearch(t, from, book.English)
		search(p, "usual mistakes")
		// CSS: a search for the text "#usual-mistakes" would find the links to the heading too.
		p.run(chromedp.Click("dialog .pages a"), chromedp.WaitVisible(chromedp.CSS("h2#usual-mistakes")))
		eventually(p, from+": the page and hash of the result", fmt.Sprintf(
			`location.pathname.endsWith(%q) && location.hash === '#usual-mistakes'`, "/"+target))
		eventually(p, from+": the heading is in the window", nearTop)
		check(p, from+": the dialog is closed", `!document.querySelector('dialog[open]')`)
	}
}

func TestSearchCount(t *testing.T) {
	for _, c := range []struct {
		lang        book.Lang
		query, said string
		shown       int
	}{
		{book.English, "prx", "No results found", 0},
		{book.English, "pretooluse", "1 result found", 1},
		{book.English, "usual mistakes", "7 results found", 7},
		{book.English, "planning", " results found, the first 20 shown", 20},
		{book.Spanish, "pln", "No se encontraron resultados", 0},
		{book.Spanish, "pretooluse", "1 resultado encontrado", 1},
		{book.Spanish, "planeacion", " resultados encontrados; se muestran los primeros 20", 20},
	} {
		got := search(openSearch(t, home, c.lang), c.query)
		// A text that starts with a space is the end of one with a number.
		ok := got.Said == c.said || strings.HasPrefix(c.said, " ") && strings.HasSuffix(got.Said, c.said)
		if !ok || len(got.Hrefs) != c.shown {
			t.Errorf("%s: %q: %q and %d results, want %q and %d", c.lang, c.query, got.Said, len(got.Hrefs), c.said, c.shown)
		}
	}
}

// TestHomeNoScript and TestHeaderNoScript look at one button each; this is every button of the search.
func TestSearchNoScript(t *testing.T) {
	for _, lang := range []book.Lang{book.English, book.Spanish} {
		for _, path := range []string{home, "start/why.html"} {
			p := open(t, path, view{Lang: lang, NoScript: true})
			check(p, path+": no search button", `!`+visible("[data-search]"))
		}
	}
}
