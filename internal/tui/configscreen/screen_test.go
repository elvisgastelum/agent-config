package configscreen_test

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/teatest"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/selfupdate/selfupdatetest"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
	"github.com/elvisgastelum/agent-config/internal/tui/apptest"
	"github.com/elvisgastelum/agent-config/internal/tui/configscreen"

	_ "github.com/elvisgastelum/agent-config/internal/items/all"
)

// session is one open Configuration screen with everything it printed so far: teatest hands
// each output byte out once, so a wait keeps what it read for the checks after it.
type session struct {
	*apptest.Harness
	seen bytes.Buffer
}

func open(env *tuiapp.Env) tuiapp.Flow { return configscreen.Open(env) }

func start(t *testing.T, setup func(testing.TB, *app.App)) *session {
	t.Helper()
	return &session{Harness: apptest.Start(t, apptest.Options{Start: open, Setup: setup, Accessible: true})}
}

// reopen opens a fresh screen over the sandbox of s, as a user does after leaving it.
func reopen(t *testing.T, s *session) *session {
	t.Helper()
	env := &tuiapp.Env{App: s.App, Accessible: true}
	m := tuiapp.NewStandalone(env, open)
	tm := teatest.NewTestModel(t, m, teatest.WithInitialTermSize(tuiapp.MinWidth, tuiapp.MinHeight))
	return &session{Harness: &apptest.Harness{T: t, Env: s.Env, App: s.App, TM: tm, Model: m}}
}

// wait waits for every text to be on screen.
func (s *session) wait(texts ...string) {
	s.T.Helper()
	teatest.WaitFor(s.T, s.TM.Output(), func(b []byte) bool {
		for _, x := range texts {
			if !bytes.Contains(b, []byte(x)) {
				return false
			}
		}
		s.seen.Reset()
		s.seen.Write(b)
		return true
	}, teatest.WithDuration(apptest.Timeout), teatest.WithCheckInterval(5*time.Millisecond))
}

// waitMore is wait for output after what was already read: the text is looked for in new output.
func (s *session) waitMore(texts ...string) string {
	s.T.Helper()
	before := s.seen.String()
	s.wait(texts...)
	out := s.seen.String()
	s.seen.Reset()
	s.seen.WriteString(before + out)
	return out
}

func (s *session) key(types ...tea.KeyType) {
	for _, k := range types {
		s.TM.Send(tea.KeyMsg{Type: k})
	}
}

// line returns the first line of out that contains text.
func line(out, text string) string {
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, text) {
			return l
		}
	}
	return ""
}

