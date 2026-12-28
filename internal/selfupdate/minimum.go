package selfupdate

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/app"
	"github.com/elvisgastelum/agent-config/internal/gitroot"
	"github.com/elvisgastelum/agent-config/internal/plansettings"
	"github.com/elvisgastelum/agent-config/internal/version"
)

// minimumCheckName is the doctor line for a repository that needs a newer agi.
const minimumCheckName = "repo agi version"

func init() {
	app.RegisterCheck(minimumCheckName, app.OrderRepoMinimum, func(env app.DoctorEnv) ([]app.Check, error) {
		goos := env.App.GOOS
		if goos == "" {
			goos = runtime.GOOS
		}
		return checkRepoMinimum(version.Running(), version.Version, version.ReleaseLine(), goos,
			Detect("", env.App.Paths()), env.ProjectDirs(), env.App.Tildify), nil
	})
}

// checkRepoMinimum warns once per repository of dirs whose minimum running does not meet, or
// whose committed settings cannot be read. built and line are those of the running build.
func checkRepoMinimum(running, built, line, goos string, in Install, dirs []string, tildify func(string) string) []app.Check {
	var out []app.Check
	warn := func(detail string) {
		out = append(out, app.Check{Name: minimumCheckName, OK: false, Detail: detail})
	}
	seen := map[string]bool{}
	for _, dir := range dirs {
		root := dir
		if info, err := gitroot.Resolve(dir); err == nil {
			root = info.Root
		}
		real := root
		if r, err := filepath.EvalSymlinks(root); err == nil {
			real = r
		}
		if seen[real] {
			continue
		}
		seen[real] = true
		min, path, err := plansettings.RepoMinimum(root)
		if min != "" {
			if met, known := version.MeetsMinimum(running, min); !met {
				has := "this is " + running
				if !known {
					has = "this build (" + running + ") has no release version to compare"
				}
				warn(fmt.Sprintf("%s needs agi %s or newer, and %s; %s",
					tildify(path), min, has, minimumFix(in, goos, built, line, min)))
				continue
			}
		}
		if err != nil {
			warn(strings.ReplaceAll(err.Error(), path, tildify(path)))
		}
	}
	return out
}

// minimumFix is how to get an agi that meets min over the install in. built is the version of the
// running build and line its release line. A pre-release minimum is met by its channel now and by
// the stable release later. Doctor does not look up which exist, so an install that does not follow
// that channel gets its usual update first and the way to the channel second.
func minimumFix(in Install, goos, built, line, min string) string {
	if in.Receipt != nil {
		line = in.Receipt.Line
	}
	// follows is the channel in takes its updates from, needs the one min is a pre-release of.
	follows := version.InstallChannel(line)
	switch {
	case in.SelfManaged():
		follows = in.Receipt.ChannelName
	case in.Manager() != "":
		follows = version.ChannelStable
	}
	needs := ""
	if l, ch, ok := version.Classify(min); ok && l == line && ch != version.ChannelStable && ch != follows {
		needs = ch
	}
	// fix is what usual says, then what needed says of the channel min needs.
	fix := func(usual string, needed func(channel string) string) string {
		if needs == "" {
			return usual
		}
		release, _, _ := strings.Cut(min, "-")
		return fmt.Sprintf("%s; while the %s line has no stable %s release, %s", usual, line, release, needed(needs))
	}
	install := func(channel string) string {
		return "install with `" + Options{GOOS: goos, Channel: channel, Line: line}.installCommand() + "`"
	}
	if in.SelfManaged() {
		if b, ok := in.Receipt.branchBuild(); ok {
			back := func(channel string) string { return "run `" + switchCommand(channel) + "`" }
			return fmt.Sprintf("to build the newest commit of branch %s from %s, run `%s`; to go back to a signed release, %s",
				b.Branch, b.Source(), updateCommand, fix(back(follows), back))
		}
		if !isReleaseVersion(built) {
			reinstall := func(channel string) string { return "run `" + reinstallCommand(in, line, channel) + "`" }
			return "to install a release, " + fix(reinstall(follows), reinstall)
		}
		return fix("to update, run `"+updateCommand+"`", func(channel string) string {
			return "run `" + switchCommand(channel) + "`"
		})
	}
	if in.Manager() != "" {
		return fix("to update, run `"+in.UpgradeCommand()+"`", func(channel string) string {
			return "remove it with `" + in.removeCommand() + "`, then " + install(channel)
		})
	}
	return "to update, " + fix(install(follows), install)
}
