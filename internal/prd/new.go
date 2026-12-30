package prd

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	"go.yaml.in/yaml/v3"

	"github.com/elvisgastelum/agent-config/internal/content"
)

// BadTitle reports whether a title has a character that is not visible, such as a line break.
func BadTitle(title string) bool {
	return strings.ContainsFunc(title, func(r rune) bool { return !unicode.IsPrint(r) })
}

// NewText is the text of a new PRD: the template with its id, product and dates, and with its title unless that is
// empty.
func NewText(id, productID, title string, now time.Time) ([]byte, error) {
	text := content.MustRender("prd/templates/prd.md.tmpl", nil)
	fill := func(old, value string) error {
		if !strings.Contains(text, old) {
			return fmt.Errorf("the PRD template has no line %q", strings.TrimSpace(old))
		}
		text = strings.Replace(text, old, value, 1)
		return nil
	}
	day := now.Format(time.DateOnly)
	steps := [][2]string{
		{"id: <PRD-PRODUCTO-NNN>\n", "id: " + id + "\n"},
		{"product: <producto>\n", "product: " + productID + "\n"},
		{"created: <AAAA-MM-DD>\n", "created: " + day + "\n"},
		{"updated: <AAAA-MM-DD>\n", "updated: " + day + "\n"},
	}
	if title != "" {
		quoted, err := yaml.Marshal(&yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: title, Style: yaml.DoubleQuotedStyle})
		if err != nil {
			return nil, err
		}
		steps = append(steps, [2]string{"title: <Título>\n", "title: " + strings.TrimSpace(string(quoted)) + "\n"}, [2]string{"\n# <Título>\n", "\n# " + title + "\n"})
	}
	for _, s := range steps {
		if err := fill(s[0], s[1]); err != nil {
			return nil, err
		}
	}
	return []byte(strings.TrimRight(text, "\n") + "\n"), nil
}
