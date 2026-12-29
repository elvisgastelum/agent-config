package planningguard

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/elvisgastelum/agent-config/internal/gitsafe"
)

// The planning policy: while /planning is active Bash may run only the commands on the
// allow-list below, each with its own limits, and writes land only under .plans/. The write
// checks in shell.go still judge every listed command that can write. A block-list cannot
// hold: an interpreter (python3 -c, node -e, perl, awk system()), a script (bash x.sh, ./x.sh,
// source), a wrapper (env, exec, xargs), a PATH= assignment or tar -C all write outside .plans/
// in ways the guard cannot read, so what is not listed is denied. docs/planning-guard.md
// describes the policy.

const (
	// NotAllowedPrefix starts the detail a command outside the allow-list is denied with.
	NotAllowedPrefix = "the command "
	// PathCommandDetail is the detail a command run by path is denied with.
	PathCommandDetail = "commands run by path (./x, /usr/bin/x, dir/x) cannot be checked: name an allow-listed command instead."
	// EnvAssignDetail is the detail a command that sets a variable in command position, or
	// through printf -v, is denied with.
	EnvAssignDetail = "commands may not set variables such as PATH that change which program runs: run allow-listed commands without assignments."
	// FindDetail is the detail a find that runs a command or writes a file is denied with.
	FindDetail = "find may not run -exec, -execdir, -ok, -okdir, -delete, -fprint, -fprint0, -fprintf or -fls."
	// GitOutputDetail is the detail a git read form that writes a file (--output) or runs a
	// command (git grep -O or --open-files-in-pager) is denied with.
	GitOutputDetail = "git may not write files or run commands through --output, git grep -O or --open-files-in-pager."
	// MovedDetail is the detail a write or a git call after a mv in the same call is denied with.
	MovedDetail = "mv may not be part of a pipe, and only commands that read may follow it, git not among them: put the next command in a Bash call of its own."
	// CopyLinkDetail is the detail a cp -r from or to a folder that holds a symlink is denied with.
	CopyLinkDetail = "cp -r may not read or write a folder that holds a symlink: a copy could land where the link leads. Copy the files by name."
	// AgiCdDetail is the detail an agi run query or agi run plan beside a cd is denied with.
	AgiCdDetail = "agi run query and agi run plan may not run beside a cd: run agi from the checkout, in a Bash call of its own."
	// CdDetail is the detail a cd whose folder the guard cannot follow is denied with.
	CdDetail = "cd takes one folder, may not be part of a pipe, and is spelled cd: name the folder (cd .plans/x && ls), not -, ~, +1 or -1. Write ./+x for a name that starts with one of them."
	// ArithSubscriptDetail is the detail a test argument holding a substitution or a
	// subscript is denied with.
	ArithSubscriptDetail = "test may not take $(, a backquote or [ in an argument: zsh evaluates numeric operands as arithmetic, which can run commands."
	// PrintfFormatDetail is the detail a printf whose format is unknown or converts numbers is
	// denied with.
	PrintfFormatDetail = "printf formats may use only %s, %b, %c, %q and %%, written out in full without numeric escapes: zsh evaluates the arguments of numeric conversions and * widths as arithmetic, which can run commands."
	// CLIDetail is the detail an agent-config call outside its allowed forms is denied with.
	CLIDetail = "agent-config runs only run query, run plan new, import, export and progress, and its read-only forms while planning: catalog, run inbox, run products list, run prd id, find, check and scan, --version and --help."
	// GitConfigDetail is the detail a git call with a global option that points it at other
	// state is denied with.
	GitConfigDetail = "git takes only -C <dir>, --no-pager and --no-optional-locks before its subcommand: other options such as -c or --git-dir can point git at other state or run commands."
	// AgiPlansDetail is the detail an agi run query or agi run plan that runs inside .plans/, or names a
	// project there, is denied with.
	AgiPlansDetail = "agi run query and agi run plan may not run inside .plans/ or in a folder the guard cannot tell: run agi from the checkout."
	// GitPlansDetail is the detail a git call that runs inside .plans/, or in a folder the guard
	// cannot tell, is denied with.
	GitPlansDetail = "git may not run inside .plans/ or in a folder the guard cannot tell: a repository written there could run commands."
	// InterpreterDetail is the detail a python call outside the store fallback is denied with.
	InterpreterDetail = "python runs only as the store fallback, python3 -m sqlite3 <store under .plans/>: other interpreter forms cannot be checked."
	// StoreDirDetail is the detail the store fallback is denied with when it runs inside .plans/
	// or in a folder the guard cannot tell.
	StoreDirDetail = "python3 -m sqlite3 may not run inside .plans/ or in a folder the guard cannot tell: Python loads modules from the current folder, so a sqlite3.py written there would run."
	// StoreDetail is the detail a store command with dot-commands, file-touching SQL or built SQL
	// is denied with.
	StoreDetail = "store commands may not run dot-commands or SQL that open, write or run other files (.shell, .system, .output, .read, ATTACH, VACUUM INTO, writefile, load_extension...), nor read SQL written with escapes."
	// StoreInputDetail is the detail a store command fed from a file or another command is
	// denied with.
	StoreInputDetail = "store commands read SQL only from their arguments, or from a single echo or printf without options, escapes or a % format: another command could feed them dot-commands that run programs."
	// TestArithDetail is the detail a test call with an arithmetic operator is denied with.
	TestArithDetail = "test may not use -eq, -ne, -lt, -le, -gt, -ge, -t or -v: the shell evaluates their operands as arithmetic, which can run commands."
)

