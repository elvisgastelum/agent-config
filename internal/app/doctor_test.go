package app_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/tiers"
)

func doctor(t *testing.T, e *env) []app.Check {
	t.Helper()
	out, err := e.a.Doctor()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func find(checks []app.Check, name string) []app.Check {
	var out []app.Check
	for _, c := range checks {
		if c.Name == name {
			out = append(out, c)
		}
	}
	return out
}

func names(checks []app.Check) []string {
	var out []string
	for _, c := range checks {
		out = append(out, c.Name)
	}
	return out
}

func TestDoctorBaseline(t *testing.T) {
	e := newEnv(t)
	// The baseline is the check list every OS shares; the Windows-only git bash check
	// has its own tests (doctor_windows_checks_test.go).
	e.a.GOOS = "linux"
	e.found["claude"] = true
	checks := doctor(t, e)
	want := []string{"claude", "opencode", "codex", "pi", "fake-before-managed", "managed files", "installed version"}
	if got := names(checks); !slices.Equal(got, want) {
		t.Fatalf("names = %v, want %v", got, want)
	}
	byName := map[string]app.Check{}
	for _, c := range checks {
		byName[c.Name] = c
	}
	if c := byName["claude"]; !c.OK || len(c.Detail) < 12 || c.Detail[:12] != "cli on PATH," {
		t.Errorf("claude = %+v", c)
	}
	for _, n := range []string{"opencode", "codex", "pi"} {
		if c := byName[n]; c.OK || c.Detail != "not installed" {
			t.Errorf("%s = %+v", n, c)
		}
	}
	if c := byName["managed files"]; !c.OK || c.Detail != "all as installed" {
		t.Errorf("managed files = %+v", c)
	}
	if c := byName["installed version"]; !c.OK || c.Detail != "all at 9.9.9" {
		t.Errorf("installed version = %+v", c)
	}
}

func TestDoctorOtherVersion(t *testing.T) {
	e := newEnv(t)
	e.a.Engine.Version = "1.0.0"
	install(t, e, cfgWith(entry("fake-skill", "", tiers.Claude)), nil)
	e.a.Engine.Version = "9.9.9"
	got := find(doctor(t, e), "installed version")
	want := "1 installed by another version (1.0.0); run `agent-config install` to bring them to 9.9.9"
	if len(got) != 1 || got[0].Detail != want {
		t.Errorf("installed version = %+v", got)
	}
}

// Re-applying an unchanged configuration clears the warning without touching the installed files.
func TestDoctorAfterReapplyWithoutChanges(t *testing.T) {
	e := newEnv(t)
	cfg := cfgWith(entry("fake-skill", "", tiers.Claude), entry("fake-skill", e.proj, tiers.Claude))
	e.a.Engine.Version = "1.0.0"
	install(t, e, cfg, nil)
	e.a.Engine.Version = "9.9.9"
	if got := find(doctor(t, e), "installed version"); len(got) != 1 || got[0].OK {
		t.Fatalf("before: %+v", got)
	}
	// An old mtime makes any rewrite visible.
	path := skillPath(e, tiers.Claude, e.proj)
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	body := read(t, path)

	if res := install(t, e, cfg, nil); res.Applied {
		t.Errorf("applied = %+v", res)
	}
	got := find(doctor(t, e), "installed version")
	if len(got) != 1 || !got[0].OK || got[0].Detail != "all at 9.9.9" {
		t.Errorf("installed version = %+v", got)
	}
	if st, err := os.Stat(path); err != nil || !st.ModTime().Equal(old) || read(t, path) != body {
		t.Errorf("project file rewritten: %v %v", st, err)
	}
}

func TestDoctorCodexMultiAgent(t *testing.T) {
	e := newEnv(t)
	put(t, filepath.Join(e.a.Paths().CodexDir(), "config.toml"), "[features]\n")
	got := find(doctor(t, e), "codex multi_agent")
	if len(got) != 1 || got[0].OK {
		t.Errorf("codex multi_agent = %+v", got)
	}
	put(t, filepath.Join(e.a.Paths().CodexDir(), "config.toml"), "[features]\nmulti_agent = true\n")
	got = find(doctor(t, e), "codex multi_agent")
	if len(got) != 1 || !got[0].OK || got[0].Detail != "enabled" {
		t.Errorf("enabled = %+v", got)
	}
}

func TestDoctorProjectHooks(t *testing.T) {
	e := newEnv(t)
	put(t, filepath.Join(e.proj, ".claude", "settings.json"),
		`{"hooks":{"PreToolUse":[{"matcher":"Read","hooks":[{"type":"command","command":"agi","args":["run","hook","x"]}]}]}}`)
	got := find(doctor(t, e), "project hooks")
	if len(got) != 1 || got[0].OK {
		t.Fatalf("without agi: %+v", got)
	}
	e.found["agi"] = true
	if got := find(doctor(t, e), "project hooks"); len(got) != 0 {
		t.Errorf("with agi: %+v", got)
	}
}

// TestDoctorProjectHooksOnceForTwoSpellings: a project reached through a symlink (the macOS
// temp dir is /var/... and /private/var/...) is checked once, not once per spelling.
func TestDoctorProjectHooksOnceForTwoSpellings(t *testing.T) {
	e := newEnv(t)
	put(t, filepath.Join(e.proj, ".claude", "settings.json"),
		`{"hooks":{"PreToolUse":[{"matcher":"Read","hooks":[{"type":"command","command":"agi","args":["run","hook","x"]}]}]}}`)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(e.proj, link); err != nil {
		t.Skipf("no symlinks: %v", err)
	}
	e.a.Cwd = link
	install(t, e, cfgWith(entry("fake-shared", e.proj, tiers.Codex)), nil)
	got := find(doctor(t, e), "project hooks")
	if len(got) != 1 || got[0].OK {
		t.Fatalf("two spellings of one project: %+v", got)
	}
}

func TestDoctorPiSubagents(t *testing.T) {
	e := newEnv(t)
	settings := filepath.Join(e.a.Paths().PiDir(), "settings.json")
	put(t, settings, `{"packages":["npm:gentle-pi"]}`)
	got := find(doctor(t, e), "pi subagents")
	want := "install a Pi subagent extension so Pi can call ladder agents"
	if len(got) != 1 || got[0].OK || got[0].Detail != want {
		t.Errorf("gentle-pi only = %+v", got)
	}
	put(t, settings, `{"packages":["npm:pi-subagents"]}`)
	got = find(doctor(t, e), "pi subagents")
	if len(got) != 1 || !got[0].OK || got[0].Detail != "subagent support found" {
		t.Errorf("pi-subagents = %+v", got)
	}
}

func TestDoctorDrift(t *testing.T) {
	e := newEnv(t)
	install(t, e, cfgWith(entry("fake-skill", "", tiers.Claude)), nil)
	put(t, skillPath(e, tiers.Claude, ""), "edited")
	got := find(doctor(t, e), "managed files")
	want := "1 changed or missing; run `agent-config install` to reapply"
	if len(got) != 1 || got[0].OK || got[0].Detail != want {
		t.Errorf("managed files = %+v", got)
	}
}

func TestRegisterCheck(t *testing.T) {
	e := newEnv(t)
	// Windows has git bash between the fake check and managed files.
	e.a.GOOS = "linux"
	checks := doctor(t, e)
	names := names(checks)
	i := slices.Index(names, "fake-before-managed")
	if i < 0 || i+1 >= len(names) || names[i+1] != "managed files" {
		t.Errorf("names = %v", names)
	}
	defer func() {
		if recover() == nil {
			t.Error("a duplicate name did not panic")
		}
	}()
	app.RegisterCheck("managed files", app.OrderManagedFiles, func(app.DoctorEnv) ([]app.Check, error) { return nil, nil })
}
