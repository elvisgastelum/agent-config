package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/hookcmd"
	"github.com/elvisgastelum/agent-config/internal/hookfixtures"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/selfupdate"
	"github.com/elvisgastelum/agent-config/internal/selfupdate/selfupdatetest"
	"github.com/elvisgastelum/agent-config/internal/startup"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// oldNames are the edits that give the hook and statusline commands their names of before `agi run`
// back: in the entries that install writes, and in the CLI.
var oldNames = map[string][2]string{
	"../hookentry/hookentry.go": {`return []string{"run", "hook", name}`, `return []string{"hook", name}`},
	"../hookcmd/statusline.go":  {"const StatusLineArg = hookentry.StatusLine", "const StatusLineArg = hookentry.OldStatusLine"},
	"root.go":                   {"if c.Core() {", "if c.Core() || reg.fromSettings {"},
	"oldnames.go":               {"if !ok || c.Core() {", "if !ok || c.Core() || registry[words[0]].fromSettings {"},
}

// buildAgi builds a real agi at ver with no default item; see buildAgiWithDefault.
func buildAgi(t *testing.T, ver string, edits map[string][2]string) string {
	t.Helper()
	return buildAgiWithDefault(t, ver, "", edits)
}

// buildAgiWithDefault builds a real agi at ver that ships item as its default ("" for none), of these
// sources with edits: for each file the text to replace and its replacement.
func buildAgiWithDefault(t *testing.T, ver, item string, edits map[string][2]string) string {
	t.Helper()
	dir := t.TempDir()
	replace := map[string]string{}
	for file, edit := range edits {
		src, err := filepath.Abs(file)
		if err != nil {
			t.Fatal(err)
		}
		code := readFile(t, src)
		if strings.Count(code, edit[0]) != 1 {
			t.Fatalf("%s does not have %q once", src, edit[0])
		}
		replace[src] = filepath.Join(dir, fmt.Sprintf("%d.go", len(replace)))
		if err := os.WriteFile(replace[src], []byte(strings.Replace(code, edit[0], edit[1], 1)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	overlay, err := json.Marshal(map[string]any{"Replace": replace})
	if err != nil {
		t.Fatal(err)
	}
	overlayFile := filepath.Join(dir, "overlay.json")
	if err := os.WriteFile(overlayFile, overlay, 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "agi")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	const pkg = "github.com/elvisgastelum/agent-config/internal/version."
	// DefaultItem is always set, so that a shipped default item does not reach this binary.
	if out, err := exec.Command("go", "build", "-overlay", overlayFile, "-ldflags", "-s -w -X "+pkg+"Version="+ver+" -X "+pkg+"Line=main -X github.com/elvisgastelum/agent-config/internal/app.DefaultItem="+item, "-o", bin, "../../cmd/agi").CombinedOutput(); err != nil {
		t.Fatalf("build agi: %v\n%s", err, out)
	}
	return bin
}

// statusCommand is the command of the status line in a Claude settings file.
func statusCommand(t *testing.T, settings string) string {
	t.Helper()
	var doc struct{ StatusLine struct{ Command string } }
	if err := json.Unmarshal([]byte(readFile(t, settings)), &doc); err != nil {
		t.Fatal(err)
	}
	return doc.StatusLine.Command
}

// guardedCalls runs the commit guard entry of a Claude settings file on recorded tool calls, one it
// lets pass and one it denies, as Claude Code does, with the agi in dir installed. The guard has to
// answer both: a command that agi does not know exits 2, which blocks every call.
func guardedCalls(t *testing.T, settings, dir string) {
	t.Helper()
	var doc struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Command string
				Args    []string
			}
		}
	}
	if err := json.Unmarshal([]byte(readFile(t, settings)), &doc); err != nil {
		t.Fatal(err)
	}
	entry := doc.Hooks["PreToolUse"][0].Hooks[0]
	t.Setenv("PATH", dir+string(os.PathListSeparator)+paths.FromOS().Var("PATH"))
	fixtures, err := hookfixtures.Dir()
	if err != nil {
		t.Fatal(err)
	}
	suite, err := hookfixtures.Load(fixtures, "commit-guard")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[bool]bool{}
	for _, c := range suite.Cases {
		if c.Hook == nil || c.Hook.ExitCode != 0 || seen[c.Hook.Stdout == ""] {
			continue
		}
		seen[c.Hook.Stdout == ""] = true
		cmd := exec.Command(entry.Command, entry.Args...)
		cmd.Stdin = strings.NewReader(c.Hook.Stdin)
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		if err := cmd.Run(); err != nil || out.String() != c.Hook.Stdout || errb.Len() > 0 {
			t.Errorf("%s: %q %q on %s: %v\nstdout: %s\nstderr: %s", settings, entry.Command, entry.Args, c.Name, err, out.String(), errb.String())
		}
	}
	if len(seen) != 2 {
		t.Fatal("no recorded call that passes, or none that is denied")
	}
}

