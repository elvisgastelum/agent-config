package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/manifest"
	"github.com/elvisgastelum/agent-config/internal/paths"
	"github.com/elvisgastelum/agent-config/internal/selfupdate"
	"github.com/elvisgastelum/agent-config/internal/selfupdate/selfupdatetest"
	"github.com/elvisgastelum/agent-config/internal/version"
)

func TestSelfUpdateRestoreUsage(t *testing.T) {
	contentEnv(t)
	t.Setenv("GOBIN", "")
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"self-update", "--restore", "--channel", "stable"}, "--restore and --channel cannot be used together"},
		{[]string{"self-update", "--restore", "--line", "main"}, "--restore and --line cannot be used together"},
		{[]string{"self-update", "--restore", "--pre"}, "--restore and --pre cannot be used together"},
		{[]string{"self-update", "--restore", "--stable"}, "--restore and --stable cannot be used together"},
		{[]string{"self-update", "--restore", "--force"}, "--restore and --force cannot be used together"},
		{[]string{"install", "--restore"}, "--restore only applies to self-update"},
		{[]string{"run", "delegate", "read", "--restore", "task"}, "--restore does not apply to run delegate"},
	} {
		t.Setenv("AGENT_CONFIG_DELEGATED", "")
		if code, _, errs := run(tc.args...); code != ExitUsage || !strings.Contains(errs, tc.want) {
			t.Errorf("%v: code=%d stderr=%q, want %q", tc.args, code, errs, tc.want)
		}
	}
	// This test binary has no receipt.
	code, out, _ := run("self-update", "--restore", "--json")
	var doc struct {
		Restore  struct{ Restorable bool }
		Restored bool
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil || code != ExitFailure || doc.Restored || doc.Restore.Restorable {
		t.Errorf("code=%d %v: %s", code, err, out)
	}
}

