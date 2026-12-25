package planningguard

import "testing"

func TestAllowListCheck(t *testing.T) {
	l := NewAllowList("git", "ls", "cd")
	notListed := func(name string) string {
		if name == "python3.12" {
			return ""
		}
		return "no " + name
	}
	for word, want := range map[string][2]string{
		"git":          {"git", ""},
		"GIT.exe":      {"git", ""},
		"python3.12":   {"python3.12", ""},
		"Python3":      {"python3", "no python3"},
		"env":          {"env", "no env"},
		"for":          {"for", "no for"},
		"[":            {"[", "no ["},
		".":            {".", "no ."},
		"FOO=1":        {"foo=1", EnvAssignDetail},
		"PATH+=x":      {"path+=x", EnvAssignDetail},
		"./x.sh":       {"./x.sh", PathCommandDetail},
		"/usr/bin/git": {"/usr/bin/git", PathCommandDetail},
		`dir\x`:        {`dir\x`, PathCommandDetail},
	} {
		if name, detail := l.Check(word, notListed); name != want[0] || detail != want[1] {
			t.Errorf("Check(%q) = %q, %q, want %q", word, name, detail, want)
		}
	}
}
