package configscreen_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/teatest"

	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/selfupdate"
	"github.com/elvisgastelum/agent-config/internal/selfupdate/selfupdatetest"
	"github.com/elvisgastelum/agent-config/internal/selfupdate/sourcetest"
	"github.com/elvisgastelum/agent-config/internal/tui/admin"
	tuiapp "github.com/elvisgastelum/agent-config/internal/tui/app"
	"github.com/elvisgastelum/agent-config/internal/tui/apptest"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// buildBound bounds the waits of a branch build, which compiles.
const buildBound = 90 * time.Second

const cancelled = "Cancelled; the installed version did not change."

// useUpdate points the update flow at opts for the test.
func useUpdate(t *testing.T, opts selfupdate.Options) {
	t.Helper()
	old := admin.UpdateOptions
	t.Cleanup(func() { admin.UpdateOptions = old })
	admin.UpdateOptions = func(*tuiapp.Env) selfupdate.Options { return opts }
	// The tab looks at the Go version in the background, and go counts its runs in the home folder,
	// also while the test deletes it.
	for _, dir := range []string{".config", filepath.Join("Library", "Application Support")} {
		dir = filepath.Join(opts.Env.Home(), dir, "go", "telemetry")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "mode"), []byte("off"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// noReleases serves an empty release listing.
func noReleases(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("[]"))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// publish serves the stable and the pre-release versions; "" means none.
func publish(t *testing.T, stable, pre string) string {
	t.Helper()
	var dirs [2]string
	for i, v := range []string{stable, pre} {
		if v != "" {
			dirs[i] = selfupdatetest.WriteRelease(t, v, "", false)
		}
	}
	return selfupdatetest.Serve(t, dirs[0], dirs[1])
}

// front redirects to url, so that a test can close or stall it.
func front(t *testing.T, url string, stall func(*http.Request) bool) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if stall != nil && stall(r) {
			<-r.Context().Done()
			return
		}
		http.Redirect(w, r, url+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// startWide opens the screen wide enough that no reason is cut off.
func startWide(t *testing.T) *session {
	t.Helper()
	return &session{Harness: apptest.Start(t, apptest.Options{Start: open, Accessible: true, Width: 600, Height: 60})}
}

// openChannel goes to the Channel tab and presses moves there.
func (s *session) openChannel(moves ...string) {
	s.T.Helper()
	s.wait("[Global]")
	s.key(tea.KeyShiftTab)
	s.Press(moves...)
}

// within is wait with a longer bound.
func (s *session) within(d time.Duration, text string) {
	s.T.Helper()
	teatest.WaitFor(s.T, s.TM.Output(), func(b []byte) bool { return bytes.Contains(b, []byte(text)) },
		teatest.WithDuration(d), teatest.WithCheckInterval(5*time.Millisecond))
}

// answer repeats key until text shows, because a question ignores keys at first.
func (s *session) answer(key, text string) {
	s.T.Helper()
	teatest.WaitFor(s.T, s.TM.Output(), func(b []byte) bool {
		if bytes.Contains(b, []byte(text)) {
			return true
		}
		s.Press(key)
		return false
	}, teatest.WithDuration(apptest.Timeout), teatest.WithCheckInterval(50*time.Millisecond))
}

// repeat presses key until done is closed or the returned stop is called.
func (s *session) repeat(key string, done <-chan struct{}) (stop func()) {
	quit, ended := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(ended)
		for {
			select {
			case <-quit:
				return
			case <-done:
				return
			case <-time.After(50 * time.Millisecond):
				s.Press(key)
			}
		}
	}()
	return func() { close(quit); <-ended }
}

// confirm answers yes until the app has quit.
func (s *session) confirm(d time.Duration) {
	s.T.Helper()
	defer s.repeat("y", nil)()
	s.TM.WaitFinished(s.T, teatest.WithFinalTimeout(d))
}

// quit leaves the tab; the second esc is for a key that opened the branch step meanwhile.
func (s *session) quit() {
	s.T.Helper()
	s.Press("esc", "esc")
	s.Finish()
}

// contents is the content of each file, to tell that nothing changed.
func contents(t *testing.T, files ...string) string {
	t.Helper()
	var b strings.Builder
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		b.WriteString(f + " " + string(data) + "|\n")
	}
	return b.String()
}

func (s *session) installState(in selfupdatetest.Install) string {
	s.T.Helper()
	return contents(s.T.(*testing.T), in.Exe, in.Receipt, s.App.Paths().ConfigPath())
}

// followed checks that the receipt follows want and that the saved channel agrees with it.
func followed(t *testing.T, s *session, in selfupdatetest.Install, want config.Channel) selfupdate.Receipt {
	t.Helper()
	rec, err := selfupdate.ReadReceipt(in.Receipt)
	if err != nil {
		t.Fatal(err)
	}
	if got := rec.Follows(); got != want {
		t.Errorf("receipt follows %+v, want %+v", got, want)
	}
	cfg, err := config.Load(s.App.Paths().ConfigPath())
	if err != nil || cfg.Channel != rec.Follows() {
		t.Errorf("saved channel %+v, %v; want %+v", cfg.Channel, err, rec.Follows())
	}
	return rec
}

// mainInstall is an install of the main line, run by a build of that line.
func mainInstall(t *testing.T, current, channel string) selfupdatetest.Install {
	t.Helper()
	selfupdatetest.UseLine(t, version.LineMain)
	return selfupdatetest.NewInstall(t, current, channel)
}

// gueypInstall is an experimental install of the gueyp line, run by a build of that line.
func gueypInstall(t *testing.T, current string) selfupdatetest.Install {
	t.Helper()
	selfupdatetest.UseLine(t, version.LineGueyp)
	in := selfupdatetest.NewInstall(t, current, "pre")
	data, err := os.ReadFile(in.Receipt)
	if err != nil {
		t.Fatal(err)
	}
	var rec map[string]any
	if err := json.Unmarshal(data, &rec); err != nil {
		t.Fatal(err)
	}
	rec["channel_name"], rec["line"] = version.ChannelExperimental, version.LineGueyp
	if data, err = json.Marshal(rec); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(in.Receipt, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return in
}

func TestChannelSwitches(t *testing.T) {
	main := func(name string) config.Channel { return config.Channel{Name: name, Line: version.LineMain} }
	for _, tc := range []struct {
		name, receipt, current, stable, pre string
		gueyp                               bool
		moves                               []string
		detail, latest                      string
		want                                config.Channel
	}{
		{name: "stable", receipt: "pre", current: "0.34.1-dev.1", stable: "0.35.0", moves: []string{"up"},
			detail: "v0.34.1-dev.1 -> v0.35.0", latest: "0.35.0", want: main(version.ChannelStable)},
		{name: "development", receipt: "stable", current: "0.34.0", pre: "0.35.0-dev.1", moves: []string{"down"},
			detail: "v0.34.0 -> v0.35.0-dev.1", latest: "0.35.0-dev.1", want: main(version.ChannelDevelopment)},
		{name: "experimental", receipt: "stable", current: "0.34.0", pre: "0.35.0-exp.1", moves: []string{"down", "down"},
			detail: "v0.34.0 -> v0.35.0-exp.1", latest: "0.35.0-exp.1", want: main(version.ChannelExperimental)},
		{name: "another line", current: "0.34.0-gueyp.exp.1", stable: "0.35.0", gueyp: true, moves: []string{"down"},
			detail: "switch to the main line", latest: "0.35.0", want: main(version.ChannelStable)},
		{name: "from main to the gueyp line", receipt: "stable", current: "0.35.0", pre: "0.35.0-gueyp.exp.1", moves: []string{"up", "up"},
			detail: "switch to the gueyp line", latest: "0.35.0-gueyp.exp.1", want: config.Channel{Name: version.ChannelExperimental, Line: version.LineGueyp}},
		{name: "the gueyp line's own channel", current: "0.35.0-gueyp.exp.3", pre: "0.35.0-gueyp.exp.4", gueyp: true,
			detail: "v0.35.0-gueyp.exp.3 -> v0.35.0-gueyp.exp.4", latest: "0.35.0-gueyp.exp.4", want: config.Channel{Name: version.ChannelExperimental, Line: version.LineGueyp}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			url := publish(t, tc.stable, tc.pre)
			var in selfupdatetest.Install
			if tc.gueyp {
				in = gueypInstall(t, tc.current)
			} else {
				in = mainInstall(t, tc.current, tc.receipt)
			}
			useUpdate(t, in.Options(url, tc.current))
			s := startWide(t)
			s.openChannel(tc.moves...)
			s.wait(tc.detail)
			s.Press("enter")
			s.wait("now?")
			s.confirm(apptest.Timeout)
			if out := s.AfterQuit(); !strings.Contains(out, "Start agent-config again") {
				t.Errorf("after quit:\n%s", out)
			}
			if rec := followed(t, s, in, tc.want); rec.Version != tc.latest {
				t.Errorf("receipt version %q, want %q", rec.Version, tc.latest)
			}
		})
	}
}

// branchInstall is a stable install that can build the branch of a new repository.
func branchInstall(t *testing.T, managed bool) (selfupdatetest.Install, sourcetest.Repo) {
	t.Helper()
	// The real go command: a version manager's shim would set itself up again in the sandbox.
	t.Setenv("PATH", filepath.Dir(sourcetest.GoBinary(t))+string(os.PathListSeparator)+paths.FromOS().Var("PATH"))
	repo := sourcetest.New(t)
	in := mainInstall(t, "0.34.0", "stable")
	env := paths.New(sourcetest.Env(t, filepath.Join(in.Dir, "home")), paths.Current(), nil)
	o := in.Options(noReleases(t), "0.34.0")
	o.Env = &env
	if managed {
		o = selfupdate.WithSourceRepository(o, repo.Dir)
	}
	useUpdate(t, o)
	return in, repo
}

func (s *session) typed(text string) {
	s.TM.Send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text)})
}

