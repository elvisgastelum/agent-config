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
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/selfupdate"
	"github.com/elvisgastelum/agent-config/internal/selfupdate/selfupdatetest"
	"github.com/elvisgastelum/agent-config/internal/startup"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// buildRenamedAgi builds a real agi at ver whose hook entries run `agi renamed hook <name>`, by
// overlaying the one function that names their arguments.
func buildRenamedAgi(t *testing.T, ver string) string {
	t.Helper()
	src, err := filepath.Abs("../hookcmd/hookcmd.go")
	if err != nil {
		t.Fatal(err)
	}
	const decl = "func Args(name string) []string {"
	code := readFile(t, src)
	if strings.Count(code, decl) != 1 {
		t.Fatalf("%s has no %q", src, decl)
	}
	dir := t.TempDir()
	changed := filepath.Join(dir, "hookcmd.go")
	code = strings.Replace(code, decl, "func Args(name string) []string { return append([]string{\"renamed\"}, oldArgs(name)...) }\n\nfunc oldArgs(name string) []string {", 1)
	if err := os.WriteFile(changed, []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	overlay, err := json.Marshal(map[string]any{"Replace": map[string]string{src: changed}})
	if err != nil {
		t.Fatal(err)
	}
	overlayFile := filepath.Join(dir, "overlay.json")
	if err := os.WriteFile(overlayFile, overlay, 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "agi")
	const pkg = "github.com/elvisgastelum/agent-config/internal/version."
	if out, err := exec.Command("go", "build", "-overlay", overlayFile, "-ldflags", "-s -w -X "+pkg+"Version="+ver+" -X "+pkg+"Line=main", "-o", bin, "../../cmd/agi").CombinedOutput(); err != nil {
		t.Fatalf("build agi: %v\n%s", err, out)
	}
	return bin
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

// A plain update to a real agi that writes another hook entry leaves that entry, and not the old
// one, in the user settings and in a project's when self-update returns. The re-apply starts no
// update, and the next start of the new binary changes nothing.
func TestUpdateRewritesTheHookEntries(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fixture releases are tar.gz archives")
	}
	oldLine := version.Line
	version.Line = version.LineMain
	t.Cleanup(func() { version.Line = oldLine })
	const current, target = "0.34.0", "0.35.0"
	bin := buildRenamedAgi(t, target)
	home := sandbox(t)
	project := t.TempDir()
	env := paths.FromOS()

	a := app.New(env)
	a.Engine.Version = current
	for _, p := range []*string{nil, &project} {
		cfg, err := a.LoadConfig()
		if err != nil {
			t.Fatal(err)
		}
		plan, err := a.PlanInstall(&cfg, "commit", app.InstallOptions{Runtimes: []string{"claude"}, Project: p})
		if err != nil {
			t.Fatal(err)
		}
		if res, err := a.Apply(cfg, plan); err != nil || len(res.Errors) > 0 {
			t.Fatalf("apply: %v %v", err, res.Errors)
		}
	}
	settings := []string{filepath.Join(home, ".claude", "settings.json"), filepath.Join(project, ".claude", "settings.json")}
	for _, s := range settings {
		if got := hookArgs(t, s); got != "hook commit-guard" {
			t.Fatalf("%s before the update: %q", s, got)
		}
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
		if got := hookArgs(t, s); got != "renamed hook commit-guard" {
			t.Errorf("%s after the update: %q", s, got)
		}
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
	bin := buildRenamedAgi(t, target)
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