// hookArgs is the joined arguments of every hook entry in a Claude settings file.
func hookArgs(t *testing.T, settings string) string {
	t.Helper()
	var doc struct {
		Hooks map[string][]struct {
			Hooks []struct{ Args []string }
		}
	}
	if err := json.Unmarshal([]byte(readFile(t, settings)), &doc); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, groups := range doc.Hooks {
		for _, g := range groups {
			for _, h := range g.Hooks {
				out = append(out, strings.Join(h.Args, " "))
			}
		}
	}
	return strings.Join(out, "\n")
}

// A plain update from a real agi with the old names of hook and statusline to a real one that has them
// under `agi run`: when self-update returns, the user settings, a project's and the status line have
// the new names and not the old ones, and the guards answer. The re-apply starts no update, and the
// next start of the new binary changes nothing.
func TestUpdateRewritesTheHookEntries(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fixture releases are tar.gz archives")
	}
	oldLine := version.Line
	version.Line = version.LineMain
	t.Cleanup(func() { version.Line = oldLine })
	const current, target = "0.35.0", "0.36.0"
	old := buildAgi(t, current, oldNames)
	bin := buildAgi(t, target, nil)
	home := sandbox(t)
	project := t.TempDir()
	env := paths.FromOS()
	shim := hookcmd.ShimPath(env)

	for _, args := range [][]string{
		{"install", "commit", "--runtime", "claude", "--yes"},
		{"install", "statusline", "--yes"},
		{"install", "commit", "--runtime", "claude", "--yes", "--project", project},
	} {
		if out, err := exec.Command(old, args...).CombinedOutput(); err != nil {
			t.Fatalf("agi %v: %v\n%s", args, err, out)
		}
	}
	settings := []string{filepath.Join(home, ".claude", "settings.json"), filepath.Join(project, ".claude", "settings.json")}
	for _, s := range settings {
		if got := hookArgs(t, s); got != "hook commit-guard" {
			t.Fatalf("%s before the update: %q", s, got)
		}
		guardedCalls(t, s, filepath.Dir(old))
	}
	if got := statusCommand(t, settings[0]); got != `"`+shim+`" statusline` {
		t.Fatalf("status line before the update: %q", got)
	}

	// A file the user edited is replaced, and self-update passes on where the copy is.
	edited := filepath.Join(home, ".claude", "skills", "commit", "SKILL.md")
	if err := os.WriteFile(edited, []byte(readFile(t, edited)+"my own line\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	in := selfupdatetest.NewInstall(t, current, "stable")
	o := in.Options(selfupdatetest.Serve(t, selfupdatetest.WriteRelease(t, target, readFile(t, bin), false), ""), current)
	o.Env = &env
	// An update started by the new binary itself would ask this server.
	var asked atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		http.NotFound(w, r)
	}))
	t.Cleanup(other.Close)
	t.Setenv(selfupdate.EnvBaseURL, other.URL)

	var out, errb bytes.Buffer
	r := &runner{in: bufio.NewReader(strings.NewReader("")), out: &out, err: &errb}
	cmd := newSelfUpdateCommand()
	if err := cmd.Flags().Parse([]string{"--yes"}); err != nil {
		t.Fatal(err)
	}
	if err := r.selfUpdate(context.Background(), newFlagValues(cmd), o); err != nil {
		t.Fatalf("%v\nstdout: %s\nstderr: %s", err, out.String(), errb.String())
	}
	if !strings.Contains(out.String(), "re-applied the installed items with it") || strings.Contains(errb.String(), "could not re") {
		t.Errorf("stdout: %s\nstderr: %s", out.String(), errb.String())
	}
	if !strings.Contains(errb.String(), "was edited since install; your copy was saved to") {
		t.Errorf("no note about the edited file:\n%s", errb.String())
	}
	for _, s := range settings {
		if got := hookArgs(t, s); got != "run hook commit-guard" {
			t.Errorf("%s after the update: %q", s, got)
		}
		guardedCalls(t, s, filepath.Dir(in.Exe))
	}
	if got := statusCommand(t, settings[0]); got != `"`+shim+`" run statusline` {
		t.Errorf("status line after the update: %q", got)
	}
	status := exec.Command("/bin/sh", "-c", statusCommand(t, settings[0]))
	status.Stdin = strings.NewReader(`{"model":{"display_name":"Opus"}}`)
	if out, err := status.CombinedOutput(); err != nil || !strings.Contains(string(out), "Opus") {
		t.Errorf("status line: %v\n%s", err, out)
	}
	if m, _, err := startup.ReadMarker(env); err != nil || m.Version != target {
		t.Errorf("marker = %+v, %v", m, err)
	}

	before := readFile(t, settings[0]) + readFile(t, env.StatePaths().Manifest)
	if text, err := exec.Command(in.Exe, "install", "--yes").CombinedOutput(); err != nil || strings.Contains(string(text), "after an upgrade") {
		t.Errorf("the next start: %v\n%s", err, text)
	}
	if readFile(t, settings[0])+readFile(t, env.StatePaths().Manifest) != before {
		t.Error("the next start changed the installed items")
	}
	if n := asked.Load(); n != 0 {
		t.Errorf("the new binary made %d release requests", n)
	}
}

