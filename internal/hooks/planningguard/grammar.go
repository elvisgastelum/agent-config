package planningguard

import (
	"regexp"
	"strings"
)

// The grammar of the Bash commands the planning, prd and sprint guards read. It holds only forms
// that bash and zsh read alike, so the words judged are the words the shell runs; whatever does
// not parse is refused. docs/planning-guard.md#allowed-command-forms defines it:
//
//	command  = simple { ( "&&" | "|" ) simple }
//	simple   = word { blank ( word | redirect ) }
//	word     = plain | quoted
//	redirect = ( ">" | ">>" | "1>" | "1>>" | "2>" | "2>>" ) [ blank ] word | "2>&1"
//
// This is the only reading of the command text. Do not add a check on the raw text beside it: if a
// form is unsafe, take it out of the grammar.

// simpleCommand is one parsed command: its words, with their quotes removed, and the files its
// redirects write. words is never empty and neither is any word.
type simpleCommand struct {
	words, outputs []string
}

// The refusal hints say what did not parse and the plain way to write it. They only word the
// message: every text the grammar does not match is refused, with OtherHint when none fits.
const (
	JoinHint       = "Join commands with && or a single |, or run each one in a Bash call of its own; loops and if are not read."
	EndHint        = "The command ends where a word is missing."
	DollarHint     = "Write values out instead of using variables or substitutions: run the inner command on its own first. Put a literal $ or backquote in single quotes."
	InputHint      = "Heredocs, here-strings and input redirects are not read: name the file as an argument, quote the text as one argument, pipe it from echo, or write a file with the Write tool."
	RedirectHint   = "Write a redirect as > file, >> file, 2> file or 2>&1 with a space before it: > file 2>&1 for &> file, and > /dev/stderr for >&2."
	GroupHint      = "Run commands without ( ), { }, loops or functions, and quote a word that holds a bracket or brace."
	GlobHint       = "Quote a pattern (find . -name '*.md') or name the files, and use test in place of [."
	BackslashHint  = "Write the command on one line, and put a word in quotes instead of using a backslash; inside double quotes a backslash may not end a line."
	PartQuoteHint  = "Put the whole word inside one pair of quotes: '--format=%h %s', not --format=\"%h %s\"."
	OpenQuoteHint  = "A quote is not closed."
	EmptyWordHint  = "Leave empty words ('' or \"\") out."
	CommentHint    = "Leave comments out, and quote a word that holds a #."
	ControlHint    = "Leave control characters other than newlines and tabs out."
	OtherHint      = "Quote the whole word when it holds anything but letters, digits and _ . / : , @ % + - =, or starts with =, and write a path out instead of ~."
	grammarSummary = " The guard reads only plain words and wholly quoted words, joined by && or |, with > file, >> file, 2> file or 2>&1 after them."
)

// GrammarDetail is the detail a command that does not parse is denied with.
func GrammarDetail(hint string) string {
	return "this form of command is not one the guard reads. " + hint + grammarSummary
}

// redirectOperator is a redirect up to its file, or the whole of 2>&1.
var redirectOperator = regexp.MustCompile(`^(?:2>&1|[12]?>>?)`)

// parser reads a command from left to right. hint is set, once, where the text stops matching.
type parser struct {
	text    string
	at      int
	windows bool
	hint    string
}

// parseCommand parses a Bash command into pipelines joined by &&, each the commands joined by |. A
// non-empty detail refuses the command.
func parseCommand(command string, windows bool) (list [][]simpleCommand, detail string) {
	p := &parser{text: strings.Trim(command, " \t\n"), windows: windows}
	pipeline := []simpleCommand{}
	for {
		c := p.simple()
		if p.hint != "" {
			return nil, GrammarDetail(p.hint)
		}
		pipeline = append(pipeline, c)
		switch {
		case p.at == len(p.text):
			return append(list, pipeline), ""
		case strings.HasPrefix(p.text[p.at:], "&&"):
			p.at += 2
			list, pipeline = append(list, pipeline), nil
		default: // simple stops only at the end, && or a single |
			p.at++
		}
		p.blanks()
	}
}

