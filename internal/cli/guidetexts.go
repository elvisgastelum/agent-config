package cli

import (
	"bytes"
	"embed"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"

	"github.com/elvisgastelum/agent-config/internal/guide/book"
)

//go:embed guide.*.yaml
var guideTexts embed.FS

// guideCatalog has the texts of the generated pages in one language, by the English text. A text that it
// lacks stays English, so an agi between two changes of the texts still has a whole guide.
type guideCatalog struct {
	texts   map[string]string
	used    map[string]bool
	missing []string // in the order found
	english bool     // a text stayed English since the last page
}

// loadGuideCatalog reads the file of the language.
func loadGuideCatalog(lang book.Lang) (*guideCatalog, error) {
	name := "guide." + string(lang) + ".yaml"
	data, err := guideTexts.ReadFile(name)
	if err != nil {
		return nil, err
	}
	return parseGuideCatalog(name, data)
}

// parseGuideCatalog reads a list of pairs. An empty `to` marks a text that is not translated yet.
func parseGuideCatalog(name string, data []byte) (*guideCatalog, error) {
	var pairs []struct{ En, To string }
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&pairs); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	c := &guideCatalog{texts: map[string]string{}, used: map[string]bool{}}
	for _, p := range pairs {
		if _, twice := c.texts[p.En]; twice || p.En == "" {
			return nil, fmt.Errorf("%s: the English text %q stands twice or is empty", name, p.En)
		}
		c.texts[p.En] = p.To
	}
	return c, nil
}

// translate returns the generated pages of the English book in the language of the catalog.
func (c *guideCatalog) translate(english *book.Book, pages []book.Generated) []book.Generated {
	out := make([]book.Generated, len(pages))
	for i, g := range pages {
		c.english = false
		// The page of an item shows its own title and summary once it has a text.
		if p, ok := english.Find(g.Section, g.Name); !ok || p.Draft || g.Section == book.Commands {
			g.Title, g.Summary = c.text(g.Title), c.text(g.Summary)
		}
		g.Markdown = c.markdown(g.Markdown)
		g.Outdated = c.english
		out[i] = g
	}
	return out
}

var (
	codeOrTarget = regexp.MustCompile("`[^`]*`" + `|\]\([^)]*\)|^agi( [a-z0-9-]+)*$`)
	labelled     = regexp.MustCompile(`^\*\*([^*]+)\*\* (.*)`)
)

// text is one text in the language. A text of only code, links or signs, or the name of a command, is the same in
// every language.
func (c *guideCatalog) text(english string) string {
	if strings.IndexFunc(codeOrTarget.ReplaceAllString(english, ""), unicode.IsLetter) < 0 {
		return english
	}
	to, known := c.texts[english]
	if !known && !c.used[english] {
		c.missing = append(c.missing, english)
	}
	c.used[english] = true
	if to == "" {
		c.english = true
		return english
	}
	return to
}

// markdown translates generated Markdown, where a line outside of code is a heading, a table row, a list
// entry or a whole paragraph. Each cell and each entry is a text.
func (c *guideCatalog) markdown(english string) string {
	lines := strings.Split(english, "\n")
	code := false
	for i, line := range lines {
		if strings.HasPrefix(line, "```") {
			code = !code
		}
		if code || line == "" {
			continue
		}
		if title, ok := strings.CutPrefix(line, "## "); ok {
			// With the id of the English heading, see internal/guide/book.
			lines[i] = "## " + c.text(title) + " {#" + strings.ReplaceAll(strings.ToLower(title), " ", "-") + "}"
		} else if row, ok := strings.CutPrefix(line, "| "); ok {
			cells := strings.Split(strings.TrimSuffix(row, " |"), " | ")
			for j := range cells {
				cells[j] = c.text(cells[j])
			}
			lines[i] = "| " + strings.Join(cells, " | ") + " |"
		} else if entry, ok := strings.CutPrefix(line, "- "); ok {
			if m := labelled.FindStringSubmatch(entry); m != nil {
				lines[i] = "- **" + c.text(m[1]) + "** " + c.text(m[2])
			} else {
				lines[i] = "- " + c.text(entry)
			}
		} else {
			lines[i] = c.text(line)
		}
	}
	return strings.Join(lines, "\n")
}