func load(t *testing.T, a *app.App) config.Config {
	t.Helper()
	cfg, err := a.LoadConfig()
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func seed(set func(*config.Config)) func(testing.TB, *app.App) {
	return func(t testing.TB, a *app.App) {
		cfg, err := a.LoadConfig()
		if err != nil {
			t.Fatal(err)
		}
		set(&cfg)
		if err := a.SaveConfig(cfg); err != nil {
			t.Fatal(err)
		}
	}
}

func TestChoosePresetSaveReload(t *testing.T) {
	s := start(t, nil)
	s.wait("[Global]", "solo", "team", "solo-with-kaneo", "team-with-kaneo")
	s.Press("down", "enter")
	s.wait("Saved team to")
	if got := load(t, s.App).Plans.Tracking; got != "git" {
		t.Errorf("saved tracking = %q, want git", got)
	}
	s.Press("esc")
	if got := s.Finish().ExitCode(); got != 0 {
		t.Errorf("exit code = %d, want 0", got)
	}

	r := reopen(t, s)
	r.wait("team (current)")
	out := r.seen.String()
	if n := strings.Count(out, "(current)"); n != 1 {
		t.Errorf("%d rows are current, want 1:\n%s", n, out)
	}
	if l := line(out, "team (current)"); !strings.Contains(l, ">") {
		t.Errorf("the cursor is not on team: %q", l)
	}
	r.Press("esc")
	r.Finish()
}

func TestKaneoPresetsShareASetting(t *testing.T) {
	s := start(t, nil)
	s.wait("[Global]", "solo-with-kaneo")
	s.Press("down", "down", "enter") // solo-with-kaneo
	s.wait("Saved solo-with-kaneo to")
	if got := load(t, s.App).Plans.Tracking; got != "kaneo" {
		t.Errorf("saved tracking = %q, want kaneo", got)
	}
	s.Press("esc")
	s.Finish()

	r := reopen(t, s)
	r.wait("solo-with-kaneo (current)", "team-with-kaneo (current)", "same saved setting as team-with-kaneo")
	out := r.seen.String()
	if n := strings.Count(out, "(current)"); n != 2 {
		t.Errorf("%d rows are current, want 2:\n%s", n, out)
	}
	if l := line(out, "team-with-kaneo (current)"); !strings.Contains(l, ">") {
		t.Errorf("the cursor is not on team-with-kaneo: %q", l)
	}
	if l := line(out, "solo-with-kaneo (current)"); strings.Contains(l, ">") {
		t.Errorf("the cursor is on solo-with-kaneo: %q", l)
	}
	r.Press("esc")
	r.Finish()

	// team-with-kaneo saves the same tracking.
	r2 := reopen(t, s)
	r2.wait("team-with-kaneo (current)")
	r2.Press("enter")
	r2.wait("Saved team-with-kaneo to")
	if got := load(t, s.App).Plans.Tracking; got != "kaneo" {
		t.Errorf("saved tracking = %q, want kaneo", got)
	}
	r2.Press("esc")
	r2.Finish()
}

func TestKaneoFieldsKept(t *testing.T) {
	cases := map[string]func(*config.Config){
		"url": func(c *config.Config) {
			c.Plans = config.PlanSettings{Tracking: "git", KaneoURL: "https://k.example.com", KaneoProject: "p"}
		},
		"instance": func(c *config.Config) {
			c.KaneoInstances = []config.KaneoInstance{{Name: "i", URL: "https://k.example.com"}}
			c.Plans = config.PlanSettings{Tracking: "git", KaneoInstance: "i", KaneoProject: "p"}
		},
	}
	for name, set := range cases {
		t.Run(name, func(t *testing.T) {
			s := start(t, seed(set))
			before := load(t, s.App)
			if before.PlansErr != nil {
				t.Fatalf("seeded config does not load: %v", before.PlansErr)
			}
			s.wait("team (current)")
			s.Press("up", "enter") // solo
			s.wait("Saved solo to")
			s.Press("esc")
			s.Finish()

			after := load(t, s.App)
			want := before
			want.Plans.Tracking = after.Plans.Tracking
			if after.Plans.Tracking != "local" && after.Plans.Tracking != "" {
				t.Errorf("tracking = %q, want local or empty", after.Plans.Tracking)
			}
			if after.Plans != want.Plans {
				t.Errorf("plans = %+v, want the Kaneo fields of %+v", after.Plans, before.Plans)
			}
			if !slices.Equal(after.KaneoInstances, before.KaneoInstances) {
				t.Errorf("kaneo instances = %v, want %v", after.KaneoInstances, before.KaneoInstances)
			}
			if len(after.Catalog) != len(before.Catalog) || after.MinLines != before.MinLines {
				t.Errorf("another setting changed: %+v", after)
			}
		})
	}
}

func TestUnusableConfigIsNeverSavedOver(t *testing.T) {
	for name, content := range map[string]string{
		"bad plans":    `{"plans":{"tracking":"bogus"}}`,
		"null file":    `null`,
		"invalid json": `{`,
		"empty array":  `[]`,
	} {
		t.Run(name, func(t *testing.T) {
			s := start(t, func(t testing.TB, a *app.App) {
				p := a.Paths().ConfigPath()
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			})
			path := s.App.Paths().ConfigPath()
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			s.wait("Could not use the saved configuration")
			s.Press("down", "enter", "enter")
			s.Press("esc")
			s.Finish()
			rest, err := io.ReadAll(s.TM.FinalOutput(t, teatest.WithFinalTimeout(apptest.Timeout)))
			if err != nil {
				t.Fatal(err)
			}
			after, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, after) {
				t.Errorf("config.json changed:\n%s\nwas:\n%s", after, before)
			}
			if bytes.Contains(rest, []byte("Saved")) || bytes.Contains(s.seen.Bytes(), []byte("Saved")) {
				t.Errorf("a save was reported:\n%s%s", s.seen.String(), rest)
			}
		})
	}
}

