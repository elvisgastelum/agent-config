// Package hookentry names the commands that the entries agi writes in Claude Code's settings run:
// `agi run hook <name>` and `agi run statusline`. It also recognizes the entries of the versions
// that had both commands at the top level (`agi hook <name>`, `agi statusline`). This version knows
// neither name, and exit 2 from a hook blocks the user's tool call, so an old entry has to be
// replaced and never kept beside the new one.
package hookentry

import (
	"slices"
	"strings"
)

// StatusLine is the arguments of the status line command, and OldStatusLine what they were.
const (
	StatusLine    = "run statusline"
	OldStatusLine = "statusline"
)

// programs are the names agi is or was installed under.
var programs = []string{"agi", "agent-config", "model-ladder"}

// Args is the argument vector of the entry that runs hook name.
func Args(name string) []string { return []string{"run", "hook", name} }

// Name is the hook that args, those of an exec-form entry, run; "" when they are not of the form
// of Args.
func Name(args []string) string {
	if len(args) == 3 && args[0] == "run" && args[1] == "hook" {
		return args[2]
	}
	return ""
}

// OldName is the hook that an entry with an old command name runs; "" for any other entry. args are
// nil for a shell-form entry. The program counts by its file name, wherever it is: every agi of this
// version refuses the old name.
func OldName(command string, args []string) string {
	if args != nil {
		if len(args) == 2 && args[0] == "hook" && isAgi(command) {
			return args[1]
		}
		return ""
	}
	fields := strings.Fields(command)
	if len(fields) < 3 {
		return ""
	}
	name := fields[len(fields)-1]
	rest, ok := cutLastWord(command, name)
	if !ok {
		return ""
	}
	if rest, ok = cutLastWord(rest, "hook"); !ok || !isAgiWord(rest) {
		return ""
	}
	return unquote(name)
}

// IsOldStatusLine reports whether the command of a status line runs agi by the old name.
func IsOldStatusLine(command string) bool {
	rest, ok := cutLastWord(command, OldStatusLine)
	return ok && isAgiWord(rest)
}

// cutLastWord cuts word off the end of a command line, with the space before it.
func cutLastWord(line, word string) (string, bool) {
	rest, ok := strings.CutSuffix(strings.TrimSpace(line), word)
	trimmed := strings.TrimSpace(rest)
	return trimmed, ok && trimmed != rest && trimmed != ""
}

// isAgiWord reports whether word is one word of a shell command line that names agi: quoted, or
// without spaces. PowerShell needs "& " before a quoted one.
func isAgiWord(word string) bool {
	word = strings.TrimSpace(strings.TrimPrefix(word, "& "))
	if path := unquote(word); path != word {
		return isAgi(path)
	}
	return !strings.ContainsAny(word, " \t\r\n;|&()<>'\"") && isAgi(word)
}

// unquote removes the quotes around a word that is quoted as a whole; `'\”` is how a POSIX shell
// writes a quote inside single quotes.
func unquote(word string) string {
	if len(word) < 2 || word[0] != word[len(word)-1] {
		return word
	}
	inner := word[1 : len(word)-1]
	switch {
	case word[0] == '"' && !strings.Contains(inner, `"`):
		return inner
	case word[0] == '\'' && !strings.Contains(strings.ReplaceAll(inner, `'\''`, ""), "'"):
		return strings.ReplaceAll(inner, `'\''`, "'")
	}
	return word
}

// isAgi reports whether the file name of path is one of programs, with or without .exe.
func isAgi(path string) bool {
	name := path[strings.LastIndexAny(path, `/\`)+1:]
	if ext := len(name) - len(".exe"); ext > 0 && strings.EqualFold(name[ext:], ".exe") {
		name = name[:ext]
	}
	return slices.Contains(programs, name)
}
