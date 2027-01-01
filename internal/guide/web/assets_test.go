package web

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

// A new part is picked up by itself, and an empty stub adds nothing.
func TestJoined(t *testing.T) {
	got, err := joined(fstest.MapFS{
		"parts/b":     {Data: []byte("b\n")},
		"parts/a":     {Data: []byte("a\n")},
		"parts/empty": {},
	}, "parts")
	if err != nil || string(got) != "a\n\nb\n" {
		t.Errorf("joined = %q, %v", got, err)
	}
}

// Every part is in the site, so the tests of guide.css and guide.js cover all of them.
func TestParts(t *testing.T) {
	site := build(t, testBook(t))
	partName := regexp.MustCompile(`^\d\d-[a-z-]+\.(css|js)$`)
	for _, kind := range []string{"css", "js"} {
		built := read(t, site, "guide."+kind)
		entries, err := fs.ReadDir(assets, "assets/"+kind)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			name := "assets/" + kind + "/" + e.Name()
			if !partName.MatchString(e.Name()) || path.Ext(e.Name()) != "."+kind {
				t.Errorf("%s is no name of a part, such as 10-area.%s", name, kind)
			}
			text := read(t, assets, name)
			if text == "" {
				continue // a stub
			}
			if !strings.Contains(built, text) {
				t.Errorf("guide.%s has not %s", kind, name)
			}
			if !strings.HasSuffix(text, "\n") || strings.HasSuffix(text, "\n\n") {
				t.Errorf("%s does not end with exactly one newline", name)
			}
		}
	}
	err := fs.WalkDir(assets, "assets/static", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		to := strings.TrimPrefix(name, "assets/static/")
		if got, err := fs.ReadFile(site, to); err != nil || string(got) != read(t, assets, name) {
			t.Errorf("%s is not in the site as it is: %v", name, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The motion follows the scroll and never takes it over: no handler of the wheel or touch, no scrollTo or scrollBy, no snap.
func TestMotionDoesNotHijack(t *testing.T) {
	site := build(t, testBook(t))
	js, css := read(t, site, "guide.js"), read(t, site, "guide.css")
	for _, word := range []string{"wheel", "touchmove", "touchstart", "scrollTo(", "scrollBy(", "scroll-snap"} {
		if strings.Contains(js, word) {
			t.Errorf("guide.js has %q", word)
		}
	}
	if strings.Contains(css, "scroll-snap-type") {
		t.Error("guide.css has scroll-snap-type")
	}
}

// The site loads nothing from elsewhere and runs only its own scripts, so it tells nobody who reads.
func TestOwnFilesOnly(t *testing.T) {
	const policy = `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'self'; style-src 'self'; ` +
		`img-src 'self'; font-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; require-trusted-types-for 'script'">`
	tag := regexp.MustCompile(`<[a-zA-Z][^>]*>`)
	value := regexp.MustCompile(`"[^"]*"`)
	inline := regexp.MustCompile(`\s(style|on[a-z]+)\s*=`)
	script := regexp.MustCompile(`<script src="[^"]+"( defer)?></script>`)
	away := regexp.MustCompile(`(href|src)\s*=\s*["']\s*(https?:|//)|url\(\s*["']?\s*(https?:|//)`)
	for name, b := range books(t) {
		site := build(t, b...)
		for p, text := range pagesOf(t, site) {
			for _, found := range tag.FindAllString(text, -1) {
				if inline.MatchString(value.ReplaceAllString(found, `""`)) || strings.HasPrefix(found, "<style") {
					t.Errorf("%s: %s: inline style or script in %s", name, p, found)
				}
				for _, m := range address.FindAllStringSubmatch(found, -1) {
					// A link of the text may go elsewhere: the reader follows it, the page does not load it.
					loaded := strings.HasPrefix(found, "<link") || strings.HasPrefix(m[0][1:], "src")
					if loaded && (strings.Contains(m[1], "//") || strings.Contains(m[1], ":")) {
						t.Errorf("%s: %s: %s is not relative", name, p, found)
					}
				}
			}
			if strings.Count(text, "Content-Security-Policy") != 1 || !strings.Contains(text, policy) {
				t.Errorf("%s: %s: not exactly the expected policy", name, p)
			}
			if strings.Count(text, "<script") != 2 || len(script.FindAllString(text, -1)) != 2 {
				t.Errorf("%s: %s: not two empty scripts with a src", name, p)
			}
		}
		err := fs.WalkDir(site, ".", func(p string, _ fs.DirEntry, err error) error {
			if err == nil && path.Ext(p) == ".svg" && away.MatchString(read(t, site, p)) {
				t.Errorf("%s: %s loads from elsewhere", name, p)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		for file, refused := range map[string][]string{
			"guide.js": {"http:", "https:", "innerHTML", "outerHTML", "insertAdjacentHTML", "eval(", "document.write"},
			"theme.js": {"http:", "https:", "innerHTML", "outerHTML", "insertAdjacentHTML", "eval(", "document.write"},
		} {
			text := read(t, site, file)
			for _, r := range refused {
				if strings.Contains(text, r) {
					t.Errorf("%s: %s has %q", name, file, r)
				}
			}
		}
		for _, problem := range urlProblems(read(t, site, "guide.css")) {
			t.Errorf("%s: guide.css: %s", name, problem)
		}
	}
}

// The site has its own two fonts, small, with their licenses, and a system font shows if one fails.
func TestFonts(t *testing.T) {
	site := build(t, testBook(t))
	css, readme := read(t, site, "guide.css"), read(t, site, "fonts/README.md")
	var found []string
	size := 0
	err := fs.WalkDir(site, ".", func(p string, _ fs.DirEntry, err error) error {
		if err != nil || path.Ext(p) != ".woff2" {
			return err
		}
		found = append(found, p)
		data := read(t, site, p)
		size += len(data)
		if !strings.HasPrefix(data, "wOF2") {
			t.Errorf("%s is no WOFF2 file", p)
		}
		if !strings.Contains(css, `url("`+p+`")`) {
			t.Errorf("guide.css does not use %s", p)
		}
		if sum := fmt.Sprintf("%x", sha256.Sum256([]byte(data))); !strings.Contains(readme, sum) {
			t.Errorf("fonts/README.md has not the SHA-256 of %s, which is %s", p, sum)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"fonts/inter-latin.woff2", "fonts/jetbrains-mono-latin.woff2"}; !slices.Equal(found, want) {
		t.Errorf("the fonts of the site are %q, want %q", found, want)
	}
	if size > 150_000 {
		t.Errorf("the fonts have %d bytes, want at most 150,000", size)
	}
	for name, holder := range map[string]string{
		"fonts/inter-OFL.txt":          "The Inter Project Authors",
		"fonts/jetbrains-mono-OFL.txt": "The JetBrains Mono Project Authors",
	} {
		text := read(t, site, name)
		for _, want := range []string{"SIL OPEN FONT LICENSE Version 1.1", holder} {
			if !strings.Contains(text, want) {
				t.Errorf("%s has not %q", name, want)
			}
		}
	}
	nodes := cssParse(css)
	swaps, families := map[int]bool{}, map[string]string{}
	for _, n := range nodes {
		if n.name == "font-display" && n.value == "swap" {
			swaps[n.block] = true
		}
		if strings.HasPrefix(n.name, "--family-") {
			families[n.name] = n.value
		}
	}
	for _, n := range nodes {
		if n.name == "" && n.value == "@font-face" && !swaps[n.block] {
			t.Error("an @font-face has not font-display: swap")
		}
	}
	for name, end := range map[string]string{"--family-text": ", system-ui, sans-serif", "--family-code": ", monospace"} {
		if !strings.HasSuffix(families[name], end) {
			t.Errorf("%s is %q, want it to end with %q", name, families[name], end)
		}
	}
}

// The site stays small enough to load fast. A reader loads one language, so each edition counts with the
// files that all share. Until all pages are written, stand-ins take the place of the drafts: about the
// text, the questions and the diagram their ticket asks for.
func TestSize(t *testing.T) {
	// standIns are the generated parts of the pages, made of the paragraph in the language.
	standIns := func(pages []book.Page, title, summary, heading, paragraph, item string) []book.Generated {
		// text is about kb KB of Markdown: mostly prose, with a heading, a list and a command now and then.
		text := func(kb int) string {
			section := "## " + heading + "\n\n" + strings.Repeat(paragraph+"\n", 6) +
				"\n- " + item + "\n- " + item + "\n\n```sh\nagi install planning --dry-run\n```\n\n"
			return strings.Repeat(section, kb*1024/len(section))
		}
		var generated []book.Generated
		add := func(s book.Section, name string, kb int) {
			generated = append(generated, book.Generated{Section: s, Name: name, Title: title, Summary: summary, Markdown: text(kb)})
		}
		for _, p := range pages {
			kb := 0
			if p.Section == book.Items {
				kb = 2 // the facts, which internal/cli makes
			}
			if p.Draft {
				kb += 6
			}
			add(p.Section, p.Name, kb)
		}
		for i := range 25 {
			add(book.Commands, fmt.Sprintf("command-%d", i), 3)
		}
		return generated
	}
	guide := books(t)["guide"]
	english, err := book.New(book.Pages(), standIns(guide[0].Pages,
		"A page", "What the page is about, in one line", "A heading",
		"You ask the agent for the export, and it says what it will change before it does anything.",
		"Read the plan.")...)
	if err != nil {
		t.Fatal(err)
	}
	spanish, err := book.Translate(english, book.Spanish, book.Translations(), standIns(guide[1].Pages,
		"Una página", "De qué trata la página, en una línea", "Un título",
		"Le pides al agente la exportación, y él dice qué cambiará antes de hacer algo más aquí.",
		"Revisa la planeación.")...)
	if err != nil {
		t.Fatal(err)
	}
	if len(english.Pages) != len(spanish.Pages) {
		t.Errorf("%d pages in English and %d in Spanish", len(english.Pages), len(spanish.Pages))
	}
	shared := map[string]bool{}
	sharedFiles(func(name string, _ []byte, err error) {
		if err != nil {
			t.Fatal(err)
		}
		shared[name] = true
	})
	common, own := 0, map[book.Lang]int{}
	err = fs.WalkDir(build(t, english, spanish), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path.Ext(p) == ".epub" {
			return err
		}
		info, err := d.Info()
		switch {
		case err != nil:
		case shared[p]:
			common += int(info.Size())
		case strings.HasPrefix(p, Folder(book.Spanish)):
			own[book.Spanish] += int(info.Size())
		default:
			own[book.English] += int(info.Size())
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d bytes of shared files", common)
	for _, b := range []*book.Book{english, spanish} {
		size := own[b.Lang] + common
		t.Logf("%s: %d pages, %d bytes with the shared files, without the EPUB", b.Lang, len(b.Pages), size)
		if size >= 2_000_000 {
			t.Errorf("%s: the edition has %d bytes, want less than 2,000,000", b.Lang, size)
		}
	}
}
