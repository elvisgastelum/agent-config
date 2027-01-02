package inbox

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/elvisgastelum/agent-config/internal/planrepo"
	"github.com/elvisgastelum/agent-config/internal/planstore"
)

// How much of a teammate's text the inbox shows, in bytes as it is written.
const (
	maxName     = 80
	maxTopic    = 60
	maxTitle    = 120
	maxQuestion = 200
	maxAnswer   = 400
)

// quoted is a text of a teammate: on one line, in double quotes that nothing in it can close, without a character
// that does not show or that could start markup, and cut to limit bytes. It says how long a text is that was cut.
func quoted(s string, limit int) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		c := plain(r)
		if b.Len()-1+len(c) > limit {
			return fmt.Sprintf(`%s" (cut, %d characters in all)`, b.String(), utf8.RuneCountInString(s))
		}
		b.WriteString(c)
	}
	return b.String() + `"`
}

// plain is r, or an escape for one that could end the quotes, be read as a tag or a code fence, or hide something.
func plain(r rune) string {
	switch {
	case r == '\n':
		return `\n`
	case r == '\t':
		return `\t`
	case r == '"' || r == '\\':
		return `\` + string(r)
	case r == '<' || r == '>' || r == '`':
		return fmt.Sprintf(`\x%02x`, r)
	case !unicode.IsPrint(r) || unicode.In(r, unicode.Variation_Selector, unicode.Other_Default_Ignorable_Code_Point):
		return fmt.Sprintf(`\u{%x}`, r)
	}
	return string(r)
}

var plainName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/:%-]*$`)

// ident is an id or a name in a record: as it is when it has the form of one, else quoted.
func ident(s string) string {
	if len(s) <= maxName && plainName.MatchString(s) {
		return s
	}
	return quoted(s, maxName)
}

// who is the person of an origin as a record names them.
func who(o planstore.Origin) string {
	if o.Actor == "" {
		return "somebody without a name"
	}
	return ident(o.Actor)
}

// whoFrom is who with the session and the repository.
func whoFrom(o planstore.Origin) string {
	name := who(o)
	var in []string
	if o.Session != "" {
		in = append(in, "session "+ident(o.Session))
	}
	if o.Repo != "" {
		in = append(in, ident(o.Repo))
	}
	if len(in) > 0 {
		name += " (" + strings.Join(in, ", ") + ")"
	}
	return name
}

// mismatch is a line that says that the author of the commit that brought file is not the person that the record
// names, "" when they agree or file is in no commit yet. what is what the record is about.
func mismatch(what string, o planstore.Origin, file string, by map[string]planrepo.Author) string {
	a, ok := by[file]
	if !ok || isAuthor(o.Actor, a) {
		return ""
	}
	said := "names " + ident(o.Actor)
	if o.Actor == "" {
		said = "names nobody"
	}
	return fmt.Sprintf("  AUTHOR MISMATCH: %s %s, but the commit that brought it is by %s. Check with them before you rely on it.\n", what, said, quoted(a.Name, maxName))
}

// isAuthor reports whether the author of a commit can be the person with the handle. agi records the handle of
// agi.actor or user.name, and git the user.name and user.email, so the handle must be the name, without regard to
// case, spaces and punctuation, the handle that agi makes of the name, or the part of the address before the @. The addresses that GitHub and GitLab give
// out to hide the real one hold the handle after a number.
func isAuthor(actor string, a planrepo.Author) bool {
	if actor == "" {
		return false
	}
	if fold(a.Name) == fold(actor) {
		return true
	}
	if h, ok := planstore.HandleFromName(a.Name); ok && fold(h) == fold(actor) {
		return true
	}
	user, host, _ := strings.Cut(a.Email, "@")
	if strings.HasPrefix(strings.ToLower(host), "users.noreply.") {
		if rest := strings.TrimLeft(user, "0123456789"); rest != user && rest != "" && strings.ContainsRune("+-", rune(rest[0])) {
			user = rest[1:]
		}
	} else {
		user, _, _ = strings.Cut(user, "+")
	}
	return strings.EqualFold(user, actor)
}

// fold is s in lower case without spaces and punctuation of a handle. Other characters stay, so a name that only
// looks like the handle is another one.
func fold(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case strings.ContainsRune(" ._-", r):
			return -1
		case 'A' <= r && r <= 'Z':
			return r + 'a' - 'A'
		}
		return r
	}, s)
}