// allowedNames are the only commands a /planning Bash call may run, and python3.N for any N.
var allowedNames = []string{"cd", "pwd", "ls", "cat", "head", "tail", "wc", "grep", "find", "echo",
	"printf", "test", "true", "false", "which", "type", "git", "agent-config", "agi",
	"sqlite3", "python", "python3", "py", "mkdir", "touch", "cp", "mv", "rm", "tee"}

var planningAllow = NewAllowList(allowedNames...)

// NotAllowedDetail is the detail a command outside the allow-list is denied with.
func NotAllowedDetail(name string) string {
	return NotAllowedPrefix + name + " is not on the planning allow-list: Bash may run only " +
		strings.Join(allowedNames[:len(allowedNames)-1], ", ") + " and " + allowedNames[len(allowedNames)-1] + "."
}

var (
	pyVersion   = regexp.MustCompile(`^-3(\.[0-9]+)?$`)
	pySafeFlags = regexp.MustCompile(`^-[IEsBP]+$`)
	// dotCommand finds a word that starts like a sqlite3 dot-command: at the start or after
	// whitespace or a quote. sqlite3 skips blanks after the dot.
	dotCommand = regexp.MustCompile(`(?i)(?:^|\s|['"])\.\s*([a-z]+)`)
	// quotedDotCommand finds a line that starts with a dot and a quote: sqlite3 decodes the
	// escapes in ."\163hell".
	quotedDotCommand = regexp.MustCompile(`(?:^|\n)\s*\.\s*["']`)
	// storeSQL is SQL that opens, writes or runs another file. SQL lets a closing quote,
	// blanks (a byte order mark is one) and comments stand between a function name and its parenthesis.
	storeSQL = regexp.MustCompile(`(?is)load_extension|writefile|\bedit\b(?:\W|/\*.*?\*/|--[^\n]*\n)*\(|fts3_tokenizer|zipfile|\battach\b.*\bas\b|\bvacuum\b.*\binto\b`)
	// storeEscape is a backslash echo or printf could decode into a character the check does not see.
	storeEscape = regexp.MustCompile(`\\(?:[^nt]|$)`)
)

// dotCommands are the sqlite3 dot-commands that run programs or open, read or write files; a
// word that is a prefix of one counts (sqlite3 accepts abbreviations: .sh is .shell).
var dotCommands = []string{"shell", "system", "output", "once", "save", "backup", "clone", "load",
	"open", "excel", "log", "cd", "read", "import", "archive", "restore", "nonce", "testctrl",
	"trace", "iotrace", "dbconfig", "filectrl", "imposter", "connection", "recover", "www",
	"session", "selftest", "testcase", "check"}

