package version

// installBase is the start of every install.sh one-liner: the raw URL of the repository,
// to which a line's branch and the script follow.
const installBase = "curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/"

// MainInstallCommand installs the main line's stable release (docs/install.md).
const MainInstallCommand = installBase + LineMain + "/install.sh | sh"

// gueypInstallCommand installs the gueyp line's experimental release with the gueyp
// branch's copy of install.sh, which trusts the gueyp signing identity (docs/release.md).
const gueypInstallCommand = installBase + LineGueyp + "/install.sh | sh -s -- --channel " + ChannelExperimental

// InstallCommandFor is the install one-liner of line: the install.sh of that line's
// branch, with the channel the line releases on. An unknown line gets the main line's.
func InstallCommandFor(line string) string {
	if line == LineGueyp {
		return gueypInstallCommand
	}
	return MainInstallCommand
}

// InstallCommand is the install one-liner of this build's release line.
func InstallCommand() string {
	return InstallCommandFor(ReleaseLine())
}
