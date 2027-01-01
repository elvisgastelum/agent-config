package web

import (
	"fmt"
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

// colors are the light and the dark values of the light-dark() tokens of a :root block.
func colors(root string) []map[string]string {
	themes := []map[string]string{{}, {}} // light, dark
	for _, m := range regexp.MustCompile(`--([\w-]+): light-dark\((#[0-9a-f]+), (#[0-9a-f]+)\);`).FindAllStringSubmatch(root, -1) {
		themes[0][m[1]], themes[1][m[1]] = m[2], m[3]
	}
	return themes
}

// between is the color at a part of the way from a to b, as a gradient in sRGB draws it.
func between(t *testing.T, a, b string, part float64) string {
	t.Helper()
	x, errA := strconv.ParseUint(strings.TrimPrefix(a, "#"), 16, 32)
	y, errB := strconv.ParseUint(strings.TrimPrefix(b, "#"), 16, 32)
	if errA != nil || errB != nil {
		t.Fatalf("%q or %q is no color #rrggbb", a, b)
	}
	color := "#"
	for _, shift := range []int{16, 8, 0} {
		from, to := float64(x>>shift&0xff), float64(y>>shift&0xff)
		color += fmt.Sprintf("%02x", int(math.Round(from+(to-from)*part)))
	}
	return color
}

func TestContrast(t *testing.T) {
	const gradient = "linear-gradient(90deg, var(--gradient-start), var(--gradient-end))"
	css := cssComment.ReplaceAllString(read(t, build(t, testBook(t)), "guide.css"), " ")
	before, root, _ := strings.Cut(css, ":root {")
	root, after, _ := strings.Cut(root, "}")
	themes := colors(root)
	backgrounds, texts := []string{"page", "panel", "card"}, []string{"text", "muted", "link", "right", "wrong"}
	// mark, border and shade are no text colors. on-gradient is the text on the gradient.
	known := slices.Concat(backgrounds, texts, []string{"mark", "border", "shade", "gradient-start", "gradient-end", "on-gradient"})
	for _, n := range cssParse(css) {
		name, custom := strings.CutPrefix(n.name, "--")
		switch {
		case !custom || scaleToken.MatchString(n.name):
		case name == "family-text" || name == "family-code": // TestFonts checks them
		case name == "ring" && n.value == "0.25rem", name == "gradient" && n.value == gradient:
		case !slices.Contains(known, name) || themes[0][name] == "":
			t.Errorf("--%s: sort it into a list of this test and write it as light-dark() in the first :root, "+
				"or make it a scale token, a font family, a ring of 0.25rem or the gradient %s", name, gradient)
		}
	}
	for _, name := range known {
		if themes[0][name] == "" {
			t.Errorf("--%s is not in the first :root", name)
		}
	}
	if rest := strings.Replace(css, "--gradient: "+gradient, "", 1); strings.Contains(rest, "gradient(") {
		t.Error("a gradient is written outside of --gradient")
	}
	lowest := math.Inf(1)
	for i, theme := range themes {
		check := func(what, a, b string) {
			if a == "" || b == "" {
				return // reported above
			}
			ratio := contrast(t, a, b)
			lowest = min(lowest, ratio)
			if ratio < 4.5 {
				t.Errorf("theme %d: %s has a contrast of %.2f", i, what, ratio)
			}
		}
		for _, text := range texts {
			for _, background := range backgrounds {
				check(text+" on "+background, theme[text], theme[background])
			}
		}
		check("text on mark", theme["text"], theme["mark"])
		start, end := theme["gradient-start"], theme["gradient-end"]
		if start == "" || end == "" {
			continue
		}
		for step := range 21 {
			color := between(t, start, end, float64(step)/20)
			at := fmt.Sprintf("the gradient at %d%%", step*5)
			check("on-gradient on "+at, theme["on-gradient"], color)
			for _, background := range backgrounds {
				check(at+" on "+background, color, theme[background])
			}
		}
	}
	t.Logf("lowest contrast: %.2f", lowest)

	// A color written elsewhere would be the same in both themes. Diagrams are drawn for white.
	rest := strings.Replace(before+after, "background: #ffffff", "", 1)
	if found := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b|\b(rgb|hsl)a?\(`).FindAllString(rest, -1); found != nil {
		t.Errorf("colors outside of the first :root: %v", found)
	}
}

// The dark theme has the colors of the design, and the light theme its own.
func TestContrastDesignColors(t *testing.T) {
	_, root, _ := strings.Cut(read(t, build(t, testBook(t)), "guide.css"), ":root {")
	root, _, _ = strings.Cut(root, "}")
	themes := colors(root)
	for name, dark := range map[string]string{
		"gradient-start": "#8b7bff", "gradient-end": "#3ee0c8", "panel": "#0b0e14", "card": "#121826", "border": "#3a4360",
	} {
		if themes[1][name] != dark {
			t.Errorf("--%s is %q in the dark theme, want %s", name, themes[1][name], dark)
		}
		if themes[0][name] == "" || themes[0][name] == themes[1][name] {
			t.Errorf("--%s has no light value of its own: %q", name, themes[0][name])
		}
	}
}
