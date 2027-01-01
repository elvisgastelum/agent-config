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

// removedFlag and its value removedValue are the one option the recorded commands give that Go
// removed: agi refuses it, and the rest of those scenarios still has to match.
const (
	removedFlag  = "--review"
	removedValue = "review-risk=deep"
)

// Args translates command input recorded from TypeScript: the item id, the flag prefix, and the
// removed option, which goes with its value. It returns a new slice and leaves args untouched.
func Args(args []string) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == tsID:
			out = append(out, goID)
		case a == removedFlag && i+1 < len(args) && args[i+1] == removedValue:
			i++
		case strings.HasPrefix(a, tsFlag):
			out = append(out, goFlag+strings.TrimPrefix(a, tsFlag))
		default:
			out = append(out, a)
		}
	}
	return out
}

// Text translates recorded output text: the item id and the flag prefix.
func Text(s string) string { return textNames.Replace(s) }
