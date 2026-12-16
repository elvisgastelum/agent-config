package prd

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/elvisgastelum/agent-config/internal/content"
)

// Rule is one "### R#" rule of a PRD.
type Rule struct {
	ID         string // "R4"
	Anchor     string // "r4": the id the rendered heading gets
	Line       int    // 1-based line of the heading in the whole file
	Deprecated bool
	HasExample bool

	heading string // text after "### ", for the not-bare failure
	bare    bool   // the heading is only "R#"
}

// Failure is one reason a PRD is not ready; Line is 1-based in the whole file.
type Failure struct {
	Line int
	Msg  string
}

var (
	ruleHeadingRE = regexp.MustCompile(`^###\s+R(\d+)\b(.*)$`)
	anyHeadingRE  = regexp.MustCompile(`^#{1,3}\s`)
	h2RE          = regexp.MustCompile(`^##\s+(.*)$`)
	h12RE         = regexp.MustCompile(`^#{1,2}\s`)
	sectionNumRE  = regexp.MustCompile(`^\d+\.\s*`)
	exampleRE     = regexp.MustCompile(`(?i)^ejemplo( \d+)?\**:\**\s*\S`)
	commentRE     = regexp.MustCompile(`(?s)<!--.*?-->`)
	blocksRE      = regexp.MustCompile(`(?i)(?:bloquea|blocks)\**\s*:([^·]*)`)
	ruleRefRE     = regexp.MustCompile(`\bR\d+\b`)
	questionRE    = regexp.MustCompile(`\bQ\d+\b`)
)

const saasScopes = "all-tenants, configurable, single-tenant or n/a"

// HeadingAnchor returns the id a renderer (Hugo, GitHub) gives a heading: lowercase, letters,
// digits, "-" and "_" kept, each space a "-", every other character dropped.
func HeadingAnchor(text string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(text) {
		switch {
		case r == ' ':
			b.WriteByte('-')
		case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		}
	}
	return b.String()
}

// splitLines splits like ParseFrontmatter does: no BOM, no trailing \r.
func splitLines(data []byte) []string {
	lines := strings.Split(strings.TrimPrefix(string(data), "\xEF\xBB\xBF"), "\n")
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	return lines
}

// frontmatterEnd is the index of the closing "---" line, or -1 when there is none.
func frontmatterEnd(lines []string) int {
	if lines[0] != "---" {
		return -1
	}
	for i := 1; i < len(lines); i++ {
		if lines[i] == "---" {
			return i
		}
	}
	return -1
}

// bodyStart is the index of the first line after the frontmatter (0 without frontmatter, and
// len(lines) when the frontmatter is never closed).
func bodyStart(lines []string) int {
	if lines[0] != "---" {
		return 0
	}
	if end := frontmatterEnd(lines); end >= 0 {
		return end + 1
	}
	return len(lines)
}

// fenceMask marks the lines of the body that are inside a fenced code block, fences included. It
// follows CommonMark: a line whose trimmed start is 3 or more of the same ` or ~ opens a fence, and
// only a line made of that char alone, at least as many times as the opener, closes it (so "```sh"
// does not close a ``` block and "```" does not close a "````" block). unclosed is the 1-based line
// of a fence still open at the end of the file, or 0.
func fenceMask(lines []string, start int) (mask []bool, unclosed int) {
	mask = make([]bool, len(lines))
	var char byte
	var width, opened int
	for i := start; i < len(lines); i++ {
		text := strings.TrimSpace(lines[i])
		if char == 0 {
			if c, n := fenceRun(text); n >= 3 {
				char, width, opened = c, n, i+1
				mask[i] = true
			}
			continue
		}
		mask[i] = true
		if c, n := fenceRun(text); c == char && n >= width && n == len(text) {
			char = 0
		}
	}
	if char != 0 {
		unclosed = opened
	}
	return mask, unclosed
}

// fenceRun returns the leading fence char (` or ~) of text and how many times it repeats.
func fenceRun(text string) (char byte, n int) {
	if text == "" || (text[0] != '`' && text[0] != '~') {
		return 0, 0
	}
	for n < len(text) && text[n] == text[0] {
		n++
	}
	return text[0], n
}

// Rules returns the "### R#" rules of the PRD body in file order.
func Rules(data []byte) []Rule {
	lines := splitLines(data)
	start := bodyStart(lines)
	fenced, _ := fenceMask(lines, start)
	var rules []Rule
	for i := start; i < len(lines); i++ {
		if fenced[i] {
			continue
		}
		m := ruleHeadingRE.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		heading := strings.TrimSpace(strings.TrimPrefix(lines[i], "###"))
		r := Rule{
			ID:      "R" + m[1],
			Anchor:  HeadingAnchor(heading),
			Line:    i + 1,
			heading: heading,
			bare:    strings.TrimSpace(m[2]) == "",
		}
		firstBody := true
		for j := i + 1; j < len(lines) && (fenced[j] || !anyHeadingRE.MatchString(lines[j])); j++ {
			text := strings.TrimSpace(lines[j])
			if text == "" {
				continue
			}
			if firstBody {
				r.Deprecated = strings.Contains(strings.ToLower(text), "deprecated")
				firstBody = false
			}
			if isExampleLine(text) {
				r.HasExample = true
			}
		}
		rules = append(rules, r)
	}
	return rules
}

func isExampleLine(text string) bool {
	text = strings.TrimPrefix(strings.TrimPrefix(text, "- "), "* ")
	return exampleRE.MatchString(strings.TrimLeft(text, "*_"))
}

