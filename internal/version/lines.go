package version

import "slices"

// lineSpec describes one release line. The lines table is the only place in Go
// that knows a line's version forms, channels and signers: a new line is one
// entry here plus its release workflow. install.sh and install.ps1 keep their
// own copy, and tests/install fails when a copy and this table disagree.
type lineSpec struct {
	// name is the line's name (Line, the receipt) and the branch whose
	// install.sh and install.ps1 install it.
	name string
	// marker is the first pre-release identifier of every version of the
	// line. Empty means the unmarked forms X.Y.Z, X.Y.Z-dev.N and X.Y.Z-exp.N;
	// a marker M gives X.Y.Z-M.N, X.Y.Z-M.dev.N and X.Y.Z-M.exp.N. Markers are
	// unique, and never "dev" or "exp".
	marker string
	// installChannel is the channel the line's install one-liner asks for.
	installChannel string
	// minSwitch is the oldest version of the line a switch may install: the
	// first release that keeps the items and settings it does not know when it
	// saves config.json. Empty means no release of the line does so yet.
	minSwitch string
	// signers are the branches whose release.yml signs the line's releases.
	signers []lineSigner
}

// lineSigner is a branch trusted to sign the releases of some channels.
type lineSigner struct {
	branch   string
	channels []string
}

// Branches whose release workflow signs releases.
const (
	BranchMain  = "main"
	BranchNext  = "next"
	BranchGueyp = "gueyp"
)

// lines is the table of release lines. The next branch signs only development
// and experimental releases of the main line, never a stable one.
var lines = []lineSpec{
	{
		name:           LineMain,
		installChannel: ChannelStable,
		minSwitch:      "0.33.0",
		signers: []lineSigner{
			{BranchMain, []string{ChannelStable, ChannelDevelopment, ChannelExperimental}},
			{BranchNext, []string{ChannelDevelopment, ChannelExperimental}},
		},
	},
	{
		name:           LineGueyp,
		marker:         "gueyp",
		installChannel: ChannelExperimental,
		minSwitch:      "0.35.0-gueyp.exp.1",
		signers: []lineSigner{
			{BranchGueyp, []string{ChannelStable, ChannelDevelopment, ChannelExperimental}},
		},
	},
}

// lineByName finds a line in the table. An unknown name is not found; it never
// falls back to another line.
func lineByName(name string) (lineSpec, bool) {
	for _, l := range lines {
		if l.name == name {
			return l, true
		}
	}
	return lineSpec{}, false
}

// Lines returns the names of the known release lines, the main line first.
func Lines() []string {
	names := make([]string, 0, len(lines))
	for _, l := range lines {
		names = append(names, l.name)
	}
	return names
}

// MinSwitchVersion returns the oldest version of line that a switch to another
// line or to an older version may install, or "" when no release of the line
// qualifies yet or the line is unknown.
func MinSwitchVersion(line string) string {
	l, _ := lineByName(line)
	return l.minSwitch
}

// SetMinSwitchVersion overrides the MinSwitchVersion of line and returns a
// function that restores it. It is a seam for tests.
func SetMinSwitchVersion(line, oldest string) (restore func()) {
	i := slices.IndexFunc(lines, func(l lineSpec) bool { return l.name == line })
	old := lines[i].minSwitch
	lines[i].minSwitch = oldest
	return func() { lines[i].minSwitch = old }
}

// SignerBranches returns the branches trusted to sign the releases of line on
// any channel, or nil for an unknown line.
func SignerBranches(line string) []string {
	l, _ := lineByName(line)
	var branches []string
	for _, s := range l.signers {
		branches = append(branches, s.branch)
	}
	return branches
}

// ChannelSignerBranches returns the branches trusted to sign a release of line
// on channel, or nil when the line or the channel is unknown.
func ChannelSignerBranches(line, channel string) []string {
	l, _ := lineByName(line)
	var branches []string
	for _, s := range l.signers {
		if slices.Contains(s.channels, channel) {
			branches = append(branches, s.branch)
		}
	}
	return branches
}
