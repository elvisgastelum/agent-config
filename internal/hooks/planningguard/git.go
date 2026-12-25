package planningguard

import (
	"regexp"
	"slices"
	"strings"
)

// This file reads a git call for the three guards: where it runs, whether git may run there, which
// subcommand it is and whether that only reads.

// gitPlain are the only git global options that pass, besides -C: they point git at no other state
// and run nothing. Any other one is refused, since git has some that take the next word as their
// value (--attr-source, --shallow-file), which would hide the subcommand.
var gitPlain = set("--no-pager", "-P", "--no-optional-locks", "--version", "-v", "--help", "-h")

// readGit are the git subcommands that pass: they read, or they are the branch, tag, stash and
// worktree forms gitCreates and the list sets judge.
var readGit = set("status", "diff", "log", "show", "rev-parse", "ls-files", "ls-tree", "cat-file",
	"blame", "describe", "shortlog", "grep", "rev-list", "show-ref", "check-ignore",
	"version", "var", "branch", "tag", "stash", "worktree")

// configReadOptions are the options a read-only git config may carry; configQueryOptions are
// the ones that make it a read.
var (
	configReadOptions = set("--get", "--get-all", "--get-regexp", "--list", "-l", "--show-origin",
		"--name-only", "-z", "--null", "--local")
	configQueryOptions = set("--get", "--get-all", "--get-regexp", "--list", "-l")
)

// The list forms of git branch, tag, stash and worktree.
var (
	gitStashReads    = set("list", "show")
	gitWorktreeReads = set("list")
	gitListOptions   = set("--list", "-l")
	// gitListingLongOptions are the only long options `git branch` and `git tag` may take.
	gitListingLongOptions = []string{"--list", "--contains", "--no-contains", "--merged",
		"--no-merged", "--points-at", "--sort", "--format", "--column", "--no-column", "--color",
		"--no-color", "--ignore-case"}
	gitBranchReadLongOptions = set(append(slices.Clone(gitListingLongOptions),
		"--all", "--remotes", "--verbose", "--show-current", "--abbrev", "--no-abbrev")...)
	gitTagReadLongOptions = set(gitListingLongOptions...)
	// gitListValueOptions are listing options that take the next word as their value.
	gitListValueOptions = set("--contains", "--no-contains", "--merged", "--no-merged",
		"--points-at", "--sort", "--format")
	gitBranchReadLetters = regexp.MustCompile(`^-[arlvi]+$`)
	gitTagReadLetters    = regexp.MustCompile(`^-[lni0-9]+$`)
)

// pushOptions are the only options git push may carry.
var pushOptions = set("-u", "--set-upstream", "-q", "--quiet", "-v", "--verbose")

// GitCall reads the words after git in dir: the folder git runs in and the subcommand with the words
// after it, "" when there is none. detail refuses a call with a global option that is not plain, and
// a subcommand in a folder that is inside .plans/ or cannot be known: a repository that /planning
// wrote there could carry a config that runs commands, also for a later /prd or /sprint.
func (g *Guard) GitCall(args []string, dir string) (folder, sub string, rest []string, detail string) {
	folder = dir
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "-C" && i+1 < len(args) && args[i+1] != "":
			i++
			folder = g.changeDir(args[i], folder)
		case gitPlain[args[i]]:
		case strings.HasPrefix(args[i], "-"):
			return "", "", nil, GitConfigDetail
		default:
			if !g.plansFree(folder) {
				return "", "", nil, GitPlansDetail
			}
			return folder, args[i], args[i+1:], ""
		}
	}
	return folder, "", nil, ""
}

// GitReads is the deny detail for a git subcommand that is not one of the read forms, "" for one
// that only reads.
func GitReads(sub string, rest []string) string {
	if gitWritesOrRuns(sub, rest) {
		return GitOutputDetail
	}
	first := ""
	if len(rest) > 0 {
		first = rest[0]
	}
	reads := readGit[sub]
	switch sub {
	case "config":
		reads = configReads(rest)
	case "remote":
		reads = remoteReads(rest)
	case "branch":
		reads = !gitCreates(rest, gitBranchReadLongOptions, gitBranchReadLetters)
	case "tag":
		reads = !gitCreates(rest, gitTagReadLongOptions, gitTagReadLetters)
	case "stash":
		reads = gitStashReads[first]
	case "worktree":
		reads = gitWorktreeReads[first]
	}
	if !reads {
		return GitWriteDetail
	}
	return ""
}

// planningGit checks a git call: read forms only, in a folder outside .plans/ (GitCall).
func (g *Guard) planningGit(args []string, dir string) string {
	_, sub, rest, detail := g.GitCall(args, dir)
	if detail != "" || sub == "" {
		return detail
	}
	return GitReads(sub, rest)
}

// gitCreates reports whether args (after `git branch` / `git tag`) create, change or delete:
// any option outside the read set, or an operand without a list option.
func gitCreates(args []string, readLong map[string]bool, readLetters *regexp.Regexp) bool {
	listed, operandSeen := false, false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case strings.HasPrefix(arg, "--"):
			name, _, hasValue := strings.Cut(arg, "=")
			if !readLong[name] {
				return true
			}
			if gitListOptions[name] {
				listed = true
			}
			if gitListValueOptions[name] && !hasValue {
				i++
			}
		case strings.HasPrefix(arg, "-"):
			if !readLetters.MatchString(arg) {
				return true
			}
			if strings.Contains(arg, "l") {
				listed = true
			}
		default:
			operandSeen = true
		}
	}
	return operandSeen && !listed
}

// gitWritesOrRuns reports whether a git read form carries an option that writes a file
// (--output, also in the abbreviations git accepts) or, for git grep, runs a pager command
// (-O, also inside a cluster such as -nOless, and --open-files-in-pager).
func gitWritesOrRuns(sub string, rest []string) bool {
	for _, a := range rest {
		if strings.HasPrefix(a, "--out") {
			return true
		}
		if sub == "grep" && (strings.HasPrefix(a, "--op") || (strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a, "O"))) {
			return true
		}
	}
	return false
}

// configReads reports whether the words after `git config` only read: every option is a read
// option and one of them queries. git takes a word after the first operand as a value, not an option.
func configReads(rest []string) bool {
	query, operand := false, false
	for _, a := range rest {
		if !strings.HasPrefix(a, "-") {
			operand = true
			continue
		}
		if operand || !configReadOptions[a] {
			return false
		}
		query = query || configQueryOptions[a]
	}
	return query
}

// remoteReads reports whether the words after `git remote` only read.
func remoteReads(rest []string) bool {
	switch {
	case len(rest) == 0:
		return true
	case len(rest) == 1 && (rest[0] == "-v" || rest[0] == "--verbose" || rest[0] == "show"):
		return true
	case len(rest) == 2 && (rest[0] == "get-url" || rest[0] == "show") && !strings.HasPrefix(rest[1], "-"):
		return true
	}
	return false
}

// PushAllowed reports whether the words after `git push` push to origin without force, delete
// or a refspec that renames or deletes: only the listed options, origin as the first operand
// (required: a bare `git push` goes where the config says) and plain branch or tag names after it.
func PushAllowed(rest []string) bool {
	operands := 0
	for _, a := range rest {
		if strings.HasPrefix(a, "-") {
			if !pushOptions[a] {
				return false
			}
			continue
		}
		if operands == 0 {
			if a != "origin" {
				return false
			}
		} else if strings.HasPrefix(a, "+") || strings.Contains(a, ":") {
			return false
		}
		operands++
	}
	return operands > 0
}