// sqliteFlags are the only sqlite3 options a planning call may carry; sqliteValued are the
// ones among them that take the next word as their value. A leading -- reads as -.
var (
	sqliteFlags = set("-ascii", "-box", "-column", "-csv", "-html", "-json", "-line", "-list",
		"-markdown", "-quote", "-table", "-tabs", "-header", "-noheader", "-bail", "-batch", "-echo",
		"-readonly", "-safe", "-nofollow", "-version", "-help")
	sqliteValued = set("-cmd", "-separator", "-newline", "-nullvalue")
)

// pythonLike reports whether a folded command name is a python interpreter name (python,
// python3, python3.12): the planning check for the names a list cannot spell out.
func pythonLike(name string) bool { return pythonName.MatchString(name) }

// pythonCommand reports whether a folded command name is the py launcher or a python name.
func pythonCommand(name string) bool { return name == "py" || pythonLike(name) }

// ---------------------------------------------------------------- file writes

// planningAllowed is Policy.Allowed: a write must land under .plans/ and in no .git folder,
// whose config or hooks would run code. The raw path and its resolved path are both checked.
func planningAllowed(g *Guard, path, cwd string) bool {
	if !g.UnderPlans(path, cwd) || hasGitPart(path) {
		return false
	}
	placed, _ := windowsPath(path)
	here, _ := windowsPath(cwd)
	target, okTarget := g.target(here, placed)
	root, okRoot := g.realOf(g.RepoRoot(here))
	if !okTarget || !okRoot {
		return false
	}
	// A cd to another checkout must not make its .plans/ writable.
	if g.start != "" && !g.UnderPlans(target, g.start) {
		return false
	}
	rel, err := filepath.Rel(filepath.Join(root, PlansDir), target)
	if err != nil || hasGitPart(rel) || g.inManagedClone(target) {
		return false
	}
	if strings.EqualFold(rel, "settings.json") {
		if g.agiSeen {
			return false
		}
		g.settingsSeen = true
	}
	return true
}

// hasGitPart reports whether any component of path is .git, in any letter case.
func hasGitPart(path string) bool {
	for _, part := range strings.FieldsFunc(path, func(r rune) bool { return r == '/' || r == '\\' }) {
		if strings.EqualFold(part, ".git") {
			return true
		}
	}
	return false
}

// plansFree reports whether folder is known to lie outside .plans/: its real path holds no
// .plans component. A repository or a sqlite3.py written under .plans/ could run code.
func (g *Guard) plansFree(folder string) bool {
	if folder == "" {
		return false
	}
	real, ok := g.realOf(folder)
	if windowsFS && !processPath(folder) {
		// realOf fails below a junction or a mounted folder and does not follow one it ends at. The
		// system does, for the deepest entry of folder that exists; a junction to a folder that does
		// not exist, which a command may still create, denies.
		entry := folder
		info, err := os.Lstat(entry)
		for err != nil && dirOf(entry) != entry {
			entry = dirOf(entry)
			info, err = os.Lstat(entry)
		}
		if err != nil {
			return false
		}
		deep, err := gitsafe.Real(entry)
		switch {
		case err != nil:
			// Some drives cannot name the real path; there a plain folder is what realOf says.
			if info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
				return false
			}
		case gitsafe.OutsidePlans(deep) != deep:
			return false
		case !ok:
			real, ok = folder, true // the missing rest may name .plans itself
		}
	}
	return ok && gitsafe.OutsidePlans(real) == real
}

// ---------------------------------------------------------------- commands

// planningPolicy is the policy New installs.
func planningPolicy() Policy {
	return Policy{Allowed: planningAllowed, Command: planningCommand, File: planRepoBody}
}

