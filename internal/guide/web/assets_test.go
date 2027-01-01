package web

import (
	"fmt"
	"io/fs"
	"path"
	"regexp"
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

// The site loads nothing from elsewhere and runs only its own scripts, so it tells nobody who reads.
func TestOwnFilesOnly(t *testing.T) {
	const policy = `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src 'self'; style-src 'self'; ` +
		`img-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; require-trusted-types-for 'script'">`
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
			"guide.css": {"url(", "@import"},
			"guide.js":  {"http:", "https:", "innerHTML", "outerHTML", "insertAdjacentHTML", "eval(", "document.write"},
			"theme.js":  {"http:", "https:", "innerHTML", "outerHTML", "insertAdjacentHTML", "eval(", "document.write"},
		} {
			text := read(t, site, file)
			for _, r := range refused {
				if strings.Contains(text, r) {
					t.Errorf("%s: %s has %q", name, file, r)
				}
			}
		}
	}
}

// The site stays small enough to load fast. Until all pages are written, stand-ins take the place
// of the drafts: about the text, the questions and the diagram their ticket asks for.
func TestSize(t *testing.T) {
	// text is about kb KB of Markdown: mostly prose, with a heading, a list and a command now and then.
	text := func(kb int) string {
		section := "## A heading\n\n" +
			strings.Repeat("You ask the agent for the export, and it says what it will change before it does anything.\n", 6) +
			"\n- Read the plan.\n- Say what is missing.\n\n```sh\nagi install planning --dry-run\n```\n\n"
		return strings.Repeat(section, kb*1024/len(section))
	}
	var generated []book.Generated
	add := func(s book.Section, name string, kb int) {
		generated = append(generated, book.Generated{Section: s, Name: name, Title: "A page", Summary: "What the page is about, in one line", Markdown: text(kb)})
	}
	for _, p := range books(t)["guide"][0].Pages {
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
	full, err := book.New(book.Pages(), generated...)
	if err != nil {
		t.Fatal(err)
	}
	size := -len(epub)
	err = fs.WalkDir(build(t, full), ".", func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err == nil {
			size += int(info.Size())
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d pages, %d bytes without the EPUB", len(full.Pages), size)
	if size >= 1_000_000 {
		t.Errorf("the site has %d bytes, want less than 1,000,000", size)
	}
}
