package hookentry

import "testing"

func TestName(t *testing.T) {
	if got := Name(Args("commit-guard")); got != "commit-guard" {
		t.Errorf("Name(Args) = %q", got)
	}
	for _, args := range [][]string{nil, {}, {"hook", "x"}, {"run", "hook"}, {"run", "hook", "x", "y"}, {"run", "statusline"}, {"renamed", "hook", "x"}} {
		if got := Name(args); got != "" {
			t.Errorf("Name(%q) = %q", args, got)
		}
	}
}

func TestOldName(t *testing.T) {
	hook := []string{"hook", "commit-guard"}
	for _, tc := range []struct {
		command string
		args    []string
		want    string
	}{
		{"agi", hook, "commit-guard"},
		{"agent-config", hook, "commit-guard"},
		{"model-ladder", hook, "commit-guard"},
		{"agi.exe", hook, "commit-guard"},
		{"/home/me/a b/.local/share/agent-config/bin/agi", hook, "commit-guard"},
		{`C:\Users\me\a b\AppData\Local\agent-config\bin\agi.EXE`, hook, "commit-guard"},

		{"agi hook commit-guard", nil, "commit-guard"},
		{" agent-config  hook\tcommit-guard ", nil, "commit-guard"},
		{"model-ladder hook commit-guard", nil, "commit-guard"},
		{`agi hook "commit-guard"`, nil, "commit-guard"},
		{`"/home/me/a b/agi" hook commit-guard`, nil, "commit-guard"},
		{`'/opt/it'\''s/agi' hook commit-guard`, nil, "commit-guard"},
		{"$HOME/.local/bin/agi hook commit-guard", nil, "commit-guard"},
		{"C:/Users/u/bin/agi.exe hook commit-guard", nil, "commit-guard"},
		{`& "C:\Users\me\a b\agi.exe" hook commit-guard`, nil, "commit-guard"},

		{"agi", Args("commit-guard"), ""},
		{"agi run hook commit-guard", nil, ""},
		{"agi", []string{"hook"}, ""},
		{"agi", []string{"hook", "commit-guard", "extra"}, ""},
		{"agi", []string{}, ""},
		{"node", hook, ""},
		{"my-agi", hook, ""},
		{"/opt/agi/run", hook, ""},
		{"agi hook", nil, ""},
		{"hook commit-guard", nil, ""},
		{"echo agi hook commit-guard", nil, ""},
		{"true && agi hook commit-guard", nil, ""},
		{"true;agi hook commit-guard", nil, ""},
		{"agi hook commit-guard || true", nil, ""},
		{"node commit-guard.mjs hook commit-guard", nil, ""},
		{`"a" "/b/agi" hook commit-guard`, nil, ""},
		{"", nil, ""},
	} {
		if got := OldName(tc.command, tc.args); got != tc.want {
			t.Errorf("OldName(%q, %q) = %q, want %q", tc.command, tc.args, got, tc.want)
		}
	}
}

func TestIsOldStatusLine(t *testing.T) {
	for command, want := range map[string]bool{
		"agi statusline":                           true,
		"agent-config statusline":                  true,
		"model-ladder statusline":                  true,
		`"/h/a b/bin/agi" statusline`:              true,
		"C:/Users/u/bin/agi.exe statusline":        true,
		`'C:/Users/me/a b/bin/agi.exe' statusline`: true,
		`"/h/bin/agi" run statusline`:              false,
		"agi run statusline":                       false,
		"statusline":                               false,
		"agi":                                      false,
		`bash "/h/.claude/statusline.sh"`:          false,
		"echo hi | agi statusline":                 false,
		"/h/agi/statusline":                        false,
		"other statusline":                         false,
		"":                                         false,
	} {
		if got := IsOldStatusLine(command); got != want {
			t.Errorf("IsOldStatusLine(%q) = %v, want %v", command, got, want)
		}
	}
}
