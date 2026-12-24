package selfupdate

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/config"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// channelCheckName is the doctor line for the wanted channel.
const channelCheckName = "channel"

func init() {
	app.RegisterCheck(channelCheckName, app.OrderChannel, func(env app.DoctorEnv) ([]app.Check, error) {
		return checkChannel(env.Config, Detect("", env.App.Paths()), isReleaseVersion(version.Version)), nil
	})
}

// checkChannel compares the channel saved in the global config with the receipt of in. It has
// no line when no channel is saved, when they match, or when there is no receipt to compare
// with (a package manager or a source build). A saved channel that cannot be read always has one.
// release is false for a build without a release version: self-update refuses to run on it, so
// no command is offered that would fail.
func checkChannel(cfg config.Config, in Install, release bool) []app.Check {
	warn := func(format string, args ...any) []app.Check {
		return []app.Check{{Name: channelCheckName, OK: false, Detail: fmt.Sprintf(format, args...)}}
	}
	const unset = "remove `" + config.ChannelKey + "` from the global config.json"
	if cfg.ChannelErr != nil {
		replace := unset
		if in.Receipt != nil && release {
			// self-update saves a channel only beside a receipt.
			replace = "run `" + switchCommand(in.Receipt.ChannelName) + "` or name another channel"
		}
		return warn("the saved channel cannot be used by this version and is kept as it is: %v; to replace it, %s", cfg.ChannelErr, replace)
	}
	want := cfg.Channel
	if want.IsZero() {
		return nil
	}
	if in.Receipt == nil {
		if in.ReceiptErr != nil {
			return warn("the saved channel is %s, but the install receipt cannot be read: %v", want, in.ReceiptErr)
		}
		return nil
	}
	have := config.Channel{Name: in.Receipt.ChannelName, Line: in.Receipt.Line}
	sameLine := want.Line == "" || want.Line == have.Line
	if want.Name == have.Name && sameLine {
		return nil
	}
	line := want.Line
	if line == "" {
		line = have.Line
	}
	follow, keep := "", "run `"+switchCommand(have.Name)+"`"
	if !release {
		keep = unset
	}
	switch {
	case want.Name == config.ChannelBranch:
		follow = "this version cannot build from a branch"
	case !sameLine && version.MinSwitchVersion(line) == "":
		follow = fmt.Sprintf("no release of the %s line keeps the settings it does not know yet, so this version does not switch to it", line)
	case !sameLine && release:
		follow = fmt.Sprintf("to follow the saved channel, run `%s --line %s`", switchCommand(want.Name), line)
	case !release:
		// self-update refuses a source build.
		follow = fmt.Sprintf("to follow the saved channel, reinstall with `%s`", reinstallCommand(in, line, want.Name))
	default:
		follow = fmt.Sprintf("to follow the saved channel, run `%s`", switchCommand(want.Name))
	}
	return warn("the saved channel is %s, but the installed one is %s; %s; to keep the installed one, %s",
		want, have, follow, keep)
}

func switchCommand(channel string) string { return "agent-config self-update --channel " + channel }

// reinstallCommand is the one-liner that reinstalls in over itself from line, following channel.
func reinstallCommand(in Install, line, channel string) string {
	return scriptCommand(in.Method, line, channel, filepath.Dir(in.Executable))
}

// scriptCommand is the one-liner that runs line's install.ps1 when method is MethodInstallPs1,
// else its install.sh, for channel. An empty dir means the script's own folder.
func scriptCommand(method Method, line, channel, dir string) string {
	script, _, _ := strings.Cut(version.InstallCommandFor(line), " | sh")
	if method == MethodInstallPs1 {
		url := strings.TrimSuffix(strings.TrimPrefix(script, "curl -fsSL "), ".sh") + ".ps1"
		cmd := fmt.Sprintf("& ([scriptblock]::Create((irm %s))) -Channel %s", url, channel)
		if dir != "" {
			cmd += " -BinDir '" + strings.ReplaceAll(dir, "'", "''") + "'"
		}
		return cmd
	}
	cmd := fmt.Sprintf("%s | sh -s -- --channel %s", script, channel)
	if dir != "" {
		cmd += " --bin-dir '" + strings.ReplaceAll(dir, "'", `'\''`) + "'"
	}
	return cmd
}