// simple reads one command and stops at the end, at && or at a single |.
func (p *parser) simple() (c simpleCommand) {
	c.words = append(c.words, p.word())
	for p.hint == "" {
		blank := p.blanks()
		rest := p.text[p.at:]
		if rest == "" || strings.HasPrefix(rest, "&&") ||
			rest[0] == '|' && !strings.HasPrefix(rest, "||") && !strings.HasPrefix(rest, "|&") {
			break
		}
		if !blank {
			p.refuse()
			break
		}
		operator := redirectOperator.FindString(rest)
		p.at += len(operator)
		switch operator {
		case "":
			c.words = append(c.words, p.word())
		case "2>&1":
		default:
			p.blanks()
			if p.at < len(p.text) && strings.IndexByte("&|!<>(", p.text[p.at]) >= 0 {
				p.hint = RedirectHint
				return c
			}
			c.outputs = append(c.outputs, p.word())
		}
	}
	return c
}

// blanks skips spaces and tabs and reports whether there were any.
func (p *parser) blanks() bool {
	from := p.at
	for p.at < len(p.text) && (p.text[p.at] == ' ' || p.text[p.at] == '\t') {
		p.at++
	}
	return p.at > from
}

// word reads one word: a plain one, or one wholly inside a pair of quotes. What follows it is for
// simple to judge.
func (p *parser) word() string {
	if p.at < len(p.text) && (p.text[p.at] == '\'' || p.text[p.at] == '"') {
		return p.quoted(p.text[p.at])
	}
	from := p.at
	for p.at < len(p.text) && p.plain(p.at, from) {
		p.at++
	}
	if p.at == from {
		p.refuse()
	}
	return p.text[from:p.at]
}

// plain reports whether the byte at i stands for itself in an unquoted word that starts at from.
// zsh expands a word that starts with =. On Windows a word may hold an 8.3 short name, as in
// C:/Users/RUNNER~1/repo: Git Bash expands a ~ only at the start of a word or after a = or a :.
// Other systems have no such names, and there zsh with extended_glob reads the ~ as a pattern.
func (p *parser) plain(i, from int) bool {
	c := p.text[i]
	switch {
	case isNameByte(c):
		return true
	case c == '=':
		return i > from
	case c == '~':
		return p.windows && i > from && (isNameByte(p.text[i-1]) || p.text[i-1] == '-') &&
			i+1 < len(p.text) && isDigit(p.text[i+1])
	}
	return strings.IndexByte("./:,@%+-", c) >= 0
}

func isNameByte(c byte) bool {
	return c == '_' || isDigit(c) || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// quoted reads a word inside one pair of quotes and returns its value. Nothing expands in single
// quotes. In double quotes a backslash escapes $, a backquote, " and itself, and stays before
// anything else; a $ stands for itself only before a dot, as in the JSON path '$.a'.
func (p *parser) quoted(quote byte) string {
	var value strings.Builder
	for i := p.at + 1; i < len(p.text); i++ {
		c, next := p.text[i], byte(0)
		if i+1 < len(p.text) {
			next = p.text[i+1]
		}
		switch {
		case c == quote:
			if value.Len() == 0 {
				p.hint = EmptyWordHint
			}
			p.at = i + 1
			return value.String()
		case c < ' ' && c != '\n' && c != '\t' || c == 0x7f:
			p.hint = ControlHint
			return ""
		case quote == '\'':
		case c == '`' || c == '$' && next != '.':
			p.hint = DollarHint
			return ""
		case c == '\\' && next == '\n':
			p.hint = BackslashHint
			return ""
		case c == '\\' && next != 0 && strings.IndexByte("$`\"\\", next) >= 0:
			i++
			c = next
		}
		value.WriteByte(c)
	}
	p.hint = OpenQuoteHint
	return ""
}

// refuse sets the hint for the text at the current position, which the grammar does not match.
func (p *parser) refuse() {
	rest := p.text[p.at:]
	if rest == "" {
		p.hint = EndHint
		return
	}
	switch c := rest[0]; {
	case strings.HasPrefix(rest, "&>"), c == '>':
		p.hint = RedirectHint
	case strings.IndexByte(";&|\n", c) >= 0:
		p.hint = JoinHint
	case c == '$', c == '`':
		p.hint = DollarHint
	case c == '<':
		p.hint = InputHint
	case strings.IndexByte("(){}", c) >= 0:
		p.hint = GroupHint
	case strings.IndexByte("*?[]", c) >= 0:
		p.hint = GlobHint
	case c == '\\':
		p.hint = BackslashHint
	case c == '\'', c == '"', p.at > 0 && (p.text[p.at-1] == '\'' || p.text[p.at-1] == '"'):
		p.hint = PartQuoteHint
	case c == '#':
		p.hint = CommentHint
	case c < ' ', c == 0x7f:
		p.hint = ControlHint
	default:
		p.hint = OtherHint
	}
}
