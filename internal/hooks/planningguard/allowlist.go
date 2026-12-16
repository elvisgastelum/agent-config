package planningguard

import (
	"regexp"
	"strings"
)

// AllowList is a set of lower-case command names a guard permits. A guard that holds its Bash
// to an allow-list checks the raw words of every simple command with Check, before wrappers
// and assignments are skipped, so nothing that changes which program runs gets through.
type AllowList map[string]bool

// NewAllowList returns the set of names.
func NewAllowList(names ...string) AllowList {
	l := make(AllowList, len(names))
	for _, n := range names {
		l[n] = true
	}
	return l
}

// Kind is the outcome of AllowList.Check.
type Kind int

const (
	// KindOK: the command is listed, or the words hold no command.
	KindOK Kind = iota
	// KindAssignment: a NAME= or NAME+= word is in command position (also a standalone one).
	KindAssignment
	// KindUnknown: the command name comes from a variable or substitution.
	KindUnknown
	// KindPath: the command word holds a / or a \, so it runs a file the guard cannot check.
	KindPath
	// KindNotListed: the command name is not in the list.
	KindNotListed
)

// Verdict is the typed outcome of AllowList.Check.
type Verdict struct {
	Kind Kind
	// Name is the normalized command name (lower case, .exe trimmed) for KindNotListed.
	Name string
}

// assignmentWord is a NAME= or NAME+= word.
var assignmentWord = regexp.MustCompile(`^\w+\+?=`)

// Check inspects the raw words of one simple command (its non-redirect words, before
// commandWords skips assignments and wrappers) and returns the verdict on its command word.
// Reserved words such as `then` or `{` are skipped as commandWords skips them; a loop head
// (`for`, `select`) has no command. A leading `(` of a subshell is dropped from the word it is
// glued to, and a lone `(` is skipped, so `(python3 -c x)` is checked as python3.
func (l AllowList) Check(texts []string) Verdict { return l.CheckFunc(texts, nil) }

// CheckFunc is Check with one more way to be listed: a name that extra (when not nil) accepts,
// such as the python3.N names a list cannot spell out.
func (l AllowList) CheckFunc(texts []string, extra func(name string) bool) Verdict {
	for _, text := range texts {
		text = strings.TrimLeft(text, "(")
		switch {
		case text == "" || reservedWords[text]:
			continue
		case loopHeadWords[text]:
			return Verdict{}
		case assignmentWord.MatchString(text):
			return Verdict{Kind: KindAssignment}
		case Unknown(text):
			return Verdict{Kind: KindUnknown}
		case strings.ContainsAny(text, `/\`):
			return Verdict{Kind: KindPath}
		}
		name := strings.TrimSuffix(strings.ToLower(text), ".exe")
		if l[name] || (extra != nil && extra(name)) {
			return Verdict{}
		}
		return Verdict{Kind: KindNotListed, Name: name}
	}
	return Verdict{}
}
