package configscreen

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
)

// look draws the screen in the display mode of the app: styled, or plain ASCII lines in
// accessible mode. A color is never the only carrier of a fact: a marker or a word stands next
// to it.
type look struct{ env *tuiapp.Env }

// plain reports whether styles are off.
func (l look) plain() bool { return !l.env.Color || l.env.Accessible }

func (l look) sgr(code, s string) string {
	if l.plain() || s == "" {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func (l look) dim(s string) string  { return l.sgr("2", s) }
func (l look) bold(s string) string { return l.sgr("1", s) }

// current styles the row or tab the cursor is on.
func (l look) current(s string) string { return l.sgr("1;36", s) }

// cursor is the marker of the current line; selection never relies on color alone.
func (l look) cursor() string {
	if l.env.Accessible {
		return ">"
	}
	return "›"
}

// tab is one tab of the Configuration screen. Adding a tab is one new file with a type that
// implements it, plus one line in the tabs slice Open builds.
type tab interface {
	title() string
	// update handles a key the screen did not take for itself.
	update(msg tea.KeyMsg) tea.Cmd
	// view is the tab body, one string per line.
	view(l look) []string
}

// capturer is implemented by a tab that is reading text: while capturing returns true the tab
// gets every key, including esc, the arrows and tab.
type capturer interface {
	capturing() bool
}

// receiver is implemented by a tab that takes messages other than keys, such as the terminal size
// or the result of its own background work, also while another tab is active.
type receiver interface {
	receive(msg tea.Msg) tea.Cmd
}

// shower is implemented by a tab that starts work when it becomes the active one.
type shower interface {
	shown() tea.Cmd
}

// openMsg replaces the screen with another flow, which a tab opened.
type openMsg struct{ flow tuiapp.Flow }

// screen is the Configuration screen: a tab strip and the active tab under it.
type screen struct {
	look
	tabs   []tab
	active int
}

// Open builds the Configuration screen.
func Open(env *tuiapp.Env) tuiapp.Flow {
	s := &screen{look: look{env: env}}
	s.tabs = []tab{newGlobal(env), newRepository(env), newKaneo(env), newChannel(env, s)}
	return s
}

// Init implements tuiapp.Flow.
func (s *screen) Init() tea.Cmd { return tea.WindowSize() }

// Update implements tuiapp.Flow.
func (s *screen) Update(msg tea.Msg) (tuiapp.Flow, tea.Cmd) {
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		if o, ok := msg.(openMsg); ok {
			return o.flow, o.flow.Init()
		}
		var cmds []tea.Cmd
		for _, t := range s.tabs {
			if r, ok := t.(receiver); ok {
				cmds = append(cmds, r.receive(msg))
			}
		}
		return s, tea.Batch(cmds...)
	}
	if s.capturing() {
		return s, s.tabs[s.active].update(k)
	}
	switch k.String() {
	case "esc":
		return nil, nil
	case "left", "shift+tab":
		return s, s.move(-1)
	case "right", "tab":
		return s, s.move(1)
	}
	return s, s.tabs[s.active].update(k)
}

// capturing reports whether the active tab takes over every key.
func (s *screen) capturing() bool {
	c, ok := s.tabs[s.active].(capturer)
	return ok && c.capturing()
}

// CapturesInput implements tuiapp.InputCapturer.
func (s *screen) CapturesInput() bool { return s.capturing() }

// move switches the active tab, wrapping around; with one tab it does nothing.
func (s *screen) move(by int) tea.Cmd {
	n := len(s.tabs)
	s.active = ((s.active+by)%n + n) % n
	if t, ok := s.tabs[s.active].(shower); ok {
		return t.shown()
	}
	return nil
}

// View implements tuiapp.Flow.
func (s *screen) View() string {
	lines := append([]string{s.strip(), ""}, s.tabs[s.active].view(s.look)...)
	return strings.Join(lines, "\n")
}

// strip is the row of tab titles; the active one is bold and colored, or in brackets when
// styles are off.
func (s *screen) strip() string {
	titles := make([]string, len(s.tabs))
	for i, t := range s.tabs {
		switch {
		case i != s.active:
			titles[i] = t.title()
		case s.plain():
			titles[i] = "[" + t.title() + "]"
		default:
			titles[i] = s.current(t.title())
		}
	}
	return strings.Join(titles, "  ")
}

// Keys implements tuiapp.KeyLiner.
func (s *screen) Keys() string {
	left, right := "←", "→"
	if s.env.Accessible {
		left, right = "left", "right"
	}
	return left + "/" + right + " or tab: switch tab · ↑/↓: move · enter: select · esc: back · ?: help · ctrl+c: quit"
}
