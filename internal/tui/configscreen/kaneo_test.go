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

	"github.com/elvisgastelum/agent-config/internal/app"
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

// seedWithTokens saves the instances and stores a token per instance URL.
func seedWithTokens(instances []config.KaneoInstance, tokens map[string]string) func(testing.TB, *app.App) {
	return func(t testing.TB, a *app.App) {
		cfg, err := a.LoadConfig()
		if err != nil {
			t.Fatal(err)
		}
		cfg.KaneoInstances = instances
		if err := a.SaveConfig(cfg); err != nil {
			t.Fatal(err)
		}
		store := credentials.ForPaths(a.Paths())
		for u, tok := range tokens {
			if err := store.Set(u, tok); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// assertNoTokenLeak checks that no token was printed and none is in a file outside the credentials store.
func assertNoTokenLeak(t *testing.T, s *session, rest []byte, toks ...string) {
	t.Helper()
	seen := s.seen.String() + string(rest)
	for _, tok := range toks {
		if strings.Contains(seen, tok) {
			t.Errorf("a token was printed on screen")
		}
	}
	credPath := s.App.Paths().CredentialsPath()
	err := filepath.Walk(s.Env.Home, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() || p == credPath {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		for _, tok := range toks {
			if strings.Contains(string(b), tok) {
				t.Errorf("a token is in %s", p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestKaneoTabRemovesAnInstanceAndOnlyItsToken(t *testing.T) {
	alpha := config.KaneoInstance{Name: "alpha", URL: "https://alpha.example.com"}
	bravo := config.KaneoInstance{Name: "bravo", URL: "https://bravo.example.com"}
	s := start(t, seedWithTokens([]config.KaneoInstance{alpha, bravo},
		map[string]string{alpha.URL: tokAlpha, bravo.URL: tokBravo}))
	s.toKaneo("alpha", "bravo", "(token saved)", "d: remove instance")
	s.Press("d")
	s.waitMore("Remove alpha?", "y: remove")
	s.Press("enter", "tab", "right") // none of these removes, leaves the screen or switches tabs
	s.Press("esc")
	// The screen only redraws what changed: no other tab header may appear, and the Kaneo list does.
	if out := s.waitMore("Kept alpha"); strings.Contains(out, "[Global]") || strings.Contains(out, "[Repository]") {
		t.Errorf("the screen switched tabs during the removal question")
	}
	store := credentials.ForPaths(s.App.Paths())
	for _, in := range []config.KaneoInstance{alpha, bravo} {
		if _, ok, err := store.Get(in.URL); err != nil || !ok {
			t.Errorf("token of %s: ok=%v err=%v, want kept", in.Name, ok, err)
		}
	}
	if got := load(t, s.App).KaneoInstances; len(got) != 2 {
		t.Errorf("instances = %+v, want both", got)
	}
	s.Press("d")
	s.waitMore("Remove alpha?")
	s.Press("y")
	s.waitMore("Removed alpha and its stored token")
	// d on the Add instance row asks nothing; going back up redraws the instance row.
	s.Press("down")
	s.waitMore("> Add instance")
	s.Press("d", "up")
	if out := s.waitMore("> bravo"); strings.Contains(out, "Remove ") {
		t.Errorf("d on Add instance asked a removal question")
	}
	s.Press("esc")
	s.Finish()
	rest, err := io.ReadAll(s.TM.FinalOutput(t, teatest.WithFinalTimeout(apptest.Timeout)))
	if err != nil {
		t.Fatal(err)
	}

	if got := load(t, s.App).KaneoInstances; len(got) != 1 || got[0] != bravo {
		t.Errorf("instances = %+v, want only bravo", got)
	}
	if _, ok, err := store.Get(alpha.URL); err != nil || ok {
		t.Errorf("token of alpha: ok=%v err=%v, want removed", ok, err)
	}
	if got, ok, err := store.Get(bravo.URL); err != nil || !ok || got != tokBravo {
		t.Errorf("token of bravo: ok=%v err=%v, matches=%v", ok, err, got == tokBravo)
	}
	raw, err := os.ReadFile(s.App.Paths().CredentialsPath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), tokAlpha) || !strings.Contains(string(raw), tokBravo) {
		t.Errorf("credentials file does not hold exactly the token of bravo")
	}
	assertNoTokenLeak(t, s, rest, tokAlpha, tokBravo)
}

func TestKaneoTabRemovesOneOfTwoInstancesSharingAURL(t *testing.T) {
	alpha := config.KaneoInstance{Name: "alpha", URL: "https://alpha.example.com"}
	beta := config.KaneoInstance{Name: "beta", URL: "https://alpha.example.com"}
	s := start(t, seedWithTokens([]config.KaneoInstance{alpha, beta},
		map[string]string{alpha.URL: tokAlpha}))
	s.toKaneo("alpha", "beta")
	s.Press("down")
	s.waitMore("> beta")
	s.Press("d")
	s.waitMore("Remove beta?", "its token is kept")
	s.Press("y")
	s.waitMore("Removed beta; its token is kept")
	if got := load(t, s.App).KaneoInstances; len(got) != 1 || got[0] != alpha {
		t.Errorf("instances = %+v, want only alpha", got)
	}
	store := credentials.ForPaths(s.App.Paths())
	if got, ok, err := store.Get(alpha.URL); err != nil || !ok || got != tokAlpha {
		t.Errorf("token of the shared URL: ok=%v err=%v, matches=%v", ok, err, got == tokAlpha)
	}
	s.Press("esc")
	s.Finish()
	rest, err := io.ReadAll(s.TM.FinalOutput(t, teatest.WithFinalTimeout(apptest.Timeout)))
	if err != nil {
		t.Fatal(err)
	}
	assertNoTokenLeak(t, s, rest, tokAlpha)
}

func TestKaneoTabKeepsTheInstanceWhenItsTokenCannotBeDeleted(t *testing.T) {
	alpha := config.KaneoInstance{Name: "alpha", URL: "https://alpha.example.com"}
	bravo := config.KaneoInstance{Name: "bravo", URL: "https://bravo.example.com"}
	s := start(t, func(tb testing.TB, a *app.App) {
		seedWithTokens([]config.KaneoInstance{alpha, bravo}, nil)(tb, a)
		path := a.Paths().CredentialsPath()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			tb.Fatal(err)
		}
		broken := `{"instances":{"https://alpha.example.com":{"token":"` + tokAlpha + `"}}`
		if err := os.WriteFile(path, []byte(broken), 0o600); err != nil {
			tb.Fatal(err)
		}
	})
	s.toKaneo("alpha")
	s.Press("d")
	s.waitMore("Remove alpha?")
	s.Press("y")
	s.waitMore("it is kept, press d to retry", "(token unreadable)")
	if got := load(t, s.App).KaneoInstances; len(got) != 2 {
		t.Errorf("instances = %+v, want both kept", got)
	}

	valid := `{"instances":{"https://alpha.example.com":{"token":"` + tokAlpha +
		`"},"https://bravo.example.com":{"token":"` + tokBravo + `"}}}`
	if err := os.WriteFile(s.App.Paths().CredentialsPath(), []byte(valid), 0o600); err != nil {
		t.Fatal(err)
	}
	s.Press("d")
	s.waitMore("Remove alpha?")
	s.Press("y")
	s.waitMore("Removed alpha and its stored token")
	s.Press("esc")
	s.Finish()
	rest, err := io.ReadAll(s.TM.FinalOutput(t, teatest.WithFinalTimeout(apptest.Timeout)))
	if err != nil {
		t.Fatal(err)
	}

	if got := load(t, s.App).KaneoInstances; len(got) != 1 || got[0] != bravo {
		t.Errorf("instances = %+v, want only bravo", got)
	}
	store := credentials.ForPaths(s.App.Paths())
	if _, ok, err := store.Get(alpha.URL); err != nil || ok {
		t.Errorf("token of alpha: ok=%v err=%v, want removed", ok, err)
	}
	if got, ok, err := store.Get(bravo.URL); err != nil || !ok || got != tokBravo {
		t.Errorf("token of bravo: ok=%v err=%v, matches=%v", ok, err, got == tokBravo)
	}
	assertNoTokenLeak(t, s, rest, tokAlpha, tokBravo)
}

func TestKaneoTabKeepsTheInstanceWhenTheConfigCannotBeSaved(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("file modes do not stop this writer")
	}
	alpha := config.KaneoInstance{Name: "alpha", URL: "https://alpha.example.com"}
	bravo := config.KaneoInstance{Name: "bravo", URL: "https://bravo.example.com"}
	s := start(t, seedWithTokens([]config.KaneoInstance{alpha, bravo},
		map[string]string{alpha.URL: tokAlpha, bravo.URL: tokBravo}))
	s.toKaneo("alpha")
	s.Press("d")
	s.waitMore("Remove alpha?")
	cfgPath := s.App.Paths().ConfigPath()
	t.Cleanup(func() { _ = os.Chmod(cfgPath, 0o600) })
	if err := os.Chmod(cfgPath, 0o400); err != nil {
		t.Fatal(err)
	}
	s.Press("y")
	s.waitMore("Deleted the token of alpha", "(no token)")
	if got := load(t, s.App).KaneoInstances; len(got) != 2 {
		t.Errorf("instances = %+v, want both kept", got)
	}
	store := credentials.ForPaths(s.App.Paths())
	if _, ok, err := store.Get(alpha.URL); err != nil || ok {
		t.Errorf("token of alpha: ok=%v err=%v, want removed", ok, err)
	}
	if got, ok, err := store.Get(bravo.URL); err != nil || !ok || got != tokBravo {
		t.Errorf("token of bravo: ok=%v err=%v, matches=%v", ok, err, got == tokBravo)
	}

	if err := os.Chmod(cfgPath, 0o600); err != nil {
		t.Fatal(err)
	}
	s.Press("d")
	s.waitMore("Remove alpha?")
	s.Press("y")
	s.waitMore("Removed alpha and its stored token")
	s.Press("esc")
	s.Finish()
	rest, err := io.ReadAll(s.TM.FinalOutput(t, teatest.WithFinalTimeout(apptest.Timeout)))
	if err != nil {
		t.Fatal(err)
	}

	if got := load(t, s.App).KaneoInstances; len(got) != 1 || got[0] != bravo {
		t.Errorf("instances = %+v, want only bravo", got)
	}
	assertNoTokenLeak(t, s, rest, tokAlpha, tokBravo)
}

func TestKaneoTabRemovesAnInstanceWhoseURLTheStoreCannotNormalize(t *testing.T) {
	odd := config.KaneoInstance{Name: "odd", URL: "https://odd.example.com/?x=1"}
	s := start(t, seedWithTokens([]config.KaneoInstance{odd}, nil))
	s.toKaneo("odd")
	s.Press("d")
	s.waitMore("Remove odd?")
	s.Press("y")
	s.waitMore("Removed odd and its stored token")
	s.Press("esc")
	s.Finish()
	if got := load(t, s.App).KaneoInstances; len(got) != 0 {
		t.Errorf("instances = %+v, want none", got)
	}
}
