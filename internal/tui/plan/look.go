package plan

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
)

// look draws the plan screens in the display mode of the app: styled, or plain ASCII lines in
// accessible mode. A bar or a color is never the only carrier of a fact: a percent or the counts
// always stand next to it.
type look struct{ env *tuiapp.Env }

func (l look) sgr(code, s string) string {
	if !l.env.Color || l.env.Accessible || s == "" {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func (l look) dim(s string) string  { return l.sgr("2", s) }
func (l look) bold(s string) string { return l.sgr("1", s) }
func (l look) red(s string) string  { return l.sgr("31", s) }

// current styles the row the cursor is on.
func (l look) current(s string) string { return l.sgr("1;36", s) }

// cursor is the marker of the current line; selection never relies on color alone.
func (l look) cursor() string {
	if l.env.Accessible {
		return ">"
	}
	return "›"
}

func (l look) box(on bool) string {
	switch {
	case l.env.Accessible && on:
		return "[x]"
	case l.env.Accessible:
		return "[ ]"
	case on:
		return "◼"
	}
	return "◻"
}

// sep separates the parts of one line.
func (l look) sep() string {
	if l.env.Accessible {
		return " | "
	}
	return " · "
}

// arrow points from a ticket to its open blockers.
func (l look) arrow() string {
	if l.env.Accessible {
		return "<-"
	}
	return "←"
}

// ellipsis ends a cut text.
func (l look) ellipsis() string {
	if l.env.Accessible {
		return "..."
	}
	return "…"
}

// none stands for a missing value.
func (l look) none() string {
	if l.env.Accessible {
		return "-"
	}
	return "—"
}

// mark is the progress mark of a ticket status.
func (l look) mark(status string) string {
	switch {
	case l.env.Accessible && status == "done":
		return "[x]"
	case l.env.Accessible && status == "in_progress":
		return "[~]"
	case l.env.Accessible:
		return "[ ]"
	case status == "done":
		return "✓"
	case status == "in_progress":
		return "◐"
	}
	return "○"
}

// bar is a progress bar width cells wide: blocks and light shade, or [####----] in accessible
// mode (width-2 inner characters).
func (l look) bar(width, done, total int) string {
	inner := width
	if l.env.Accessible {
		inner = max(width-2, 1)
	}
	full := 0
	if total > 0 {
		full = min(max((done*inner*2+total)/(total*2), 0), inner) // rounded to the nearest cell
		if done > 0 && full == 0 {
			full = 1
		}
		if done < total && full == inner {
			full = inner - 1
		}
	}
	if l.env.Accessible {
		return "[" + strings.Repeat("#", full) + strings.Repeat("-", inner-full) + "]"
	}
	return strings.Repeat("█", full) + strings.Repeat("░", inner-full)
}

// fit pads or cuts s to exactly w cells.
func (l look) fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if ansi.StringWidth(s) > w {
		s = ansi.Truncate(s, w, l.ellipsis())
	}
	return s + strings.Repeat(" ", w-ansi.StringWidth(s))
}

// cutLeft keeps the end of s within w cells, for paths whose last folders tell them apart.
func (l look) cutLeft(s string, w int) string {
	w = max(w, 0)
	width := ansi.StringWidth(s)
	if width <= w {
		return s
	}
	e := l.ellipsis()
	// TruncateLeft keeps a wide character the cut lands inside, so drop one more cell until it fits.
	for n := min(width-w+ansi.StringWidth(e), width); ; n++ {
		if r := ansi.TruncateLeft(s, n, e); ansi.StringWidth(r) <= w || n >= width {
			if ansi.StringWidth(r) > w {
				return ""
			}
			return r
		}
	}
}

// cut cuts s to at most w cells, without padding.
func (l look) cut(s string, w int) string {
	if ansi.StringWidth(s) <= w {
		return s
	}
	return ansi.Truncate(s, max(w, 0), l.ellipsis())
}

// to points from a plan to where a step puts it.
func (l look) to() string {
	if l.env.Accessible {
		return "->"
	}
	return "→"
}

// screen is the size a sub-screen was given; zero means the default terminal.
type screen struct{ width, height int }

func (s screen) dims() (int, int) {
	w, h := s.width, s.height
	if w == 0 {
		w = defWidth
	}
	if h == 0 {
		h = defHeight
	}
	return w, h
}
