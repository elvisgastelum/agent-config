package version

// installBase is the start of every install.sh one-liner: the raw URL of the repository,
// to which a line's branch and the script follow.
const installBase = "curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/"

// MainInstallCommand installs the main line's stable release (docs/install.md).
const MainInstallCommand = installBase + LineMain + "/install.sh | sh"

// InstallChannel is the channel that line's install one-liner asks for, or "" for an unknown line.
func InstallChannel(line string) string {
	l, _ := lineByName(line)
	return l.installChannel
}

// InstallCommandFor is the install one-liner of line: the install.sh of that line's
// branch, which trusts that line's signers (docs/release.md), with the channel the line
// releases on. An unknown line gets the main line's.
func InstallCommandFor(line string) string {
	l, ok := lineByName(line)
	if !ok {
		return MainInstallCommand
	}
	cmd := installBase + l.name + "/install.sh | sh"
	if l.installChannel != ChannelStable {
		cmd += " -s -- --channel " + l.installChannel
	}
	return cmd
}

// InstallCommand is the install one-liner of this build's release line.
func InstallCommand() string {
	return InstallCommandFor(ReleaseLine())
}
