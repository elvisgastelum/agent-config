package briefguard

import (
	"strings"
	"unicode/utf8"
)

// The quoting of a command that shellsplit does not read: comments and $'...'. brief-guard runs on
// every Bash call, so unlike the planning guards it cannot hold commands to a small grammar.

const (
	// AnsiQuoteDetail is the detail a command holding $'...' quoting is denied with.
	AnsiQuoteDetail = "$'...' quoting cannot be checked: its escapes and quotes read differently to the guard and the shell. Use '...' or \"...\"."
	// CommentDetail is the detail a command holding a shell comment is denied with.
	CommentDetail = "shell comments (#) cannot be checked: a quote inside one would hide the commands after it. Leave comments out."
)

// Quote kinds of quoteKinds.
const (
	kindNone   byte = 0
	kindSingle byte = '\''
	kindDouble byte = '"'
	kindEscape byte = '\\'
)

// hasAnsiQuote reports whether command holds $'...' quoting, also when a backslash-newline line
// continuation splits the $ from the quote ($\<newline>'), which the shell joins again.
func hasAnsiQuote(command string) bool {
	return strings.Contains(joinUnquoted(command), "$'")
}

// joinUnquoted removes the line continuations the shell joins: backslash-newline (and
// backslash-CRLF) outside single quotes. joinContinuations removes every one.
func joinUnquoted(command string) string {
	if !strings.Contains(command, "\\\n") && !strings.Contains(command, "\\\r\n") {
		return command
	}
	// Only a backslash that is neither single-quoted nor itself escaped starts a continuation,
	// so the joined text keeps the quoting zsh sees.
	kinds := quoteKinds(command)
	var b strings.Builder
	for i := 0; i < len(command); i++ {
		if command[i] == '\\' && kinds[i] != kindSingle && kinds[i] != kindEscape {
			if i+1 < len(command) && command[i+1] == '\n' {
				i++
				continue
			}
			if i+2 < len(command) && command[i+1] == '\r' && command[i+2] == '\n' {
				i += 2
				continue
			}
		}
		b.WriteByte(command[i])
	}
	return b.String()
}

// commentDetail is CommentDetail for a command holding a shell comment, or "". Neither the splitter nor quoteKinds
// knows #, so a quote inside a comment (ls #') would open a string that hides every command up
// to the matching quote on a later line. It fails closed: an unquoted # passes only right after
// $ ($#) or an unquoted word character (notes#1); after anything else (a space, an operator, a
// backslash-escaped character, a backslash-newline, `, <, >, {) it counts as a comment.
func commentDetail(command string) string {
	kinds := quoteKinds(command)
	for i := 0; i < len(command); i++ {
		if command[i] != '#' || kinds[i] != kindNone {
			continue
		}
		if i == 0 || kinds[i-1] != kindNone || !inWordBeforeHash(command[i-1]) {
			return CommentDetail
		}
	}
	return ""
}

// inWordBeforeHash reports whether c, unquoted right before a #, keeps the # inside a word.
func inWordBeforeHash(c byte) bool {
	return c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
		strings.IndexByte("._-/:=+,@%", c) >= 0
}

// heredocOperator is the length of a `<<` or `<<-` operator (not the `<<<` here-string) at the
// start of s, or 0.
func heredocOperator(s string) int {
	if !strings.HasPrefix(s, "<<") || strings.HasPrefix(s, "<<<") {
		return 0
	}
	if strings.HasPrefix(s, "<<-") {
		return 3
	}
	return 2
}

// isLineTerminator is what JavaScript's `.` does not match.
func isLineTerminator(r rune) bool {
	return r == '\n' || r == '\r' || r == 0x2028 || r == 0x2029
}

// heredocDelimiter is HEREDOC_DELIMITER,
// /^[ \t]*(?:(["'])(.*?)\1|(\\)?([^\s"'();&|<>]+))/: the delimiter word after `<<`, and
// whether it is quoted ('EOF', "EOF", \EOF: the body never expands).
func heredocDelimiter(s string) (delimiter string, quoted, ok bool) {
	k := 0
	for k < len(s) && (s[k] == ' ' || s[k] == '\t') {
		k++
	}
	if k == len(s) {
		return "", false, false
	}
	if q := s[k]; q == '\'' || q == '"' {
		for j, r := range s[k+1:] {
			if r == rune(q) {
				return s[k+1 : k+1+j], true, true
			}
			if isLineTerminator(r) {
				break
			}
		}
		return "", false, false
	}
	word := func(from int) string {
		end := from
		for end < len(s) {
			r, size := utf8.DecodeRuneInString(s[end:])
			if jsSpace(r) || strings.ContainsRune(`"'();&|<>`, r) {
				break
			}
			end += size
		}
		return s[from:end]
	}
	if s[k] == '\\' {
		if w := word(k + 1); w != "" {
			return w, true, true
		}
	}
	if w := word(k); w != "" {
		return w, false, true
	}
	return "", false, false
}

// afterHeredocs is where the heredoc bodies starting at from end: each runs through a line
// holding its delimiter, after any leading tabs.
func afterHeredocs(command string, from int, delimiters []string) int {
	at := from
	for _, delimiter := range delimiters {
		for at < len(command) {
			lineEnd := len(command)
			if next := strings.IndexByte(command[at:], '\n'); next != -1 {
				lineEnd = at + next
			}
			line := strings.TrimLeft(command[at:lineEnd], "\t")
			at = lineEnd + 1
			if line == delimiter {
				break
			}
		}
	}
	return min(at, len(command))
}

// quoteKinds is the quoting around each byte: the single or double quote it sits in,
// kindEscape for a backslash-escaped one, kindNone outside quotes. Heredoc bodies count as
// single-quoted when the delimiter is quoted (nothing expands) and as double-quoted otherwise.
func quoteKinds(command string) []byte {
	kinds := make([]byte, len(command))
	type pendingDoc struct {
		delimiter string
		quoted    bool
	}
	var pending []pendingDoc
	quote := kindNone
	for i := 0; i < len(command); i++ {
		c := command[i]
		kinds[i] = quote
		switch {
		case quote == kindSingle:
			if c == '\'' {
				quote = kindNone
			}
		case c == '\\':
			if i+1 < len(command) {
				i++
				kinds[i] = kindEscape
			}
		case c == '\'' && quote == kindNone:
			quote = kindSingle
		case c == '"':
			if quote != kindNone {
				quote = kindNone
			} else {
				quote = kindDouble
			}
		case quote == kindNone && c == '<' && heredocOperator(command[i:]) > 0:
			op := heredocOperator(command[i:])
			if delimiter, quoted, ok := heredocDelimiter(command[i+op:]); ok {
				pending = append(pending, pendingDoc{delimiter, quoted})
			}
			i += op - 1
		case quote == kindNone && c == '\n' && len(pending) > 0:
			at := i + 1
			for _, doc := range pending {
				end := afterHeredocs(command, at, []string{doc.delimiter})
				fill := kindDouble
				if doc.quoted {
					fill = kindSingle
				}
				for j := at; j < end; j++ {
					kinds[j] = fill
				}
				at = end
			}
			pending = nil
			i = at - 1
		}
	}
	return kinds
}
