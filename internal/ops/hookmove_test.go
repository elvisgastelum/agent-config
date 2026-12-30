package ops

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/manifest"
)

// A new version can give a hook another matcher: the recorded entry moves, in one write, and uninstall
// leaves the file as it was before the first install.
func TestHookMovesToItsNewMatcher(t *testing.T) {
	entry := func(name string) string {
		return `{"type":"command","command":"agi","args":["run","hook","` + name + `"]}`
	}
	group := func(matcher, entries string) string { return `{"matcher":"` + matcher + `","hooks":[` + entries + `]}` }
	settings := func(groups string) string { return `{"hooks":{"PreToolUse":[` + groups + `]}}` }
	both := entry("a") + "," + entry("b")
	users := `{"type":"command","command":"mine"}`
	for name, tc := range map[string]struct{ before, moved, uninstalled string }{
		"no file":                   {"", settings(group("New", both)), ""},
		"no hooks":                  {`{"model":"x"}`, `{"model":"x","hooks":{"PreToolUse":[` + group("New", both) + `]}}`, `{"model":"x"}`},
		"the user's old group":      {settings(group("Old", users)), settings(group("Old", users) + "," + group("New", both)), settings(group("Old", users))},
		"the user's new group":      {settings(group("New", users)), settings(group("New", users+","+both)), settings(group("New", users))},
		"the user's empty group":    {settings(group("Old", "")), settings(group("Old", "") + "," + group("New", both)), settings(group("Old", ""))},
		"another event of the user": {`{"hooks":{"Stop":[` + group("", users) + `]}}`, `{"hooks":{"Stop":[` + group("", users) + `],"PreToolUse":[` + group("New", both) + `]}}`, `{"hooks":{"Stop":[` + group("", users) + `]}}`},
	} {
		t.Run(name, func(t *testing.T) {
			e, home := newEngine(t)
			path := filepath.Join(home, "p", "settings.json")
			if tc.before != "" {
				writeText(t, path, tc.before)
			}
			install := func(matcher string) {
				t.Helper()
				for _, hook := range []string{"a", "b"} {
					if res := apply(t, e, execHook(path, matcher, hook)); len(res.Errors) > 0 {
						t.Fatal(res.Errors)
					}
				}
			}
			install("Old")
			writes := 0
			e.writeFile = func(name string, data []byte, perm os.FileMode) error {
				writes++
				return os.WriteFile(name, data, perm)
			}
			install("New")
			if got := canonical(t, read(t, path)); got != canonical(t, tc.moved) || writes != 2 {
				t.Errorf("moved in %d writes: %s\nwant %s", writes, got, tc.moved)
			}
			if _, err := e.Uninstall(func(*manifest.Record) bool { return true }, false); err != nil {
				t.Fatal(err)
			}
			if tc.uninstalled == "" {
				if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
					t.Errorf("the created folder is still there: %v", err)
				}
			} else if got := canonical(t, read(t, path)); got != canonical(t, tc.uninstalled) {
				t.Errorf("uninstalled: %s\nwant %s", got, tc.uninstalled)
			}
		})
	}
}

// A group that the user made after the install stays, also when agent-config made what is around it.
func TestHookMovesToAGroupMadeLater(t *testing.T) {
	const mine = `{"matcher":"New","hooks":[]}`
	e, home := newEngine(t)
	path := filepath.Join(home, "p", "settings.json")
	writeText(t, path, "{}")
	for _, hook := range []string{"a", "b"} {
		apply(t, e, execHook(path, "Old", hook))
	}
	writeText(t, path, strings.Replace(canonical(t, read(t, path)), `"PreToolUse":[`, `"PreToolUse":[`+mine+",", 1))
	for _, hook := range []string{"a", "b"} {
		if res := apply(t, e, execHook(path, "New", hook)); len(res.Errors) > 0 {
			t.Fatal(res.Errors)
		}
	}
	if got := read(t, path); strings.Contains(got, "Old") || strings.Count(got, "New") != 1 {
		t.Errorf("moved: %s", got)
	}
	if _, err := e.Uninstall(func(*manifest.Record) bool { return true }, false); err != nil {
		t.Fatal(err)
	}
	if got, want := canonical(t, read(t, path)), canonical(t, `{"hooks":{"PreToolUse":[`+mine+`]}}`); got != want {
		t.Errorf("uninstalled: %s\nwant %s", got, want)
	}
}
