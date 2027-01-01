package web

import (
	"fmt"
	"io/fs"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var (
	cssComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	cssString  = regexp.MustCompile(`"[^"]*"|'[^']*'`)
	// cssToken finds hex colors, numbers with their unit, names and the signs of calc().
	cssToken    = regexp.MustCompile(`#[\w-]+|[+-]?(?:\d*\.)?\d+(?:e[+-]?\d+)?(?:[a-zA-Z]+|%)?|-{0,2}[a-zA-Z_][\w-]*|[*/()]`)
	cssNumber   = regexp.MustCompile(`^([+-]?(?:\d*\.)?\d+(?:e[+-]?\d+)?)([a-zA-Z]+|%)?$`)
	borderWidth = regexp.MustCompile(`^border(-(top|right|bottom|left|(inline|block)(-(start|end))?))?(-width)?$`)
	scaleToken  = regexp.MustCompile(`^--(space|radius|icon|font|line)-(\d+)$`)
	keyframes   = regexp.MustCompile(`^@(-\w+-)?keyframes\b`)
	cssMath     = regexp.MustCompile(`\b(calc|min|max|clamp)\(`)
	varUse      = regexp.MustCompile(`var\(\s*(--[\w-]+)`)
	// cssSkipped finds comments and strings, whichever starts first.
	cssSkipped = regexp.MustCompile(`(?s)/\*.*?\*/|"[^"]*"|'[^']*'`)
)

// cssNode is the start of a block, with its prelude as value, or a declaration with its name.
type cssNode struct {
	stack       []string // the preludes around it
	block       int      // the block a declaration is in, or the one a prelude starts
	name, value string
}

// where says which rule a declaration is in, for a problem.
func (n cssNode) where() string {
	return fmt.Sprintf("%s { %s: %s }", strings.Join(n.stack, " { "), n.name, n.value)
}

// cssParse lists the blocks and declarations of a style sheet in their order.
func cssParse(css string) []cssNode {
	css = cssComment.ReplaceAllString(css, " ")
	var nodes []cssNode
	var stack []string
	var quote rune
	blocks, depth, start := []int{0}, 0, 0
	count := 0
	declaration := func(end int) {
		text := strings.TrimSpace(css[start:end])
		name, value, ok := strings.Cut(text, ":")
		if !ok || strings.HasPrefix(text, "@") {
			return
		}
		if name = strings.TrimSpace(name); !strings.HasPrefix(name, "--") {
			name = strings.ToLower(name)
		}
		value = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(value), "!important"))
		nodes = append(nodes, cssNode{slices.Clone(stack), blocks[len(blocks)-1], name, value})
	}
	for i, r := range css {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
		case r == '(':
			depth++
		case r == ')':
			depth--
		case depth > 0:
		case r == '{':
			count++
			prelude := strings.TrimSpace(css[start:i])
			nodes = append(nodes, cssNode{stack: slices.Clone(stack), block: count, value: prelude})
			stack, blocks, start = append(stack, prelude), append(blocks, count), i+1
		case r == ';' || r == '}':
			declaration(i)
			start = i + 1
			if r == '}' && len(stack) > 0 {
				stack, blocks = stack[:len(stack)-1], blocks[:len(blocks)-1]
			}
		}
	}
	declaration(len(css))
	return nodes
}

// split cuts a value at a separator that is not within parentheses.
func split(value string, separator rune) []string {
	var parts []string
	depth, start := 0, 0
	for i, r := range value {
		switch {
		case r == '(':
			depth++
		case r == ')':
			depth--
		case r == separator && depth == 0:
			parts, start = append(parts, strings.TrimSpace(value[start:i])), i+1
		}
	}
	return append(parts, strings.TrimSpace(value[start:]))
}

