package browsertest

import (
	"fmt"
	"slices"
	"testing"

	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/kb"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

const (
	installTabs = `[...document.querySelectorAll('.install [role="tab"]')]`
	installWays = `[...document.querySelectorAll('.install-way')]`
	// installParts are what a reader sees of all the ways at once.
	installParts = `.install-way h3, .install-way pre`
)

var installLabels = []string{"macOS/Linux", "Windows (PowerShell)", "Homebrew", "Scoop"}

// tabSelected checks that only tab n is selected and in the Tab order, and that only its panel is visible.
func tabSelected(p *page, n int) {
	p.t.Helper()
	check(p, fmt.Sprintf("only tab %d is selected, with its panel", n), fmt.Sprintf(`%s.length === 4 &&
		%[1]s.every((tab, i) => tab.getAttribute('aria-selected') === String(i === %[3]d) && tab.tabIndex === (i === %[3]d ? 0 : -1)) &&
		%[2]s.every((way, i) => way.checkVisibility() === (i === %[3]d))`, installTabs, installWays, n))
}

// allWays checks that all four ways are visible with their names.
func allWays(p *page) {
	p.t.Helper()
	check(p, "every name and command is visible", allVisible(installParts)+fmt.Sprintf(
		` && document.querySelectorAll(%q).length === 8`, installParts))
}

func TestInstallTabs(t *testing.T) {
	for _, lang := range []book.Lang{book.English, book.Spanish} {
		for _, dark := range []bool{false, true} {
			for _, width := range []int64{narrow, wide} {
				t.Run(fmt.Sprintf("%s/dark=%v/%d", lang, dark, width), func(t *testing.T) {
					p := open(t, home, view{Lang: lang, Dark: dark, Width: width})
					if got := value[[]string](p, installTabs+`.map(tab => tab.textContent)`); !slices.Equal(got, installLabels) {
						t.Fatalf("the tabs are %q, want %q", got, installLabels)
					}
					tabSelected(p, 0)
					for i := range installLabels {
						p.run(chromedp.Click(fmt.Sprintf("#_install-tab-%d", i+1)))
						tabSelected(p, i)
						check(p, "the tab and its panel name each other", fmt.Sprintf(`((tab, way) =>
							tab.getAttribute('aria-controls') === way.id && way.getAttribute('aria-labelledby') === tab.id &&
							way.getAttribute('role') === 'tabpanel')(%s[%d], %s[%[2]d])`, installTabs, i, installWays))
						p.noSidewaysScroll()
						check(p, "the section is inside of the window", `[...document.querySelectorAll('.install, .install *')].every(e => {
							const box = e.getBoundingClientRect();
							return box.left >= 0 && box.right <= document.documentElement.clientWidth;
						})`)
						check(p, "the command does not scroll sideways", fmt.Sprintf(
							`(pre => pre.scrollWidth <= pre.clientWidth)(%s[%d].querySelector('pre'))`, installWays, i))
						p.checkAxe()
					}
				})
			}
		}
	}
}

func TestInstallKeyboard(t *testing.T) {
	p := open(t, home, view{})
	value[bool](p, `(document.querySelector('#_install-tab-1').focus(), true)`)
	for _, step := range []struct {
		key  string
		want int
	}{
		{kb.ArrowRight, 1}, {kb.ArrowLeft, 0}, {kb.ArrowLeft, 3}, {kb.ArrowRight, 0}, {kb.End, 3}, {kb.Home, 0},
	} {
		p.run(chromedp.KeyEvent(step.key))
		tabSelected(p, step.want)
		check(p, "the focus is on the selected tab", fmt.Sprintf(`document.activeElement === %s[%d]`, installTabs, step.want))
	}
	check(p, "Alt+ArrowRight is left to the browser", `document.activeElement.dispatchEvent(
		new KeyboardEvent('keydown', {key: 'ArrowRight', altKey: true, bubbles: true, cancelable: true}))`)
	tabSelected(p, 0)
	p.run(chromedp.KeyEvent("\t"))
	check(p, "Tab goes to the command", `document.activeElement.matches('#_install-way-1 pre')`)
}

func TestInstallNoScript(t *testing.T) {
	for _, lang := range []book.Lang{book.English, book.Spanish} {
		for _, width := range []int64{narrow, wide} {
			p := open(t, home, view{Lang: lang, Width: width, NoScript: true})
			allWays(p)
			check(p, "no tabs", `!document.querySelector('[role="tablist"], [role="tab"]')`)
			p.noSidewaysScroll()
		}
	}
}

func TestInstallPrint(t *testing.T) {
	for _, lang := range []book.Lang{book.English, book.Spanish} {
		p := open(t, home, view{Lang: lang, Print: true})
		value[bool](p, `(document.querySelector('#_install-tab-3').click(), true)`)
		allWays(p)
		check(p, "no tabs on paper", `!`+visible(`.install [role="tablist"]`))
	}
}

func TestInstallCopy(t *testing.T) {
	p := open(t, home, view{})
	value[bool](p, `(navigator.clipboard.writeText = async text => { window.copied = text; }, true)`)
	p.run(chromedp.Click("#_install-tab-4"), chromedp.Click("#_install-way-4 .code button"))
	want := "scoop bucket add elvisgastelum https://github.com/elvisgastelum/scoop-bucket\nscoop install elvisgastelum/agent-config"
	if got := value[string](p, `window.copied ?? ''`); got != want {
		t.Errorf("the button copies %q, want %q", got, want)
	}
}
