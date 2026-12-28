package selfupdate

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// minimumRepo is a new git repository whose committed settings are body; "" writes none.
func minimumRepo(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	cmd := exec.Command("git", "init", "-q", dir)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	if body != "" {
		file := filepath.Join(dir, ".plans", "settings.json")
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestCheckRepoMinimum(t *testing.T) {
	const needs = `{"minAgiVersion":"0.36.0"}`
	for _, tc := range []struct {
		name, running, body string
		want                []string // nil means no line
	}{
		{"met", "0.36.0", needs, nil},
		{"unmet", "0.35.0", needs, []string{"settings.json needs agi 0.36.0 or newer, and this is 0.35.0; to update, install with `"}},
		{"unset", "0.35.0", `{"tracking":"git"}`, nil},
		{"no file", "0.35.0", "", nil},
		{"unknown build", "0.30.0-dev", needs, []string{"and this build (0.30.0-dev) has no release version to compare; "}},
		{"malformed", "0.36.0", `{"minAgiVersion":"v1"}`, []string{"settings.json: minAgiVersion:"}},
		{"met beside an unknown key", "0.36.0", `{"minAgiVersion":"0.36.0","later":1}`, []string{"later: unknown field"}},
		{"unmet beside an unknown key", "0.35.0", `{"minAgiVersion":"0.36.0","later":1}`, []string{"needs agi 0.36.0 or newer"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := checkRepoMinimum(tc.running, tc.running, version.LineMain, "linux", Install{Method: MethodUnknown},
				[]string{minimumRepo(t, tc.body)}, func(p string) string { return p })
			if tc.want == nil {
				if len(got) != 0 {
					t.Fatalf("got %+v, want no line", got)
				}
				return
			}
			if len(got) != 1 || got[0].OK || got[0].Name != minimumCheckName {
				t.Fatalf("got %+v, want one warning", got)
			}
			for _, w := range tc.want {
				if !strings.Contains(got[0].Detail, w) {
					t.Errorf("detail lacks %q:\n%s", w, got[0].Detail)
				}
			}
		})
	}
}

func TestCheckRepoMinimumOncePerRepository(t *testing.T) {
	repo := minimumRepo(t, `{"minAgiVersion":"0.36.0"}`)
	sub := filepath.Join(repo, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	got := checkRepoMinimum("0.35.0", "0.35.0", version.LineMain, "linux", Install{Method: MethodUnknown},
		[]string{sub, repo, repo}, func(p string) string { return p })
	if len(got) != 1 {
		t.Fatalf("got %+v, want one line", got)
	}
}

func TestMinimumFix(t *testing.T) {
	receipt := func(r Receipt) Install {
		return Install{Method: MethodInstallSh, Executable: filepath.Join("opt", "agi"), Receipt: &r}
	}
	stable := receipt(Receipt{ChannelName: ChannelStable, Line: version.LineMain})
	brew := Install{Method: MethodHomebrew}
	for _, tc := range []struct {
		name             string
		in               Install
		goos, built, min string
		want             []string
	}{
		{"receipt stable", stable, "linux", "0.35.0", "0.36.0", []string{"to update, run `agent-config self-update`"}},
		{"receipt gueyp experimental", receipt(Receipt{ChannelName: ChannelExperimental, Line: version.LineGueyp}), "linux",
			"0.35.0-gueyp.exp.1", "0.36.0", []string{"to update, run `agent-config self-update`"}},
		{"receipt gueyp stable, gueyp exp minimum", receipt(Receipt{ChannelName: ChannelStable, Line: version.LineGueyp}), "linux",
			"0.36.0-gueyp.1", "0.37.0-gueyp.exp.1", []string{
				"to update, run `agent-config self-update`; while the gueyp line has no stable 0.37.0 release, run `agent-config self-update --channel experimental`"}},
		{"receipt stable, -exp minimum", stable, "linux", "0.35.0", "0.36.0-exp.1",
			[]string{"to update, run `agent-config self-update`; while the main line has no stable 0.36.0 release, run `agent-config self-update --channel experimental`"}},
		{"receipt experimental, -exp minimum", receipt(Receipt{ChannelName: ChannelExperimental, Line: version.LineMain}), "linux",
			"0.35.0", "0.36.0-exp.1", []string{"to update, run `agent-config self-update`"}},
		{"receipt gueyp experimental, gueyp minimum", receipt(Receipt{ChannelName: ChannelExperimental, Line: version.LineGueyp}), "linux",
			"0.35.0-gueyp.exp.1", "0.35.0-gueyp.exp.2", []string{"to update, run `agent-config self-update`"}},
		{"receipt, source build", stable, "linux", "0.30.0-dev", "0.36.0",
			[]string{"to install a release, run `curl ", "--channel stable --bin-dir 'opt'`"}},
		{"branch build", receipt(Receipt{ChannelName: ChannelStable, Line: version.LineMain, Branch: "feat/x", Commit: strings.Repeat("ab", 20)}),
			"linux", "0.35.0+branch.gabababababab", "0.36.0", []string{
				"to build the newest commit of branch feat/x from " + Repo + ", run `agent-config self-update`",
				"to go back to a signed release, run `agent-config self-update --channel stable`"}},
		{"Homebrew", brew, "darwin", "0.35.0", "0.36.0", []string{"to update, run `brew upgrade --cask " + homebrewCask + "`"}},
		{"Homebrew, -exp minimum", brew, "darwin", "0.35.0", "0.36.0-exp.1", []string{
			"to update, run `brew upgrade --cask " + homebrewCask + "`; while the main line has no stable 0.36.0 release, remove it with `brew uninstall --cask " + homebrewCask + "`, then install with `curl ",
			"--channel experimental`"}},
		{"unknown, -exp minimum", Install{Method: MethodUnknown}, "linux", "0.35.0", "0.36.0-exp.1", []string{
			"to update, install with `curl ", "--channel stable`; while the main line has no stable 0.36.0 release, install with `curl ", "--channel experimental`"}},
		{"Scoop", Install{Method: MethodScoop}, "windows", "0.35.0", "0.36.0", []string{"to update, run `scoop update " + scoopApp + "`"}},
		{"go install", Install{Method: MethodGoInstall}, "linux", "0.30.0-dev", "0.36.0",
			[]string{"to update, run `go install " + modulePath + "@latest`"}},
		{"unknown on linux", Install{Method: MethodUnknown}, "linux", "0.35.0", "0.36.0",
			[]string{"to update, install with `curl ", "install.sh | sh -s -- --channel stable`"}},
		{"unknown on windows", Install{Method: MethodUnknown}, "windows", "0.35.0", "0.36.0",
			[]string{"to update, install with `& ([scriptblock]::Create((irm ", "install.ps1))) -Channel stable`"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := minimumFix(tc.in, tc.goos, tc.built, version.LineMain, tc.min)
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("fix lacks %q:\n%s", w, got)
				}
			}
			if fallback := strings.Contains(strings.Join(tc.want, ""), "while"); strings.Contains(got, "while") != fallback {
				t.Errorf("fallback = %v, want %v:\n%s", !fallback, fallback, got)
			}
		})
	}
}

// The check reaches agi doctor. The test binary has no release version, so any minimum warns.
func TestDoctorRepoMinimum(t *testing.T) {
	home := t.TempDir()
	a := app.New(paths.New(map[string]string{"HOME": home}, paths.Posix(), func() string { return home }))
	a.Cwd = minimumRepo(t, `{"minAgiVersion":"0.36.0"}`)
	a.LookPath = func(string) (string, error) { return "", os.ErrNotExist }
	checks, err := a.Doctor()
	if err != nil {
		t.Fatal(err)
	}
	var got []app.Check
	for _, c := range checks {
		if c.Name == minimumCheckName {
			got = append(got, c)
		}
	}
	if len(got) != 1 || got[0].OK || !strings.Contains(got[0].Detail, "needs agi 0.36.0 or newer") {
		t.Fatalf("got %+v, want one warning", got)
	}
}