// Check runs the mechanical ready gate of docs/prd-check.md over a PRD and returns the failures
// sorted by line. No failure means the PRD is ready-eligible.
func Check(data []byte) []Failure {
	lines := splitLines(data)
	var fails []Failure
	add := func(line int, format string, args ...any) {
		fails = append(fails, Failure{Line: line, Msg: fmt.Sprintf(format, args...)})
	}

	fm, ok, err := ParseFrontmatter(data)
	switch {
	case err != nil:
		add(1, "frontmatter: %v", err)
	case !ok:
		add(1, "no frontmatter: the file must start with a --- line")
		fallthrough
	default:
		checkSaaSScope(lines, fm.SaaSScope, add)
	}

	var live []Rule
	for _, r := range Rules(data) {
		if r.Deprecated {
			continue
		}
		live = append(live, r)
		if !r.bare {
			add(r.Line, "%s: heading %q is not bare; its anchor is #%s, not #%s (put the name in bold on the next line)",
				r.ID, "### "+r.heading, r.Anchor, strings.ToLower(r.ID))
		}
		if !r.HasExample {
			add(r.Line, "%s (#%s): no Ejemplo line", r.ID, r.Anchor)
		}
	}
	if len(live) == 0 {
		add(1, `no live rule: add a "### R1" heading with its name in bold on the next line`)
	}

	start := bodyStart(lines)
	if _, unclosed := fenceMask(lines, start); unclosed > 0 {
		add(unclosed, "code fence opened here is never closed")
	}
	checkOutOfScope(lines, start, add)
	checkQuestions(lines, start, live, add)

	slices.SortStableFunc(fails, func(a, b Failure) int { return a.Line - b.Line })
	return fails
}

func checkSaaSScope(lines []string, value string, add func(int, string, ...any)) {
	switch value {
	case "all-tenants", "configurable", "single-tenant", "n/a":
		return
	}
	line := 1
	if end := frontmatterEnd(lines); end > 0 {
		for i := 1; i < end; i++ {
			if strings.HasPrefix(lines[i], "saas_scope:") {
				line = i + 1
				break
			}
		}
	}
	if value == "" {
		add(line, "saas_scope is not set (all-tenants | configurable | single-tenant | n/a)")
		return
	}
	add(line, "saas_scope %q is not %s", value, saasScopes)
}

// section is an H2 section: Head is the 1-based heading line, Lines the body after it.
type section struct {
	Head  int
	Title string
	First int // 1-based line of Lines[0]
	Lines []string
}

func sections(lines []string, start int) []section {
	var out []section
	fenced, _ := fenceMask(lines, start)
	for i := start; i < len(lines); i++ {
		if fenced[i] {
			continue
		}
		m := h2RE.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		title := strings.ToLower(strings.TrimSpace(sectionNumRE.ReplaceAllString(strings.TrimSpace(m[1]), "")))
		s := section{Head: i + 1, Title: title, First: i + 2}
		for j := i + 1; j < len(lines) && (fenced[j] || !h12RE.MatchString(lines[j])); j++ {
			s.Lines = append(s.Lines, lines[j])
		}
		out = append(out, s)
	}
	return out
}

// templateGuideLines holds the trimmed non-heading body lines of the PRD
// template: guide text that does not count as content. The path must match
// internal/items/prd's prdTemplate (not imported: its deps may import this package).
var templateGuideLines = sync.OnceValue(func() map[string]bool {
	body := content.MustRender("prd/templates/prd.md.tmpl", nil)
	lines := strings.Split(body, "\n")
	if len(lines) > 0 && strings.TrimSpace(lines[0]) == "---" {
		for i := 1; i < len(lines); i++ {
			if strings.TrimSpace(lines[i]) == "---" {
				lines = lines[i+1:]
				break
			}
		}
	}
	guide := map[string]bool{}
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l != "" && !strings.HasPrefix(l, "#") {
			guide[l] = true
		}
	}
	return guide
})

func checkOutOfScope(lines []string, start int, add func(int, string, ...any)) {
	for _, s := range sections(lines, start) {
		if s.Title != "fuera de alcance" && s.Title != "out of scope" {
			continue
		}
		empty := true
		guide := templateGuideLines()
		for _, l := range strings.Split(commentRE.ReplaceAllString(strings.Join(s.Lines, "\n"), ""), "\n") {
			if l = strings.TrimSpace(l); l != "" && !guide[l] {
				empty = false
				break
			}
		}
		if empty {
			add(s.Head, "out of scope: section is empty")
		}
		return
	}
	add(1, `out of scope: no "## Fuera de alcance" section`)
}

func checkQuestions(lines []string, start int, live []Rule, add func(int, string, ...any)) {
	for _, s := range sections(lines, start) {
		if s.Title != "preguntas abiertas" && s.Title != "open questions" {
			continue
		}
		for k, text := range s.Lines {
			m := blocksRE.FindStringSubmatch(text)
			if m == nil {
				continue
			}
			q := "question"
			if id := questionRE.FindString(text); id != "" {
				q = id
			}
			seen := map[string]bool{}
			for _, ref := range ruleRefRE.FindAllString(m[1], -1) {
				if seen[ref] {
					continue
				}
				seen[ref] = true
				if i := slices.IndexFunc(live, func(r Rule) bool { return r.ID == ref }); i >= 0 {
					add(s.First+k, "%s blocks %s (#%s)", q, ref, live[i].Anchor)
				}
			}
		}
	}
}
