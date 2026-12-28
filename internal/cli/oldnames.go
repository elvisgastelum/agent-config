package cli

import (
	"slices"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/commands"
)

// refuseOldName refuses an item command typed without `run`, its name of before `agi run`, and
// says the new one and the item it comes with. It reads no config, so the text is the same
// whether or not the item is installed.
func refuseOldName(args []string) error {
	words := commandWords(args)
	if len(words) == 0 || words[0] == commands.Run {
		return nil
	}
	path, c, _, ok := commands.Find(words)
	if !ok || c.Core() {
		return nil
	}
	msg := "`agi " + strings.TrimPrefix(path, commands.Run+" ") + "` is now `agi " + path + "`."
	// The settings of an agent may still have the old name, written by an older agi.
	if registry[words[0]].fromSettings {
		msg += " If your agent's settings still call the old name, run `agi install` to rewrite them; `agi doctor` names the command for any it leaves."
	}
	msg += " It comes with the item " + orList(c.Owners)
	if len(c.Owners) == 1 {
		msg += "; if it is not installed, run `agi install " + c.Owners[0] + "`."
	} else {
		msg += "; if none is installed, run for example `agi install " + c.Owners[0] + "`."
	}
	return usageErrorf("%s", msg)
}

// commandWords is args from the first positional on, without the global options before it. It is
// nil when an option before it is unknown.
func commandWords(args []string) []string {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--":
			return args[i+1:]
		case strings.HasPrefix(arg, "--"):
			name, _, inline := strings.Cut(arg[2:], "=")
			if repl, ok := deprecatedFlagAliases[name]; ok {
				name = repl
			}
			o := findLong(name)
			if o == nil {
				return nil
			}
			if o.str && !inline {
				i++ // its value
			}
		case len(arg) > 1 && arg[0] == '-':
			// Every short option is a boolean.
			if slices.ContainsFunc(strings.Split(arg[1:], ""), func(c string) bool { return findShort(c) == nil }) {
				return nil
			}
		default:
			return args[i:]
		}
	}
	return nil
}
