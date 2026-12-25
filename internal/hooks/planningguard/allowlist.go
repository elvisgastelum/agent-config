package planningguard

import (
	"regexp"
	"strings"
)

// AllowList is a set of lower-case command names a guard permits.
type AllowList map[string]bool

// NewAllowList returns the set of names.
func NewAllowList(names ...string) AllowList {
	l := make(AllowList, len(names))
	for _, n := range names {
		l[n] = true
	}
	return l
}

// assignmentWord is a NAME= or NAME+= word.
var assignmentWord = regexp.MustCompile(`^\w+\+?=`)

// foldedName is a command word as the guards match it: in lower case without .exe, so Git, GIT and
// git.exe are git.
func foldedName(word string) string { return strings.TrimSuffix(strings.ToLower(word), ".exe") }

// Check returns the folded name of a command's first word, and the detail it is denied with when
// it sets a variable, runs a file by path, or is not on the list. notListed gives the last one;
// it may return "" for a name the list cannot spell out, such as python3.12.
func (l AllowList) Check(word string, notListed func(name string) string) (name, detail string) {
	name = foldedName(word)
	switch {
	case assignmentWord.MatchString(word):
		return name, EnvAssignDetail
	case strings.ContainsAny(word, `/\`):
		return name, PathCommandDetail
	case l[name]:
		return name, ""
	}
	return name, notListed(name)
}
