package golden

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newTestNormalizer(t *testing.T) (*Normalizer, string) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "agi-golden-x")
	ts := filepath.Join(base, "ts")
	for _, d := range []string{filepath.Join(root, "home"), filepath.Join(root, "project"), filepath.Join(root, "bin"), ts} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	node := filepath.Join(base, "nodebin", "node")
	if err := os.MkdirAll(filepath.Dir(node), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(node, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	return NewNormalizer(root, ts, node, "0.26.0", "v26.14.0"), root
}

func TestNormalizerPaths(t *testing.T) {
	n, root := newTestNormalizer(t)
	cases := map[string]string{
		filepath.Join(root, "home") + "/.claude/x":                       "<HOME>/.claude/x",
		filepath.Join(root, "project") + "/a":                            "<PROJECT>/a",
		filepath.Join(root, "bin") + ":" + root + "/other":               "<BIN>:<TMP>/other",
		strings.TrimPrefix(filepath.Join(root, "home"), "/") + "/backup": "<HOME>/backup",
	}
	for in, want := range cases {
		if got := n.Text(in); got != want {
			t.Errorf("Text(%q) = %q, want %q", in, got, want)
		}
	}
	if got := n.Text("run " + filepath.Join(filepath.Dir(root), "ts", "dist", "cli.mjs")); got != "run "+filepath.Join("<TS>", "dist", "cli.mjs") {
		t.Errorf("ts dir: %q", got)
	}
	if got := n.Text(filepath.Join(filepath.Dir(root), "nodebin", "node")); got != "<NODE>" {
		t.Errorf("node: %q", got)
	}
}

func TestNormalizerSymlinkForm(t *testing.T) {
	base := t.TempDir()
	real := filepath.Join(base, "real")
	link := filepath.Join(base, "link")
	if err := os.MkdirAll(filepath.Join(real, "home"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	n := NewNormalizer(link, "", "", "0.26.0", "")
	realResolved, _ := filepath.EvalSymlinks(real)
	want := filepath.Join("<HOME>", "f")
	if got := n.Text(filepath.Join(realResolved, "home", "f")); got != want {
		t.Errorf("resolved form: %q", got)
	}
	if got := n.Text(filepath.Join(link, "home", "f")); got != want {
		t.Errorf("given form: %q", got)
	}
}

func TestNormalizerStampsAndTimestamps(t *testing.T) {
	n, _ := newTestNormalizer(t)
	in := "backup 2026-01-02T03-04-05-678Z at 2026-01-02T03:04:05.123Z and 2026-01-02T03:04:05+02:00 and 2026-01-02T03:04:05Z"
	want := "backup <STAMP> at <TIMESTAMP> and <TIMESTAMP> and <TIMESTAMP>"
	if got := n.Text(in); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestNormalizerVersionOnlyTargeted(t *testing.T) {
	n, _ := newTestNormalizer(t)
	cases := map[string]string{
		`{"version":   "0.26.0"}`:   `{"version": "<VERSION>"}`,
		`"version": "1.0.0"`:        `"version": "1.0.0"`,
		"installed at 0.26.0.":      "installed at <VERSION>.",
		"installed at v0.26.0":      "installed at <VERSION>",
		"value 0.26.0 stays":        "value 0.26.0 stays",
		"at 0.26.01":                "at 0.26.01",
		"range 10.26.0 and v0.26.0": "range 10.26.0 and v0.26.0",
		"node v26.14.0 here":        "node <NODE_VERSION> here",
		"other node v26.14.1 stays": "other node v26.14.1 stays",
	}
	for in, want := range cases {
		if got := n.Text(in); got != want {
			t.Errorf("Text(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizerSHAMap(t *testing.T) {
	n, root := newTestNormalizer(t)
	raw := []byte("path " + filepath.Join(root, "home") + "/x\n")
	rawSum := sha256Hex(raw)
	normSum := sha256Hex([]byte("path <HOME>/x\n"))
	if got := n.Text(`{"sha256": "` + rawSum + `"}`); !strings.Contains(got, rawSum) {
		t.Fatalf("replaced before Learn: %q", got)
	}
	n.Learn(raw)
	if got := n.Text(`{"sha256": "` + rawSum + `"}`); got != `{"sha256": "`+normSum+`"}` {
		t.Errorf("after Learn: %q", got)
	}
	n.Learn([]byte("plain"))
	if got := n.Text(sha256Hex([]byte("plain"))); got != sha256Hex([]byte("plain")) {
		t.Errorf("unchanged content mapped: %q", got)
	}
}

func TestNormalizerModelIDs(t *testing.T) {
	n, _ := newTestNormalizer(t)
	for in, want := range map[string]string{
		"claude-sonnet-5-6":            "claude-sonnet-5-5",
		"claude-opus-5-6":              "claude-opus-5-5",
		"anthropic/claude-opus-5-6":    "anthropic/claude-opus-5-5",
		`"model": "claude-sonnet-5-6"`: `"model": "claude-sonnet-5-5"`,
		"claude-haiku-5-5":             "claude-haiku-5-5",
		"claude-sonnet-5-60":           "claude-sonnet-5-60",
		"claude-sonnet-4-6":            "claude-sonnet-4-6",
		"claude-haiku-5-6":             "claude-haiku-5-6",
	} {
		if got := n.Text(in); got != want {
			t.Errorf("Text(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizerModelIDsLearnDigest(t *testing.T) {
	n, _ := newTestNormalizer(t)
	raw5_6 := []byte("model: claude-opus-5-6\nmodel: anthropic/claude-sonnet-5-6\n")
	raw5_5 := []byte("model: claude-opus-5-5\nmodel: anthropic/claude-sonnet-5-5\n")
	n.Learn(raw5_6)
	if got, want := n.Text(sha256Hex(raw5_6)), sha256Hex(raw5_5); got != want {
		t.Errorf("5-6 digest mapped to %q, want %q", got, want)
	}
}

func TestNormalizerCommandPhrases(t *testing.T) {
	n, _ := newTestNormalizer(t)
	for in, want := range map[string]string{
		"agi run delegate read --runtime claude":                 "agent-config delegate read --runtime claude",
		"agi run delegate review --runtime pi":                   "agent-config delegate review --runtime pi",
		"use `agi run delegate read|explore|research`":           "use `agent-config delegate read|explore|research`",
		"`agi run delegate` runs the agent headlessly":           "`agent-config delegate` runs the agent headlessly",
		"(no subagents, no `agi run delegate`).":                 "(no subagents, no `agent-config delegate`).",
		"| `agi run delegate` or a native agent |":               "| `agent-config delegate` or a native agent |",
		"repairs with `agi run fix-claude-code`, taking":         "repairs with `agent-config fix-claude-code`, taking",
		"`agi run fix-claude-code remote <host> diagnose`":       "`agent-config fix-claude-code remote <host> diagnose`",
		"picker (or `agi`, then \"Fix\")":                        "picker (or `agent-config`, then \"Fix\")",
		"`agi run delegate explore|research`":                    "`agi run delegate explore|research`",
		"`agi fix-claude-code` is now `agi run fix-claude-code`": "`agi fix-claude-code` is now `agi run fix-claude-code`",
		"through `agi run delegate` when it cannot":              "through `agi run delegate` when it cannot",
	} {
		if got := n.Text(in); got != want {
			t.Errorf("Text(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizerCommandPhrasesLearnDigest(t *testing.T) {
	n, _ := newTestNormalizer(t)
	newRaw := []byte("agi run delegate edit --runtime codex\nmodel: claude-opus-5-6\n")
	oldRaw := []byte("agent-config delegate edit --runtime codex\nmodel: claude-opus-5-5\n")
	n.Learn(newRaw)
	if got, want := n.Text(sha256Hex(newRaw)), sha256Hex(oldRaw); got != want {
		t.Errorf("new-name digest mapped to %q, want %q", got, want)
	}
}

func TestNormalizerGentleAITexts(t *testing.T) {
	n, _ := newTestNormalizer(t)
	const (
		pi   = "install a Pi subagent extension so Pi can call ladder agents"
		rule = "4. Do not climb for speed. A wrong cheap answer that you then verify still costs less than starting high."
	)
	if got, want := n.Text(pi), "install a Pi subagent extension (for example gentle-pi) so Pi can call ladder agents"; got != want {
		t.Errorf("Text(%q) = %q, want %q", pi, got, want)
	}
	got := n.Text(rule)
	if !strings.HasPrefix(got, rule+"\n\n## Gentle AI reviews\n\nGentle AI review agents (") || !strings.HasSuffix(got, "before capturing the result.") {
		t.Errorf("Text(%q) = %q, want the Gentle AI section after it", rule, got)
	}
	for _, near := range []string{
		got,
		"install a Pi subagent extension so Pi can call agents",
		"4. Do not climb for speed.",
	} {
		if got := n.Text(near); got != near {
			t.Errorf("Text(%q) = %q, want it unchanged", near, got)
		}
	}
}

func TestDropGentleAICheck(t *testing.T) {
	const other = "ok   git                found\n"
	for _, tt := range []struct {
		name, in, want string
		dropped        bool
	}{
		{"line", other + gentleAILine + other, other + other, true},
		{"first line", gentleAILine + other, other, true},
		{"record", "  [\n" + gentleAIRecord + "  ]\n", "  [\n  ]\n", true},
		{"one of two", gentleAILine + gentleAILine, gentleAILine, true},
		{"not at a line start", "x" + gentleAILine, "x" + gentleAILine, false},
		{"other detail", "ok   gentle-ai          installed (review-models applies)\n", "ok   gentle-ai          installed (review-models applies)\n", false},
	} {
		got, dropped := DropGentleAICheck(tt.in)
		if got != tt.want || dropped != tt.dropped {
			t.Errorf("%s: DropGentleAICheck = %q, %v; want %q, %v", tt.name, got, dropped, tt.want, tt.dropped)
		}
	}
}

func TestRulesTokens(t *testing.T) {
	if len(Rules()) == 0 {
		t.Fatal("no rules")
	}
	for _, r := range Rules() {
		if r.Token == "" || r.Description == "" {
			t.Errorf("incomplete rule %+v", r)
		}
	}
}

func TestDoctorWindowsPlaceholders(t *testing.T) {
	n := NewNormalizer(t.TempDir(), "", "", "", "")
	cases := map[string]string{
		"ok   git bash           found, C:\\Program Files\\Git\\usr\\bin\\bash.exe\n": "ok   git bash           found, <GIT_BASH_PATH>\n",
		`"detail": "found, C:\\Program Files\\Git\\bin\\bash.exe",`:                   `"detail": "found, <GIT_BASH_PATH>",`,
		"warn git bash           not found (looked for bash.exe)\n":                   "warn git bash           not found (looked for bash.exe)\n",
	}
	for in, want := range cases {
		if got := n.Text(in); got != want {
			t.Errorf("Text(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWindowsPathForms(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{`C:\Users\me\Temp\agi-replay-1\home`, []string{
			`C:/Users/me/Temp/agi-replay-1/home`,
			`C:\\Users\\me\\Temp\\agi-replay-1\\home`,
			`C/Users/me/Temp/agi-replay-1/home`,
			`C\Users\me\Temp\agi-replay-1\home`,
			`C\\Users\\me\\Temp\\agi-replay-1\\home`,
		}},
		{`C:/Users/me/home`, []string{
			`C:\\Users\\me\\home`,
			`C/Users/me/home`,
			`C\Users\me\home`,
			`C\\Users\\me\\home`,
		}},
		{`\\server\share\dir`, []string{
			`//server/share/dir`,
			`\\\\server\\share\\dir`,
		}},
		{`/tmp/x`, []string{`\\tmp\\x`}},
		{`tmp`, nil},
		{``, nil},
	}
	for _, c := range cases {
		got := WindowsPathForms(c.in)
		if len(got) != len(c.want) {
			t.Errorf("WindowsPathForms(%q) = %q, want %q", c.in, got, c.want)
			continue
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Errorf("WindowsPathForms(%q)[%d] = %q, want %q", c.in, i, got[i], c.want[i])
			}
		}
	}
}

func TestUsageGuideLine(t *testing.T) {
	const help = "error: x\nRun agent-config --help for usage.\n"
	const line = "Read the guide: agi guide status\n"
	for _, c := range []struct{ name, in, want string }{
		{"at the end", help + line, help},
		{"page list", help + "Read the guide: agi guide list\n", help},
		{"page with hyphen", help + "Read the guide: agi guide fix-claude-code\n", help},
		{"alone", line, line},
		{"in the middle", help + line + "more\n", help + line + "more\n"},
		{"not after the help line", "error: x\n" + line, "error: x\n" + line},
		{"twice", help + line + line, help + line + line},
		{"other wording", help + "See the guide: agi guide status\n", help + "See the guide: agi guide status\n"},
		{"trailing text", help + "Read the guide: agi guide status now\n", help + "Read the guide: agi guide status now\n"},
		{"no newline", help + "Read the guide: agi guide status", help + "Read the guide: agi guide status"},
	} {
		if got := UsageGuideLine(c.in); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