// withoutContinue is a build overlay for an agi that lacks the continue item.
func withoutContinue(t *testing.T) string {
	t.Helper()
	files, err := filepath.Glob("../items/all/*.go")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	replace := map[string]string{}
	for _, f := range files {
		var kept []string
		cut := false
		for _, line := range strings.Split(readFile(t, f), "\n") {
			if strings.Contains(line, `internal/items/continue"`) {
				cut = true
				continue
			}
			kept = append(kept, line)
		}
		if !cut {
			continue
		}
		src, err := filepath.Abs(f)
		if err != nil {
			t.Fatal(err)
		}
		replace[src] = filepath.Join(dir, filepath.Base(f))
		if err := os.WriteFile(replace[src], []byte(strings.Join(kept, "\n")), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if len(replace) != 1 {
		t.Fatalf("%d files import the continue item", len(replace))
	}
	overlay, err := json.Marshal(map[string]any{"Replace": replace})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "overlay.json")
	if err := os.WriteFile(file, overlay, 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func parsed(t *testing.T, text string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// recordsText is the records without the fields that say when they were written.
func recordsText(t *testing.T, file string) string {
	t.Helper()
	var doc struct{ Records []map[string]any }
	if err := json.Unmarshal([]byte(readFile(t, file)), &doc); err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, r := range doc.Records {
		for _, f := range manifest.VolatileRecordFields() {
			delete(r, f)
		}
		b, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, string(b))
	}
	slices.Sort(lines)
	return strings.Join(lines, "\n")
}

// Two real versions: a switch to one that writes another hook entry, then --restore. The previous
// binary, config and records are back, and so is the old hook entry, in the user settings and in a
// project's. Doctor sees no channel mismatch.
func TestSwitchThenRestore(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the fixture releases are tar.gz archives")
	}
	oldLine := version.Line
	version.Line = version.LineMain
	t.Cleanup(func() { version.Line = oldLine })
	const current, target = "0.34.0", "0.35.0"
	old := filepath.Join(t.TempDir(), "agi")
	const pkg = "github.com/elvisgastelum/agent-config/internal/version."
	// The old version does not know the continue item yet.
	if out, err := exec.Command("go", "build", "-overlay", withoutContinue(t), "-ldflags", "-s -w -X "+pkg+"Version="+current+" -X "+pkg+"Line=main", "-o", old, "../../cmd/agi").CombinedOutput(); err != nil {
		t.Fatalf("build agi: %v\n%s", err, out)
	}
	renamed := buildRenamedAgi(t, target)
	home := sandbox(t)
	project := t.TempDir()
	env := paths.FromOS()

	in := selfupdatetest.NewInstall(t, current, "pre")
	if err := os.WriteFile(in.Exe, []byte(readFile(t, old)), 0o755); err != nil {
		t.Fatal(err)
	}
	agi := func(args ...string) string {
		t.Helper()
		out, err := exec.Command(in.Exe, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("agi %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	agi("install", "commit", "--runtime", "claude", "--yes")
	agi("install", "commit", "--runtime", "claude", "--yes", "--project", project)
	settings := []string{filepath.Join(home, ".claude", "settings.json"), filepath.Join(project, ".claude", "settings.json")}
	files := append([]string{in.Exe, in.Receipt, env.ConfigPath()}, settings...)
	before := map[string]string{}
	for _, f := range files {
		before[f] = readFile(t, f)
	}
	records := recordsText(t, env.StatePaths().Manifest)

	o := in.Options(selfupdatetest.Serve(t, selfupdatetest.WriteRelease(t, target, readFile(t, renamed), false), ""), current)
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
	for _, s := range settings {
		if got := hookArgs(t, s); got != "renamed hook commit-guard" {
			t.Fatalf("%s after the switch: %q", s, got)
		}
	}
	for _, f := range files {
		if readFile(t, f) == before[f] {
			t.Fatalf("the switch did not change %s", f)
		}
	}

	// An item that only the new version knows.
	later := filepath.Join(home, ".claude", "skills", "continue", "SKILL.md")
	agi("install", "continue", "--runtime", "claude", "--yes")
	if !exists(later) {
		t.Fatalf("%s was not installed", later)
	}

	// Nothing listens there: a restore downloads nothing.
	t.Setenv(selfupdate.EnvBaseURL, "http://127.0.0.1:1")
	if got := agi("self-update", "--restore", "--dry-run"); !strings.Contains(got, "restore v"+current) {
		t.Errorf("dry run: %s", got)
	}
	if got := strings.TrimSpace(agi("--version")); got != target {
		t.Fatalf("a dry run restored %s", got)
	}
	if text, err := exec.Command(in.Exe, "self-update", "--restore").CombinedOutput(); err == nil || !strings.Contains(string(text), "refusing to restore without --yes") {
		t.Errorf("without --yes: %v\n%s", err, text)
	}
	var doc struct {
		Restored, Reapplied bool
		Version             string
	}
	text, err := exec.Command(in.Exe, "self-update", "--restore", "--yes", "--json").Output()
	if err != nil {
		t.Fatalf("restore: %v\n%s", err, text)
	}
	if err := json.Unmarshal(text, &doc); err != nil || !doc.Restored || !doc.Reapplied || doc.Version != current {
		t.Errorf("%v: %s", err, text)
	}
	for _, f := range files {
		if slices.Contains(settings, f) {
			// Only the layout of the entry that was written again differs.
			if !reflect.DeepEqual(parsed(t, readFile(t, f)), parsed(t, before[f])) {
				t.Errorf("%s = %s\nwant %s", f, readFile(t, f), before[f])
			}
			continue
		}
		if got := readFile(t, f); got != before[f] {
			if f == in.Exe {
				got, before[f] = "another binary", "the previous one"
			}
			t.Errorf("%s = %s\nwant %s", f, got, before[f])
		}
	}
	for _, s := range settings {
		if got := hookArgs(t, s); got != "hook commit-guard" {
			t.Errorf("%s after the restore: %q", s, got)
		}
	}
	if exists(later) {
		t.Errorf("%s, installed since, is still there", later)
	}
	if got := recordsText(t, env.StatePaths().Manifest); got != records {
		t.Errorf("records = %s\nwant %s", got, records)
	}
	// doctor may exit 1 for other reasons in a bare home.
	if text, _ := exec.Command(in.Exe, "doctor").CombinedOutput(); strings.Contains(string(text), "saved channel") {
		t.Errorf("doctor reports a channel mismatch:\n%s", text)
	}

	// The items come and go with the state, also when everything was uninstalled in between.
	agi("uninstall", "--yes")
	for i, want := range []string{"renamed hook commit-guard", "", "renamed hook commit-guard"} {
		agi("self-update", "--restore", "--yes")
		if exists(later) != (want != "") {
			t.Errorf("%s after restore %d: %v", later, i+2, exists(later))
		}
		for _, s := range settings {
			got := ""
			if exists(s) {
				got = hookArgs(t, s)
			}
			if got != want {
				t.Errorf("%s after restore %d: %q, want %q", s, i+2, got, want)
			}
		}
	}
}
