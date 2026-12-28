package hookcmd

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/version"
)

func writeSettings(t *testing.T, dir, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".claude", "settings.json"), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

const agiHooks = `{"hooks":{"PreToolUse":[{"matcher":"Read","hooks":[{"type":"command","command":"agi","args":["run","hook","guard"],"onFailure":"block"}]}]}}`

func found(string) (string, error)   { return "/usr/bin/agi", nil }
func missing(string) (string, error) { return "", errors.New("not found") }

func TestCheckProjectHooks(t *testing.T) {
	t.Run("no file", func(t *testing.T) {
		w, err := CheckProjectHooks(t.TempDir(), missing)
		if w != nil || err != nil {
			t.Errorf("got %v, %v", w, err)
		}
	})
	t.Run("hooks and agi resolvable", func(t *testing.T) {
		dir := t.TempDir()
		writeSettings(t, dir, agiHooks)
		if w, err := CheckProjectHooks(dir, found); w != nil || err != nil {
			t.Errorf("got %v, %v", w, err)
		}
	})
	t.Run("hooks and agi missing", func(t *testing.T) {
		dir := t.TempDir()
		writeSettings(t, dir, agiHooks)
		w, err := CheckProjectHooks(dir, missing)
		if err != nil || w == nil {
			t.Fatalf("got %v, %v", w, err)
		}
		if w.Settings != filepath.Join(dir, ".claude", "settings.json") {
			t.Errorf("Settings = %q", w.Settings)
		}
		for _, s := range []string{w.Settings, version.InstallCommand(), InstallURL} {
			if !strings.Contains(w.Message, s) {
				t.Errorf("message lacks %q: %s", s, w.Message)
			}
		}
	})
	t.Run("other hooks only", func(t *testing.T) {
		dir := t.TempDir()
		writeSettings(t, dir, `{"hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":"node","args":["x.js"]},{"type":"command","command":"agi","args":["status"]},{"type":"command","command":"agi"}]}]}}`)
		if w, err := CheckProjectHooks(dir, missing); w != nil || err != nil {
			t.Errorf("got %v, %v", w, err)
		}
	})
	t.Run("invalid json", func(t *testing.T) {
		dir := t.TempDir()
		writeSettings(t, dir, `{"hooks":`)
		if _, err := CheckProjectHooks(dir, missing); err == nil {
			t.Error("want an error")
		}
	})
}

// The hooks of an entry with an old name are found missing too, and CheckOldEntries says how to
// rewrite the entries.
func TestCheckOldEntries(t *testing.T) {
	setGoos(t, "linux")
	const (
		head = `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[`
		tail = `]}]}}`
	)
	exec := func(command, name string) string {
		return `{"type":"command","command":"` + command + `","args":["hook","` + name + `"]}`
	}
	for _, tc := range []struct {
		name, text, project string
		want                []string
	}{
		{"no file", "", "", nil},
		{"new names", agiHooks, "/p", nil},
		{"not agi", head + exec("node", "x") + tail, "/p", nil},
		{"project", head + exec("agi", "commit-guard") + "," + exec("agi", "commit-guard") + "," + `{"type":"command","command":"agent-config hook brief-guard"}` + tail, "/a b",
			[]string{"(agi hook commit-guard, agi hook brief-guard), so guarded tool calls are blocked; run `agi install commit --project '/a b'`, `agi install brief --project '/a b'` to rewrite them"}},
		{"user", head + exec("/d/bin/agi", "read-guard") + tail, "", []string{"run `agi install model-ladder` to rewrite them"}},
		{"no item there", head + exec("agi", "read-guard") + "," + exec("agi", "mine") + tail, "/p", []string{"no item installs agi hook read-guard, agi hook mine there, so remove it from the file"}},
		{"status line", `{"statusLine":{"type":"command","command":"\"/d/bin/agi\" statusline"}}`, "", []string{"(agi statusline); run `agi install statusline` to rewrite them"}},
		{"new status line", `{"statusLine":{"type":"command","command":"\"/d/bin/agi\" run statusline"}}`, "", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.text != "" {
				writeSettings(t, dir, tc.text)
			}
			file := filepath.Join(dir, ".claude", "settings.json")
			got, err := CheckOldEntries(file, tc.project)
			if err != nil || (got == "") != (tc.want == nil) || got != "" && !strings.HasPrefix(got, file) {
				t.Fatalf("got %q, %v", got, err)
			}
			for _, w := range tc.want {
				if !strings.Contains(got, w) {
					t.Errorf("got %q\nwant %q", got, w)
				}
			}
		})
	}
	dir := t.TempDir()
	writeSettings(t, dir, head+exec("agi", "commit-guard")+tail)
	if w, err := CheckProjectHooks(dir, missing); w == nil || err != nil {
		t.Errorf("old entry with agi missing: %v, %v", w, err)
	}
	writeSettings(t, dir, `{"hooks":`)
	if _, err := CheckOldEntries(filepath.Join(dir, ".claude", "settings.json"), dir); err == nil {
		t.Error("want an error for invalid JSON")
	}
}

func TestShellWord(t *testing.T) {
	for _, tc := range []struct{ goos, path, want string }{
		{"linux", "/a/b", "/a/b"},
		{"linux", "/a b/it's", `'/a b/it'\''s'`},
		{"windows", `C:\work\proj`, "C:/work/proj"},
		{"windows", `C:\my work\proj`, `"C:/my work/proj"`},
	} {
		setGoos(t, tc.goos)
		if got := shellWord(tc.path); got != tc.want {
			t.Errorf("%s: shellWord(%q) = %q, want %q", tc.goos, tc.path, got, tc.want)
		}
	}
}
