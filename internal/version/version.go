// Package version holds the CLI version and semver helpers.
package version

// Version is the CLI version. It is set at build time with
// -ldflags "-X github.com/elvisgastelum/agent-config/internal/version.Version=X.Y.Z".
var Version = "0.30.0-dev"

// Release lines. A line is the source tree a build comes from; every release
// channel publishes builds of one line.
const (
	// LineMain is the main line, the default.
	LineMain = "main"
	// LineGueyp is the gueyp line.
	LineGueyp = "gueyp"
)

// Line is the release line of this build. It is set at build time with
// -ldflags "-X github.com/elvisgastelum/agent-config/internal/version.Line=main".
// Read it through ReleaseLine, which maps an empty or unknown value to
// LineMain.
var Line = LineMain

// ReleaseLine returns the release line of this build: Line when it is a known
// line, otherwise LineMain.
func ReleaseLine() string {
	if IsLine(Line) {
		return Line
	}
	return LineMain
}

// IsLine reports whether s names a known release line.
func IsLine(s string) bool {
	return s == LineMain || s == LineGueyp
}

// FirstGoVersion is the lowest version of the Go era; anything below it is
// the TypeScript era.
const FirstGoVersion = "0.30.0-0"

// String returns the current version.
func String() string {
	return Version
}

// IsNewer reports whether v is a newer semver than than. It is false when
// either value does not parse.
func IsNewer(v, than string) bool {
	a, err := Parse(v)
	if err != nil {
		return false
	}
	b, err := Parse(than)
	if err != nil {
		return false
	}
	return Compare(a, b) > 0
}

// IsTSEra reports whether v parses and is older than FirstGoVersion.
func IsTSEra(v string) bool {
	a, err := Parse(v)
	if err != nil {
		return false
	}
	first, err := Parse(FirstGoVersion)
	if err != nil {
		return false
	}
	return Compare(a, first) < 0
}
