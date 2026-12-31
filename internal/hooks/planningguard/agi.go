package planningguard

import (
	"regexp"
	"slices"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/commands"
)

// The agent-config CLI (agi, agent-config) under the planning, prd and sprint guards. The command
// table (internal/commands) says what each command does and which items own it; a guard lets the
// read-only commands of its items pass, and `agi guide`, which belongs to no item. A command counts with and without the leading `run`: the
// CLI refuses the name without it, so the guards need not tell the two apart.

// planningItems are the items whose commands a /planning session may run: its own, and prd,
// whose PRDs a plan starts from. A core command passes when it only reads and starts without the
// re-apply, which leaves out status, doctor and config.
var planningItems = []string{"planning", "prd"}

var (
	// agiPlanValueOptions are the plan options that take the next word as their value.
	agiPlanValueOptions = set("--plan", "--project", "--out", "--to")
	// plainWord is an argument that cannot hide an option or a command.
	plainWord = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	// noHelpCall are the commands whose --help does not count as a help call: those that parse
	// their own arguments, but for guide, where help always wins, and delegate, which starts a headless
	// agent these guards do not see.
	noHelpCall = func() map[string]bool {
		names := set("delegate")
		for _, c := range commands.All() {
			names[c.Name] = names[c.Name] || c.OwnArgs && !isGuide(c)
		}
		return names
	}()
)

// CLIReads reports whether agent-config args only print: a help call, the guide, or a command of
// one of the items that the command table marks as read-only, with the words and options it may
// have.
func CLIReads(args []string, items ...string) bool {
	return asksCLIHelp(args) || readCall(args, func(c commands.Command) bool { return isGuide(c) || ownedBy(c, items) })
}

// isGuide reports whether c is the core command guide. It starts without the preflight and prints
// embedded texts, whatever words follow it. Its options do more, and readCall refuses them.
func isGuide(c commands.Command) bool { return c.Core() && c.Name == commands.Guide }

// CLIWritesPages reports whether args call a command that makes or removes a page of the plan repo and that the item
// owns. Such a command takes no options but --help.
func CLIWritesPages(args []string, item string) bool {
	_, c, rest, ok := commands.Find(args)
	return ok && c.Access == commands.WritesPages && ownedBy(c, []string{item}) &&
		!slices.ContainsFunc(rest, func(a string) bool { return strings.HasPrefix(a, "-") })
}

// ownedBy reports whether one of the items owns c; a core command has no owner.
func ownedBy(c commands.Command, items []string) bool {
	return slices.ContainsFunc(c.Owners, func(o string) bool { return slices.Contains(items, o) })
}

// readCall reports whether args are a call of a read-only command that may accepts. A command
// that runs git in the working folder is none: its caller has to check that folder.
func readCall(args []string, may func(commands.Command) bool) bool {
	_, c, rest, ok := commands.Find(args)
	if !ok || !c.ReadOnly() || c.InRepo || !may(c) {
		return false
	}
	options := true
	for _, a := range rest {
		switch {
		case options && a == "--":
			options = false
		case options && strings.HasPrefix(a, "-"):
			if !readOption(c, a) {
				return false
			}
		case !c.Operands:
			return false
		}
	}
	return true
}

// readOption reports whether c still only reads with the option.
func readOption(c commands.Command, option string) bool {
	return option == "--help" || option == "-h" ||
		strings.HasPrefix(option, "--") && slices.Contains(c.ReadFlags, option[2:])
}

// asksCLIHelp reports whether agent-config args only print help: --help or -h stands before a --
// end-of-options marker, every word is plain, and none names a command that could run in spite
// of it (noHelpCall).
func asksCLIHelp(args []string) bool {
	help, ended := false, false
	for _, a := range args {
		switch {
		case !plainWord.MatchString(a) || noHelpCall[a]:
			return false
		case a == "--":
			ended = true
		case !ended && (a == "--help" || a == "-h"):
			help = true
		}
	}
	return help
}

// storeCommand returns the command of agent-config args that work on the .plans store, such as
// query or plan, and its index. The command is the first word, after a leading `run`, that is neither an
// option nor the value of a top-level --project.
func storeCommand(args []string) (at int, c commands.Command, ok bool) {
	run := false
	for at = 0; at < len(args); at++ {
		switch a := args[at]; {
		case a == "--project":
			at++
		case strings.HasPrefix(a, "-"):
		case a == commands.Run && !run:
			run = true
		default:
			_, c, _, ok = commands.Find(args[at : at+1])
			return at, c, ok && c.InRepo
		}
	}
	return 0, commands.Command{}, false
}

// planningStore reports whether /planning may run c, a command that works on the .plans store of
// a folder the guard has checked.
func planningStore(c commands.Command) bool {
	return c.InRepo && (c.Access == commands.Reads || c.Access == commands.WritesPlans) && ownedBy(c, planningItems)
}

// planningAgentConfig checks an agent-config call. The store commands, such as query and plan,
// have the rules of agiWrites: plan runs only new, import, export and progress, --out
// stays under .plans/ and --project in the current checkout. Of the rest only the read-only
// forms pass. `delegate` is not one of them: it starts a headless agent this guard does not see.
func (g *Guard) planningAgentConfig(args []string, dir string) string {
	if at, c, ok := storeCommand(args); ok {
		g.agiSeen = true
		if g.cdSeen {
			return AgiCdDetail
		}
		return g.agiWrites(args, at, c, dir)
	}
	// Any option other than --json, --help and -h (and --version first) may change what the
	// command does: only the options named here pass, before a -- end-of-options marker.
	for i, a := range args {
		if a == "--" {
			break
		}
		if strings.HasPrefix(a, "-") && a != "--json" && a != "--help" && a != "-h" && !(i == 0 && a == "--version") {
			return CLIDetail
		}
	}
	// A command after --version is not a version call, so only --json may follow.
	if slices.Equal(args, []string{"--version"}) || slices.Equal(args, []string{"--version", "--json"}) ||
		CLIReads(args, planningItems...) ||
		readCall(args, func(c commands.Command) bool { return c.Core() && c.NoReapply }) {
		return ""
	}
	return CLIDetail
}

