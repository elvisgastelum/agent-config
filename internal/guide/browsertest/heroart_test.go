package browsertest

import (
	"fmt"
	"testing"

	"github.com/chromedp/chromedp"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

const heroArt = `.hero-art-svg`

// heroArtColors are the panel fill, the card fill and stroke, and the color of each kind of stop.
const heroArtColors = `(() => {
	const of = s => getComputedStyle(document.querySelector('.hero-art-svg ' + s));
	return [of('.hero-art-panel').fill, of('.hero-art-card').fill, of('.hero-art-card').stroke,
		of('.hero-art-start').stopColor, of('.hero-art-end').stopColor];
})()`

func TestHeroArt(t *testing.T) {
	for _, lang := range []book.Lang{book.English, book.Spanish} {
		for _, dark := range []bool{false, true} {
			for _, width := range []int64{narrow, wide} {
				t.Run(fmt.Sprintf("%s/dark=%v/%d", lang, dark, width), func(t *testing.T) {
					p := open(t, home, view{Lang: lang, Dark: dark, Width: width})
					p.noSidewaysScroll()
					p.checkAxe()
					check(p, "the art is visible", allVisible(heroArt))
					check(p, "the art is within the window", `(b => b.left >= 0 && b.right <= document.documentElement.clientWidth)(
						document.querySelector('.hero-art-svg').getBoundingClientRect())`)
					check(p, "no label leaves the art or overlaps a card or a label", `(() => {
						const svg = document.querySelector('.hero-art-svg');
						const art = svg.getBoundingClientRect();
						const labels = [...svg.querySelectorAll('.hero-art-label')];
						const others = [...svg.querySelectorAll('.hero-art-ticket, .hero-art-done-card'), ...labels];
						return labels.length === 3 && labels.every(label => {
							const a = label.getBoundingClientRect();
							return a.left >= art.left && a.right <= art.right && a.top >= art.top && a.bottom <= art.bottom &&
								others.every(other => {
									const b = other.getBoundingClientRect();
									return other === label || a.right <= b.left || b.right <= a.left || a.bottom <= b.top || b.bottom <= a.top;
								});
						});
					})()`)
					size := value[float64](p, `parseFloat(getComputedStyle(document.querySelector('.hero-art-label')).fontSize) *
						document.querySelector('.hero-art-svg').getBoundingClientRect().width / 480`)
					if size < 12 {
						t.Errorf("the labels are %gpx high, want at least 12px", size)
					}
					place := "b.top >= c.bottom"
					if width == wide {
						place = "b.left >= c.right"
					}
					check(p, "the art is beside the title when wide, else below it", fmt.Sprintf(
						`((b, c) => %s)(document.querySelector('.hero-art-svg').getBoundingClientRect(),
						document.querySelector('.hero-copy').getBoundingClientRect())`, place))
				})
			}
		}
	}
}

func TestHeroArtTheme(t *testing.T) {
	p := open(t, home, view{Dark: true})
	dark := [5]string{"rgb(11, 14, 20)", "rgb(18, 24, 38)", "rgb(58, 67, 96)", "rgb(139, 123, 255)", "rgb(62, 224, 200)"}
	if got := value[[5]string](p, heroArtColors); got != dark {
		t.Errorf("dark: the colors are %q, want %q", got, dark)
	}
	p.run(chromedp.Click("header [data-theme-toggle]"))
	light := [5]string{"rgb(236, 239, 248)", "rgb(255, 255, 255)", "rgb(198, 205, 224)", "rgb(91, 70, 220)", "rgb(10, 114, 99)"}
	if got := value[[5]string](p, heroArtColors); got != light {
		t.Errorf("light: the colors are %q, want %q", got, light)
	}
}

func TestHeroArtPrint(t *testing.T) {
	for _, lang := range []book.Lang{book.English, book.Spanish} {
		p := open(t, home, view{Lang: lang, Print: true, Dark: true})
		check(p, "the art is visible", allVisible(heroArt))
		got := value[[2]string](p, `['.hero-art-label', '.hero-art-panel']
			.map(s => getComputedStyle(document.querySelector(s)).fill)`)
		if want := [2]string{"rgb(20, 25, 39)", "rgb(236, 239, 248)"}; got != want {
			t.Errorf("%s: the label and the panel have the colors %q on paper, want %q", lang, got, want)
		}
	}
}