// After an update that agi did not make itself (Homebrew, Scoop), agi install rewrites the entries of
// the version before, and so does the first other command. No entry is doubled, and uninstall leaves
// none.
func TestInstallRewritesOldEntries(t *testing.T) {
	old := buildAgi(t, "0.35.0", oldNames)
	oldVersion := version.Version
	version.Version = "0.36.0"
	t.Cleanup(func() { version.Version = oldVersion })
	for name, args := range map[string][]string{"install": {"install", "--yes"}, "another command": {"status"}} {
		t.Run(name, func(t *testing.T) {
			home := sandbox(t)
			project := t.TempDir()
			for _, args := range [][]string{
				{"install", "commit", "--runtime", "claude", "--yes"},
				{"install", "statusline", "--yes"},
				{"install", "commit", "--runtime", "claude", "--yes", "--project", project},
			} {
				if out, err := exec.Command(old, args...).CombinedOutput(); err != nil {
					t.Fatalf("agi %v: %v\n%s", args, err, out)
				}
			}
			user := filepath.Join(home, ".claude", "settings.json")
			settings := []string{user, filepath.Join(project, ".claude", "settings.json")}
			for _, s := range settings {
				if got := hookArgs(t, s); got != "hook commit-guard" {
					t.Fatalf("%s before: %q", s, got)
				}
			}
			runWant(t, 0, args...)
			for _, s := range settings {
				if got := hookArgs(t, s); got != "run hook commit-guard" {
					t.Errorf("%s = %q", s, got)
				}
			}
			if got, want := statusCommand(t, user), hookcmd.StatusLineCommand(hookcmd.ShimPath(paths.FromOS())); got != want {
				t.Errorf("status line %q, want %q", got, want)
			}
			runWant(t, 0, "uninstall", "--yes")
			for _, s := range settings {
				if exists(s) && strings.Contains(readFile(t, s), "agi") {
					t.Errorf("%s after uninstall:\n%s", s, readFile(t, s))
				}
			}
		})
	}
}

