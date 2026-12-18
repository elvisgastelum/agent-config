package configscreen

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
)

// fakeTab records the keys it gets.
type fakeTab struct {
	name string
	keys []string
}

func (f *fakeTab) title() string { return f.name }
func (f *fakeTab) update(k tea.KeyMsg) tea.Cmd {
	f.keys = append(f.keys, k.String())
	return nil
}
func (f *fakeTab) view(look) []string { return []string{f.name} }

// capturingTab is a fakeTab that reads text.
type capturingTab struct{ fakeTab }

func (c *capturingTab) capturing() bool { return true }

func TestCapturingTabGetsEveryKey(t *testing.T) {
	c := &capturingTab{fakeTab{name: "one"}}
	other := &fakeTab{name: "two"}
	s := &screen{tabs: []tab{c, other}}
	if !s.CapturesInput() {
		t.Fatal("CapturesInput = false with a capturing tab")
	}
	keys := []tea.KeyType{tea.KeyLeft, tea.KeyRight, tea.KeyTab, tea.KeyShiftTab, tea.KeyEsc}
	for _, k := range keys {
		next, _ := s.Update(tea.KeyMsg{Type: k})
		if next == nil {
			t.Fatalf("%v ended the screen", k)
		}
	}
	if s.active != 0 {
		t.Errorf("active tab = %d, want 0", s.active)
	}
	if len(c.keys) != len(keys) {
		t.Errorf("the tab got %v, want all %d keys", c.keys, len(keys))
	}
}

func TestPlainTabLeavesKeysToTheScreen(t *testing.T) {
	a, b := &fakeTab{name: "one"}, &fakeTab{name: "two"}
	s := &screen{tabs: []tab{a, b}}
	if s.CapturesInput() {
		t.Fatal("CapturesInput = true without a capturing tab")
	}
	s.Update(tea.KeyMsg{Type: tea.KeyRight})
	if s.active != 1 {
		t.Errorf("right: active = %d, want 1", s.active)
	}
	s.Update(tea.KeyMsg{Type: tea.KeyShiftTab})
	if s.active != 0 {
		t.Errorf("shift+tab: active = %d, want 0", s.active)
	}
	s.Update(tea.KeyMsg{Type: tea.KeyTab})
	s.Update(tea.KeyMsg{Type: tea.KeyLeft})
	if s.active != 0 {
		t.Errorf("tab then left: active = %d, want 0", s.active)
	}
	var flow tuiapp.Flow
	flow, _ = s.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if flow != nil {
		t.Error("esc did not end the screen")
	}
	if len(a.keys)+len(b.keys) != 0 {
		t.Errorf("tabs got keys %v %v, want none", a.keys, b.keys)
	}
}