// askBuild enters the branch and the checkout and waits for the question about its commit.
func askBuild(t *testing.T, s *session, repo sourcetest.Repo, checkout string) {
	t.Helper()
	s.openChannel("up")
	s.wait("Enter asks for the branch")
	s.Press("enter")
	s.wait("Branch: ")
	s.typed(sourcetest.Branch)
	s.Press("enter")
	s.wait("Local checkout:")
	if checkout != "" {
		s.typed(checkout)
	}
	s.Press("enter")
	s.within(buildBound, "Build and install commit "+repo.Head(t)[:12])
}

func TestChannelBuildsABranch(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fixture install has no .exe name")
	}
	for name, managed := range map[string]bool{"checkout": false, "managed clone": true} {
		t.Run(name, func(t *testing.T) {
			in, repo := branchInstall(t, managed)
			checkout := repo.Dir
			if managed {
				checkout = ""
			}
			s := startWide(t)
			askBuild(t, s, repo, checkout)
			s.confirm(buildBound)
			if out := s.AfterQuit(); !strings.Contains(out, "Start agent-config again") {
				t.Errorf("after quit:\n%s", out)
			}
			rec := followed(t, s, in, config.Channel{Name: config.ChannelBranch, Branch: sourcetest.Branch, Checkout: checkout})
			if rec.Commit != repo.Head(t) || rec.Signature != selfupdate.SignatureUnsigned {
				t.Errorf("receipt = %+v", rec)
			}
		})
	}
}

