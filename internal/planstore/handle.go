package planstore

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// latinLetters are the Latin letters that Unicode does not take apart into a plain letter and a mark.
var latinLetters = map[rune]string{
	'ß': "ss", 'æ': "ae", 'œ': "oe", 'ø': "o", 'ł': "l", 'đ': "d", 'ð': "d", 'þ': "th", 'ħ': "h", 'ı': "i",
}

// HandleFromName is the handle for a git name: a name that is a handle stays as it is, and another one, such
// as "Ana López", is written in lower case without marks and with "-" between its words, as "ana-lopez".
//
// It is false for an email address, which is never recorded, and for a name with a letter or digit that has no
// plain Latin form: leaving it out would give two different people one handle.
func HandleFromName(name string) (string, bool) {
	if ValidHandle(name) {
		return name, true
	}
	if strings.Contains(name, "@") {
		return "", false
	}
	var b strings.Builder
	gap := false
	// NFD, not NFKD: a full-width or other look-alike letter must not become a plain one.
	for _, r := range norm.NFD.String(name) {
		r = unicode.ToLower(r)
		plain := latinLetters[r]
		switch {
		case 'a' <= r && r <= 'z' || '0' <= r && r <= '9':
			plain = string(r)
		case plain != "":
		case r == '\'' || r == '’':
			continue // O'Brien is obrien
		case unicode.Is(unicode.Mn, r) && b.Len() > 0 && !gap:
			continue // the mark of an accented letter
		case unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r):
			gap = b.Len() > 0
			continue
		default:
			return "", false
		}
		if gap {
			b.WriteByte('-')
			gap = false
		}
		b.WriteString(plain)
	}
	handle := b.String()
	if len(handle) > maxHandle {
		handle = strings.TrimRight(handle[:maxHandle], "-")
	}
	return handle, ValidHandle(handle)
}
