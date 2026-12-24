// Package tsrename holds the single TypeScript-to-Go rename table for the parity goldens.
// TypeScript 0.26 names the item figma-source-of-truth; Go renamed it to design-source-of-truth
// in ACG-27, with its --figma-* flags. The goldens recorded from TypeScript keep the old
// names, so tests translate them through this package.
package tsrename

import "strings"

const (
	tsID   = "figma-source-of-truth"
	goID   = "design-source-of-truth"
	tsFlag = "--figma-"
	goFlag = "--design-"
)

var textNames = strings.NewReplacer(
	tsID, goID,
	tsFlag, goFlag,
)

// Args translates command input recorded from TypeScript: the item id and the flag prefix.
// It returns a new slice and leaves args untouched.
func Args(args []string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		switch {
		case a == tsID:
			out[i] = goID
		case strings.HasPrefix(a, tsFlag):
			out[i] = goFlag + strings.TrimPrefix(a, tsFlag)
		default:
			out[i] = a
		}
	}
	return out
}

// Text translates recorded output text: the item id and the flag prefix.
func Text(s string) string { return textNames.Replace(s) }