func TestChannelBranchDeclinedByDefault(t *testing.T) {
	in, repo := branchInstall(t, false)
	s := startWide(t)
	before := s.installState(in)
	askBuild(t, s, repo, repo.Dir)
	if !strings.Contains(s.seen.String(), "Local checkout:") {
		t.Fatal("the checkout step was not seen")
	}
	s.answer("enter", "Release channel")
	s.quit()
	if out := s.AfterQuit(); strings.Contains(out, "Start agent-config") {
		t.Errorf("declining installed:\n%s", out)
	}
	if after := s.installState(in); after != before {
		t.Errorf("changed:\n%s\nwas:\n%s", after, before)
	}
}

func TestChannelBranchSteps(t *testing.T) {
	branchInstall(t, false)
	s := startWide(t)
	s.openChannel("up")
	s.wait("Enter asks for the branch")
	s.Press("enter")
	s.wait("Branch: ")
	s.typed("a b")
	s.Press("enter")
	s.wait("Not accepted:")
	s.key(tea.KeyCtrlU)
	s.typed(sourcetest.Branch)
	s.Press("enter")
	s.wait("Local checkout:")
	s.Press("esc")
	s.wait("The name of a git branch")
	s.Press("esc")
	s.wait("Release channel")
	s.Press("esc")
	s.Finish()
}