// planningCommand is Policy.Command: the allow-list and the limits of each listed command.
func planningCommand(g *Guard, c Call) string {
	args := c.Args
	// `command -v NAME` only prints where NAME is; any other command runs one.
	if c.Word == "command" && len(args) == 2 && (args[0] == "-v" || args[0] == "-V") && !strings.HasPrefix(args[1], "-") {
		return ""
	}
	name, detail := planningAllow.Check(c.Word, func(name string) string {
		if pythonLike(name) {
			return ""
		}
		return NotAllowedDetail(name)
	})
	if detail != "" {
		return detail
	}
	switch {
	case name == "cd":
		g.cdSeen = true
		if g.agiSeen {
			return AgiCdDetail
		}
	case name == "find":
		if FindRuns(args) {
			return FindDetail
		}
	case name == "test" || name == "printf":
		return ArithCallDetail(name, args)
	case name == "agent-config" || name == "agi":
		return g.planningAgentConfig(args, c.Dir)
	case name == "git":
		return g.planningGit(args, c.Dir)
	case name == "sqlite3":
		return g.planningSqlite(args, c.Dir, c.Feeder)
	case pythonCommand(name):
		return g.planningPython(name, args, c.Dir, c.Feeder)
	}
	return g.WriteDetail(name, args, c.Dir)
}

// findDenied are the find actions that run a command or write a file.
var findDenied = set("-exec", "-execdir", "-ok", "-okdir", "-delete", "-fprint", "-fprint0", "-fprintf", "-fls")

// FindRuns reports whether find args hold an action that runs a command or writes a file.
func FindRuns(args []string) bool {
	return slices.ContainsFunc(args, func(a string) bool { return findDenied[a] })
}

// arithTest are the test operators whose operands the shell evaluates as arithmetic.
var arithTest = set("-eq", "-ne", "-lt", "-le", "-gt", "-ge", "-t", "-v")

// ArithCallDetail is the deny detail for a test or printf call whose arguments zsh could
// evaluate as arithmetic, or "" when the call is safe. test may not use an arithmetic
// operator or carry $(, a backquote or [ in an argument; printf may not set a variable (-v) and
// its format must be a literal that uses only string conversions, because zsh evaluates the
// argument of %d, %f, %x and the like (and of a * width) as arithmetic, recursively through
// variable names, so even printf '%d' x runs code when x holds NAME[$(cmd)].
func ArithCallDetail(name string, args []string) string {
	if name != "printf" {
		for _, a := range args {
			if arithTest[a] {
				return TestArithDetail
			}
		}
		if hasArithSink(args) {
			return ArithSubscriptDetail
		}
		return ""
	}
	for _, a := range args {
		if strings.HasPrefix(a, "-v") {
			return EnvAssignDetail
		}
	}
	format := args
	if len(format) > 0 && format[0] == "--" {
		format = format[1:]
	}
	if len(format) == 0 {
		return ""
	}
	if !safePrintfFormat(format[0]) {
		return PrintfFormatDetail
	}
	return ""
}

// safePrintfFormat reports whether a printf format is a known literal whose conversions are
// only %s, %b, %c, %q and %%, with flags, digit widths, precisions and n$ positions but no *,
// and that holds no octal, hex or unicode escape.
func safePrintfFormat(f string) bool {
	if strings.Contains(f, "$(") || strings.Contains(f, "${") || strings.Contains(f, "`") {
		return false
	}
	for i := 0; i < len(f); i++ {
		// A numeric escape could spell a % the check cannot see: $'\045d' reaches printf as %d.
		if f[i] == '\\' && i+1 < len(f) && strings.IndexByte("01234567xuU", f[i+1]) >= 0 {
			return false
		}
		if f[i] != '%' {
			continue
		}
		i++
		for i < len(f) && strings.IndexByte("-+ #0'123456789.$", f[i]) >= 0 {
			i++
		}
		if i >= len(f) {
			return false
		}
		if strings.IndexByte("sbcq%", f[i]) < 0 {
			return false
		}
	}
	return true
}

