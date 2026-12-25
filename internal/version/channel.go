package version

// Channels a release belongs to.
const (
	ChannelStable       = "stable"
	ChannelDevelopment  = "development"
	ChannelExperimental = "experimental"
)

// Classify returns the release line and channel of a release version (no
// leading "v"), by the version forms of the lines table:
//
//	main line:  X.Y.Z, X.Y.Z-dev.N, X.Y.Z-exp.N
//	gueyp line: X.Y.Z-gueyp.N, X.Y.Z-gueyp.dev.N, X.Y.Z-gueyp.exp.N
//
// N is a numeric identifier. Any other form (alpha, beta, rc, a marker
// without a counter, build metadata) is not a release of any channel.
func Classify(v string) (line, channel string, ok bool) {
	sv, err := Parse(v)
	if err != nil || sv.String() != v || sv.Build != "" {
		return "", "", false
	}
	for _, l := range lines {
		if channel, ok := l.channelOf(sv.Pre); ok {
			return l.name, channel, true
		}
	}
	return "", "", false
}

// channelOf returns the channel of the pre-release identifiers pre on line l,
// or false when they are not a version form of l.
func (l lineSpec) channelOf(pre []string) (string, bool) {
	if l.marker == "" {
		if len(pre) == 0 {
			return ChannelStable, true
		}
	} else {
		if len(pre) == 0 || pre[0] != l.marker {
			return "", false
		}
		pre = pre[1:]
		if len(pre) == 1 && isNumeric(pre[0]) {
			return ChannelStable, true
		}
	}
	if len(pre) == 2 && isNumeric(pre[1]) {
		switch pre[0] {
		case "dev":
			return ChannelDevelopment, true
		case "exp":
			return ChannelExperimental, true
		}
	}
	return "", false
}

// CurrentChannel is the channel of this build's Version. A version that is not
// a release version (the untagged "0.30.0-dev", goreleaser snapshots) is on the
// experimental channel.
func CurrentChannel() string {
	if _, ch, ok := Classify(Version); ok {
		return ch
	}
	return ChannelExperimental
}
