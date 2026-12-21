package briefguard

import (
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/hooks/planningguard"
)

// TestHiddenCopyDenied pins ACG-53: a shell comment or $'...' quoting hides a command from the
// splitter, so a command that holds either and mentions a clipboard tool or a brief is denied.
func TestHiddenCopyDenied(t *testing.T) {
	env := func(name string) string {
		if name == "HOME" {
			return t.TempDir()
		}
		return ""
	}
	decide := func(command string) (string, bool) {
		return Decide(map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": command}, "cwd": "/"}, env)
	}
	const brief = "~/.local/state/agent-config/briefs/X.md"
	denied := []struct{ name, command, detail string }{
		// The splitter reads #'...' as a quote that hides the copy; the shell reads a comment.
		{"comment hides the copy", "ls #'\npbcopy < " + brief + "\nls #'", planningguard.CommentDetail},
		{"comment hides the copy across a continuation", "ls #'\\\npbcopy < " + brief + "\nls #'", planningguard.CommentDetail},
		{"comment after a copy", "pbcopy < " + brief + " # copy it", planningguard.CommentDetail},
		{"comment names only the brief", "ls #'\ncat " + brief + " | xclip\nls #'", planningguard.CommentDetail},
		// The splitter reads $'\'' as $ and a quoted backslash, then a quote that hides the copy.
		{"ansi quote hides the copy", "echo $'\\'' ; pbcopy < " + brief + " ; echo $'\\''", planningguard.AnsiQuoteDetail},
		{"ansi escapes spell the tool", "$'\\x70bcopy' < " + brief, planningguard.AnsiQuoteDetail},
		{"ansi octal escapes spell the tool", "$'\\160bcopy' < " + brief, planningguard.AnsiQuoteDetail},
		{"ansi escapes spell the tool and the brief", "$'\\x70bcopy' < $'\\x7e/.local/state/agent\\x2dconfig/briefs/X.md'", planningguard.AnsiQuoteDetail},
		{"ansi quote split by a continuation", "echo $\\\n'\\'' ; pbcopy < " + brief + " ; echo $'\\''", planningguard.AnsiQuoteDetail},
		{"quotes split the tool name", "ls #'\np''bc\"\"opy < x\nls #'", planningguard.CommentDetail},
		// A $' the shell does not read as $'...' (quoted, or after a backslash) must not
		// mangle the rest: pb\copy is pbcopy, \c is no control escape here. HasAnsiQuote
		// matches any $', as in planning-guard.
		{"quoted $' before escaped names", "ls #'\necho '$'; pb\\copy < ~/.local/state/agent-\\config/briefs/X.md\nls #'", planningguard.AnsiQuoteDetail},
		{"double-quoted $' before escaped names", "ls #'\necho \"$'\"; pb\\copy < x\nls #'", planningguard.AnsiQuoteDetail},
		{"escaped $' before escaped names", "ls #'\necho \\$'; pb\\copy < x\nls #'", planningguard.AnsiQuoteDetail},
		// A quote in a comment must not keep real $'...' escapes from being decoded.
		{"comment quote before ansi-spelled names", "ls #'\n$'\\x70bcopy' < $'\\x7e/.local/state/agent\\x2dconfig/briefs/X.md'\nls #'", planningguard.AnsiQuoteDetail},
		{"quoted $' before ansi-spelled names", "echo '$'; $'\\x70bcopy' < $'\\x7e/.local/state/agent\\x2dconfig/briefs/X.md'", planningguard.AnsiQuoteDetail},
		{"clip.exe", "ls #'\nclip.exe < x\nls #'", planningguard.CommentDetail},
		{"Set-Clipboard", "ls #'\nSet-Clipboard < x\nls #'", planningguard.CommentDetail},
		// An expansion can build the tool or the brief name, so no text check can rule a copy
		// out: a hidden form beside any expansion is denied.
		{"empty expansion splits the names", "ls #'\npb${e}copy < ~/.local/state/agent-config/brief${e}s/X.md\nls #'", planningguard.CommentDetail},
		{"variable builds the tool", "ls #'\np=pb\n${p}copy < x\nls #'", planningguard.CommentDetail},
		{"bare variable builds the tool", "ls #'\np=pb\n$p\"copy\" < x\nls #'", planningguard.CommentDetail},
		{"substitution builds the tool", "ls #'\n$(printf pb)copy < x\nls #'", planningguard.CommentDetail},
		{"backticks build the tool", "ls #'\n`printf pb`copy < x\nls #'", planningguard.CommentDetail},
		{"locale quotes split the names", "ls #'\npb$\"\"copy < ~/.local/state/agent-config/brief$\"\"s/X.md\nls #'", planningguard.CommentDetail},
		// Fail closed: a comment beside any expansion is denied, even a harmless one.
		{"comment beside a variable", "echo $HOME # home", planningguard.CommentDetail},
		{"ansi quote beside a variable", "echo $'\\'' ; ${p}copy < x ; echo $'\\''", planningguard.AnsiQuoteDetail},
	}
	for _, c := range denied {
		r, ok := decide(c.command)
		if !ok || !strings.HasPrefix(r, Name+": ") || !strings.Contains(r, c.detail) {
			t.Errorf("%s: %q -> %q %v, want a deny with %q", c.name, c.command, r, ok, c.detail)
		}
	}
	passed := []string{
		"ls # just listing",
		"git status # no copy here",
		"IFS=$'\\n' read -r line",
		"printf $'a\\tb\\n'",
		"echo notes#1",
		"cargo clippy --all # lint",
		"echo hi # see eclipse",
		"git log --oneline # Clippy",
		"grep -r xselect . # find",
		"echo $ # a lone dollar",
		"echo cost: 5$ # price",
		"echo $HOME",
		"printf '%s' \"$x\"",
	}
	for _, command := range passed {
		if r, ok := decide(command); ok {
			t.Errorf("%q denied: %q", command, r)
		}
	}
}