// A project's settings file with the old names came from a teammate, so this machine has no record of
// it: doctor names the command that rewrites the entry, and that command does.
func TestInstallRewritesATeammatesEntry(t *testing.T) {
	sandbox(t)
	project := t.TempDir()
	settings := filepath.Join(project, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(settings), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, []byte(`{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"agi","args":["hook","commit-guard"],"onFailure":"block"}]}]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(project)
	const problem = "runs commands that agi no longer has (agi hook commit-guard)"
	if _, out, _ := run("doctor"); !strings.Contains(out, problem) || !strings.Contains(out, "agi install commit --project ") {
		t.Errorf("doctor does not report the old entry:\n%s", out)
	}
	runWant(t, 0, "install", "commit", "--project", project, "--runtime", "claude", "--yes")
	if got := hookArgs(t, settings); got != "run hook commit-guard" {
		t.Errorf("entries = %q", got)
	}
	if _, out, _ := run("doctor"); strings.Contains(out, problem) {
		t.Errorf("doctor still reports it:\n%s", out)
	}
	runWant(t, 0, "uninstall", "commit", "--project", project, "--yes")
	if exists(settings) && strings.Contains(readFile(t, settings), "commit-guard") {
		t.Errorf("after uninstall:\n%s", readFile(t, settings))
	}
}

// A new version that knows none of the saved items has nothing to re-apply: a real agi says so
// with the exit code and text that self-update knows, and nobody is warned.
func TestUpdateWithoutKnownItemsIsClean(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fixture releases are tar.gz archives")
	}
	oldLine := version.Line
	version.Line = version.LineMain
	t.Cleanup(func() { version.Line = oldLine })
	const current, target = "0.34.0", "0.35.0"
	bin := buildAgi(t, target, nil)
	sandbox(t)
	env := paths.FromOS()
	ver := current
	if err := manifest.Save(env.StatePaths().Manifest, &manifest.Manifest{Records: []*manifest.Record{
		{Kind: manifest.KindFile, Runtime: "claude", Component: "c", Path: "/p", Label: "l", Version: &ver},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(env.ConfigPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(env.ConfigPath(), []byte(`{"catalog":[{"item":"later-item","runtimes":["claude"]}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	in := selfupdatetest.NewInstall(t, current, "stable")
	o := in.Options(selfupdatetest.Serve(t, selfupdatetest.WriteRelease(t, target, readFile(t, bin), false), ""), current)
	o.Env = &env
	res := selfupdate.Run(context.Background(), selfupdate.CheckForUpdate(context.Background(), o), o)
	if res.Err != nil || !res.Updated || res.Reapplied || res.Warning != "" {
		t.Errorf("run = %+v", res)
	}
}

// A dry run, a declined update and one refused outside a terminal start nothing.
func TestUpdateNotMadeStartsNothing(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fixture releases run a shell script")
	}
	for _, tc := range []struct {
		name, answer string
		args         []string
		tty          bool
	}{
		{"dry run", "", []string{"--dry-run", "--yes"}, false},
		{"declined", "n\n", nil, true},
		{"no terminal", "", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			oldLine := version.Line
			version.Line = version.LineMain
			t.Cleanup(func() { version.Line = oldLine })
			sandbox(t)
			env := paths.FromOS()
			a := app.New(env)
			a.Engine.Version = "0.34.0"
			cfg, err := a.LoadConfig()
			if err != nil {
				t.Fatal(err)
			}
			plan, err := a.PlanInstall(&cfg, "", app.InstallOptions{Runtimes: []string{"claude"}})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := a.Apply(cfg, plan); err != nil {
				t.Fatal(err)
			}
			ran := filepath.Join(t.TempDir(), "ran")
			script := fmt.Sprintf("#!/bin/sh\necho \"$*\" >> '%s'\necho 0.35.0\n", ran)
			in := selfupdatetest.NewInstall(t, "0.34.0", "stable")
			o := in.Options(selfupdatetest.Serve(t, selfupdatetest.WriteRelease(t, "0.35.0", script, false), ""), "0.34.0")
			o.Env = &env
			var out, errb bytes.Buffer
			r := &runner{in: bufio.NewReader(strings.NewReader(tc.answer)), out: &out, err: &errb, stdinTTY: tc.tty}
			cmd := newSelfUpdateCommand()
			if err := cmd.Flags().Parse(tc.args); err != nil {
				t.Fatal(err)
			}
			_ = r.selfUpdate(context.Background(), newFlagValues(cmd), o)
			if !strings.Contains(out.String()+errb.String(), "0.35.0") {
				t.Errorf("the update was not found:\n%s%s", out.String(), errb.String())
			}
			if _, err := os.Stat(ran); !os.IsNotExist(err) {
				t.Errorf("the new binary ran: %v", err)
			}
			if _, found, err := startup.ReadMarker(env); found || err != nil {
				t.Errorf("marker written: %v, %v", found, err)
			}
		})
	}
}

// selfUpdateTo updates an install of current to the binary next, as self-update --yes does, and
// returns the installed executable and what was written.
func selfUpdateTo(t *testing.T, next, current, target string) (exe, stdout, stderr string) {
	t.Helper()
	env := paths.FromOS()
	in := selfupdatetest.NewInstall(t, current, "stable")
	o := in.Options(selfupdatetest.Serve(t, selfupdatetest.WriteRelease(t, target, readFile(t, next), false), ""), current)
	o.Env = &env
	// Nothing listens there: the new binary finds no update of its own.
	t.Setenv(selfupdate.EnvBaseURL, "http://127.0.0.1:1")
	var out, errb bytes.Buffer
	r := &runner{in: bufio.NewReader(strings.NewReader("")), out: &out, err: &errb}
	cmd := newSelfUpdateCommand()
	if err := cmd.Flags().Parse([]string{"--yes"}); err != nil {
		t.Fatal(err)
	}
	if err := r.selfUpdate(context.Background(), newFlagValues(cmd), o); err != nil {
		t.Fatalf("%v\nstdout: %s\nstderr: %s", err, out.String(), errb.String())
	}
	return in.Exe, out.String(), errb.String()
}

// runBinary runs the agi at exe and fails unless it succeeds.
func runBinary(t *testing.T, exe string, args ...string) string {
	t.Helper()
	out, err := exec.Command(exe, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("agi %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// seedCurrent is a sandbox with ~/.claude where an agi of version current, without a default item,
// installed continue with args. It returns HOME.
func seedCurrent(t *testing.T, current string, args ...string) string {
	t.Helper()
	home := sandbox(t)
	t.Chdir(t.TempDir())
	if err := os.Mkdir(filepath.Join(home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	withDefaultItem(t, "")
	withVersion(t, current)
	runWant(t, 0, append([]string{"install", "continue", "--runtime", "claude", "--yes"}, args...)...)
	return home
}

// wantOnlyProjectItem fails unless the project's item is back, nothing was added for the user and the
// marker has version ver.
func wantOnlyProjectItem(t *testing.T, home, skill, ver string) {
	t.Helper()
	if !exists(skill) {
		t.Errorf("%s was not re-applied", skill)
	}
	if cat := savedCatalog(t, home); len(cat) != 1 || cat[0]["item"] != "continue" || cat[0]["project"] == nil {
		t.Errorf("catalog = %v", cat)
	}
	claude := filepath.Join(home, ".claude")
	if got := homeFiles(t, claude); !slices.Equal(got, []string{claude}) {
		t.Errorf("added under ~/.claude: %v", got)
	}
	if m, _, err := startup.ReadMarker(paths.FromOS()); err != nil || m.Version != ver {
		t.Errorf("marker = %+v, %v; want %s", m, err, ver)
	}
}

// wantDefaultAdded fails unless commit is saved as automatic for claude and its skill is there.
func wantDefaultAdded(t *testing.T, home string) {
	t.Helper()
	cat := savedCatalog(t, home)
	i := slices.IndexFunc(cat, func(e map[string]any) bool { return e["item"] == "commit" })
	if i < 0 || cat[i]["automatic"] != true || !reflect.DeepEqual(cat[i]["runtimes"], []any{"claude"}) {
		t.Errorf("catalog = %v", cat)
	}
	if !exists(filepath.Join(home, ".claude", "skills", "commit", "SKILL.md")) {
		t.Error("commit skill not installed")
	}
}

// Updates and restores between real binaries that ship commit as the default item: they add it only
// beside something saved at user scope, and a typed install adds it afterwards.
func TestUpdateWithDefaultItem(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fixture releases are tar.gz archives")
	}
	oldLine := version.Line
	version.Line = version.LineMain
	t.Cleanup(func() { version.Line = oldLine })
	const current, target = "0.35.0", "0.36.0"
	previous := buildAgiWithDefault(t, current, "commit", nil)
	next := buildAgiWithDefault(t, target, "commit", nil)

	t.Run("a user-scope item brings the default", func(t *testing.T) {
		home := seedCurrent(t, current)
		_, out, errs := selfUpdateTo(t, next, current, target)
		wantDefaultAdded(t, home)
		for _, note := range []string{"commit was added too", "agi uninstall commit"} {
			if n := strings.Count(out+errs, note); n != 1 {
				t.Errorf("%q shown %d times\nstdout: %s\nstderr: %s", note, n, out, errs)
			}
		}
	})

	t.Run("a project item alone does not", func(t *testing.T) {
		project := t.TempDir()
		home := seedCurrent(t, current, "--project", project)
		skill := filepath.Join(project, ".claude", "skills", "continue", "SKILL.md")
		if err := os.Remove(skill); err != nil {
			t.Fatal(err)
		}
		exe, out, errs := selfUpdateTo(t, next, current, target)
		wantOnlyProjectItem(t, home, skill, target)
		if strings.Contains(out+errs, "agi uninstall commit") {
			t.Errorf("stdout: %s\nstderr: %s", out, errs)
		}
		runBinary(t, exe, "install", "--yes")
		wantDefaultAdded(t, home)
	})

	t.Run("a restore does not either", func(t *testing.T) {
		home := sandbox(t)
		t.Chdir(t.TempDir())
		project := t.TempDir()
		if err := os.Mkdir(filepath.Join(home, ".claude"), 0o755); err != nil {
			t.Fatal(err)
		}
		in := selfupdatetest.NewInstall(t, current, "pre")
		if err := os.WriteFile(in.Exe, []byte(readFile(t, previous)), 0o755); err != nil {
			t.Fatal(err)
		}
		runBinary(t, in.Exe, "install", "continue", "--runtime", "claude", "--yes", "--project", project)

		env := paths.FromOS()
		o := in.Options(selfupdatetest.Serve(t, selfupdatetest.WriteRelease(t, target, readFile(t, next), false), ""), current)
		o.Env, o.Channel = &env, "stable"
		var out, errb bytes.Buffer
		r := &runner{in: bufio.NewReader(strings.NewReader("")), out: &out, err: &errb}
		cmd := newSelfUpdateCommand()
		if err := cmd.Flags().Parse([]string{"--yes"}); err != nil {
			t.Fatal(err)
		}
		if err := r.selfUpdate(context.Background(), newFlagValues(cmd), o); err != nil {
			t.Fatalf("%v\nstdout: %s\nstderr: %s", err, out.String(), errb.String())
		}
		skill := filepath.Join(project, ".claude", "skills", "continue", "SKILL.md")
		wantOnlyProjectItem(t, home, skill, target)

		if err := os.Remove(skill); err != nil {
			t.Fatal(err)
		}
		t.Setenv(selfupdate.EnvBaseURL, "http://127.0.0.1:1")
		text := runBinary(t, in.Exe, "self-update", "--restore", "--yes")
		if got := strings.TrimSpace(runBinary(t, in.Exe, "--version")); got != current {
			t.Fatalf("restored %s:\n%s", got, text)
		}
		wantOnlyProjectItem(t, home, skill, current)
		if strings.Contains(text, "agi uninstall commit") {
			t.Errorf("restore: %s", text)
		}
		runBinary(t, in.Exe, "install", "--yes")
		wantDefaultAdded(t, home)
	})

	t.Run("a broken config is left alone", func(t *testing.T) {
		home := seedCurrent(t, current)
		conf := paths.FromOS().ConfigPath()
		writeFile(t, conf, "{broken")
		_, out, errs := selfUpdateTo(t, next, current, target)
		if got := readFile(t, conf); got != "{broken" {
			t.Errorf("config.json = %s", got)
		}
		if exists(filepath.Join(home, ".claude", "skills", "commit")) {
			t.Error("commit was installed")
		}
		// Nothing is re-applied, and the update says nothing about the file.
		if text := out + errs; strings.Contains(text, "re-appl") || strings.Contains(text, "config.json") {
			t.Errorf("stdout: %s\nstderr: %s", out, errs)
		}
	})
}