func TestFileBrokenAfterOpeningIsNotSavedOver(t *testing.T) {
	s := start(t, nil)
	s.wait("[Global]", "solo")
	path := s.App.Paths().ConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.Press("enter")
	s.wait("Could not use the saved configuration")
	s.Press("esc")
	s.Finish()
	rest, err := io.ReadAll(s.TM.FinalOutput(t, teatest.WithFinalTimeout(apptest.Timeout)))
	if err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != "{" {
		t.Errorf("config.json changed: %q", after)
	}
	if bytes.Contains(rest, []byte("Saved")) || bytes.Contains(s.seen.Bytes(), []byte("Saved")) {
		t.Errorf("a save was reported:\n%s%s", s.seen.String(), rest)
	}
}

func TestChangeMadeAfterOpeningIsKept(t *testing.T) {
	s := start(t, nil)
	s.wait("[Global]", "solo")
	// Another process saves Kaneo settings while the screen is open.
	other := load(t, s.App)
	other.Plans = config.PlanSettings{Tracking: "kaneo", KaneoURL: "https://k.example.com", KaneoProject: "p"}
	if err := s.App.SaveConfig(other); err != nil {
		t.Fatal(err)
	}
	if got := load(t, s.App); got.PlansErr != nil || got.Plans != other.Plans {
		t.Fatalf("the other process's settings do not load: %+v (%v)", got.Plans, got.PlansErr)
	}
	s.Press("enter") // the cursor starts on solo
	s.wait("Saved solo to")
	s.Press("esc")
	s.Finish()

	after := load(t, s.App)
	want := other.Plans
	want.Tracking = after.Plans.Tracking
	if after.Plans.Tracking != "local" && after.Plans.Tracking != "" {
		t.Errorf("tracking = %q, want local or empty", after.Plans.Tracking)
	}
	if after.Plans != want {
		t.Errorf("plans = %+v, want the Kaneo fields of %+v", after.Plans, other.Plans)
	}
}

func TestEscEndsTheScreen(t *testing.T) {
	s := start(t, nil)
	s.wait("[Global]")
	before := s.State()
	s.Press("esc")
	if got := s.Finish().ExitCode(); got != 0 {
		t.Errorf("exit code = %d, want 0", got)
	}
	s.AssertUnchanged(before)
}

func TestTabKeysSwitchBetweenTabs(t *testing.T) {
	// The Channel tab looks for releases: keep it off the network.
	in := selfupdatetest.NewInstall(t, "0.34.0", "stable")
	useUpdate(t, in.Options(noReleases(t), "0.34.0"))
	s := start(t, nil)
	s.wait("[Global]", "team-with-kaneo")
	steps := []struct {
		key  tea.KeyType
		want string
	}{
		{tea.KeyTab, "[Repository]"},
		{tea.KeyTab, "[Kaneo]"},
		{tea.KeyTab, "[Channel]"},
		{tea.KeyTab, "[Global]"},
		{tea.KeyShiftTab, "[Channel]"},
		{tea.KeyShiftTab, "[Kaneo]"},
		{tea.KeyShiftTab, "[Repository]"},
		{tea.KeyShiftTab, "[Global]"},
		{tea.KeyRight, "[Repository]"},
		{tea.KeyRight, "[Kaneo]"},
		{tea.KeyRight, "[Channel]"},
		{tea.KeyLeft, "[Kaneo]"},
		{tea.KeyLeft, "[Repository]"},
		{tea.KeyLeft, "[Global]"},
	}
	for _, st := range steps {
		s.key(st.key)
		s.wait(st.want)
	}
	// Back on Global the tab keys did not move its cursor.
	s.Press("down", "enter")
	out := s.waitMore("Saved team to")
	if !strings.Contains(s.seen.String(), "[Global]") {
		t.Errorf("the tab strip is gone:\n%s", out)
	}
	if got := load(t, s.App).Plans.Tracking; got != "git" {
		t.Errorf("saved tracking = %q, want git (the tab keys moved the cursor?)", got)
	}
	s.Press("esc")
	s.Finish()
}

func TestSaveFailureIsShown(t *testing.T) {
	s := start(t, nil)
	s.wait("[Global]", "solo")
	// A read-only config directory: the file is absent so it loads, but the save cannot create it.
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("a read-only directory does not stop root or Windows")
	}
	dir := filepath.Dir(s.App.Paths().ConfigPath())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	s.Press("down", "enter")
	out := s.waitMore("Could not save:")
	if strings.Contains(out, "Saved") {
		t.Errorf("a save was reported:\n%s", out)
	}
	s.Press("esc")
	s.Finish()
}