func TestChannelReceiptOnlySwitch(t *testing.T) {
	url := publish(t, "0.35.0", "")
	in := mainInstall(t, "0.35.0", "stable")
	useUpdate(t, in.Options(url, "0.35.0"))
	s := startWide(t)
	s.openChannel("down")
	s.wait("Enter follows this channel")
	s.Press("enter")
	s.wait("Now following")
	s.Press("enter")
	s.wait("development (current)")
	s.quit()
	followed(t, s, in, config.Channel{Name: version.ChannelDevelopment, Line: version.LineMain})
}

// managedExe is an executable under a package manager's folders, without a receipt.
func managedExe(t *testing.T, folders ...string) selfupdatetest.Install {
	t.Helper()
	selfupdatetest.UseLine(t, version.LineMain)
	dir := filepath.Join(append([]string{t.TempDir()}, folders...)...)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	in := selfupdatetest.Install{Dir: dir, Exe: filepath.Join(dir, "agi"), Receipt: filepath.Join(dir, selfupdate.ReceiptName)}
	if err := os.WriteFile(in.Exe, []byte(selfupdatetest.OldBinary), 0o755); err != nil {
		t.Fatal(err)
	}
	return in
}

// noBuildTools leaves only a package manager on PATH and returns its install commands.
func noBuildTools(t *testing.T) []string {
	t.Helper()
	manager, commands := "apt-get", []string{"sudo apt-get install git", "sudo apt-get install golang-go"}
	switch runtime.GOOS {
	case "darwin":
		manager, commands = "brew", []string{"brew install git", "brew install go"}
	case "windows":
		manager, commands = "winget.exe", []string{"winget install --id Git.Git -e", "winget install --id GoLang.Go -e"}
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, manager), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	return commands
}

func TestChannelUnavailable(t *testing.T) {
	receipted := func(t *testing.T) selfupdatetest.Install { return mainInstall(t, "0.34.0", "stable") }
	brew := func(t *testing.T) selfupdatetest.Install { return managedExe(t, "Caskroom", "agi") }
	scoop := func(t *testing.T) selfupdatetest.Install { return managedExe(t, "scoop", "apps", "agent-config") }
	const branchCommand = "`agent-config self-update --branch BRANCH`"
	reinstall := "--channel development"
	if runtime.GOOS == "windows" {
		reinstall = "-Channel development"
	}
	for _, tc := range []struct {
		name    string
		install func(*testing.T) selfupdatetest.Install
		moves   []string
		offline bool
		noTools bool
		want    []string
	}{
		{name: "homebrew development", install: brew, moves: []string{"down"},
			want: []string{"Homebrew, which has only stable releases", "brew uninstall --cask", reinstall}},
		{name: "homebrew branch", install: brew, moves: []string{"up"},
			want: []string{"Homebrew, which has only stable releases", branchCommand}},
		{name: "scoop development", install: scoop, moves: []string{"down"},
			want: []string{"Scoop, which has only stable releases", "scoop uninstall agent-config", reinstall}},
		{name: "scoop branch", install: scoop, moves: []string{"up"},
			want: []string{"Scoop, which has only stable releases", branchCommand}},
		{name: "no git and go", install: receipted, moves: []string{"up"}, noTools: true, want: []string{branchCommand}},
		{name: "no release", install: receipted, moves: []string{"down"},
			want: []string{"no development agi release", "once there is one, run `agent-config self-update --channel development`"}},
		{name: "offline", install: receipted, offline: true,
			want: []string{"check the connection, then run `agent-config self-update --channel stable`"}},
		{name: "gueyp line", install: receipted, moves: []string{"down", "down", "down"}, want: []string{"no stable agi release for the gueyp line", "once there is one, run `agent-config self-update --channel stable --line gueyp`"}},
		{name: "no receipt", install: func(t *testing.T) selfupdatetest.Install { return managedExe(t, "elsewhere") },
			want: []string{"reinstall with:"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			url := noReleases(t)
			if tc.offline {
				srv := front(t, url, nil)
				url = srv.URL
				srv.Close()
			}
			in := tc.install(t)
			useUpdate(t, in.Options(url, "0.34.0"))
			want := tc.want
			if tc.noTools {
				want = append(noBuildTools(t), want...)
			}
			s := startWide(t)
			before := s.installState(in)
			s.openChannel(tc.moves...)
			s.wait(append([]string{"Unavailable: "}, want...)...)
			s.Press("enter")
			s.quit()
			if after := s.installState(in); after != before {
				t.Errorf("changed:\n%s\nwas:\n%s", after, before)
			}
		})
	}
}

