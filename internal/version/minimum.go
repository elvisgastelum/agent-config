package version

import (
	"fmt"
	"runtime/debug"
	"strings"
)

// modulePath is the Go module of agi, as build information records it.
const modulePath = "github.com/elvisgastelum/agent-config"

// CompareRelease orders two release versions (no leading "v"): negative when a
// is older than b, zero when equal or when either does not parse (an
// unparseable version is never newer, as in IsNewer), positive when a is newer.
//
// On the main line this is plain semver. On the gueyp line a stable tag
// carries a pre-release part (X.Y.Z-gueyp.N), so plain semver would rank
// X.Y.Z-gueyp.dev.N and X.Y.Z-gueyp.exp.N above X.Y.Z-gueyp.N (the identifier
// "dev" sorts above the number); two classified tags of the same line
// therefore compare X.Y.Z first and, at equal X.Y.Z, rank the stable tag above
// every dev and exp tag. Any other pair (unclassified, or on different lines)
// compares as plain semver.
func CompareRelease(a, b string) int {
	sa, errA := Parse(a)
	sb, errB := Parse(b)
	if errA != nil || errB != nil {
		return 0
	}
	la, ca, okA := Classify(a)
	lb, cb, okB := Classify(b)
	if okA && okB && la == lb {
		if c := cmpCore(sa, sb); c != 0 {
			return c
		}
		if sx, sy := ca == ChannelStable, cb == ChannelStable; sx != sy {
			if sx {
				return 1
			}
			return -1
		}
	}
	return Compare(sa, sb)
}

func cmpCore(a, b Semver) int {
	for _, p := range [][2]uint64{{a.Major, b.Major}, {a.Minor, b.Minor}, {a.Patch, b.Patch}} {
		if c := cmpUint(p[0], p[1]); c != 0 {
			return c
		}
	}
	return 0
}

// CheckMinimum checks that s can be a minimum version in a settings file: a release version of
// any line and channel.
func CheckMinimum(s string) error {
	if _, _, ok := Classify(s); !ok {
		return fmt.Errorf(`%q must be an agi release version such as 0.36.0 or 0.36.0-exp.1, without a leading "v"`, s)
	}
	return nil
}

// MeetsMinimum reports whether the build of version running is at least the release min. It
// serves every settings file that names a minimum, such as the plan repo's.
//
// Build metadata of running is ignored: a branch build (X.Y.Z+branch.g<hex>) and a "make install"
// build (X.Y.Z+3.g<hex>) count as the release they start from. known is false, and met with it,
// when what is left of running, or min, is no release version.
//
// Versions of one line compare as CompareRelease does. Across lines, a version of a marked line
// counts as the main release X.Y.Z, on either side: a gueyp release is numbered after the main
// release it is built on, and plain semver would never let it meet that release's minimum.
func MeetsMinimum(running, min string) (met, known bool) {
	running, _, _ = strings.Cut(running, "+")
	rl, _, okR := Classify(running)
	ml, _, okM := Classify(min)
	if !okR || !okM {
		return false, false
	}
	if rl != ml {
		running, min = mainRelease(rl, running), mainRelease(ml, min)
	}
	return CompareRelease(running, min) >= 0, true
}

// mainRelease is v, a release version of line, as the main line counts it.
func mainRelease(line, v string) string {
	if l, _ := lineByName(line); l.marker == "" {
		return v
	}
	core, _, _ := strings.Cut(v, "-")
	return core
}

// Running is the version of this build to compare with a minimum: Version, or, for a build
// without one, the module version that "go install ...@latest" records.
func Running() string {
	info, _ := debug.ReadBuildInfo()
	return running(Version, info)
}

func running(v string, info *debug.BuildInfo) string {
	base, _, _ := strings.Cut(v, "+")
	if _, _, ok := Classify(base); ok || info == nil || info.Main.Path != modulePath {
		return v
	}
	module := strings.TrimPrefix(info.Main.Version, "v")
	if _, _, ok := Classify(module); ok {
		return module
	}
	return v
}
