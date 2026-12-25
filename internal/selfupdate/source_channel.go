package selfupdate

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/version"
)

// Channels an install can follow. ChannelPre is the legacy name of
// ChannelDevelopment: the receipt's legacy channel field holds it for any
// channel but stable, and --pre is the alias of --channel development.
const (
	ChannelStable = version.ChannelStable
	ChannelPre    = "pre"

	ChannelDevelopment  = version.ChannelDevelopment
	ChannelExperimental = version.ChannelExperimental
)

// ParseChannel maps a channel name to its canonical value: "pre" is the
// legacy name of "development". Matching is case-sensitive.
func ParseChannel(s string) (string, error) {
	switch s {
	case ChannelStable:
		return ChannelStable, nil
	case ChannelDevelopment, ChannelPre:
		return ChannelDevelopment, nil
	case ChannelExperimental:
		return ChannelExperimental, nil
	}
	return "", fmt.Errorf("unknown channel %q (want stable, development or experimental)", s)
}

func unknownLine(line string) error {
	return fmt.Errorf("unknown release line %q (want %s)", line, strings.Join(version.Lines(), " or "))
}

// classifyTag returns the release line and channel of a release version (no
// leading "v"); see version.Classify for the tag forms.
func classifyTag(v string) (line, channel string, ok bool) {
	return version.Classify(v)
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// isReleaseVersion reports whether v can be the version of a published
// release: it parses, has no build metadata, and is either stable or a
// pre-release whose last identifier is a numeric counter. A release tag
// always ends in a numeric counter when it is a pre-release; the default
// untagged build "0.30.0-dev" and goreleaser snapshots
// ("0.30.0-0.snapshot+<commit>") are not releases.
func isReleaseVersion(v string) bool {
	sv, err := version.Parse(v)
	if err != nil || sv.String() != v || sv.Build != "" {
		return false
	}
	if len(sv.Pre) == 0 {
		return true
	}
	return isDigits(sv.Pre[len(sv.Pre)-1])
}

// pick selects the release a line and channel follow among versions (no
// leading "v"), or "" when none qualifies.
//
// Each channel follows the newest tag (by compareRelease order) of its own
// form on its own line. Development and experimental also take a newer stable
// tag of the same line: on each line a stable X.Y.Z outranks every dev and exp
// tag of the same X.Y.Z (X.Y.Z-dev.N and X.Y.Z-exp.N on main,
// X.Y.Z-gueyp.dev.N and X.Y.Z-gueyp.exp.N on gueyp), so a follower of a
// pre-release channel is not left behind once the stable ships. The two pre-release
// channels are separate streams: experimental never takes a -dev tag and
// development never takes an -exp tag. Lines never mix: a main build never
// picks a -gueyp tag and a gueyp build never picks a main tag.
func pick(vs []string, line, channel string) string {
	var keep []string
	for _, v := range vs {
		l, c, ok := classifyTag(v)
		if ok && l == line && (c == channel || c == ChannelStable) {
			keep = append(keep, v)
		}
	}
	best := ""
	for _, v := range keep {
		if best == "" || compareRelease(v, best) > 0 {
			best = v
		}
	}
	return best
}

// compareRelease orders two release versions (no leading "v"): negative when a
// is older than b, zero when equal or when either does not parse (an
// unparseable version is never newer, as in version.IsNewer), positive when a
// is newer.
//
// On the main line this is plain semver. On the gueyp line a stable tag
// carries a pre-release part (X.Y.Z-gueyp.N), so plain semver would rank
// X.Y.Z-gueyp.dev.N and X.Y.Z-gueyp.exp.N above X.Y.Z-gueyp.N (the identifier
// "dev" sorts above the number); two classified tags of the same line
// therefore compare X.Y.Z first and, at equal X.Y.Z, rank the stable tag above
// every dev and exp tag. Any other pair (unclassified, or on different lines)
// compares as plain semver.
func compareRelease(a, b string) int {
	sa, errA := version.Parse(a)
	sb, errB := version.Parse(b)
	if errA != nil || errB != nil {
		return 0
	}
	la, ca, okA := classifyTag(a)
	lb, cb, okB := classifyTag(b)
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
	return version.Compare(sa, sb)
}

func cmpCore(a, b version.Semver) int {
	for _, p := range [][2]uint64{{a.Major, b.Major}, {a.Minor, b.Minor}, {a.Patch, b.Patch}} {
		if p[0] != p[1] {
			if p[0] < p[1] {
				return -1
			}
			return 1
		}
	}
	return 0
}

// errNoRelease marks a line and channel that have published nothing yet.
var errNoRelease = errors.New("no release")

type noRelease string

func (n noRelease) Error() string        { return "no " + string(n) + " agi release" }
func (n noRelease) Is(target error) bool { return target == errNoRelease }

// resolve picks the release a release line and channel follow (see pick for the
// rule). Every line publishes on Repo, so it reads the listing until a page
// holds a release of exactly this line and channel: a stable release alone does
// not end the search of a pre-release channel. The archived pre-cutover repository is never
// listed: its tags (alpha, beta) are not of any channel's form.
func (s *source) resolve(ctx context.Context, line, channel string) (ver, repo string, err error) {
	channel, err = ParseChannel(channel)
	if err != nil {
		return "", "", err
	}
	if !version.IsLine(line) {
		return "", "", unknownLine(line)
	}
	vs, err := s.versions(ctx, Repo, true, func(page []string) bool {
		return slices.ContainsFunc(page, func(v string) bool {
			l, c, ok := classifyTag(v)
			return ok && l == line && c == channel
		})
	})
	if err != nil {
		return "", "", err
	}
	if best := pick(vs, line, channel); best != "" {
		return best, Repo, nil
	}
	if channel == ChannelStable && line == version.LineMain {
		return "", "", errNoStable
	}
	return "", "", fmt.Errorf("%w for the %s line exists yet in %s", noRelease(channel), line, Repo)
}
