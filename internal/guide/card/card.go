// Package card loads the cards of the guide, short Markdown pages, and checks them.
package card

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/elvisgastelum/agent-config/internal/commandtext"
)

// Card is one page of the guide.
type Card struct {
	Name, Summary string
	Text          string // the whole file, heading included
}

const (
	// MaxSummary is the longest summary, in bytes.
	MaxSummary = 60
	// MinWords is the least number of words under a required heading.
	MinWords = 20
	// UnavailableMark stands on each line that names a command that is not available yet.
	UnavailableMark = "(not available yet)"
)

var cardName = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)

// Load reads every .md file in the root of fsys as a card, sorted by name. It ignores other
// files. It returns the faults of all cards together, and no cards when there is one.
func Load(fsys fs.FS) ([]Card, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, err
	}
	var cards []Card
	var errs []error
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".md")
		if !ok || e.IsDir() {
			continue
		}
		c, err := load(fsys, name)
		cards, errs = append(cards, c), append(errs, err)
	}
	if len(cards) == 0 {
		return nil, errors.New("no card: the folder has no .md file")
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	slices.SortFunc(cards, func(a, b Card) int { return cmp.Compare(a.Name, b.Name) })
	return cards, nil
}

// load reads the card of the name.
func load(fsys fs.FS, name string) (Card, error) {
	file := name + ".md"
	data, err := fs.ReadFile(fsys, file)
	if err != nil {
		return Card{}, err
	}
	c := Card{Name: name, Text: strings.ReplaceAll(string(data), "\r\n", "\n")}
	var errs []error
	fault := func(format string, args ...any) {
		errs = append(errs, fmt.Errorf("%s: "+format, append([]any{file}, args...)...))
	}
	if !cardName.MatchString(name) {
		fault("the name must be lower case words joined by hyphens")
	}
	first, _, _ := strings.Cut(c.Text, "\n")
	summary, ok := strings.CutPrefix(first, "# ")
	c.Summary = strings.TrimSpace(summary)
	switch {
	case !ok:
		fault(`the first line must be "# " and a summary`)
	case c.Summary == "":
		fault("the summary is empty")
	case len(c.Summary) > MaxSummary:
		fault("the summary is %d bytes, over %d", len(c.Summary), MaxSummary)
	}
	return c, errors.Join(errs...)
}

// Check returns every fault of the card, each starting with its name. It is for the tests of the
// card packages: limit is the most bytes the text may have, headings are those it must have,
// without hashes, and unavailable says whether a command is not available yet. It gets the path
// of the command as commands.Find takes it, after strings.Fields. Commands are read where
// commandtext.Scan finds them: write each one as code, on one line.
func Check(c Card, limit int, headings []string, unavailable func(path string) bool) []string {
	var out []string
	if len(c.Text) > limit {
		out = append(out, fmt.Sprintf("the text is %d bytes, over the limit of %d", len(c.Text), limit))
	}
	out = append(out, checkHeadings(c.Text, headings)...)
	out = append(out, checkCommands(c.Text, unavailable)...)
	for i := range out {
		out[i] = c.Name + ": " + out[i]
	}
	return out
}

// textLine is a line of a card: a heading of a level, or words.
type textLine struct {
	level   int // the number of hashes of a heading, 0 for any other line
	heading string
	words   int
}

// textLines reads the lines of text, without the fence markers.
func textLines(text string) []textLine {
	var out []textLine
	fenced := false
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fenced = !fenced
			continue
		}
		rest := strings.TrimLeft(line, "#")
		level := len(line) - len(rest)
		if !fenced && level > 0 && level <= 6 && (rest == "" || rest[0] == ' ' || rest[0] == '\t') {
			out = append(out, textLine{level: level, heading: strings.TrimSpace(rest)})
			continue
		}
		out = append(out, textLine{words: countWords(line)})
	}
	return out
}

// countWords counts the words of line that hold a letter or a digit.
func countWords(line string) int {
	n := 0
	for _, w := range strings.Fields(line) {
		if strings.ContainsFunc(w, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
			n++
		}
	}
	return n
}

// checkHeadings returns the faults of the required headings, at each place one stands.
func checkHeadings(text string, headings []string) []string {
	lines := textLines(text)
	var out []string
	for _, want := range headings {
		found := false
		for i, l := range lines {
			if l.level < 2 || l.heading != want {
				continue
			}
			found = true
			if n := wordsUnder(lines[i+1:], l.level); n < MinWords {
				out = append(out, fmt.Sprintf("%d words under the heading %q, under %d", n, want, MinWords))
			}
		}
		if !found {
			out = append(out, fmt.Sprintf("no heading %q", want))
		}
	}
	return out
}

// wordsUnder counts the words up to the next heading of the level or a higher one.
func wordsUnder(lines []textLine, level int) int {
	n := 0
	for _, l := range lines {
		if l.level > 0 && l.level <= level {
			break
		}
		n += l.words
	}
	return n
}

// checkCommands returns the faults of the commands the text names, and of the marks on its lines.
func checkCommands(text string, unavailable func(path string) bool) []string {
	var out []string
	paths := map[int][]string{} // the commands that are not available, by line number
	for _, m := range commandtext.Scan(text) {
		if m.Kind != "" {
			_, p := m.Problem(nil)
			out = append(out, fmt.Sprintf("line %d: %s", m.Num, p))
			continue
		}
		for _, path := range m.Paths {
			if unavailable(path) && !slices.Contains(paths[m.Num], path) {
				paths[m.Num] = append(paths[m.Num], path)
			}
		}
	}
	for n, line := range strings.Split(text, "\n") {
		marked := strings.Contains(line, UnavailableMark)
		switch num := n + 1; {
		case marked && len(paths[num]) == 0:
			out = append(out, fmt.Sprintf("line %d: %q, but the line names no unavailable command", num, UnavailableMark))
		case !marked:
			for _, path := range paths[num] {
				out = append(out, fmt.Sprintf("line %d: %q is not available, mark the line %q", num, path, UnavailableMark))
			}
		}
	}
	return out
}