func TestChannelOfflineAfterTheCheck(t *testing.T) {
	srv := front(t, publish(t, "", "0.35.0-dev.1"), nil)
	in := mainInstall(t, "0.34.0", "stable")
	useUpdate(t, in.Options(srv.URL, "0.34.0"))
	s := startWide(t)
	before := s.installState(in)
	s.openChannel("down")
	s.wait("v0.34.0 -> v0.35.0-dev.1")
	srv.Close()
	s.Press("enter")
	s.wait("Cannot switch to")
	s.Press("enter")
	s.wait("Release channel")
	s.quit()
	if after := s.installState(in); after != before {
		t.Errorf("changed:\n%s\nwas:\n%s", after, before)
	}
}

func TestChannelCancelDownload(t *testing.T) {
	for _, key := range []string{"esc", "ctrl+c"} {
		t.Run(key, func(t *testing.T) {
			started := make(chan struct{})
			var once sync.Once
			srv := front(t, publish(t, "0.35.0", ""), func(r *http.Request) bool {
				if !strings.HasSuffix(r.URL.Path, ".tar.gz") {
					return false
				}
				once.Do(func() { close(started) })
				return true
			})
			in := mainInstall(t, "0.34.0", "stable")
			useUpdate(t, in.Options(srv.URL, "0.34.0"))
			s := startWide(t)
			before := s.installState(in)
			s.openChannel()
			s.wait("v0.34.0 -> v0.35.0")
			s.Press("enter")
			s.wait("now?")
			stop := s.repeat("y", started)
			select {
			case <-started:
			case <-time.After(apptest.Timeout):
				t.Error("the download did not start")
			}
			stop()
			s.Press(key)
			if key == "esc" {
				s.wait(cancelled)
				s.Press("enter")
				s.wait("Release channel")
				s.quit()
			}
			if out := s.AfterQuit(); strings.Count(out, cancelled) != 1 {
				t.Errorf("after quit:\n%s", out)
			}
			if after := s.installState(in); after != before {
				t.Errorf("changed:\n%s\nwas:\n%s", after, before)
			}
		})
	}
}

func TestChannelReasonFitsTheScreen(t *testing.T) {
	in := managedExe(t, "Caskroom", "agi")
	useUpdate(t, in.Options(noReleases(t), "0.34.0"))
	for _, accessible := range []bool{false, true} {
		s := &session{Harness: apptest.Start(t, apptest.Options{Start: open, Accessible: accessible})}
		s.openChannel("up")
		// "BRANCH`" ends the last command of the reason, and wrapping cannot split it.
		out := s.waitMore("BRANCH`", "Press enter to check again.")
		if strings.Contains(out, "more line(s)") {
			t.Errorf("accessible=%v: the reason is clipped:\n%s", accessible, out)
		}
		s.quit()
	}
}
