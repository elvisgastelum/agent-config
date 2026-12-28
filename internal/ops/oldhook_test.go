package ops

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/hookentry"
	"github.com/elvisgastelum/agent-config/internal/jsonc"
	"github.com/elvisgastelum/agent-config/internal/manifest"
)

const (
	oldExec = `{"type":"command","command":"agi","args":["hook","guard"],"onFailure":"block"}`
	newExec = `{"type":"command","command":"agi","args":["run","hook","guard"],"onFailure":"block"}`
	userOwn = `{"type":"command","command":"mine"}`
)

// newHook is the op of the guard hook, by its new name.
func newHook(path string) manifest.Op {
	op := itemHook(path, "Bash", "agi")
	op.Args, op.OnFailure = hookentry.Args("guard"), "block"
	return op
}

func settingsWith(entries ...string) string {
	return `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[` + strings.Join(entries, ",") + `]}]}}`
}

func writeText(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func canonical(t *testing.T, text string) string {
	t.Helper()
	v, err := jsonc.ParseJSON("settings", text)
	if err != nil {
		t.Fatal(err)
	}
	return jsonc.CanonicalJSON(v)
}

// Entries with an old name that no record explains, as in a settings file a teammate committed, are
// replaced by one new entry, and uninstall leaves only what is the user's.
func TestOldHookEntriesAreReplaced(t *testing.T) {
	shell := func(command string) string { return fmt.Sprintf(`{"type":"command","command":%q}`, command) }
	for _, tc := range []struct {
		name, before, after, uninstalled string
	}{
		{"exec form", settingsWith(oldExec), settingsWith(newExec), `{"hooks":{"PreToolUse":[]}}`},
		{"shell forms", settingsWith(shell("agent-config hook guard"), shell("model-ladder hook guard"), shell(`"/a b/agi" hook guard`)), settingsWith(newExec), `{"hooks":{"PreToolUse":[]}}`},
		{"windows", settingsWith(`{"type":"command","command":"C:\\u\\bin\\agi.exe","args":["hook","guard"]}`, shell("C:/u/bin/agi.exe hook guard")), settingsWith(newExec), `{"hooks":{"PreToolUse":[]}}`},
		{"beside the user's", settingsWith(userOwn, oldExec), settingsWith(userOwn, newExec), settingsWith(userOwn)},
		{"beside the new one", settingsWith(newExec, oldExec), settingsWith(newExec), `{"hooks":{"PreToolUse":[]}}`},
		{
			"another matcher",
			`{"hooks":{"PreToolUse":[{"matcher":"Edit","hooks":[` + oldExec + `]}]}}`,
			settingsWith(newExec),
			`{"hooks":{"PreToolUse":[]}}`,
		},
		{
			"another event",
			`{"hooks":{"PermissionRequest":[{"matcher":"Bash","hooks":[` + oldExec + `]}],"PreToolUse":[{"matcher":"Bash","hooks":[` + userOwn + `]}]}}`,
			settingsWith(userOwn, newExec),
			settingsWith(userOwn),
		},
		{"another hook", settingsWith(`{"type":"command","command":"agi","args":["hook","other"]}`), settingsWith(`{"type":"command","command":"agi","args":["hook","other"]}`, newExec), settingsWith(`{"type":"command","command":"agi","args":["hook","other"]}`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, home := newEngine(t)
			path := filepath.Join(home, "p", "settings.json")
			writeText(t, path, tc.before)
			if p := mustPlan(t, e, newHook(path), nil); p.Action != ActionUpdate {
				t.Fatalf("plan = %+v", p)
			}
			if res := apply(t, e, newHook(path)); len(res.Errors) > 0 {
				t.Fatal(res.Errors)
			}
			if got := canonical(t, read(t, path)); got != canonical(t, tc.after) {
				t.Errorf("installed: %s\nwant %s", got, tc.after)
			}
			if p := mustPlan(t, e, newHook(path), records(t, e)[0]); p.Action != ActionUnchanged {
				t.Errorf("plan again = %+v", p)
			}
			if _, err := e.Uninstall(func(*manifest.Record) bool { return true }, false); err != nil {
				t.Fatal(err)
			}
			if got := canonical(t, read(t, path)); got != canonical(t, tc.uninstalled) {
				t.Errorf("uninstalled: %s\nwant %s", got, tc.uninstalled)
			}
		})
	}
}

// The record names the old entry, as after an upgrade: the plan removes it and adds the new one. The
// file may have the new entry already, alone or beside the old one, when it came with a git pull.
func TestRecordedOldHookEntry(t *testing.T) {
	for name, now := range map[string]string{
		"old": settingsWith(userOwn, oldExec), "new": settingsWith(userOwn, newExec), "both": settingsWith(userOwn, newExec, oldExec),
		"both, other onFailure": settingsWith(userOwn, strings.Replace(newExec, "block", "continue", 1), oldExec),
		"two old":               settingsWith(userOwn, oldExec, `{"type":"command","command":"agi hook guard"}`),
	} {
		t.Run(name, func(t *testing.T) {
			e, home := newEngine(t)
			path := filepath.Join(home, "p", "settings.json")
			writeText(t, path, settingsWith(userOwn))
			old := newHook(path)
			old.Args = []string{"hook", "guard"}
			apply(t, e, old)
			writeText(t, path, now)
			res, err := e.ApplyPlan([]Planned{mustPlan(t, e, newHook(path), nil), PlanRemoval(records(t, e)[0])})
			if err != nil || len(res.Errors) > 0 {
				t.Fatal(err, res.Errors)
			}
			if got := canonical(t, read(t, path)); got != canonical(t, settingsWith(userOwn, newExec)) {
				t.Errorf("settings = %s", got)
			}
			if recs := records(t, e); len(recs) != 1 || !slices.Equal(recs[0].Args, hookentry.Args("guard")) {
				t.Errorf("records = %+v", recs)
			}
			if _, err := e.Uninstall(func(*manifest.Record) bool { return true }, false); err != nil {
				t.Fatal(err)
			}
			if got := canonical(t, read(t, path)); got != canonical(t, settingsWith(userOwn)) {
				t.Errorf("uninstalled = %s", got)
			}
		})
	}
}

// The file went back to the old entry after the new one was installed, as a checkout of an older
// commit does: uninstall still removes the entry.
func TestUninstallRemovesARevertedHookEntry(t *testing.T) {
	e, home := newEngine(t)
	path := filepath.Join(home, "p", "settings.json")
	writeText(t, path, settingsWith(userOwn))
	apply(t, e, newHook(path))
	writeText(t, path, settingsWith(userOwn, oldExec))
	res, err := e.Uninstall(func(*manifest.Record) bool { return true }, false)
	if err != nil || len(res) != 1 || res[0].Outcome != UndoRemoved {
		t.Errorf("uninstall = %+v, %v", res, err)
	}
	if got := canonical(t, read(t, path)); got != canonical(t, settingsWith(userOwn)) {
		t.Errorf("settings = %s", got)
	}
}

// An old status line of agi is not the user's: uninstall neither gives it back nor leaves it.
func TestOldStatusLine(t *testing.T) {
	status := func(command string) *jsonc.Value {
		return jsonc.NewObject(jsonc.Member{Key: "command", Value: jsonc.NewString(command)})
	}
	text := func(command string) string { return fmt.Sprintf(`{"a":1,"statusLine":{"command":%q}}`, command) }
	const old, now = `"/s/agi" statusline`, `"/s/agi" run statusline`
	for _, tc := range []struct{ name, before, later, want string }{
		{"unrecorded old one", text(old), "", `{"a":1}`},
		{"reverted to the old one", `{"a":1}`, text("agi statusline"), `{"a":1}`},
		{"the user's", text("mine"), "", text("mine")},
		{"changed by the user", text("mine"), text("other"), text("other")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, home := newEngine(t)
			path := filepath.Join(home, "settings.json")
			writeText(t, path, tc.before)
			op := manifest.Op{Kind: manifest.KindJSONSet, Runtime: "claude", Component: "catalog", Path: path, Pointer: []string{"statusLine"}, Value: status(now), Label: "statusLine command"}
			apply(t, e, op)
			if got := canonical(t, read(t, path)); got != canonical(t, text(now)) {
				t.Fatalf("installed = %s", got)
			}
			if tc.later != "" {
				writeText(t, path, tc.later)
			}
			if _, err := e.Uninstall(func(*manifest.Record) bool { return true }, false); err != nil {
				t.Fatal(err)
			}
			if got := canonical(t, read(t, path)); got != canonical(t, tc.want) {
				t.Errorf("uninstalled = %s, want %s", got, tc.want)
			}
		})
	}
	// What an earlier version saved as the previous value.
	e, home := newEngine(t)
	path := filepath.Join(home, "settings.json")
	writeText(t, path, text(now))
	r := &manifest.Record{Kind: manifest.KindJSONSet, Path: path, Pointer: []string{"statusLine"}, Value: status(now), Prev: &manifest.Prev{Present: true, Value: status(old)}}
	if res, err := e.UndoRecord(r, false); err != nil || res.Outcome != UndoRemoved {
		t.Errorf("undo = %+v, %v", res, err)
	}
}