// hasArithSink reports whether an argument holds a command substitution ($( or a backquote) or
// a [ subscript. zsh evaluates the numeric arguments of printf (%d and the like) and of test
// operators as arithmetic, where NAME[$(cmd)] runs cmd even inside single quotes.
func hasArithSink(args []string) bool {
	for _, a := range args {
		if strings.Contains(a, "$(") || strings.ContainsAny(a, "`[") {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- the store

// planningSqlite checks a sqlite3 call: the store check of shell.go plus a fixed list of
// options (StoreDetail otherwise); any other option can load an init file, open another file or run a command.
func (g *Guard) planningSqlite(args []string, dir string, feeder []string) string {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") {
			continue
		}
		// sqlite3 reads --X as -X.
		if strings.HasPrefix(a, "--") {
			a = a[1:]
		}
		switch {
		case sqliteValued[a]:
			i++
		case !sqliteFlags[a]:
			return StoreDetail
		}
	}
	if detail := g.sqliteWrites(args, dir); detail != "" {
		return detail
	}
	return storeInput(args, feeder)
}

// planningPython allows python only as the store fallback: `[py -3] [-I -E -s -B -P] -m
// sqlite3 STORE`, run outside .plans/ (Python puts the folder it runs in on its path, so a
// sqlite3.py written there would run).
func (g *Guard) planningPython(name string, args []string, dir string, feeder []string) string {
	i := 0
	if name == "py" && i < len(args) && pyVersion.MatchString(args[i]) {
		i++
	}
	for i < len(args) && pySafeFlags.MatchString(args[i]) {
		i++
	}
	switch {
	case i+1 < len(args) && args[i] == "-m" && args[i+1] == "sqlite3":
		i += 2
	case i < len(args) && args[i] == "-msqlite3":
		i++
	default:
		return InterpreterDetail
	}
	rest := args[i:]
	if len(rest) != 1 || strings.HasPrefix(rest[0], "-") || hasFoldedPrefix(rest[0], "file:") {
		return InterpreterDetail
	}
	if detail := g.sqliteWrites(rest, dir); detail != "" {
		return detail
	}
	if !g.plansFree(dir) {
		return StoreDirDetail
	}
	return storeInput(rest, feeder)
}

// storeInput checks what a store command reads: the SQL in its arguments and, from a pipe, in the
// words of a single echo or printf. Any other command could feed it dot-commands that run
// programs, printf joins its arguments and drops a %s that has none, and echo and printf decode
// escapes. The store commands decode none in SQL.
func storeInput(args, feeder []string) string {
	if len(feeder) > 0 {
		name, words := foldedName(feeder[0]), feeder[1:]
		if len(words) > 0 && words[0] == "-n" && name == "echo" {
			words = words[1:]
		}
		if name != "echo" && (name != "printf" || len(words) > 1) ||
			slices.ContainsFunc(words, func(w string) bool { return strings.HasPrefix(w, "-") || name == "printf" && strings.Contains(w, "%") }) {
			return StoreInputDetail
		}
		if slices.ContainsFunc(words, storeEscape.MatchString) {
			return StoreDetail
		}
		args = append(slices.Clone(args), words...)
	}
	// Only some echoes decode a \n, so the text is checked with it and with the newline.
	text := strings.Join(args, "\n")
	for _, t := range []string{text, blankEscapes.Replace(text)} {
		if quotedDotCommand.MatchString(t) || storeText(t) || storeText(unquote.Replace(t)) {
			return StoreDetail
		}
	}
	return ""
}

// blankEscapes decodes the only escapes a feeder of a store may hold (storeEscape).
var blankEscapes = strings.NewReplacer(`\n`, "\n", `\t`, "\t")

// unquote drops the quotes sqlite3 drops from the words of a dot-command (."sh"ell).
var unquote = strings.NewReplacer("'", "", `"`, "", `\`, "")

// storeText reports whether text holds a dot-command or SQL that opens, writes or runs another
// file.
func storeText(text string) bool {
	for _, m := range dotCommand.FindAllStringSubmatch(text, -1) {
		word := strings.ToLower(m[1])
		if slices.ContainsFunc(dotCommands, func(name string) bool { return strings.HasPrefix(name, word) }) {
			return true
		}
	}
	return storeSQL.MatchString(text)
}
