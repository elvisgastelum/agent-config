package planrepo

import "strings"

const (
	conflictStart = "<<<<<<<"
	conflictEnd   = ">>>>>>>"
)

// HasConflictMarkers reports whether a line of text starts a git conflict. A line of ======= is also a
// Markdown heading and >>>>>>> a quote, so only <<<<<<< counts. Inside a closed code fence it is an
// example, unless its >>>>>>> is not in the same fence: then one side of a conflict holds the fence.
// A real conflict that lies inside a fence is found by git's index (planstore reads it, and Sync writes it).
func HasConflictMarkers(text string) bool {
	if !strings.Contains(text, conflictStart) {
		return false
	}
	lines := strings.Split(text, "\n")
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	// longest[i] is the longest closing fence of ` and of ~ from line i on. A fence that never closes
	// hides nothing: its lines are looked at like any other.
	longest := make([][2]int, len(lines)+1)
	for i := len(lines) - 1; i >= 0; i-- {
		longest[i] = longest[i+1]
		if mark, info, ok := codeFence(lines[i]); ok && info == "" {
			at := &longest[i][fenceKind(mark)]
			*at = max(*at, len(mark))
		}
	}
	for i := 0; i < len(lines); i++ {
		if isMarker(lines[i], conflictStart) {
			return true
		}
		mark, _, ok := codeFence(lines[i])
		if !ok || longest[i+1][fenceKind(mark)] < len(mark) {
			continue
		}
		open := false
		for j := i + 1; j < len(lines); j++ {
			if end, info, ok := codeFence(lines[j]); ok && info == "" && strings.HasPrefix(end, mark) {
				if open {
					return true
				}
				i = j
				break
			}
			switch {
			case isMarker(lines[j], conflictStart):
				open = true
			case isMarker(lines[j], conflictEnd):
				open = false
			}
		}
	}
	return false
}

// fenceKind is 0 for a fence of ` and 1 for one of ~.
func fenceKind(mark string) int {
	if mark[0] == '~' {
		return 1
	}
	return 0
}

func isMarker(line, marker string) bool {
	rest, ok := strings.CutPrefix(line, marker)
	return ok && (rest == "" || rest[0] == ' ')
}

// codeFence splits a line that opens or closes a fenced code block into its run of ` or ~ and the
// text after it.
func codeFence(line string) (mark, info string, ok bool) {
	s := strings.TrimLeft(line, " ")
	if len(line)-len(s) > 3 || s == "" || (s[0] != '`' && s[0] != '~') {
		return "", "", false
	}
	rest := strings.TrimLeft(s, s[:1])
	mark, info = s[:len(s)-len(rest)], strings.TrimSpace(rest)
	if len(mark) < 3 || (s[0] == '`' && strings.Contains(info, "`")) {
		return "", "", false
	}
	return mark, info, true
}
