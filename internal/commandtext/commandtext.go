// Package commandtext finds and judges the agi commands named in a text.
package commandtext

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/commands"
)

// The kinds of problem a command in a text can have.
const (
	UnknownCommand = "unknown"
	OldName        = "old name"
	ForeignCommand = "foreign"
)

// Mention is one command found in a text. A Kind of "" means the command is right as written,
// though it may still be foreign to the item that says it, which only the caller knows.
type Mention struct {
	Kind, Detail string
	Written      string
	Owners       []string // nil for core commands, which every item may name
	// Paths are the full paths, as commands.Walk gives them, of the commands the mention names
	// that exist. Only a mention with the Kind "" has them.
	Paths []string
	Line  string
	Num   int // the number of the line in the text, from 1
}

// Problem is what is wrong with the mention in a text of the owners, with its kind; both are ""
// for a fine one.
func (m Mention) Problem(owners []string) (kind, text string) {
	if m.Kind != "" {
		return m.Kind, fmt.Sprintf("%s: %q%s", m.Kind, m.Written, m.Detail)
	}
	if m.Owners != nil && !slices.ContainsFunc(m.Owners, func(o string) bool { return slices.Contains(owners, o) }) {
		return ForeignCommand, fmt.Sprintf("%s: %q belongs to %s", ForeignCommand, m.Written, strings.Join(m.Owners, ", "))
	}
	return "", ""
}

var (
	// programName also matches after a path, and before the quote that closes a quoted path.
	programName = regexp.MustCompile(`(?:^|[^A-Za-z0-9_.-])((?:agi|agent-config|model-ladder)(?:\.exe)?["']?[ \t]+)`)
	backticks   = regexp.MustCompile("`+")
	commandEnd  = regexp.MustCompile(`\n| \| |&&|;`)
	plainWord   = regexp.MustCompile(`^[a-z][a-z-]*$`)
)

// Scan finds the commands a markdown text names. Fence lines and inline code spans are
// code; the rest is prose, where a program name is often just the product's name.
func Scan(text string) []Mention {
	var out []Mention
	fenced := false
	for n, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fenced = !fenced
			continue
		}
		parts := []string{line}
		if !fenced {
			parts = backticks.Split(line, -1)
		}
		for i, part := range parts {
			// `\|` is how a markdown table writes a pipe.
			part = strings.ReplaceAll(part, `\|`, "|")
			code := fenced || i%2 == 1
			var found []Mention
			for _, at := range programName.FindAllStringSubmatchIndex(part, -1) {
				found = append(found, judge(part[at[2]:], commandWords(part[at[3]:]), code)...)
			}
			if code {
				found = append(found, judgeBare(commandWords(strings.TrimSpace(part)))...)
			}
			for _, m := range found {
				m.Line, m.Num = line, n+1
				out = append(out, m)
			}
		}
	}
	return out
}

// commandWords splits the first command of s into words. A word that ends a clause ends the
// command too, so that the prose after it is not read as a subcommand.
func commandWords(s string) []string {
	if at := commandEnd.FindStringIndex(s); at != nil {
		s = s[:at[0]]
	}
	var out []string
	for _, w := range strings.Fields(s) {
		clean := strings.TrimRight(w, `.,:;!?)]}*"'`)
		if strings.HasPrefix(w, `"`) || strings.HasPrefix(w, "'") {
			clean = w // a quoted value is an argument, keep its quote to say so
		}
		if clean == "" {
			break
		}
		out = append(out, clean)
		if clean != w && strings.ContainsAny(w[len(w)-1:], ".,:!?)") {
			break
		}
	}
	return out
}

// skipOptions drops the options before a command, with the value of those that take one.
func skipOptions(words []string) []string {
	for len(words) > 0 && strings.HasPrefix(words[0], "-") {
		takesValue := words[0] == "--project" || words[0] == "--plan"
		words = words[1:]
		if !takesValue || len(words) == 0 {
			continue
		}
		// A placeholder or a quoted value may hold blanks.
		end := map[byte]string{'<': ">", '"': `"`, '\'': "'"}[words[0][0]]
		for end != "" && len(words) > 1 && !strings.HasSuffix(words[0][1:], end) {
			words = words[1:]
		}
		words = words[1:]
	}
	return words
}