// gridProblems finds the lengths that are off the grid of 4px, and what could leave it.
func gridProblems(css string) []string {
	var problems []string
	for _, n := range cssParse(css) {
		if n.name == "" && !strings.HasPrefix(n.value, "@") {
			continue // a selector has no lengths
		}
		bad := func(format string, args ...any) {
			where := n.where()
			if n.name == "" {
				where = n.value
			}
			problems = append(problems, where+": "+fmt.Sprintf(format, args...))
		}
		value := cssString.ReplaceAllString(n.value, `""`)
		for _, token := range cssToken.FindAllString(value, -1) {
			m := cssNumber.FindStringSubmatch(token)
			if m == nil {
				continue
			}
			number, _ := strconv.ParseFloat(m[1], 64)
			switch unit := strings.ToLower(m[2]); unit {
			case "px", "rem":
				if unit == "rem" {
					number *= 16
				}
				if math.Mod(number, 4) != 0 && (token != "1px" || !borderWidth.MatchString(n.name)) {
					bad("%s is not on the 4px grid", token)
				}
			case "em", "ex", "ch", "cap", "ic", "lh", "rlh", "rex", "rch", "rcap", "ric", "pt", "pc", "cm", "mm", "in", "q":
				bad("%s has a refused unit", token)
			}
		}
		switch n.name {
		case "line-height":
			if !onLineScale(value) {
				bad("line-height wants var(--line-N), inherit or a length in px or rem")
			}
		case "font-size":
			if !onFontScale(value) {
				bad("font-size wants var(--font-N), inherit or a length in px or rem")
			}
		case "font":
			parts := split(value, '/')
			if len(parts) > 1 {
				size, rest := split(parts[0], ' '), split(parts[1], ' ')
				if !onFontScale(size[len(size)-1]) {
					bad("the size wants var(--font-N) or a length in px or rem")
				}
				if !onLineScale(rest[0]) {
					bad("the line height wants var(--line-N) or a length in px or rem")
				}
				break
			}
			if value != "inherit" {
				bad("font wants inherit, or a size and a line height: without one it is normal")
			}
		}
		if borderWidth.MatchString(n.name) || n.name == "outline" || n.name == "outline-width" {
			for _, word := range split(value, ' ') {
				if word == "thin" || word == "medium" || word == "thick" {
					bad("%s is no width on the grid", word)
				}
			}
		}
		for at := cssMath.FindStringIndex(value); at != nil; at = cssMath.FindStringIndex(value) {
			value = value[at[1]:]
			depth := 1
			end := strings.IndexFunc(value, func(r rune) bool {
				switch r {
				case '(':
					depth++
				case ')':
					depth--
				}
				return depth == 0
			})
			if end < 0 {
				end = len(value)
			}
			tokens := slices.DeleteFunc(cssToken.FindAllString(value[:end], -1), func(s string) bool { return s == "(" || s == ")" })
			for j, token := range tokens {
				if token == "/" {
					bad("a length is divided")
				}
				if token != "*" {
					continue
				}
				for _, k := range []int{j - 1, j + 1} {
					if k >= 0 && k < len(tokens) {
						if f, err := strconv.ParseFloat(tokens[k], 64); err == nil && f != math.Trunc(f) {
							bad("a length is multiplied by %s", tokens[k])
						}
					}
				}
			}
		}
	}
	return problems
}

// isLength says whether a value is one length in px or rem, or 0.
func isLength(value string) bool {
	m := cssNumber.FindStringSubmatch(value)
	return value == "0" || m != nil && (m[2] == "px" || m[2] == "rem")
}

func onLineScale(value string) bool {
	return value == "inherit" || isLength(value) || regexp.MustCompile(`^var\(--line-\d+\)$`).MatchString(value)
}

func onFontScale(value string) bool {
	return value == "inherit" || isLength(value) || regexp.MustCompile(`^var\(--font-\d+\)$`).MatchString(value)
}

// motionProblems finds what animates other than transform and opacity.
func motionProblems(css string) []string {
	var problems []string
	moves := func(s string) bool { return s == "transform" || s == "opacity" }
	for _, n := range cssParse(css) {
		if n.name == "" {
			continue
		}
		name := strings.TrimPrefix(n.name, "-webkit-")
		switch {
		case slices.ContainsFunc(n.stack, keyframes.MatchString):
			if !moves(n.name) && n.name != "animation-timing-function" {
				problems = append(problems, n.where()+": a keyframe changes "+n.name)
			}
		case name == "transition-duration":
			problems = append(problems, n.where()+": alone it animates all, so write it in transition")
		case (name == "transition" || name == "transition-property") && n.value != "none":
			for _, part := range split(n.value, ',') {
				if !slices.ContainsFunc(split(part, ' '), moves) {
					problems = append(problems, n.where()+": "+part+" animates neither transform nor opacity")
				}
			}
		}
	}
	return problems
}

