package selfupdate

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sigstore/sigstore-go/pkg/testing/ca"

	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/startup"
	"github.com/elvisgastelum/agent-config/internal/verify"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// seedInstalled saves a config with one item and a manifest stamped ver, so that a switch has
// something to re-apply.
func seedInstalled(t *testing.T, env paths.Paths, ver string) {
	t.Helper()
	seedManifest(t, env, ver)
	if err := os.MkdirAll(filepath.Dir(env.ConfigPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(env.ConfigPath(), []byte(`{"catalog":[{"item":"some-item","runtimes":["claude"]}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
}

// reapplyScript is an agi that prints ver, and writes its re-apply arguments, HOME and the marker
// it starts from to $HOME/ran before it leaves with code.
func reapplyScript(ver string, code int) string {
	return "#!/bin/sh\nif [ \"$1\" = --version ]; then echo " + ver + "; exit 0; fi\n" +
		"{ echo \"$*\"; echo \"$HOME\"; cat \"$HOME/.local/state/agent-config/" + startup.MarkerFile + "\"; } > \"$HOME/ran\"\n" +
		"echo working; echo 'error: disk full' >&2\nexit " + strconv.Itoa(code) + "\n"
}

func marker(t *testing.T, env paths.Paths) string {
	t.Helper()
	m, _, err := startup.ReadMarker(env)
	if err != nil {
		t.Fatal(err)
	}
	return m.Version
}

// An explicit switch installs an older version, of the same line with --force and of another line
// without it, and has the new binary re-apply before it returns.
func TestSwitchToAnOlderVersionReapplies(t *testing.T) {
	skipWindows(t)
	for _, tc := range []struct {
		name, line, current string
		opts                Options
		summary             string
	}{
		{"same line", version.LineMain, "0.35.0-dev.3", Options{Channel: ChannelStable, Force: true}, "downgrade available: v0.35.0-dev.3 -> v0.34.0"},
		{"other line", version.LineGueyp, "0.35.0-gueyp.exp.3", Options{Line: version.LineMain, Channel: ChannelStable}, "switch to the main line: v0.35.0-gueyp.exp.3 -> v0.34.0 (stable"},
		{"gueyp line", version.LineMain, "0.35.0", Options{Line: version.LineGueyp, Channel: ChannelExperimental}, "switch to the gueyp line: v0.35.0 -> v0.35.0-gueyp.exp.1 (experimental"},
		{"same gueyp line", version.LineGueyp, "0.35.0-gueyp.exp.3", Options{Channel: ChannelExperimental, Force: true}, "downgrade available: v0.35.0-gueyp.exp.3 -> v0.35.0-gueyp.exp.1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target, signer, wantLine, wantChannel := "0.34.0", verify.IdentityStable, version.LineMain, ChannelStable
			if tc.opts.Channel == ChannelExperimental {
				target, signer, wantLine, wantChannel = "0.35.0-gueyp.exp.1", verify.IdentityGueyp, version.LineGueyp, ChannelExperimental
			}
			url := newWorld(t, &relSpec{version: target, signer: signer, script: reapplyScript(target, 0)}, nil)
			in := newInstall(t, tc.current, ChannelPre)
			o := in.options(url)
			o.line, o.Line, o.Channel, o.Force = tc.line, tc.opts.Line, tc.opts.Channel, tc.opts.Force
			seedInstalled(t, *o.Env, tc.current)
			if err := startup.WriteMarker(*o.Env, tc.current); err != nil {
				t.Fatal(err)
			}
			var steps []Step
			o.Progress = func(p Progress) { steps = append(steps, p.Step) }
			c := CheckForUpdate(context.Background(), o)
			if !c.Updatable || !c.Available || !strings.HasPrefix(c.Summary(), tc.summary) {
				t.Fatalf("check = %+v, summary %q", c, c.Summary())
			}
			res := Run(context.Background(), c, o)
			if res.Err != nil || !res.Updated || !res.Reapplied || res.Warning != "" {
				t.Fatalf("run = %+v", res)
			}
			if steps[len(steps)-1] != StepReapply {
				t.Errorf("steps = %v", steps)
			}
			// It ran in the environment of the options, with the marker pinned below its version, so
			// that an interrupted switch is retried by the next start.
			want := "install --yes\n" + o.Env.Home() + "\n" + `{"format":1,"version":"` + version.FirstGoVersion + `","tried":true}` + "\n"
			if got := readFile(t, filepath.Join(o.Env.Home(), "ran")); got != want {
				t.Errorf("re-apply saw %q, want %q", got, want)
			}
			// The marker holds the installed version, or its next update would skip its re-apply.
			if got := marker(t, *o.Env); got != target {
				t.Errorf("marker = %q", got)
			}
			r, err := ReadReceipt(in.receipt)
			if err != nil || r.Line != wantLine || r.ChannelName != wantChannel || r.Version != target {
				t.Errorf("receipt = %+v, %v", r, err)
			}
		})
	}
}

func TestFailedReapplyKeepsTheNewBinary(t *testing.T) {
	skipWindows(t)
	url := newWorld(t, &relSpec{version: "0.34.0", script: reapplyScript("0.34.0", 1)}, nil)
	in := newInstall(t, "0.35.0-gueyp.exp.3", ChannelPre)
	o := in.options(url)
	o.line, o.Line, o.Channel = version.LineGueyp, version.LineMain, ChannelStable
	seedInstalled(t, *o.Env, in.rec.Version)
	res := Run(context.Background(), CheckForUpdate(context.Background(), o), o)
	if res.Err != nil || !res.Updated || res.Reapplied || res.Version != "0.34.0" {
		t.Fatalf("run = %+v", res)
	}
	for _, want := range []string{
		"v0.34.0 is installed, but it could not re-apply the installed items, which may still match v0.35.0-gueyp.exp.3",
		"exit status 1", "error: disk full", "run `agent-config install` to re-apply them",
	} {
		if !strings.Contains(res.Warning, want) {
			t.Errorf("warning lacks %q: %s", want, res.Warning)
		}
	}
	if got := readFile(t, in.exe); !strings.Contains(got, "0.34.0") {
		t.Errorf("agi = %q", got)
	}
	if got := marker(t, *o.Env); got != version.FirstGoVersion {
		t.Errorf("marker = %q, want one that the next start of v0.34.0 re-applies over", got)
	}
}

// Every replaced binary re-applies the installed items once; nothing installed, or a
// configuration that cannot be read, runs nothing.
func TestReapplyRunsAfterEveryUpdateWithItems(t *testing.T) {
	skipWindows(t)
	for _, tc := range []struct {
		name, line, current, target, channel string
		force                                bool
		config                               string // replaces the seeded one; "-" seeds nothing
		want                                 int
	}{
		{"plain update", version.LineMain, "0.33.0", "0.34.0", "", false, "", 1},
		{"same channel by flag", version.LineMain, "0.33.0", "0.34.0", ChannelDevelopment, false, "", 1},
		{"newer version of another channel", version.LineMain, "0.33.0", "0.34.0", ChannelStable, false, "", 1},
		{"same version with force", version.LineMain, "0.34.0", "0.34.0", "", true, "", 1},
		{"gueyp development to stable", version.LineGueyp, "0.35.0-gueyp.dev.3", "0.35.0-gueyp.1", "", false, "", 1},
		{"nothing installed", version.LineMain, "0.33.0", "0.34.0", "", false, "-", 0},
		{"config not JSON", version.LineMain, "0.33.0", "0.34.0", "", false, "not json", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			signer := verify.IdentityStable
			if tc.line == version.LineGueyp {
				signer = verify.IdentityGueyp
			}
			in := newInstall(t, tc.current, ChannelPre)
			o := in.options(newWorld(t, &relSpec{version: tc.target, signer: signer}, nil))
			o.line, o.Channel, o.Force = tc.line, tc.channel, tc.force
			if tc.config != "-" {
				seedInstalled(t, *o.Env, tc.current)
			}
			if tc.config != "" && tc.config != "-" {
				if err := os.WriteFile(o.Env.ConfigPath(), []byte(tc.config), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			ran := 0
			o.reapply = func(context.Context, string) ([]string, error) { ran++; return nil, nil }
			res := Run(context.Background(), CheckForUpdate(context.Background(), o), o)
			if res.Err != nil || !res.Updated || res.Version != tc.target || ran != tc.want || res.Reapplied != (tc.want == 1) || res.Warning != "" {
				t.Fatalf("ran = %d, run = %+v", ran, res)
			}
			if tc.want == 1 {
				if got := marker(t, *o.Env); got != tc.target {
					t.Errorf("marker = %q", got)
				}
			} else if _, err := os.Stat(startup.MarkerPath(*o.Env)); !os.IsNotExist(err) {
				t.Errorf("marker written: %v", err)
			}
		})
	}
}

// A new binary that knows none of the saved items is no failure; any other exit 2 is.
func TestReapplyWithNothingToInstall(t *testing.T) {
	skipWindows(t)
	for _, tc := range []struct {
		name, stderr, marker string
		warns                bool
	}{
		{"nothing to install", "error: nothing to install yet; add a catalog item", "0.34.0", false},
		{"other usage error", "error: unknown flag", version.FirstGoVersion, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			script := "#!/bin/sh\nif [ \"$1\" = --version ]; then echo 0.34.0; exit 0; fi\n" +
				"echo '" + tc.stderr + "' >&2\nexit 2\n"
			in := newInstall(t, "0.33.0", ChannelStable)
			o := in.options(newWorld(t, &relSpec{version: "0.34.0", script: script}, nil))
			seedInstalled(t, *o.Env, "0.33.0")
			res := Run(context.Background(), CheckForUpdate(context.Background(), o), o)
			if res.Err != nil || !res.Updated || res.Reapplied || (res.Warning != "") != tc.warns {
				t.Fatalf("run = %+v", res)
			}
			if tc.warns && !strings.Contains(res.Warning, tc.stderr) {
				t.Errorf("warning = %q", res.Warning)
			}
			if got := marker(t, *o.Env); got != tc.marker {
				t.Errorf("marker = %q, want %q", got, tc.marker)
			}
		})
	}
}

// The download is checked against the signer of the target line, never the running one's.
func TestSwitchTrustsOnlyTheTargetLine(t *testing.T) {
	skipWindows(t)
	for _, tc := range []struct{ running, current, target, version, channel, signer string }{
		{version.LineGueyp, "0.35.0-gueyp.exp.3", version.LineMain, "0.34.0", ChannelStable, verify.IdentityStable},
		{version.LineMain, "0.35.0", version.LineGueyp, "0.35.0-gueyp.exp.1", ChannelExperimental, verify.IdentityGueyp},
	} {
		for _, signer := range []string{verify.IdentityStable, verify.IdentityNext, verify.IdentityGueyp} {
			in := newInstall(t, tc.current, ChannelPre)
			o := in.options(newWorld(t, &relSpec{version: tc.version, signer: signer}, nil))
			o.line, o.Line, o.Channel = tc.running, tc.target, tc.channel
			before := snapshot(t, in.dir)
			res := Run(context.Background(), CheckForUpdate(context.Background(), o), o)
			if signer == tc.signer {
				if res.Err != nil || !res.Updated {
					t.Errorf("to %s, %s: run = %+v", tc.target, signer, res)
				}
				continue
			}
			if res.Err == nil || res.Updated || !strings.Contains(res.Message, "verification failed") {
				t.Errorf("to %s, %s: run = %+v", tc.target, signer, res)
			}
			sameSnapshot(t, before, snapshot(t, in.dir))
		}
	}
}

// The Sigstore verifier of agi itself is asked about the target line too.
func TestSigstoreVerifierUsesTheTargetLine(t *testing.T) {
	vs, err := ca.NewVirtualSigstore()
	if err != nil {
		t.Fatal(err)
	}
	o := Options{line: version.LineGueyp, Line: version.LineMain, TrustedMaterial: vs}
	if _, err := o.sigstoreVerifier(nil, nil, []string{verify.IdentityGueyp}); !errors.Is(err, verify.ErrIdentityNotAllowed) {
		t.Errorf("gueyp signer: %v", err)
	}
	if _, err := o.sigstoreVerifier(nil, nil, []string{verify.IdentityStable}); !errors.Is(err, verify.ErrMissingBundle) {
		t.Errorf("main signer: %v", err)
	}
}

func TestSwitchRefusesTargetsBelowTheMinimum(t *testing.T) {
	skipWindows(t)
	const noMinimum = "line without a minimum"
	for _, tc := range []struct {
		name, line, current, target string
		opts                        Options
		want                        string
	}{
		{"other line", version.LineGueyp, "0.32.0-gueyp.exp.1", "0.32.0", Options{Line: version.LineMain, Channel: ChannelStable},
			"v0.32.0 is older than v0.33.0, the first release of the main line that keeps the settings it does not know, so switching to it could lose saved settings; stay on v0.32.0-gueyp.exp.1"},
		{"downgrade", version.LineMain, "0.34.0", "0.32.0", Options{Force: true}, "v0.32.0 is older than v0.33.0"},
		{"pre-release of the minimum", version.LineMain, "0.34.0", "0.33.0-dev.9", Options{Channel: ChannelDevelopment, Force: true}, "v0.33.0-dev.9 is older than v0.33.0"},
		{"gueyp line", version.LineMain, "0.34.0", "0.31.1-gueyp.exp.1", Options{Line: version.LineGueyp, Channel: ChannelExperimental},
			"v0.31.1-gueyp.exp.1 is older than v0.35.0-gueyp.exp.1, the first release of the gueyp line that keeps the settings"},
		{"downgrade on the gueyp line", version.LineGueyp, "0.35.0-gueyp.exp.2", "0.31.1-gueyp.exp.1", Options{Channel: ChannelExperimental, Force: true},
			"v0.31.1-gueyp.exp.1 is older than v0.35.0-gueyp.exp.1"},
		{noMinimum, version.LineMain, "0.34.0", "0.99.0-gueyp.exp.1", Options{Line: version.LineGueyp, Channel: ChannelExperimental},
			"no release of the gueyp line keeps the settings it does not know yet"},
		{noMinimum + " or a release of the channel", version.LineMain, "0.34.0", "0.99.0-gueyp.exp.1", Options{Line: version.LineGueyp},
			"no release of the gueyp line keeps the settings it does not know yet"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if strings.HasPrefix(tc.name, noMinimum) {
				t.Cleanup(version.SetMinSwitchVersion(tc.opts.Line, ""))
			}
			in := newInstall(t, tc.current, ChannelStable)
			signer := verify.IdentityStable
			if strings.Contains(tc.target, "gueyp") {
				signer = verify.IdentityGueyp
			}
			o := in.options(newWorld(t, &relSpec{version: tc.target, signer: signer}, nil))
			o.line, o.Line, o.Channel, o.Force = tc.line, tc.opts.Line, tc.opts.Channel, tc.opts.Force
			before := snapshot(t, in.dir)
			c := CheckForUpdate(context.Background(), o)
			if c.Updatable || c.Available || c.NeedsRun() || !strings.Contains(c.Summary(), tc.want) {
				t.Fatalf("check = %+v\nsummary %q, want %q", c, c.Summary(), tc.want)
			}
			// Run refuses a hand-built check too.
			c.Updatable, c.Available = true, true
			c.Latest, c.Repo, c.Asset = tc.target, Repo, assetName(tc.target, o.goos(), o.goarch())
			if res := Run(context.Background(), c, o); res.Err == nil || !strings.Contains(res.Message, tc.want) {
				t.Errorf("run = %+v", res)
			}
			sameSnapshot(t, before, snapshot(t, in.dir))
		})
	}
	// Moving forward in the line is no switch: the minimum does not apply.
	in := newInstall(t, "0.30.0-gueyp.exp.1", ChannelPre)
	o := in.options(newWorld(t, &relSpec{version: "0.31.0-gueyp.exp.1", signer: verify.IdentityGueyp}, nil))
	o.line, o.Channel = version.LineGueyp, ChannelExperimental
	if c := CheckForUpdate(context.Background(), o); !c.Available {
		t.Errorf("update in the line: %+v", c)
	}
}

// A line given by flag that the binary already has corrects a receipt that names another one.
func TestLineFlagOfTheRunningLine(t *testing.T) {
	in := newInstall(t, "0.34.0", ChannelStable)
	rec := in.rec
	rec.follow(version.LineGueyp, ChannelStable)
	if err := writeReceipt(in.receipt, rec); err != nil {
		t.Fatal(err)
	}
	o := in.options(newWorld(t, spec("0.34.0"), nil))
	o.Line = version.LineMain
	c := CheckForUpdate(context.Background(), o)
	if c.LineChanged || c.Available || !c.NeedsRun() {
		t.Fatalf("check = %+v", c)
	}
	if res := Run(context.Background(), c, o); res.Err != nil || res.Updated {
		t.Fatalf("run = %+v", res)
	}
	if r, err := ReadReceipt(in.receipt); err != nil || r.Line != version.LineMain {
		t.Errorf("receipt = %+v, %v", r, err)
	}
	o.Line = "nope"
	if c := CheckForUpdate(context.Background(), o); c.Updatable || !strings.Contains(c.Reason, `unknown release line "nope" (want main or gueyp)`) {
		t.Errorf("check = %+v", c)
	}
}

func TestSwitchOnAPackageManagerInstall(t *testing.T) {
	// Detect resolves symlinks, and the temp dir is behind one on macOS.
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	env := paths.New(map[string]string{"HOME": root}, paths.Posix(), nil)
	brew := filepath.Join(root, "Cellar", "agent-config", "1", "bin", "agi")
	goBin := filepath.Join(root, "go", "bin", "agi")
	odd := filepath.Join(root, "odd", "Cellar", "agi") // beside a receipt that cannot be read
	for _, exe := range []string{brew, goBin, odd} {
		if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(exe, []byte(oldBinary), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(odd), ReceiptName), []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	const raw = "https://raw.githubusercontent.com/elvisgastelum/agent-config/"
	for _, tc := range []struct {
		exe, goos, channel, line string
		want                     []string // nil means the manager's own upgrade command
	}{
		{brew, "linux", ChannelStable, version.LineMain, nil},
		{brew, "linux", "", "", nil},
		{brew, "linux", ChannelDevelopment, "", []string{"Homebrew", "`brew uninstall --cask elvisgastelum/tap/agent-config`", "curl -fsSL " + raw + "main/install.sh | sh -s -- --channel development"}},
		{brew, "linux", "", version.LineGueyp, []string{"Homebrew", "`brew uninstall --cask elvisgastelum/tap/agent-config`", "curl -fsSL " + raw + "gueyp/install.sh | sh -s -- --channel experimental"}},
		{odd, "linux", ChannelStable, "", nil},
		{odd, "linux", ChannelDevelopment, "", []string{"the install receipt cannot be used", "main/install.sh | sh -s -- --channel development"}},
		{goBin, "windows", ChannelExperimental, "", []string{"go install", "irm " + raw + "main/install.ps1))) -Channel experimental"}},
	} {
		c := CheckForUpdate(context.Background(), Options{Executable: tc.exe, Current: "0.34.0", Channel: tc.channel, Line: tc.line,
			BaseURL: "http://127.0.0.1:1", Env: &env, GOOS: tc.goos})
		if !c.PackageManaged() || c.Updatable || c.Refused() != (tc.want != nil) {
			t.Errorf("%+v: check = %+v", tc, c)
		}
		want := tc.want
		if want == nil {
			want = []string{"brew upgrade --cask"}
		}
		for _, w := range want {
			if !strings.Contains(c.Summary(), w) {
				t.Errorf("summary lacks %q: %s", w, c.Summary())
			}
		}
	}
}

// Both lines publish in one repository: the newest release of a line may be pages deep.
func TestResolveReadsFurtherPages(t *testing.T) {
	var tags []string
	for i := 250; i > 0; i-- {
		tags = append(tags, "v0.40.0-gueyp.exp."+strconv.Itoa(i))
	}
	tags = append(tags, "v0.35.0-dev.2", "v0.34.0", "v0.33.0")
	var pages []string
	endless := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		pages = append(pages, r.URL.Query().Get("page"))
		if endless {
			page = 1
		}
		list := []map[string]any{}
		for _, tag := range tags[min((page-1)*listingPageSize, len(tags)):min(page*listingPageSize, len(tags))] {
			list = append(list, map[string]any{"tag_name": tag})
		}
		_ = json.NewEncoder(w).Encode(list)
	}))
	t.Cleanup(srv.Close)
	s, err := newSource(srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		line, channel, want string
		pages               []string
	}{
		{version.LineGueyp, ChannelExperimental, "0.40.0-gueyp.exp.250", []string{"1"}},
		{version.LineMain, ChannelStable, "0.34.0", []string{"1", "2", "3"}},
		{version.LineMain, ChannelDevelopment, "0.35.0-dev.2", []string{"1", "2", "3"}},
		{version.LineMain, ChannelExperimental, "0.34.0", []string{"1", "2", "3"}},
	} {
		pages = nil
		got, _, err := s.resolve(context.Background(), tc.line, tc.channel)
		if err != nil || got != tc.want || !slices.Equal(pages, tc.pages) {
			t.Errorf("%s %s = %q, %v from pages %v; want %s from %v", tc.line, tc.channel, got, err, pages, tc.want, tc.pages)
		}
	}
	pages, endless = nil, true
	if _, _, err := s.resolve(context.Background(), version.LineMain, ChannelStable); !errors.Is(err, errNoStable) || len(pages) != maxListingPages {
		t.Errorf("endless listing: %v after %d pages", err, len(pages))
	}
}

func TestReapplyNotes(t *testing.T) {
	out := "agent-config: ~/a.md was edited since install; your copy was saved to ~/a.md.bak\r\n" +
		"agent-config: warning: start-up re-apply failed: disk full; it runs again on the next start\n" +
		"create  agent  ~/note a\n\nnote ~/b.md was edited\nApplied 1 change(s).\n"
	want := []string{"~/a.md was edited since install; your copy was saved to ~/a.md.bak", "~/b.md was edited"}
	if got := reapplyNotes(out); !slices.Equal(got, want) {
		t.Errorf("notes = %q, want %q", got, want)
	}
}

// The start-up re-apply and install can say the same note.
func TestReapplyNotesOnce(t *testing.T) {
	want := []string{"X"}
	if got := reapplyNotes("agent-config: X\nnote X\n"); !slices.Equal(got, want) {
		t.Errorf("notes = %q, want %q", got, want)
	}
}