// alternatives are the words that `new|import` or `<read|edit>` stands for, and the word itself
// otherwise. Anything that is no plain word, such as a placeholder or a value, is left out.
func alternatives(word string) []string {
	if strings.Contains(word, "|") {
		word = strings.Trim(word, "<>{}()[]")
	}
	return slices.DeleteFunc(strings.Split(word, "|"), func(w string) bool { return !plainWord.MatchString(w) })
}

func isItemCommand(name string) bool {
	_, c, _, ok := commands.Find([]string{name})
	return ok && !c.Core() && name != commands.Run
}

// judge checks the words after a program name. written is the text from the program on.
func judge(written string, words []string, code bool) []Mention {
	words = skipOptions(words)
	if len(words) == 0 {
		return nil
	}
	if !code && words[0] != commands.Run && !slices.ContainsFunc(alternatives(words[0]), isItemCommand) {
		return nil
	}
	return judgeCommand(shorten(written), words)
}

// judgeBare checks code that starts with a command without the program name. A lone word such as
// `plan` is a table or a skill, not a command.
func judgeBare(words []string) []Mention {
	if len(words) < 2 {
		return nil
	}
	if words[0] == commands.Run {
		if !slices.ContainsFunc(alternatives(words[1]), isItemCommand) {
			return nil // such as `run make`
		}
		return judgeCommand(strings.Join(words, " "), words)
	}
	if !isItemCommand(words[0]) {
		return nil
	}
	_, c, _, _ := commands.Find(words[:1])
	isSub := func(w string) bool {
		return slices.ContainsFunc(c.Subs, func(s commands.Command) bool { return s.Name == w })
	}
	if len(c.Subs) > 0 && !slices.ContainsFunc(alternatives(words[1]), isSub) {
		return nil
	}
	return judgeCommand(strings.Join(words, " "), words)
}

// judgeCommand checks a command line that starts at the command or at `run`.
func judgeCommand(written string, words []string) []Mention {
	under := words[0] == commands.Run
	if under {
		words = skipOptions(words[1:])
	}
	if len(words) == 0 {
		return nil
	}
	var out []Mention
	for _, name := range alternatives(words[0]) {
		args := []string{name}
		if under {
			args = []string{commands.Run, name}
		}
		// Find answers `run` itself, with the word left over, for what is no item command.
		path, c, _, ok := commands.Find(args)
		if !ok || under && path == commands.Run {
			out = append(out, Mention{Kind: UnknownCommand, Detail: ", no such command", Written: written})
			continue
		}
		paths, unknown := descend(path, c, words[1:])
		m := Mention{Written: written, Owners: c.Owners, Paths: paths}
		if !under && !c.Core() {
			// Find takes the short form, which the cli only knows to refuse.
			out = append(out, Mention{Kind: OldName, Detail: ", write it under `run`", Written: written})
		}
		out = append(out, m)
		for _, sub := range unknown {
			out = append(out, Mention{Kind: UnknownCommand, Detail: ", no subcommand " + sub, Written: written})
		}
	}
	return out
}

// descend follows the words after c, the command at path, through its subcommands at any depth.
// It returns the paths of the commands the words name, path itself when they name no subcommand
// of it, and the words that stand where a subcommand belongs and name none.
func descend(path string, c commands.Command, words []string) (paths, unknown []string) {
	if len(c.Subs) > 0 && len(words) > 0 {
		for _, name := range alternatives(words[0]) {
			i := slices.IndexFunc(c.Subs, func(s commands.Command) bool { return s.Name == name })
			if i < 0 {
				unknown = append(unknown, name)
				continue
			}
			below, bad := descend(path+" "+name, c.Subs[i], words[1:])
			paths, unknown = append(paths, below...), append(unknown, bad...)
		}
	}
	if len(paths) == 0 {
		paths = []string{path}
	}
	return paths, unknown
}

// shorten cuts a command as written to where it ends, for messages.
func shorten(s string) string {
	if at := commandEnd.FindStringIndex(s); at != nil {
		s = s[:at[0]]
	}
	if words := strings.Fields(s); len(words) > 4 {
		s = strings.Join(words[:4], " ")
	}
	return strings.TrimSpace(s)
}