// agiWrites checks a call of the store command c at args[at]. Anything it cannot read denies.
func (g *Guard) agiWrites(args []string, at int, c commands.Command, dir string) string {
	for i := 0; i < at; i++ {
		switch arg := args[i]; {
		case strings.HasPrefix(arg, "--project="):
			if g.agiProjectOutside(strings.TrimPrefix(arg, "--project="), dir) {
				return ShellWriteDetail
			}
		case arg == "--project":
			i++ // storeCommand skipped its value, so it is there
			if g.agiProjectOutside(args[i], dir) {
				return ShellWriteDetail
			}
		case arg == commands.Run, arg == "--json", arg == "-h", arg == "--help", arg == "-v", arg == "--version":
		default: // also --, after which the CLI hoists a command
			return ShellWriteDetail
		}
	}
	// The CLI runs git for its working folder and writes the .plans of the repo it is in,
	// so a folder inside .plans/, where a repo may be planted, or an unknown one denies.
	if !g.plansFree(dir) {
		return AgiPlansDetail
	}
	if _, detail := g.connected(dir); detail != "" {
		return detail
	}
	if len(c.Subs) > 0 {
		return g.agiPlanWrites(args, at, dir)
	}
	if !planningStore(c) || c.ReadOnly() && !storeReads(c, args, 1) {
		return ShellWriteDetail
	}
	return g.agiQueryWrites(args[at+1:], dir)
}

// agiQueryWrites scans every word after `query`, or another store command without subcommands: --plan and --project take the next word as
// their value, and each --project must stay in the current checkout.
func (g *Guard) agiQueryWrites(words []string, dir string) string {
	for i := 0; i < len(words); i++ {
		w := words[i]
		switch {
		case strings.HasPrefix(w, "--project="):
			if g.agiProjectOutside(strings.TrimPrefix(w, "--project="), dir) {
				return ShellWriteDetail
			}
		case w == "--plan" || w == "--project":
			if i+1 >= len(words) || (w == "--project" && g.agiProjectOutside(words[i+1], dir)) {
				return ShellWriteDetail
			}
			i++
		}
	}
	return ""
}

// agiProjectOutside reports whether a --project value may name another checkout than the one
// of dir, or a folder inside .plans/; true denies.
func (g *Guard) agiProjectOutside(value, dir string) bool {
	if strings.HasPrefix(value, "~") || dir == "" {
		return true
	}
	path, okPath := windowsPath(value)
	here, okDir := windowsPath(dir)
	if !okPath || !okDir {
		return true
	}
	project := g.resolve(here, path)
	if !g.plansFree(project) {
		return true
	}
	target, okTarget := g.realOf(g.RepoRoot(project))
	root, okRoot := g.realOf(g.RepoRoot(here))
	return !okTarget || !okRoot || target != root
}

// agiPlanWrites checks the words after `plan`, which is args[at]. Before the subcommand every
// option must be known; after it only the --out and --project values are scanned, and a
// subcommand that only reads takes no option but its own.
func (g *Guard) agiPlanWrites(args []string, at int, dir string) string {
	words, sub := args[at+1:], ""
	outside := func(option, value string) bool {
		return option == "--out" && g.outsidePlans(value, dir) || option == "--project" && g.agiProjectOutside(value, dir)
	}
	for i := 0; i < len(words); i++ {
		w := words[i]
		name, value, hasValue := strings.Cut(w, "=")
		switch {
		case sub == "" && w == "--":
			return ShellWriteDetail
		case agiPlanValueOptions[w]:
			if i+1 >= len(words) || outside(w, words[i+1]) {
				return ShellWriteDetail
			}
			i++
		case hasValue && agiPlanValueOptions[name]:
			if outside(name, value) {
				return ShellWriteDetail
			}
		case sub != "":
		case strings.HasPrefix(w, "-"):
			// The CLI takes the word after an option it does not know here, also --json and -h, as
			// its value, so the subcommand would be the word after that.
			return ShellWriteDetail
		default:
			sub = w
		}
	}
	// No subcommand opens the plan hub TUI, and publish commits and pushes; Find answers no
	// subcommand and an unknown one with plan itself, which planningStore refuses.
	_, c, _, _ := commands.Find([]string{args[at], sub})
	return detailIf(!planningStore(c) || c.ReadOnly() && !storeReads(c, args, 2))
}

// storeReads reports whether args, a call of c, a command on the .plans store that only reads,
// still only read: every option is one of c's own, and no word follows the depth words that name
// c after `run`, unless c takes operands.
func storeReads(c commands.Command, args []string, depth int) bool {
	words := 0
	for i := 0; i < len(args); i++ {
		name, _, _ := strings.Cut(args[i], "=")
		switch {
		case strings.HasPrefix(name, "-"):
			if !readOption(c, name) {
				return false
			}
			if agiPlanValueOptions[args[i]] {
				i++
			}
		case words > 0 || args[i] != commands.Run:
			words++
		}
	}
	return words <= depth || c.Operands
}
