package browsertest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/chromedp"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

const home = "index.html"

func TestFindChrome(t *testing.T) {
	for _, tt := range []struct {
		name, env, want string
		onPath          []string
		required        bool
	}{
		{name: "the variable wins", env: "/my/chrome", onPath: []string{"chrome"}, want: "/my/chrome", required: true},
		{name: "the first on PATH", onPath: []string{"chrome", "chromium"}, want: "/bin/chromium"},
		{name: "none"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path, required := findChrome(
				func(key string) string { return map[string]string{chromeVar: tt.env}[key] },
				func(name string) (string, error) {
					if slices.Contains(tt.onPath, name) {
						return "/bin/" + name, nil
					}
					return "", errors.New("not found")
				})
			if path != tt.want || required != tt.required {
				t.Errorf("findChrome = %q, %v, want %q, %v", path, required, tt.want, tt.required)
			}
		})
	}
}

func TestAxePinned(t *testing.T) {
	const want = "29348999450cdf2849a8e70b7912fc2da85a849da39c0d0d5394f51d4a9ed95c"
	sum := sha256.Sum256([]byte(axeSource))
	if got := hex.EncodeToString(sum[:]); got != want {
		t.Errorf("the SHA-256 of axe.min.js is %s, want %s", got, want)
	}
	if !strings.Contains(axeSource, "axe v4.14.1") {
		t.Error("axe.min.js is not version 4.14.1")
	}
	for _, name := range []string{"LICENSE", "LICENSE-3RD-PARTY.txt"} {
		if _, err := os.Stat("testdata/axe/" + name); err != nil {
			t.Error(err)
		}
	}
}

func TestSandbox(t *testing.T) {
	ctx, cancel := context.WithTimeout(chrome(t), limit)
	defer cancel()
	line, err := cdp.Call(ctx, chromedp.FromContext(ctx).Browser, browser.GetBrowserCommandLine, cdp.Empty{})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(line.Arguments, "--enable-automation") {
		t.Fatalf("this is not the command line of Chrome: %q", line.Arguments)
	}
	for _, argument := range line.Arguments {
		name, _, _ := strings.Cut(strings.TrimLeft(argument, "-"), "=")
		switch name {
		case "no-sandbox", "disable-setuid-sandbox", "disable-namespace-sandbox", "disable-seccomp-filter-sandbox":
			t.Errorf("Chrome runs with %s", argument)
		}
	}
}

// matches says whether the media query holds on the page.
func matches(p *page, query string) bool {
	p.t.Helper()
	return value[bool](p, fmt.Sprintf(`matchMedia(%q).matches`, query))
}

func TestSmoke(t *testing.T) {
	for _, lang := range []book.Lang{book.English, book.Spanish} {
		for _, dark := range []bool{false, true} {
			for _, width := range []int64{narrow, wide} {
				t.Run(fmt.Sprintf("%s/dark=%v/%d", lang, dark, width), func(t *testing.T) {
					p := open(t, home, view{Lang: lang, Dark: dark, Width: width})
					if got := value[string](p, `document.documentElement.lang`); got != string(lang) {
						t.Errorf("lang = %q", got)
					}
					if got := matches(p, "(prefers-color-scheme: dark)"); got != dark {
						t.Errorf("dark = %v", got)
					}
					if got := value[int64](p, `innerWidth`); got != width {
						t.Errorf("innerWidth = %d", got)
					}
					p.noSidewaysScroll()
					p.checkAxe()
				})
			}
		}
	}
}

func TestThemeButton(t *testing.T) {
	p := open(t, home, view{})
	p.run(chromedp.Click("header [data-theme-toggle]"))
	got := value[[2]string](p,
		`[document.documentElement.dataset.theme ?? '', document.querySelector('header [data-theme-toggle]').getAttribute('aria-pressed')]`)
	if got != [2]string{"dark", "true"} {
		t.Errorf("data-theme and aria-pressed = %q", got)
	}
}

func TestNoScript(t *testing.T) {
	p := open(t, home, view{NoScript: true})
	if value[bool](p, `document.documentElement.classList.contains('js')`) {
		t.Error("JavaScript ran")
	}
	if !value[bool](p, `document.querySelector('h1').checkVisibility()`) {
		t.Error("the heading is not visible")
	}
}

func TestPrint(t *testing.T) {
	p := open(t, home, view{Print: true})
	if got := value[string](p, `getComputedStyle(document.querySelector('header')).display`); got != "none" {
		t.Errorf("the header has display %q on paper", got)
	}
}

func TestReducedMotion(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		p := open(t, home, view{ReducedMotion: reduced})
		if got := matches(p, "(prefers-reduced-motion: reduce)"); got != reduced {
			t.Errorf("reduced motion = %v, want %v", got, reduced)
		}
	}
}

// TestAxeFindsProblems proves that the accessibility check can fail.
func TestAxeFindsProblems(t *testing.T) {
	p := open(t, home, view{})
	// Styles set one by one from a script: the content security policy refuses them in markup.
	value[bool](p, `(() => {
		const text = document.createElement('p');
		text.textContent = 'Low contrast';
		Object.assign(text.style, {color: '#777', background: '#888'});
		const box = document.createElement('div');
		for (const name of ['a', 'b']) {
			const button = document.createElement('button');
			button.textContent = name;
			Object.assign(button.style, {width: '10px', height: '10px', minWidth: '0', minHeight: '0',
				padding: '0', border: '0', margin: '0', fontSize: '8px'});
			box.append(button);
		}
		document.querySelector('h1').after(text, box);
		return true;
	})()`)
	var ids []string
	for _, v := range p.axe() {
		ids = append(ids, v.ID)
	}
	for _, want := range []string{"color-contrast", "target-size"} {
		if !slices.Contains(ids, want) {
			t.Errorf("axe did not report %s, only %q", want, ids)
		}
	}
}