// tokenProblems finds custom properties that are unknown, defined twice or elsewhere, or off their scale.
func tokenProblems(css string) []string {
	var problems []string
	nodes := cssParse(css)
	root := -1
	defined := map[string]bool{}
	for _, n := range nodes {
		if root < 0 && n.name == "" && n.value == ":root" && len(n.stack) == 0 {
			root = n.block
		}
		if !strings.HasPrefix(n.name, "--") {
			continue
		}
		switch {
		case n.block != root:
			problems = append(problems, n.where()+": defined outside of the first :root")
		case defined[n.name]:
			problems = append(problems, n.where()+": defined twice")
		}
		defined[n.name] = true
		if m := scaleToken.FindStringSubmatch(n.name); m != nil {
			step, _ := strconv.Atoi(m[2])
			if want := strconv.FormatFloat(float64(step)/4, 'f', -1, 64) + "rem"; n.value != want {
				problems = append(problems, n.where()+": want "+want)
			}
		}
	}
	for _, n := range nodes {
		for _, m := range varUse.FindAllStringSubmatch(n.value, -1) {
			if !defined[m[1]] {
				problems = append(problems, n.where()+": "+m[1]+" is not defined")
			}
		}
	}
	return problems
}

// urlProblems finds what could load a file other than the two fonts of the site.
func urlProblems(css string) []string {
	var problems []string
	for _, s := range cssSkipped.FindAllString(css, -1) {
		if !strings.HasPrefix(s, "/*") && strings.Contains(s, "/*") {
			problems = append(problems, s+": the start of a comment in a string hides what follows")
		}
	}
	code := strings.ToLower(cssComment.ReplaceAllString(css, " "))
	if strings.Contains(code, `\`) {
		problems = append(problems, "a backslash can spell url( in another way")
	}
	for _, loads := range []string{"src(", "image-set(", "@import"} {
		if strings.Contains(code, loads) {
			problems = append(problems, loads+" loads a file")
		}
	}
	fonts := []string{
		`url("fonts/inter-latin.woff2") format("woff2")`,
		`url("fonts/jetbrains-mono-latin.woff2") format("woff2")`,
	}
	allowed := 0
	for _, n := range cssParse(css) {
		if n.name == "src" && len(n.stack) > 0 && n.stack[len(n.stack)-1] == "@font-face" && slices.Contains(fonts, n.value) {
			allowed++
		}
	}
	// A count also finds a url( that is in no declaration, such as that of an @import.
	if strings.Count(code, "url(") != allowed {
		problems = append(problems, "url( is only for the src of an @font-face, with a font of the site")
	}
	return problems
}

// table checks that a rule accepts every good snippet and refuses every bad one.
func table(t *testing.T, rule func(string) []string, good, bad []string) {
	t.Helper()
	for _, css := range good {
		if got := rule(css); got != nil {
			t.Errorf("%s: refused: %v", css, got)
		}
	}
	for _, css := range bad {
		if rule(css) == nil {
			t.Errorf("%s: accepted", css)
		}
	}
}

// everyPart runs a rule over each part of guide.css.
func everyPart(t *testing.T, rule func(string) []string) {
	t.Helper()
	entries, err := fs.ReadDir(assets, "assets/css")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		for _, problem := range rule(read(t, assets, "assets/css/"+e.Name())) {
			t.Errorf("%s: %s", e.Name(), problem)
		}
	}
}

func TestGridProblems(t *testing.T) {
	table(t, gridProblems, []string{
		`a { margin: -4px .5rem 0 2rem; width: min(20rem, 85vw); height: 100dvh }`,
		`a { border: 1px solid #0b0e14; border-left-width: 1px; border-inline-start: 1px solid; border-block: 1px solid }`,
		`a { padding: var(--space-4); gap: calc(var(--space-1) * 2 + 100% - 4px); flex: 1.5; transition: opacity 0.2s }`,
		`a { line-height: var(--line-6); font-size: var(--font-4) } b { line-height: 0; font-size: 1rem }`,
		`a { font: inherit } b { font: 600 var(--font-4)/var(--line-6) system-ui } c { font: 1rem/1.5rem serif }`,
		`@media (min-width: 60rem) { a { line-height: inherit; font-size: inherit } } /* 3px 1em */`,
		`a[data-x="1em"] h4:nth-child(2n+1) { content: "3px"; color: #1e3 }`,
	}, []string{
		`a { margin: 2px }`, `a { margin: -0.3rem }`, `a { top: .1rem }`, `@media (max-width: 30.1rem) {}`,
		`a { width: min(40rem, 100vw - 1.5px) }`, `a { transform: translateY(2px) }`, `a { box-shadow: 0 1px 2px red }`,
		`a { border-radius: 1px }`, `a { outline: 1px solid }`, `a { width: 1px }`, `a { border: 3px solid }`,
		`a { margin: 1em }`, `a { width: 20ch }`, `a { width: 12pt }`, `a { width: 1in }`, `a { width: 4Q }`,
		`a { line-height: 1.5 }`, `a { line-height: 150% }`, `a { font: 1rem/1.5 serif }`, `a { font: 100%/1.5rem serif }`,
		`a { font: larger serif }`, `a { font: var(--font-4) serif }`, `a { font-size: 100% }`, `a { font-size: small }`, `a { font-size: var(--space-4) }`,
		`a { border: thin solid }`, `a { outline-width: thick }`, `a { border-top-width: medium }`,
		`a { width: calc(100% / 2) }`, `a { width: calc(var(--space-1) * 1.5) }`, `a { width: calc(.5 * (100% - 4px)) }`,
		`a { width: min(var(--space-4) / 3, 20rem) }`, `a { width: clamp(0px, var(--space-1) * 1.3, 20rem) }`,
	})
}

