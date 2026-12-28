package planningguard

import (
	"regexp"
	"slices"
	"strings"
)

// The agent-config CLI (agi, agent-config) under the planning, prd and sprint guards. Which of its
// commands a guard lets pass is written only here.

// readForms are the agent-config commands that only read, by their one or two command words; true
// means only --json may follow them.
var readForms = map[string]bool{
	"catalog": false, "version": false, "help": false,
	"products list": true, "company show": true, "sprint next": true, "sprint tally": true,
	"prd id": false, "prd find": false, "prd check": false, "prd scan": false,
}

// The commands of readForms each guard lets pass.
var (
	PRDReads      = []string{"products list", "prd id", "prd find", "prd check", "prd scan"}
	SprintReads   = append([]string{"company show", "sprint next", "sprint tally"}, PRDReads...)
	planningReads = append([]string{"catalog", "version", "help"}, PRDReads...)
)

var (
	// agiPlanAllowed are the plan subcommands that write only the .plans store of the current
	// checkout (export once its --out is checked; plan new and progress may also run the one-time
	// legacy layout migration in newApp, as every agi command does); publish commits and pushes,
	// so it and any other subcommand deny.
	agiPlanAllowed = set("new", "import", "export", "progress")
	// agiPlanValueOptions are the plan options that take the next word as their value.
	agiPlanValueOptions = set("--plan", "--project", "--out", "--to")
	// ownArgsCommands are the agent-config commands that parse their own arguments and run no
	// preflight (ownArgs in their registration in internal/cli): a --help after a value option such as --out is that
	// option's value, and the command runs.
	ownArgsCommands = set("hook", "statusline", "plan", "query")
	// plainWord is an argument that cannot hide an option or a command.
	plainWord = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
)

// CLIReads reports whether agent-config args only print: a help call, or one of the named commands
// of readForms with the words it may have.
func CLIReads(args, commands []string) bool {
	if asksCLIHelp(args) {
		return true
	}
	for words := 1; words <= 2 && words <= len(args); words++ {
		command := strings.Join(args[:words], " ")
		onlyJSON, reads := readForms[command]
		if !reads || !slices.Contains(commands, command) {
			continue
		}
		rest := args[words:]
		return !onlyJSON || len(rest) == 0 || len(rest) == 1 && rest[0] == "--json"
	}
	return false
}

// asksCLIHelp reports whether agent-config args only print help: --help or -h stands before a --
// end-of-options marker, every word is plain, and none names a command that could run in spite
// of it. delegate starts a headless agent these guards do not see, so it never counts as a help
// call.
func asksCLIHelp(args []string) bool {
	help, ended := false, false
	for _, a := range args {
		switch {
		case !plainWord.MatchString(a) || a == "delegate" || ownArgsCommands[a]:
			return false
		case a == "--":
			ended = true
		case !ended && (a == "--help" || a == "-h"):
			help = true
		}
	}
	return help
}

// storeCall reports whether agent-config args run query or plan: the first word that is neither
// an option nor the value of a top-level --project.
func storeCall(args []string) bool {
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--project":
			i++
		case !strings.HasPrefix(a, "-"):
			return a == "query" || a == "plan"
		}
	}
	return false
}

// planningAgentConfig checks an agent-config call. query and plan, which write only the .plans
// store, have the rules of agiWrites: plan runs only new, import, export and progress, --out
// stays under .plans/ and --project in the current checkout. Of the rest only the read-only
// forms pass. `delegate` is not one of them: it starts a headless agent this guard does not see.
func (g *Guard) planningAgentConfig(args []string, dir string) string {
	if storeCall(args) {
		g.agiSeen = true
		if g.cdSeen {
			return AgiCdDetail
		}
		return g.agiWrites(args, dir)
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
		CLIReads(args, planningReads) {
		return ""
	}
	return CLIDetail
}

// agiWrites checks a call for which storeCall is true. Anything it cannot read denies.
func (g *Guard) agiWrites(args []string, dir string) string {
	for i := 0; i < len(args); i++ {
		switch arg := args[i]; {
		case strings.HasPrefix(arg, "--project="):
			if g.agiProjectOutside(strings.TrimPrefix(arg, "--project="), dir) {
				return ShellWriteDetail
			}
		case arg == "--project":
			if i+1 >= len(args) || g.agiProjectOutside(args[i+1], dir) {
				return ShellWriteDetail
			}
			i++
		case arg == "--json", arg == "-h", arg == "--help", arg == "-v", arg == "--version":
		case arg == "plan" || arg == "query":
			// The CLI runs git for its working folder and writes the .plans of the repo it is in,
			// so a folder inside .plans/, where a repo may be planted, or an unknown one denies.
			if !g.plansFree(dir) {
				return AgiPlansDetail
			}
			if arg == "plan" {
				return g.agiPlanWrites(args[i+1:], dir)
			}
			return g.agiQueryWrites(args[i+1:], dir)
		default: // also --, after which the CLI hoists a command
			return ShellWriteDetail
		}
	}
	return ShellWriteDetail
}

// agiQueryWrites scans every word after `query`: --plan and --project take the next word as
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

// agiPlanWrites checks the words after `agi plan`. Before the subcommand every option must be
// known; after it only the --out and --project values are scanned.
func (g *Guard) agiPlanWrites(words []string, dir string) string {
	sub := ""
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
		case w == "--json" || w == "-h" || w == "--help":
		case strings.HasPrefix(w, "-"):
			return ShellWriteDetail
		default:
			sub = w
		}
	}
	// No subcommand opens the plan hub TUI.
	return detailIf(!agiPlanAllowed[sub])
}
