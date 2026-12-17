package plan

import (
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// textField is a single-line editor: a caret, typing, backspace and horizontal scrolling. A
// newline in the value shows as ↵. A field the user never edited gives back the exact text it
// was made from.
type textField struct {
	orig   string
	value  []rune
	caret  int
	left   int // first cell shown
	edited bool
}

func newTextField(s string) *textField {
	f := &textField{orig: s, value: []rune(s)}
	f.caret = len(f.value)
	return f
}

// changed is the text when the user edited it to something else than it opened with, else nil.
func (f *textField) changed() *string {
	if s := f.String(); f.edited && s != f.orig {
		return &s
	}
	return nil
}

// String is the field's text.
func (f *textField) String() string {
	if !f.edited {
		return f.orig
	}
	return string(f.value)
}

func (f *textField) insert(r []rune) {
	f.value = slices.Insert(f.value, f.caret, r...)
	f.caret += len(r)
	f.edited = true
}

// key applies an editing key and reports whether it was one.
func (f *textField) key(k tea.KeyMsg) bool {
	switch k.Type {
	case tea.KeyLeft:
		f.caret = max(f.caret-1, 0)
	case tea.KeyRight:
		f.caret = min(f.caret+1, len(f.value))
	case tea.KeyHome, tea.KeyCtrlA:
		f.caret = 0
	case tea.KeyEnd, tea.KeyCtrlE:
		f.caret = len(f.value)
	case tea.KeyBackspace:
		if f.caret > 0 {
			f.value = slices.Delete(f.value, f.caret-1, f.caret)
			f.caret--
			f.edited = true
		}
	case tea.KeyDelete:
		if f.caret < len(f.value) {
			f.value = slices.Delete(f.value, f.caret, f.caret+1)
			f.edited = true
		}
	case tea.KeyCtrlU:
		if f.caret > 0 {
			f.value = slices.Delete(f.value, 0, f.caret)
			f.caret = 0
			f.edited = true
		}
	case tea.KeySpace:
		f.insert([]rune{' '})
	case tea.KeyRunes:
		if k.Alt {
			return false
		}
		f.insert(k.Runes)
	default:
		return false
	}
	return true
}

// render draws the field within w cells: the caret shows while focused and the text scrolls to
// keep it in view.
func (f *textField) render(l look, w int, focused bool) string {
	nl := "↵"
	if l.env.Accessible {
		nl = `\n`
	}
	cells := make([]string, len(f.value))
	for i, r := range f.value {
		switch r {
		case '\n':
			cells[i] = nl
		case '\r', '\t':
			cells[i] = " "
		default:
			cells[i] = string(r)
		}
	}
	span := func(a, b int) int {
		n := 0
		for _, c := range cells[a:b] {
			n += ansi.StringWidth(c)
		}
		return n
	}
	if !focused {
		return l.cut(strings.Join(cells, ""), w)
	}
	caret := "█"
	if l.env.Accessible {
		caret = "_"
	}
	f.left = min(f.left, f.caret)
	if f.left > 0 && span(0, len(cells))+1 <= w {
		f.left = 0
	}
	for f.left < f.caret {
		need := span(f.left, f.caret) + 1
		if f.left > 0 {
			need += ansi.StringWidth(l.ellipsis())
		}
		if f.caret < len(cells) {
			need += ansi.StringWidth(l.ellipsis())
		}
		if need <= w {
			break
		}
		f.left++
	}
	s := strings.Join(cells[f.left:f.caret], "") + caret + strings.Join(cells[f.caret:], "")
	if f.left > 0 {
		s = l.ellipsis() + s
	}
	return l.cut(s, w)
}

// choice is a ‹ › select over fixed options.
type choice struct {
	opts []string
	i    int
	orig string // the value it opened with
}

// newChoice selects cur; a value that is not an option is added so saving it changes nothing.
func newChoice(opts []string, cur string) *choice {
	opts = slices.Clone(opts)
	i := slices.Index(opts, cur)
	if i < 0 {
		opts = append(opts, cur)
		i = len(opts) - 1
	}
	return &choice{opts: opts, i: i, orig: cur}
}

func (c *choice) value() string { return c.opts[c.i] }

// changed is the value when the user chose another one than it opened with, else nil.
func (c *choice) changed() *string {
	if v := c.value(); v != c.orig {
		return &v
	}
	return nil
}

func (c *choice) move(d int) { c.i = (c.i + d + len(c.opts)) % len(c.opts) }

// render is "‹ project ›" ("< project >" in accessible mode); label overrides the shown text.
func (c *choice) render(l look, label string) string {
	if label == "" {
		label = c.value()
	}
	if l.env.Accessible {
		return "< " + label + " >"
	}
	return "‹ " + label + " ›"
}
