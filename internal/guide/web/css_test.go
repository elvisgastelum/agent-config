package web

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// contrast is the contrast ratio of WCAG 2 between two colors #rrggbb.
func contrast(t *testing.T, a, b string) float64 {
	t.Helper()
	luminance := func(color string) float64 {
		n, err := strconv.ParseUint(strings.TrimPrefix(color, "#"), 16, 32)
		if err != nil || len(color) != 7 {
			t.Fatalf("%q is no color #rrggbb", color)
		}
		sum := 0.0
		for i, weight := range []float64{0.2126, 0.7152, 0.0722} {
			c := float64(n>>(16-8*i)&0xff) / 255
			if c <= 0.04045 {
				c /= 12.92
			} else {
				c = math.Pow((c+0.055)/1.055, 2.4)
			}
			sum += weight * c
		}
		return sum
	}
	x, y := luminance(a), luminance(b)
	return (max(x, y) + 0.05) / (min(x, y) + 0.05)
}

func TestContrast(t *testing.T) {
	css := read(t, build(t, testBook(t)), "guide.css")
	before, root, _ := strings.Cut(css, ":root {")
	root, after, _ := strings.Cut(root, "}")
	themes := []map[string]string{{}, {}} // light, dark
	for _, m := range regexp.MustCompile(`--([\w-]+): light-dark\((#[0-9a-f]+), (#[0-9a-f]+)\);`).FindAllStringSubmatch(root, -1) {
		themes[0][m[1]], themes[1][m[1]] = m[2], m[3]
	}
	backgrounds, texts := []string{"page", "panel"}, []string{"text", "muted", "link", "right", "wrong"}
	known := slices.Concat(backgrounds, texts, []string{"mark", "line", "shade"}) // line and shade are no text colors
	for _, m := range regexp.MustCompile(`--([\w-]+)\s*:`).FindAllStringSubmatch(css, -1) {
		if !slices.Contains(known, m[1]) || themes[0][m[1]] == "" {
			t.Errorf("--%s: sort it into a list of this test, and write it as light-dark() in the first :root", m[1])
		}
	}
	lowest := math.Inf(1)
	for i, theme := range themes {
		check := func(text, background string) {
			ratio := contrast(t, theme[text], theme[background])
			lowest = min(lowest, ratio)
			if ratio < 4.5 {
				t.Errorf("theme %d: %s on %s has a contrast of %.2f", i, text, background, ratio)
			}
		}
		for _, text := range texts {
			for _, background := range backgrounds {
				check(text, background)
			}
		}
		check("text", "mark")
	}
	t.Logf("lowest contrast: %.2f", lowest)

	// A color written elsewhere would be the same in both themes. Diagrams are drawn for white.
	rest := strings.Replace(before+after, "background: #ffffff", "", 1)
	if found := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b|\b(rgb|hsl)a?\(`).FindAllString(rest, -1); found != nil {
		t.Errorf("colors outside of the first :root: %v", found)
	}
}
