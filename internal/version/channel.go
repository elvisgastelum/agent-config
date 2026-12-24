package version

// Channels a release belongs to.
const (
	ChannelStable       = "stable"
	ChannelDevelopment  = "development"
	ChannelExperimental = "experimental"
)

// Classify returns the release line and channel of a release version (no
// leading "v"). The tag forms are:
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
	pre := sv.Pre
	if len(pre) == 0 {
		return LineMain, ChannelStable, true
	}
	line = LineMain
	if pre[0] == "gueyp" {
		line, pre = LineGueyp, pre[1:]
		if len(pre) == 1 && isNumeric(pre[0]) {
			return line, ChannelStable, true
		}
	}
	if len(pre) == 2 && isNumeric(pre[1]) {
		switch pre[0] {
		case "dev":
			return line, ChannelDevelopment, true
		case "exp":
			return line, ChannelExperimental, true
		}
	}
	return "", "", false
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
