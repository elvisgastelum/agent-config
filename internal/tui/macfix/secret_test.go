package tuimacfix

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
	"github.com/elvisgastelum/agent-config/internal/tui/apptest"
)

const testPassword = "Pa55-w0rd!zq"

// TestFlowNeverFormatsTheTypedPassword drives the flow to the password step directly and
// prints the whole model, and its view, with every verb while the password sits in it.
func TestFlowNeverFormatsTheTypedPassword(t *testing.T) {
	f := New(&tuiapp.Env{}, Deps{Supported: true}, false)
	for _, k := range []tea.KeyMsg{
		{Type: tea.KeyEnter},                      // This Mac
		{Type: tea.KeyDown}, {Type: tea.KeyEnter}, // Fix
		{Type: tea.KeyEnter}, // Type it now
		{Type: tea.KeyRunes, Runes: []rune(testPassword)},
	} {
		f, _ = f.Update(k)
	}
	if got := f.View(); strings.Contains(got, testPassword) || !strings.Contains(got, strings.Repeat("•", len([]rune(testPassword)))) {
		t.Fatalf("view = %q", got)
	}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%X", "%d"} {
		out := fmt.Sprintf(verb, f)
		if strings.Contains(out, testPassword) || strings.Contains(out, fmt.Sprint([]byte(testPassword))) ||
			strings.Contains(out, fmt.Sprintf("%x", testPassword)) {
			t.Errorf("flow %s leaked: %s", verb, out)
		}
	}
}

// TestCtrlCMidEntryWipesThePassword quits the shell while the password is typed: the shell
// closes the flow, which wipes the bytes.
func TestCtrlCMidEntryWipesThePassword(t *testing.T) {
	var fl *flow
	_, a := apptest.NewApp(t)
	m := tuiapp.NewStandalone(&tuiapp.Env{App: a}, func(env *tuiapp.Env) tuiapp.Flow {
		fl = New(env, Deps{Supported: true}, true).(*flow)
		return fl
	})
	for _, k := range []tea.KeyMsg{
		{Type: tea.KeyEnter}, {Type: tea.KeyDown}, {Type: tea.KeyEnter}, {Type: tea.KeyEnter},
		{Type: tea.KeyRunes, Runes: []rune(testPassword)},
	} {
		m.Update(k)
	}
	if fl.pw == nil || fl.pw.Len() != len([]rune(testPassword)) {
		t.Fatalf("not at the password step: %v", fl.pw)
	}
	// The zeroing of the backing array itself is pinned by TestInputWipeZeroesBackingArray in internal/tui/secretinput.
	held := fl.pw
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if m.ExitCode() != tuiapp.ExitCancelled || fl.pw != nil || !held.Empty() {
		t.Errorf("code=%d pw=%v emptied=%v", m.ExitCode(), fl.pw, held.Empty())
	}
}
