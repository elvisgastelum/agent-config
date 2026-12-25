package tuicatalog

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"

	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
)

// armDelay is how long a guarded prompt ignores keys after it appears, so keys typed ahead or
// pressed twice never answer it.
const armDelay = 250 * time.Millisecond

// frame is one prompt on the stack and what its answer leads to.
type frame struct {
	p prompt
	// next runs when p is submitted: it pushes the next frame or ends the flow.
	next func() outcome
	// esc, when set, runs on Esc instead of popping: the step before cannot be undone.
	esc func() outcome
	// guarded ignores keys until the frame has been shown for armDelay.
	guarded bool
	shown   time.Time
}

// outcome is where a submitted answer goes: a new frame, or the flow that replaces the wizard.
type outcome struct {
	push *frame
	done tuiapp.Flow
}

func push(p prompt, next func() outcome) outcome { return outcome{push: &frame{p: p, next: next}} }

// ask pushes a guarded confirm; esc may be nil.
func ask(c *confirmPrompt, next, esc func() outcome) outcome {
	return outcome{push: &frame{p: c, next: next, esc: esc, guarded: true}}
}

func done(f tuiapp.Flow) outcome { return outcome{done: f} }

// wizard is a stack of prompts. Esc pops one and restores it as it was left, unless the frame
// has its own esc; Esc on the first returns to the menu.
type wizard struct {
	stack  []*frame
	width  int
	height int
}

// start puts the first outcome on the wizard, or returns the flow it ends with.
func (w *wizard) start(o outcome) tuiapp.Flow {
	if o.done != nil {
		return o.done
	}
	w.put(o.push)
	return w
}

// put shows fr on top of the stack.
func (w *wizard) put(fr *frame) {
	fr.shown = time.Now()
	w.stack = append(w.stack, fr)
}

// follow goes where an answer leads.
func (w *wizard) follow(o outcome) (tuiapp.Flow, tea.Cmd) {
	if o.done != nil {
		return o.done, o.done.Init()
	}
	w.put(o.push)
	return w, nil
}

// Init implements tuiapp.Flow. It asks for the terminal size: the shell sends none when a
// flow opens, and the confirm view fits the plan to the height.
func (w *wizard) Init() tea.Cmd { return tea.WindowSize() }

// CapturesInput implements tuiapp.InputCapturer: true while a text prompt is open.
func (w *wizard) CapturesInput() bool {
	return len(w.stack) > 0 && w.stack[len(w.stack)-1].p.captures()
}

// Update implements tuiapp.Flow.
func (w *wizard) Update(msg tea.Msg) (tuiapp.Flow, tea.Cmd) {
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		w.width, w.height = m.Width, m.Height
	case tea.KeyMsg:
		top := w.stack[len(w.stack)-1]
		if top.guarded && time.Since(top.shown) < armDelay {
			return w, nil
		}
		if m.Type == tea.KeyEsc {
			if top.esc != nil {
				return w.follow(top.esc())
			}
			w.stack = w.stack[:len(w.stack)-1]
			if len(w.stack) == 0 {
				return nil, nil
			}
			w.stack[len(w.stack)-1].shown = time.Now()
			return w, nil
		}
		if top.p.key(m) {
			return w.follow(top.next())
		}
	}
	return w, nil
}

// View implements tuiapp.Flow.
func (w *wizard) View() string { return w.stack[len(w.stack)-1].p.view() }
