package configscreen_test

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/teatest"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/credentials"
	"github.com/elvisgastelum/agent-config/internal/tui/apptest"
)

const (
	tokAlpha = "tok-ALPHA-5f1c9e"
	tokBravo = "tok-BRAVO-8d2a77"
)

// typeText sends s as typed text.
func (s *session) typeText(text string) {
	s.TM.Send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text)})
}

// toKaneo opens the Kaneo tab.
func (s *session) toKaneo(texts ...string) {
	s.wait("[Global]")
	s.Press("tab", "tab")
	s.wait(append([]string{"[Kaneo]", "Add instance"}, texts...)...)
}

// addInstance walks the add flow for one instance.
func (s *session) addInstance(name, url, token string) {
	s.Press("enter") // the cursor rests on Add instance
	s.waitMore("name")
	s.typeText(name)
	s.Press("enter")
	s.waitMore("URL")
	s.typeText(url)
	s.Press("enter")
	s.waitMore("API token for " + name)
	if token != "" {
		s.typeText(token)
		s.waitMore(strings.Repeat("*", len(token))) // only the mask shows
	}
	s.Press("enter")
}

func TestKaneoTabAddsInstancesAndKeepsTokensOutOfView(t *testing.T) {
	s := start(t, nil)
	s.toKaneo()
	s.addInstance("alpha", "https://alpha.example.com", tokAlpha)
	s.waitMore("Saved alpha to")
	s.addInstance("bravo", "https://Bravo.example.com/", tokBravo)
	s.waitMore("Saved bravo to", "(token saved)")
	s.Press("esc")
	s.Finish()
	rest, err := io.ReadAll(s.TM.FinalOutput(t, teatest.WithFinalTimeout(apptest.Timeout)))
	if err != nil {
		t.Fatal(err)
	}

	cfg := load(t, s.App)
	want := []config.KaneoInstance{
		{Name: "alpha", URL: "https://alpha.example.com"},
		{Name: "bravo", URL: "https://bravo.example.com"},
	}
	if len(cfg.KaneoInstances) != 2 || cfg.KaneoInstances[0] != want[0] || cfg.KaneoInstances[1] != want[1] {
		t.Errorf("instances = %+v, want %+v", cfg.KaneoInstances, want)
	}
	store := credentials.ForPaths(s.App.Paths())
	for i, tok := range []string{tokAlpha, tokBravo} {
		got, ok, err := store.Get(want[i].URL)
		if err != nil || !ok || got != tok {
			t.Errorf("token of %s: ok=%v err=%v, matches=%v", want[i].Name, ok, err, got == tok)
		}
	}

	seen := s.seen.String() + string(rest)
	for _, tok := range []string{tokAlpha, tokBravo} {
		if strings.Contains(seen, tok) {
			t.Errorf("a token was printed on screen")
		}
	}
	if !strings.Contains(s.seen.String(), "*") {
		t.Errorf("the mask never showed:\n%s", rest)
	}

	credPath := s.App.Paths().CredentialsPath()
	err = filepath.Walk(s.Env.Home, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || p == credPath {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		for _, tok := range []string{tokAlpha, tokBravo} {
			if strings.Contains(string(b), tok) {
				t.Errorf("a token is in %s", p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(credPath)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("credentials mode = %v, want 0600", info.Mode().Perm())
		}
	}
}

func TestKaneoTabReplacesAToken(t *testing.T) {
	const url = "https://alpha.example.com"
	s := start(t, seed(func(c *config.Config) {
		c.KaneoInstances = []config.KaneoInstance{{Name: "alpha", URL: url}}
	}))
	s.toKaneo("alpha", url, "(no token)")
	s.Press("enter")
	s.wait("API token for alpha", "stored only in")
	s.typeText(tokAlpha)
	s.Press("enter")
	s.wait("Saved token for alpha to", "(token saved)")
	if tok, ok, err := credentials.ForPaths(s.App.Paths()).Get(url); err != nil || !ok || tok != tokAlpha {
		t.Errorf("token: ok=%v err=%v, matches=%v", ok, err, tok == tokAlpha)
	}
	if strings.Contains(s.seen.String(), tokAlpha) {
		t.Errorf("the token was printed on screen")
	}
	s.Press("esc")
	s.Finish()
}

func TestKaneoTabEscCancelsTheEntry(t *testing.T) {
	s := start(t, nil)
	s.toKaneo()
	s.addInstance("alpha", "https://alpha.example.com", "")
	s.wait("Saved alpha to")
	s.Press("up", "enter") // alpha row: token-only flow
	s.wait("API token for alpha")
	s.typeText(tokAlpha)
	s.Press("esc")
	s.wait("Cancelled", "(no token)")
	if strings.Contains(s.seen.String(), tokAlpha) {
		t.Errorf("the token was printed on screen")
	}
	if _, ok, _ := credentials.ForPaths(s.App.Paths()).Get("https://alpha.example.com"); ok {
		t.Errorf("a token was saved after esc")
	}
	// Out of capture, esc leaves the screen.
	s.Press("esc")
	if got := s.Finish().ExitCode(); got != 0 {
		t.Errorf("exit code = %d, want 0", got)
	}

	// An add flow cancelled at the token step saves nothing either.
	s2 := start(t, nil)
	s2.toKaneo()
	s2.Press("enter")
	s2.wait("name")
	s2.typeText("bravo")
	s2.Press("enter")
	s2.wait("URL")
	s2.typeText("https://bravo.example.com")
	s2.Press("enter")
	s2.wait("API token for bravo")
	s2.typeText(tokBravo)
	s2.Press("esc")
	s2.wait("Cancelled")
	if got := load(t, s2.App).KaneoInstances; len(got) != 0 {
		t.Errorf("instances = %+v, want none", got)
	}
	if _, err := os.Stat(s2.App.Paths().CredentialsPath()); err == nil {
		t.Errorf("a credentials file was written")
	}
	s2.Press("esc")
	s2.Finish()
}

func TestKaneoTabRejectsADuplicateURLWhateverItsSpelling(t *testing.T) {
	s := start(t, seed(func(c *config.Config) {
		c.KaneoInstances = []config.KaneoInstance{{Name: "alpha", URL: "https://Alpha.example.com/"}}
	}))
	s.toKaneo()
	s.Press("up", "enter") // Add instance
	s.wait("name")
	s.typeText("other")
	s.Press("enter")
	s.wait("URL")
	s.typeText("https://alpha.example.com")
	s.Press("enter")
	s.waitMore("An instance with this URL already exists")
	if got := load(t, s.App).KaneoInstances; len(got) != 1 || got[0].Name != "alpha" {
		t.Errorf("instances = %+v, want only alpha", got)
	}
	s.Press("esc")
	s.wait("Cancelled")
	s.Press("esc")
	s.Finish()
}

func TestKaneoTabRejectsBadInput(t *testing.T) {
	s := start(t, seed(func(c *config.Config) {
		c.KaneoInstances = []config.KaneoInstance{{Name: "alpha", URL: "https://alpha.example.com"}}
	}))
	s.toKaneo()
	s.Press("up", "enter") // Add instance
	s.wait("name")
	s.typeText("alpha")
	s.Press("enter")
	s.waitMore("already exists")
	s.Press("backspace", "backspace", "backspace", "backspace", "backspace")
	s.typeText("bravo")
	s.Press("enter")
	s.wait("URL")
	s.typeText("ftp://x")
	s.Press("enter")
	s.waitMore("invalid Kaneo URL")
	if got := load(t, s.App).KaneoInstances; len(got) != 1 {
		t.Errorf("instances = %+v, want only alpha", got)
	}
	s.Press("esc")
	s.wait("Cancelled")
	s.Press("esc")
	s.Finish()
}

func TestKaneoTabAppliesTheHTTPSRule(t *testing.T) {
	s := start(t, nil)
	s.toKaneo()
	s.Press("enter") // Add instance
	s.waitMore("name")
	s.typeText("bravo")
	s.Press("enter")
	s.waitMore("URL")
	s.typeText("http://k.example.com")
	s.Press("enter")
	s.waitMore("must use https")
	if got := load(t, s.App).KaneoInstances; len(got) != 0 {
		t.Errorf("instances = %+v, want none", got)
	}
	for range len("http://k.example.com") {
		s.TM.Send(tea.KeyMsg{Type: tea.KeyBackspace})
	}
	s.typeText("http://localhost:3000")
	s.Press("enter")
	s.waitMore("API token for bravo")
	s.Press("esc")
	s.wait("Cancelled")
	s.Press("esc")
	s.Finish()
}

func TestKaneoTabCapturesTabAndHelpKeys(t *testing.T) {
	s := start(t, nil)
	s.toKaneo()
	s.Press("enter")
	s.wait("name")
	s.typeText("?")
	s.Press("tab")
	s.wait("> ?")
	s.Press("esc")
	s.wait("Cancelled") // only the Kaneo tab says so: tab did not switch tabs
	s.Press("esc")
	s.Finish()
}