func TestGrid(t *testing.T) { everyPart(t, gridProblems) }

func TestMotionProblems(t *testing.T) {
	table(t, motionProblems, []string{
		`a { transition: none }`, `a { transition-property: none }`, `a { transition-property: opacity, transform }`,
		`a { transition: opacity 0.2s cubic-bezier(0, 0, 0.2, 1), transform 0.2s }`,
		`@keyframes in { from { opacity: 0 } 50% { transform: none; animation-timing-function: ease } to { opacity: 1 } }`,
		`@media screen { @-webkit-keyframes in { to { opacity: 1 } } a { color: red } }`,
	}, []string{
		`a { transition: 0.2s }`, `a { transition: all 0.2s }`, `a { transition: opacity 0.2s, color 0.2s }`,
		`a { -webkit-transition: width 1s }`, `a { transition-property: height }`, `a { transition-duration: 0.2s }`,
		`@keyframes in { from { width: 0 } }`, `@media screen { @-webkit-keyframes in { 0%, 100% { color: red } } }`,
	})
}

func TestMotion(t *testing.T) { everyPart(t, motionProblems) }

func TestURLProblems(t *testing.T) {
	const inter = `url("fonts/inter-latin.woff2") format("woff2")`
	const mono = `url("fonts/jetbrains-mono-latin.woff2") format("woff2")`
	face := func(src string) string { return `@font-face { font-family: "Inter"; src: ` + src + ` }` }
	table(t, urlProblems, []string{
		face(inter), face(mono) + face(inter), `/* url(x) \ src( */ a { color: red }`,
	}, []string{
		face(`url("data:font/woff2;base64,AA") format("woff2")`),
		face(`url("https://example.com/inter.woff2") format("woff2")`),
		face(`url("fonts/other.woff2") format("woff2")`),
		face(inter + `, url("fonts/other.woff2")`),
		face(`URL("fonts/inter-latin.woff2") format("woff2")`),
		`a { background: url("fonts/inter-latin.woff2") }`, `a { src: ` + inter + ` }`,
		`@font-face { a { src: ` + inter + ` } }`, `a { background: URL(icon.svg) }`,
		`@import url("fonts/inter-latin.woff2");`, `a { background: u\72l(icon.svg) }`, `a { background: src("icon.svg") }`,
		`@IMPORT "other.css";`, `a { background: Image-Set("icon.svg" 1x) }`,
		`a { content: "/*" } b { background: url(icon.svg) } c { content: "*/" }`,
	})
}

func TestTokenProblems(t *testing.T) {
	table(t, tokenProblems, []string{
		`:root { --space-3: 0.75rem; --line-6: 1.5rem; --page: red } a { gap: var(--space-3); color: var(--page, red) }`,
		`/* --x: 1 */ :root { color-scheme: light } :root[data-theme="dark"] { color-scheme: dark }`,
	}, []string{
		`a { gap: var(--space-3) }`, `:root { --a: 1 } a { --b: 2 }`, `:root { --a: 1 } :root { --b: 2 }`,
		`@media print { :root { --a: 1 } }`, `:root { --a: 1; --a: 2 }`, `:root { --space-3: 1rem }`,
		`:root { --radius-2: 8px }`,
	})
}

func TestTokens(t *testing.T) {
	for _, problem := range tokenProblems(read(t, build(t, testBook(t)), "guide.css")) {
		t.Error(problem)
	}
}
