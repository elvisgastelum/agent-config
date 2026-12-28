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
// running build and line its release line.
func minimumFix(in Install, goos, built, line, min string) string {
	if in.Receipt != nil {
		line = in.Receipt.Line
	}
	// needs is the channel min asks for beyond stable, on this line.
	needs := ""
	if l, ch, ok := version.Classify(min); ok && l == line && ch != version.ChannelStable {
		needs = ch
	}
	install := func(channel string) string {
		return Options{GOOS: goos, Channel: channel, Line: line}.installCommand()
	}
	if in.SelfManaged() {
		ch := in.Receipt.ChannelName
		if needs != "" {
			ch = needs
		}
		b, branch := in.Receipt.branchBuild()
		switch {
		case branch:
			return fmt.Sprintf("to build the newest commit of branch %s from %s, run `%s`; to go back to a signed release, run `%s`",
				b.Branch, b.Source(), updateCommand, switchCommand(ch))
		case !isReleaseVersion(built):
			return fmt.Sprintf("to install a release, run `%s`", reinstallCommand(in, line, ch))
		case ch != in.Receipt.ChannelName:
			return fmt.Sprintf("to update, run `%s`", switchCommand(ch))
		}
		return fmt.Sprintf("to update, run `%s`", updateCommand)
	}
	switch {
	case in.Manager() != "" && needs == "":
		return fmt.Sprintf("to update, run `%s`", in.UpgradeCommand())
	case in.Manager() != "":
		return fmt.Sprintf("%s has only stable releases of the main line; remove it with `%s`, then install with `%s`",
			in.Manager(), in.removeCommand(), install(needs))
	}
	if needs == "" {
		needs = version.InstallChannel(line)
	}
	return fmt.Sprintf("to update, install with `%s`", install(needs))
}
