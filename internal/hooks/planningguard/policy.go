package planningguard

import (
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/elvisgastelum/agent-config/internal/shellsplit"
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
	// UnknownCommandDetail is the detail a command whose name cannot be known is denied with.
	UnknownCommandDetail = "a command whose name comes from a variable or substitution cannot be checked."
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
	// TargetDirDetail is the detail a cp or mv with a target-directory option is denied with.
	TargetDirDetail = "cp and mv may not use -t or --target-directory: name the destination as the last operand."
	// AnsiQuoteDetail is the detail a command holding $'...' quoting is denied with.
	AnsiQuoteDetail = "$'...' quoting cannot be checked: its escapes and quotes read differently to the guard and the shell. Use '...' or \"...\"."
	// LocaleQuoteDetail is the detail a command holding $"..." quoting is denied with.
	LocaleQuoteDetail = "$\"...\" quoting cannot be checked: the guard keeps the $ and the shell drops it. Use \"...\"."
	// StoreGrammarDetail is the detail a command that names agi query or agi plan is denied with
	// when it does not parse as storeGrammar.
	StoreGrammarDetail = "a command that names agi query or agi plan may hold only plain words and wholly quoted words, joined by && or |, with > file, >> file, 2> file, 2>> file or 2>&1 after them: no cd, ;, ||, &, variable, substitution, heredoc, line continuation, glob, brace, empty word, or backslash outside double quotes. Run agi on its own."
	// SpaceDetail is the detail an unquoted whitespace character the shell does not split on is
	// denied with.
	SpaceDetail = "unquoted carriage returns, vertical tabs, form feeds and Unicode spaces cannot be checked: the guard would split words there and the shell does not. Use plain spaces, or quote them."
	// BacktickEscapeDetail is the detail a backquote substitution holding a backslash is denied
	// with.
	BacktickEscapeDetail = "a backslash inside a backquote substitution cannot be checked: the shell removes a level of escapes there before it reads the command. Use $(...) instead."
	// HeredocContinuationDetail is the detail a backslash-newline in an unquoted heredoc body is
	// denied with.
	HeredocContinuationDetail = "a backslash-newline inside a heredoc with an unquoted delimiter cannot be checked: the shell joins the lines before it looks for the delimiter. Quote the delimiter (<<'EOF') or leave it out."
	// HeredocEndDetail is the detail a heredoc or here-string is denied with when the guard and
	// the shell may end it at different places.
	HeredocEndDetail = "the guard cannot tell where this heredoc or here-string ends. Use one plain word as the delimiter (<<'EOF'), end the body with that word alone at the start of its line, and put no line after a here-string (<<<)."
	// DescriptorDetail is the detail a >& or <& redirect is denied with when its target is not one
	// of the forms the guard and the shell read alike.
	DescriptorDetail = "a >& or <& redirect may name only a descriptor on its own (2>&1, >&2, >&-): the shell reads >&2/path as a file. Write > file for a file."
	// ClobberDetail is a > followed by | or !: the splitter reads >| as a pipe and >!f as a file
	// named !f, and zsh writes f for both.
	ClobberDetail = "a redirect may not be written >| or >!: zsh reads both as an overwrite of the file after them, and the guard does not. Write > file, or > '!file' for a name that starts with !."
	// RedirectWordDetail is a word before a redirect that only some shells take for a descriptor.
	RedirectWordDetail = "only one plain digit may touch a < or > as its descriptor (2>file): the shells and the guard disagree on 12>, \"2\">, 2&>, 2<<EOF and {name}>, so one of them would drop a word that another keeps. Put a space before the redirect, and quote a '{name}' before it."
	// TrailingBackslashDetail is a command that ends in a backslash.
	TrailingBackslashDetail = "a backslash at the very end of a command cannot be checked: bash keeps it in the last word and zsh drops it. Leave it out, or quote it."
	// BraceContinuationDetail is a word that ends in an unmatched } right before a line continuation.
	BraceContinuationDetail = "a } without a { before it in its word cannot be checked right before a backslash-newline: zsh drops it from the end of the word and bash keeps it. Put a space before the backslash, or quote the }."
	// NestedQuoteDetail is the detail a substitution whose quotes leave the guard unsure where
	// the enclosing double quotes end is denied with.
	NestedQuoteDetail = "quotes inside a substitution within \"...\" cannot be checked when they leave the guard unsure where the double quotes end: quote the substitution's words with the same kind of quote, or move it out of the double quotes."
	// SubstitutionHeredocDetail is the detail a heredoc inside a $(...), <(...) or >(...)
	// substitution is denied with.
	SubstitutionHeredocDetail = "a heredoc inside $(...), <(...) or >(...) cannot be checked: the guard cannot tell where the substitution ends. Write the heredoc outside the substitution, or use a here-string (<<<)."
	// TestUnknownDetail is the detail a test or [ call with a variable or substituted argument is
	// denied with.
	TestUnknownDetail = "test and [ may not take a variable or substitution as an argument: the guard cannot tell whether its value is an arithmetic operator such as -v or an operand such as x[$(cmd)]."
	// SubscriptDetail is the detail a parameter with a subscript is denied with.
	SubscriptDetail = "parameter flags, subscripts and modifiers ($~NAME, $NAME[...], $?[...], $NAME:h) cannot be checked: zsh evaluates subscripts and :F as arithmetic, which can run commands."
	// CommentDetail is the detail a command holding a shell comment is denied with.
	CommentDetail = "shell comments (#) cannot be checked: a quote inside one would hide the commands after it. Leave comments out."
	// CpLinkDetail is the detail a cp that makes links instead of copies is denied with.
	CpLinkDetail = "cp may not use -s, -l, --symbolic-link or --link: a link could send a later write outside .plans/."
	// ArithSubscriptDetail is the detail a printf, test or [ argument holding a command
	// substitution or a subscript is denied with.
	ArithSubscriptDetail = "test and [ may not take $(, a backquote or [ in an argument: zsh evaluates numeric operands as arithmetic, which can run commands."
	// PrintfFormatDetail is the detail a printf whose format is unknown or converts numbers is
	// denied with.
	PrintfFormatDetail = "printf formats may use only %s, %b, %c, %q and %%, written out in full without numeric escapes: zsh evaluates the arguments of numeric conversions and * widths as arithmetic, which can run commands."
	// CaseDetail is the detail a case statement is denied with.
	CaseDetail = "case statements cannot be checked: run each command on its own."
	// LoopVarDetail is the detail a for or select loop with a variable that could change which
	// program runs is denied with.
	LoopVarDetail = "loop variables must be lower-case names that do not end in path: a loop may not set PATH or other variables that change which program runs."
	// CLIDetail is the detail an agent-config call outside its allowed forms is denied with.
	CLIDetail = "agent-config runs only query, plan new, import, export and progress, and its read-only forms while planning: catalog, products list, prd id, find, check and scan, version and help."
	// GitConfigDetail is the detail a git call with a global option that points it at other
	// state is denied with.
	GitConfigDetail = "git may not take -c, --git-dir, --work-tree, --namespace, --config-env, --exec-path, --super-prefix or --bare: they point git at other state or run commands."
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
	StoreDetail = "store commands may not run dot-commands or SQL that open, write or run other files (.shell, .system, .output, .read, ATTACH, VACUUM INTO, writefile, load_extension...), nor build SQL from substitutions, loops or escapes."
	// StoreInputDetail is the detail a store command fed from a file or another command is
	// denied with.
	StoreInputDetail = "store commands read SQL only from their arguments, a heredoc, or a single echo or printf: a file or another command could feed them dot-commands that run programs."
	// ShortFormDetail is the detail a zsh short form of a loop, if, while, until or brace group
	// is denied with.
	ShortFormDetail = "zsh short forms of for, select, if, while and until cannot be checked: use the do ... done and then ... fi forms."
	// TestArithDetail is the detail a test or [ call with an arithmetic operator is denied with.
	TestArithDetail = "test and [ may not use -eq, -ne, -lt, -le, -gt, -ge, -t or -v: the shell evaluates their operands as arithmetic, which can run commands."
	// ExpansionDetail is the detail a parameter expansion other than ${NAME} is denied with.
	ExpansionDetail = "parameter expansions other than ${NAME} (${x:=y}, ${(e)x}, ...) cannot be checked: they assign variables or run code."
	// ArithDetail is the detail a $[...] or $((...)) arithmetic expansion is denied with.
	ArithDetail = "$[...] and $((...)) arithmetic cannot be checked: it can run commands through array subscripts."
	// CdChainDetail is the detail a run with a cd that is joined to other commands in a way
	// that lets them run after a failed cd is denied with.
	CdChainDetail = "after cd, join commands with && only (no ;, ||, &, !, newlines or pipes), so a failed cd stops the command."
	// GlobArgsDetail is the detail a call of one of globCommands with an unquoted glob is
	// denied with.
	GlobArgsDetail = "cp, mv, rm, touch, tee, mkdir and find may not take unquoted globs: a file name could expand into an option such as --target-directory."
	// BraceDetail is the detail an unquoted brace expansion is denied with.
	BraceDetail = "unquoted brace expansion ({a,b}, {1..3}) cannot be checked: it can turn one word into an option or a path outside .plans/."
	// CdArgsDetail is the detail a cd with more than one operand is denied with.
	CdArgsDetail = "cd takes one folder: zsh's cd OLD NEW rewrites the current path."
	// EqualsDetail is the detail a word starting with = is denied with.
	EqualsDetail = "zsh expands a word starting with = to a command's path, so =name cannot be checked."
	// GlobDetail is the detail a zsh glob qualifier, =(...) or function definition is denied
	// with.
	GlobDetail = "zsh glob qualifiers, =(...) and function definitions cannot be checked."
)

// allowedNames are the only commands a /planning Bash call may run, and python3.N for any N.
var allowedNames = []string{"cd", "pwd", "ls", "cat", "head", "tail", "wc", "grep", "find", "echo",
	"printf", "test", "[", "true", "false", "which", "type", "git", "agent-config", "agi",
	"sqlite3", "python", "python3", "py", "mkdir", "touch", "cp", "mv", "rm", "tee"}

var planningAllow = NewAllowList(allowedNames...)

// NotAllowedDetail is the detail a command outside the allow-list is denied with.
func NotAllowedDetail(name string) string {
	return NotAllowedPrefix + name + " is not on the planning allow-list: Bash may run only " +
		strings.Join(allowedNames[:len(allowedNames)-1], ", ") + " and " + allowedNames[len(allowedNames)-1] + "."
}

var (
	loopVariable = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)
	pyVersion    = regexp.MustCompile(`^-3(\.[0-9]+)?$`)
	pySafeFlags  = regexp.MustCompile(`^-[IEsBP]+$`)
	// plainBrace is a ${NAME} reference at the start of the text.
	plainBrace = regexp.MustCompile(`^\$\{\w+\}`)
	// dotCommand finds a word that starts like a sqlite3 dot-command: at the start, after
	// whitespace or a quote, or after a literal \n.
	dotCommand = regexp.MustCompile(`(?i)(?:^|\s|['"]|\\n)\.([a-z]+)`)
	// storeSQL is SQL that opens, writes or runs another file.
	storeSQL = regexp.MustCompile(`(?is)load_extension|writefile|edit\s*\(|fts3_tokenizer|zipfile|\battach\b.*\bas\b|\bvacuum\b.*\binto\b`)
	// storeEscapes are escapes that write a character by code.
	storeEscapes = regexp.MustCompile(`(?i)\\[xu0-7]`)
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

// planningPolicy is the policy New installs.
func planningPolicy() Policy {
	return Policy{
		Allowed: planningAllowed,
		Command: planningCommand,
		Words:   planningWords,
		Stage:   planningStage,
		Pre:     planningPre,
		Raw:     planningRaw,
	}
}

// ---------------------------------------------------------------- file writes

// planningAllowed is Policy.Allowed: a write must land under .plans/ and in no .git folder,
// whose config or hooks would run code. The raw path and its resolved path are both checked.
func planningAllowed(g *Guard, path, cwd string) bool {
	if !g.UnderPlans(path, cwd) || hasGitPart(path) {
		return false
	}
	placed, _ := windowsPath(path)
	here, _ := windowsPath(cwd)
	target, okTarget := g.realOf(g.resolve(here, placed))
	root, okRoot := g.realOf(g.RepoRoot(here))
	if !okTarget || !okRoot {
		return false
	}
	rel, err := filepath.Rel(filepath.Join(root, PlansDir), target)
	return err == nil && !hasGitPart(rel)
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
	if !ok {
		return false
	}
	for _, part := range strings.FieldsFunc(real, func(r rune) bool { return r == '/' || r == '\\' }) {
		if strings.EqualFold(part, PlansDir) {
			return false
		}
	}
	return true
}

// ---------------------------------------------------------------- words

// planningWords is Policy.Words: the command word of every simple command must be on the
// allow-list, and a few shapes of it are judged here.
func planningWords(g *Guard, texts []string, _ string) string {
	g.passthrough = false
	lead := -1
	for i, text := range texts {
		text = strings.TrimLeft(text, "(")
		switch {
		case text == "":
			continue
		case text == "}" && i+1 < len(texts):
			// zsh runs the words after a closing } as a command.
			return ShortFormDetail
		case text == "case":
			return CaseDetail
		case text == "while" || text == "until":
			g.loopSeen = true
			continue
		case reservedWords[text]:
			continue
		}
		lead = i
		break
	}
	if lead >= 0 {
		switch strings.TrimLeft(texts[lead], "(") {
		case "for", "select":
			// zsh ties path, cdpath, fpath, manpath and module_path to PATH-like variables.
			g.loopSeen = true
			if lead+1 >= len(texts) || !loopVariable.MatchString(texts[lead+1]) || strings.HasSuffix(texts[lead+1], "path") {
				return LoopVarDetail
			}
			// zsh runs `for x (a b) cmd` and `for x a b cmd`: only `for x in LIST` is checked.
			if lead+2 < len(texts) && texts[lead+2] != "in" {
				return ShortFormDetail
			}
		case "[", "[[":
			// zsh runs the words after a closing ] or ]] as a command.
			for _, text := range texts[lead+1:] {
				if (text == "]" || text == "]]") && text != texts[len(texts)-1] {
					return ShortFormDetail
				}
			}
		case "command":
			// `command -v NAME` only prints where NAME is; any other command runs one.
			if rest := texts[lead+1:]; len(rest) == 2 && (rest[0] == "-v" || rest[0] == "-V") &&
				!strings.HasPrefix(rest[1], "-") && !Unknown(rest[1]) {
				g.passthrough = true
				return ""
			}
		}
	}
	v := planningAllow.CheckFunc(texts, pythonLike)
	switch v.Kind {
	case KindNotListed:
		return NotAllowedDetail(v.Name)
	case KindPath:
		return PathCommandDetail
	case KindAssignment:
		return EnvAssignDetail
	case KindUnknown:
		return UnknownCommandDetail
	}
	return ""
}

// ---------------------------------------------------------------- commands

// findDenied are the find actions that run a command or write a file.
var findDenied = set("-exec", "-execdir", "-ok", "-okdir", "-delete", "-fprint", "-fprint0", "-fprintf", "-fls")

func whereOf(dir string) where {
	if dir == "" {
		return where{}
	}
	return known(dir)
}

// planningCommand is Policy.Command: the limits of each allow-listed command. Whatever it does
// not judge falls to the writer checks of shell.go.
func planningCommand(g *Guard, name string, args []string, dir string) (string, bool) {
	if g.passthrough {
		return "", true
	}
	if Unknown(name) {
		return UnknownCommandDetail, true
	}
	// Command names are matched in lower case without .exe: Git, GIT and git.exe are git.
	name = strings.TrimSuffix(strings.ToLower(name), ".exe")
	if planningAllow.CheckFunc([]string{name}, pythonLike).Kind != KindOK {
		return NotAllowedDetail(name), true
	}
	if name != "sqlite3" && !pythonCommand(name) {
		for _, a := range args {
			if storeEscapes.MatchString(a) {
				g.escapeSeen = true
			}
		}
	}
	switch {
	case name == "cd":
		g.cdSeen = true
		if g.storePlain {
			return StoreGrammarDetail, true
		}
		if len(operands(args)) > 1 {
			return CdArgsDetail, true
		}
	case name == "cp" || name == "mv":
		if hasTargetDir(args) {
			return TargetDirDetail, true
		}
		if name == "cp" && HasLinkFlag(args) {
			return CpLinkDetail, true
		}
	case name == "find":
		for _, a := range args {
			if findDenied[a] {
				return FindDetail, true
			}
		}
	case name == "test" || name == "[" || name == "printf":
		if d := ArithCallDetail(name, args); d != "" {
			return d, true
		}
	case name == "agent-config" || name == "agi":
		return planningAgentConfig(g, args, whereOf(dir)), true
	case name == "git":
		return g.planningGit(args, dir), true
	case name == "sqlite3":
		return g.planningSqlite(args, dir), true
	case pythonCommand(name):
		return g.planningPython(name, args, dir), true
	}
	if w := writerFor(name); w != nil {
		return w(g, args, whereOf(dir), 0), true
	}
	return "", true
}

// arithTest are the test and [ operators whose operands the shell evaluates as arithmetic.
var arithTest = set("-eq", "-ne", "-lt", "-le", "-gt", "-ge", "-t", "-v")

// ArithCallDetail is the deny detail for a test, [ or printf call whose arguments zsh could
// evaluate as arithmetic, or "" when the call is safe. test and [ may not use an arithmetic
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
		// A variable or substitution is masked before this check, so its value could be any
		// operator or operand: test $(echo -v) "$x" runs as test -v x[$(cmd)].
		if anyUnknown(args) {
			return TestUnknownDetail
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
	if Unknown(f) || strings.Contains(f, "$(") || strings.Contains(f, "${") || strings.Contains(f, "`") {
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

// HasLinkFlag reports whether cp args ask for links instead of copies: a short-option cluster
// containing s or l, or a long option that is a prefix of --symbolic-link (--sy and longer) or
// of --link (--l and longer). Words after a -- end-of-options marker are operands.
func HasLinkFlag(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if strings.HasPrefix(a, "--") {
			if len(a) > 3 && strings.HasPrefix("--symbolic-link", a) || len(a) > 2 && strings.HasPrefix("--link", a) {
				return true
			}
			continue
		}
		if strings.HasPrefix(a, "-") && strings.ContainsAny(a[1:], "sl") {
			return true
		}
	}
	return false
}

// hasTargetDir reports whether args carry a target-directory option: a word starting with --t
// (any prefix of --target-directory) or a short-option cluster containing t. Words after a --
// end-of-options marker are operands.
func hasTargetDir(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if strings.HasPrefix(a, "--t") || (strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--") && strings.Contains(a, "t")) {
			return true
		}
	}
	return false
}

func anyUnknown(words []string) bool {
	for _, w := range words {
		if Unknown(w) {
			return true
		}
	}
	return false
}

// ownArgsCommands are the agent-config commands that parse their own arguments and run no
// preflight (cli.ownArgsCommands): a --help after a value option such as --out is that option's
// value, and the command runs.
var ownArgsCommands = set("hook", "statusline", "plan", "query")

// plainWord is an argument the shell passes on as written: no variable, substitution or glob.
var plainWord = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// AsksCLIHelp reports whether agent-config args only print help: --help or -h stands before a --
// end-of-options marker, every word is plain, and none names a command that could run in spite
// of it. delegate starts a headless agent these guards do not see, so it never counts as a help
// call.
func AsksCLIHelp(args []string) bool {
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
		case agiValueOptions[a]:
			i++
		case !strings.HasPrefix(a, "-"):
			return a == "query" || a == "plan"
		}
	}
	return false
}

// planningAgentConfig checks an agent-config call. query and plan, which write only the .plans
// store, keep the rules of agiWrites: plan runs only new, import, export and progress, --out
// stays under .plans/ and --project in the current checkout. Of the rest only the read-only
// forms pass. `delegate` is not one of them: it starts a headless agent this guard does not see.
func planningAgentConfig(g *Guard, args []string, cwd where) string {
	if storeCall(args) {
		// A call planningPre did not hold to storeGrammar cannot be judged.
		if !g.storePlain {
			return StoreGrammarDetail
		}
		return agiWrites(g, args, cwd, 0)
	}
	if anyUnknown(args) {
		return CLIDetail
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
	if AsksCLIHelp(args) {
		return ""
	}
	switch {
	case len(args) == 0:
	case args[0] == "--version":
		// A command after --version is not a version call, so only --json may follow.
		if rest := args[1:]; len(rest) == 0 || (len(rest) == 1 && rest[0] == "--json") {
			return ""
		}
	case args[0] == "catalog", args[0] == "version", args[0] == "help":
		return ""
	case len(args) >= 2 && args[0] == "products" && args[1] == "list":
		if rest := args[2:]; len(rest) == 0 || (len(rest) == 1 && rest[0] == "--json") {
			return ""
		}
	case len(args) >= 2 && args[0] == "prd":
		switch args[1] {
		case "id", "find", "check", "scan":
			return ""
		}
	}
	return CLIDetail
}

// ---------------------------------------------------------------- git

// gitUnsafe are the git global options that can point git at other state.
var gitUnsafe = set("-c", "--git-dir", "--work-tree", "--namespace", "--config-env", "--exec-path",
	"--super-prefix", "--bare")

// readGit are the git subcommands that pass: they read, or they are the branch, tag, stash and
// worktree forms gitWrites judges itself.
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

// planningGit checks a git call: read forms only, in a folder outside .plans/, with no global
// option that points git at other state.
func (g *Guard) planningGit(args []string, dir string) string {
	folder, folderKnown := dir, dir != ""
	i := 0
	for ; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") {
			break
		}
		switch {
		case arg == "-C":
			if i+1 >= len(args) || Unknown(args[i+1]) || strings.HasPrefix(args[i+1], "~") {
				return GitPlansDetail
			}
			i++
			placed, ok := windowsPath(args[i])
			if !ok {
				return GitPlansDetail
			}
			switch {
			case filepath.IsAbs(placed):
				folder, folderKnown = placed, true
			case folderKnown:
				folder = filepath.Join(folder, placed)
			}
		case strings.HasPrefix(arg, "-C"), gitUnsafe[arg], strings.HasPrefix(arg, "-c"), gitUnsafeEqual(arg):
			return GitConfigDetail
		}
	}
	if i >= len(args) {
		return ""
	}
	if anyUnknown(args) {
		return GitWriteDetail
	}
	sub, rest := args[i], args[i+1:]
	if gitWritesOrRuns(sub, rest) {
		return GitOutputDetail
	}
	switch {
	case readGit[sub]:
	case sub == "config" && configReads(rest), sub == "remote" && remoteReads(rest):
	default:
		return GitWriteDetail
	}
	// A repository written under .plans/ could carry a config that runs commands.
	if !folderKnown || !g.plansFree(folder) {
		return GitPlansDetail
	}
	if readGit[sub] {
		return gitWrites(g, args, where{}, 0)
	}
	return ""
}

// gitUnsafeEqual reports whether arg is an unsafe global option in its `--name=value` form.
func gitUnsafeEqual(arg string) bool {
	name, _, ok := strings.Cut(arg, "=")
	return ok && gitUnsafe[name]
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
// option and one of them queries.
func configReads(rest []string) bool {
	query := false
	for _, a := range rest {
		if !strings.HasPrefix(a, "-") {
			continue
		}
		if !configReadOptions[a] {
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

// ---------------------------------------------------------------- the store

// planningSqlite checks a sqlite3 call: the store check of shell.go plus a fixed list of
// options (StoreDetail otherwise); any other option can load an init file, open another file or run a command.
func (g *Guard) planningSqlite(args []string, dir string) string {
	g.storeSeen = true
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
	return sqliteWrites(g, args, whereOf(dir), 0)
}

// planningPython allows python only as the store fallback: `[py -3] [-I -E -s -B -P] -m
// sqlite3 STORE`, run outside .plans/ (Python puts the folder it runs in on its path, so a
// sqlite3.py written there would run).
func (g *Guard) planningPython(name string, args []string, dir string) string {
	g.storeSeen = true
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
	if detail := sqliteWrites(g, rest, whereOf(dir), 0); detail != "" {
		return detail
	}
	if !g.plansFree(dir) {
		return StoreDirDetail
	}
	return ""
}

// foldedCommand is the folded name and arguments of a command's non-redirect words, and false
// when it runs nothing.
func foldedCommand(c shellsplit.Command) (string, []string, bool) {
	var texts []string
	for _, w := range c {
		if !w.Output && !w.Input {
			texts = append(texts, w.Text)
		}
	}
	name, args, ok := commandWords(texts)
	if !ok {
		return "", nil, false
	}
	return strings.TrimSuffix(strings.ToLower(name), ".exe"), args, true
}

// isStoreName reports whether a folded command name is a store command: sqlite3, or python as
// the store fallback.
func isStoreName(name string) bool {
	return name == "sqlite3" || pythonCommand(name)
}

// planningStage is Policy.Stage: a store command reads SQL only from its arguments, a heredoc
// or a here-string, or from a single echo or printf piped in. A file or another command could
// feed it dot-commands that run programs, and printf joins its pieces.
func planningStage(g *Guard, pipeline []shellsplit.Command, i int, _ string) string {
	for _, w := range pipeline[i] {
		if w.Input {
			// Any command of the run may hold the redirect: { sqlite3 STORE; } < file.
			g.inputSeen = true
		}
	}
	name, _, ok := foldedCommand(pipeline[i])
	// A cd in a pipeline runs in a subshell, and its failure does not stop the rest.
	if ok && len(pipeline) > 1 && cdCommands[name] {
		return CdChainDetail
	}
	if !ok || !isStoreName(name) {
		return ""
	}
	if g.inputSeen {
		return StoreInputDetail
	}
	if i == 0 {
		return ""
	}
	producer, args, ok := foldedCommand(pipeline[i-1])
	if !ok || (producer != "echo" && producer != "printf") {
		return StoreInputDetail
	}
	operands := 0
	for _, a := range args {
		if strings.HasPrefix(a, "-") {
			if a != "-n" {
				return StoreInputDetail
			}
			continue
		}
		operands++
	}
	if producer == "printf" && operands > 1 {
		return StoreInputDetail
	}
	return ""
}

// ---------------------------------------------------------------- raw text

// quoting drops what the shell removes inside a word, so that a"g"i and ag\<newline>i read agi.
var quoting = strings.NewReplacer("\\\n", "", `\`, "", "'", "", `"`, "")

// storeMention finds the agent-config CLI name with the word query or plan after it, wherever it
// stands: no parsing, so nothing can hide a call from it. Text that only mentions one counts too.
var storeMention = regexp.MustCompile(`(?is)(?:^|[^\w.-])(?:agi|agent-config)(?:\.exe)?(?:[^\w./-].*)?[^\w./-](?:query|plan)(?:$|[^\w./-])`)

// storeGrammar is the only form a command that names agi query or agi plan may have: simple
// commands joined by && or |, each a word and then blank-separated words and redirects. A word is
// plain, or wholly quoted and not empty. Every shell and the splitter read this form alike;
// TestStoreGrammarMatchesShell compares them.
var storeGrammar = newStoreGrammar(`[\w./:,@%+-]`, `[\w./:,@%+=-]`)

// storeGrammarWindows is storeGrammar for Windows, where a plain word may also hold an 8.3 short
// name, as in C:/Users/RUNNER~1/repo. Git Bash expands a ~ only at the start of a word or after
// a = or a :, so a ~ between a name character and a digit stands for itself. Other systems have
// no such names, and there zsh with extended_glob reads the ~ as a pattern.
var storeGrammarWindows = newStoreGrammar(`(?:[\w./:,@%+-]|[\w-]~[0-9])`, `(?:[\w./:,@%+=-]|[\w-]~[0-9])`)

// newStoreGrammar builds storeGrammar from what a plain word starts with and goes on with.
func newStoreGrammar(first, next string) *regexp.Regexp {
	plain := first + next + `*`
	const (
		blank = `[ \t]+`
		// Nothing expands in single quotes. In double quotes only a $ before a dot, as in the
		// JSON path '$.a', stands for itself.
		single = `'[^'\x00]+'`
		double = `"(?:[^"\\$\x60\x00]|\\[^\n\x00]|\$\.)+"`
	)
	word := `(?:` + plain + `|` + single + `|` + double + `)`
	redirect := `(?:2>&1|[12]?>>?[ \t]*` + word + `)`
	command := word + `(?:` + blank + `(?:` + redirect + `|` + word + `))*`
	return regexp.MustCompile(`^[ \t\n]*` + command + `(?:[ \t]*(?:&&|\|)[ \t]*` + command + `)*[ \t\n]*$`)
}

// planningPre is Policy.Pre: bash arithmetic is denied before the shell check reads the
// command, which would take $((x)) for a substitution of a command named x.
//
// A command that names agi query or agi plan must parse as storeGrammar before anything else
// reads it, so the words judged are the words the shell runs.
func planningPre(g *Guard, command string) string {
	if storeMention.MatchString(quoting.Replace(command)) {
		grammar := storeGrammar
		if onWindows() {
			grammar = storeGrammarWindows
		}
		if !grammar.MatchString(command) {
			return StoreGrammarDetail
		}
		// The grammar holds no expansion, comment or heredoc for SharedPre to find.
		g.storePlain = true
		return ""
	}
	return SharedPre(g, command)
}

// HasAnsiQuote reports whether command holds $'...' quoting, also when a backslash-newline line
// continuation splits the $ from the quote ($\<newline>'), which the shell joins again.
func HasAnsiQuote(command string) bool {
	return strings.Contains(joinContinuations(command), "$'")
}

// SharedPre is the Policy.Pre both the planning and prd guards run, on the command with its
// line continuations joined (the shell joins them before reading anything): $'...' quoting,
// $"..." quoting, shell comments, function definitions, words that only some shells take for a
// descriptor, $[...] and $((...)) arithmetic, ${...} other than ${NAME}, and zsh parameter
// flags and subscripts. The splitter cannot see any of them. It also runs on every
// substitution body.
func SharedPre(g *Guard, command string) string {
	// The checks run on the text as written and with continuations joined: a blind join can
	// misread an escaped backslash before a newline, so either reading denies.
	for _, text := range []string{command, joinContinuations(command)} {
		if detail := sharedText(g, text); detail != "" {
			return detail
		}
	}
	return ""
}

// sharedText is SharedPre for one reading of the command.
func sharedText(g *Guard, text string) string {
	if strings.Contains(text, "$'") {
		return AnsiQuoteDetail
	}
	if detail := CommentPre(g, text); detail != "" {
		return detail
	}
	kinds, docs := quoteKindsDocs(text)
	for i := 0; i+1 < len(text); i++ {
		if text[i] == '$' && text[i+1] == '"' && kinds[i] == kindNone {
			return LocaleQuoteDetail
		}
	}
	if detail := splitDifference(text, kinds); detail != "" {
		return detail
	}
	if descriptorMisread(text, kinds) {
		return DescriptorDetail
	}
	if clobberRedirect(text, kinds) {
		return ClobberDetail
	}
	if n := len(text); n > 0 && text[n-1] == '\\' && (kinds[n-1] == kindNone || kinds[n-1] == kindDouble) {
		return TrailingBackslashDetail
	}
	top, topKinds := topLevel(text, kinds)
	if braceContinuation(top, topKinds) {
		return BraceContinuationDetail
	}
	tokens := shellTokens(top, topKinds)
	if redirectWordMisread(top, topKinds, tokens) {
		return RedirectWordDetail
	}
	if emptyParens(text, kinds) || functionKeyword(top, topKinds, tokens) {
		return GlobDetail
	}
	if heredocMisread(text, kinds) {
		return HeredocEndDetail
	}
	if heredocContinuation(text, kinds, docs) {
		return HeredocContinuationDetail
	}
	if substitutionHeredoc(text, kinds) {
		return SubstitutionHeredocDetail
	}
	if quotesCrossSubstitution(text, kinds) {
		return NestedQuoteDetail
	}
	if arithExpansion(text, kinds) {
		return ArithDetail
	}
	for i := 0; i+1 < len(text); i++ {
		if text[i] == '$' && text[i+1] == '{' && !plainBrace.MatchString(text[i:]) {
			return ExpansionDetail
		}
	}
	if subscriptExpansion(text, kinds) {
		return SubscriptDetail
	}
	return ""
}

// splitDifference is the detail for text the command splitter reads differently from the
// shell, or "" when there is none: outside quotes the splitter breaks words at a carriage
// return, vertical tab, form feed and Unicode spaces, which the shell keeps inside the word, so
// >.plans/x\r/../../f would be judged as a write to .plans/x.
func splitDifference(text string, kinds []byte) string {
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		if kinds[i] == kindNone && foreignSpace(r) {
			return SpaceDetail
		}
		i += size
	}
	return ""
}

// plainDescriptor is a descriptor after >& or <& that is a whole word: anything glued to it makes
// the word a file name to the shell. A < or > after it counts as glued, because <(cmd) and >(cmd)
// go on with the word.
var plainDescriptor = regexp.MustCompile("^(?:[0-9]{1,2}|-)(?:[ \t\n;&|)`]|$)")

// plainDupFile is a file name after >& that every shell reads as it is written: one whole unquoted
// word of plain characters. Older bash (3.2 on macOS, 5.2) expands the word after >& a second time
// when it names a file, so >&'$(cmd)' runs cmd and >&"a\\b" writes ab there. Without a space the
// word may not start with a digit, which the splitter takes for a descriptor.
var plainDupFile = regexp.MustCompile("^(?:[ \t]+[\\w./]|[A-Za-z_./])[\\w./:,@%+-]*(?:[ \t\n;&|)`]|$)")

// descriptorMisread reports whether an unquoted >& or <& has a target the splitter and the shell
// may read differently. The splitter takes the digits and dashes after >& for a descriptor and
// starts a new word after them, so in >&2/../f it sees a copy of descriptor 2 where the shell
// writes a file. Only a whole descriptor passes, or, after >&, a plain file name, which is checked
// as a path. zsh's >>& takes no descriptor (>>&2 writes a file named 2), and its >&| and >&! are
// operators.
func descriptorMisread(text string, kinds []byte) bool {
	// A backquote ends a target only when it closes a substitution around it.
	closing := map[int]bool{}
	for _, sub := range substitutions(text, kinds) {
		closing[sub.to-1] = true
	}
	for i := 0; i+1 < len(text); i++ {
		if text[i] != '>' && text[i] != '<' || text[i+1] != '&' || kinds[i] != kindNone || kinds[i+1] != kindNone {
			continue
		}
		target := text[i+2:]
		appends := i > 0 && text[i-1] == '>' && kinds[i-1] == kindNone
		m := ""
		if !appends {
			m = plainDescriptor.FindString(target)
		}
		if m == "" && text[i] == '>' {
			m = plainDupFile.FindString(target)
		}
		if m == "" || strings.HasSuffix(m, "`") && !closing[i+1+len(m)] {
			return true
		}
	}
	return false
}

// clobberRedirect reports whether an unquoted > is followed by | or !, as in >|f, >>!f and &>!f.
func clobberRedirect(text string, kinds []byte) bool {
	for i := 0; i+1 < len(text); i++ {
		if text[i] == '>' && kinds[i] == kindNone && kinds[i+1] == kindNone && (text[i+1] == '|' || text[i+1] == '!') {
			return true
		}
	}
	return false
}

// braceContinuation reports whether an unquoted } right before a backslash-newline is one that zsh
// drops from the end of its word, so .plans/..}\<newline> is .plans/.. to it. zsh keeps a } that
// an unquoted { opens in the same word (${NAME}, HEAD@{1}), and one that stands alone closes a group.
func braceContinuation(text string, kinds []byte) bool {
	var froms map[int]int
	for i := 1; i+2 < len(text); i++ {
		if text[i] != '}' || kinds[i] != kindNone || text[i+1] != '\\' || text[i+2] != '\n' {
			continue
		}
		if froms == nil {
			froms = map[int]int{}
			for _, sub := range substitutions(text, kinds) {
				froms[sub.to-1] = sub.from
			}
		}
		if !braceStays(text, kinds, i, froms) {
			return true
		}
	}
	return false
}

// braceStays reports whether the } at i is matched by a { of its word or is a word of its own. froms
// maps the last byte of each substitution to its first: a { in its body does not match a } outside.
func braceStays(text string, kinds []byte, i int, froms map[int]int) bool {
	alone, open := true, 0
	for j := i - 1; j >= 0; j-- {
		if from, ok := froms[j]; ok {
			alone, j = false, from
			continue
		}
		switch {
		case kinds[j] == kindEscape && text[j] == '\n':
			j-- // a line continuation
		case kinds[j] != kindNone:
			alone = false
		case strings.IndexByte(" \t\n;&|()<>", text[j]) >= 0:
			return alone && strings.IndexByte("|(<>", text[j]) < 0
		case text[j] == '{' && open == 0:
			return true
		case text[j] == '{':
			open--
		case text[j] == '}':
			open++
			alone = false
		default:
			alone = false
		}
	}
	return alone
}

// token is a span of a command's text: one unquoted operator byte (op is that byte), or a word
// (op is 0), quotes and whole substitutions included.
type token struct {
	from, to int
	op       byte
}

// shellTokens splits text into words and the operator bytes ; & | ( ) < > and newline. The bodies
// of substitutions are part of their word: Policy.Pre reads each on its own.
func shellTokens(text string, kinds []byte) []token {
	ends := map[int]int{}
	for _, sub := range substitutions(text, kinds) {
		ends[sub.from] = min(sub.to, len(text))
	}
	var tokens []token
	start := -1
	end := func(at int) {
		if start >= 0 {
			tokens = append(tokens, token{from: start, to: at})
			start = -1
		}
	}
	for i := 0; i < len(text); i++ {
		to, isSub := ends[i]
		switch {
		case !isSub && kinds[i] == kindNone && (text[i] == ' ' || text[i] == '\t'):
			end(i)
		case !isSub && kinds[i] == kindNone && strings.IndexByte(";&|()<>\n", text[i]) >= 0:
			end(i)
			tokens = append(tokens, token{from: i, to: i + 1, op: text[i]})
		default:
			if start < 0 {
				start = i
			}
			if isSub {
				i = to - 1
			}
		}
	}
	end(len(text))
	return tokens
}

// redirectAt reports whether a redirect operator (<, > or &>) starts at tokens[i].
func redirectAt(tokens []token, i int) bool {
	if i >= len(tokens) {
		return false
	}
	switch tokens[i].op {
	case '<', '>':
		return true
	case '&':
		return i+1 < len(tokens) && tokens[i+1].op == '>' && tokens[i+1].from == tokens[i].to
	}
	return false
}

// allDigits is a word of digits only.
var allDigits = regexp.MustCompile(`^[0-9]+$`)

// redirectWordMisread reports whether the word before a redirect is a descriptor to one of the
// shells or the splitter and a word to another. The splitter drops every word of digits that
// touches a < or >, also a quoted one or one too large to be a descriptor; bash reads several
// digits and zsh only one. Before &> only zsh takes a digit, and before << the splitter keeps it. A {name} is a variable that receives
// the descriptor: to bash 4.1 and later when it touches the redirect, to zsh also with blanks
// between them.
func redirectWordMisread(text string, kinds []byte, tokens []token) bool {
	for i, tok := range tokens {
		if tok.op != 0 || !redirectAt(tokens, i+1) {
			continue
		}
		word, next := text[tok.from:tok.to], tokens[i+1]
		if len(word) > 2 && word[0] == '{' && word[len(word)-1] == '}' && kinds[tok.from] == kindNone && kinds[tok.to-1] == kindNone {
			return true
		}
		if next.from != tok.to || !allDigits.MatchString(quoting.Replace(word)) {
			continue
		}
		// The shells drop a line continuation before the digit. After it, zsh takes the digit for a word.
		for strings.HasPrefix(word, "\\\n") {
			word = word[2:]
		}
		if single := len(word) == 1; next.op == '&' && single || next.op != '&' && (!single || heredocOperator(text[next.from:]) > 0) {
			return true
		}
	}
	return false
}

// emptyParens reports whether an unquoted ( is closed with only whitespace after it: a function
// definition, also with a space before it (ls () (cd x)), or zsh's anonymous () { ...; }. The body
// is read as commands of the line, so a cd in it would count for the commands after it. An empty
// $(), <() or >() passes, but after an escaped $, < or > the ( opens no substitution.
func emptyParens(text string, kinds []byte) bool {
	for i := range len(text) {
		if text[i] != '(' || kinds[i] != kindNone || i > 0 && kinds[i-1] == kindNone && strings.IndexByte("$<>", text[i-1]) >= 0 {
			continue
		}
		if strings.HasPrefix(strings.TrimLeft(text[i+1:], " \t\r\n"), ")") {
			return true
		}
	}
	return false
}

// functionKeyword reports whether an unquoted word function stands where a command starts, which
// defines a function: only control-flow words, assignments and redirects may stand before it in
// its simple command. As an argument (grep function x) it passes.
func functionKeyword(text string, kinds []byte, tokens []token) bool {
	named, target := false, false
	for i, tok := range tokens {
		switch {
		case tok.op == '<' || tok.op == '>':
			target = true
		case tok.op == '&' && (redirectAt(tokens, i) || i > 0 && tokens[i-1].to == tok.from && (tokens[i-1].op == '<' || tokens[i-1].op == '>')):
		case tok.op != 0:
			named, target = false, false
		case target:
			// The - of <<- belongs to the operator: the delimiter may follow after a blank.
			target = text[tok.from:tok.to] == "-" && heredocDash(tokens, i)
		default:
			word := text[tok.from:tok.to]
			switch {
			case word == "function" && kinds[tok.from] == kindNone && !named:
				return true
			case word == "{" || word == "}":
				named = false
			case reservedWords[word] || word == "time" || word == "coproc" || word == "nocorrect" || assignment.MatchString(word):
			case len(word) == 1 && allDigits.MatchString(word) && redirectAt(tokens, i+1) && tokens[i+1].from == tok.to:
			default:
				named = true
			}
		}
	}
	return false
}

// heredocDash reports whether the word tokens[i], a -, touches a << that is not a <<<.
func heredocDash(tokens []token, i int) bool {
	open := func(k int) bool { return k >= 0 && tokens[k].op == '<' && tokens[k].to == tokens[k+1].from }
	return open(i-1) && open(i-2) && !open(i-3)
}

// plainDelimiter is a heredoc delimiter the splitter, quoteKinds and the shell read alike: one
// plain word, wholly quoted, after one backslash, or bare.
var plainDelimiter = regexp.MustCompile(`^[ \t]*(?:'([\w.-]+)'|"([\w.-]+)"|\\?([\w.-]+))(?:[\s;&|<>()]|$)`)

// heredocMisread reports whether the guard and the shell may end a heredoc at different lines,
// which would hide the commands after it: a delimiter that is not plain (<<”, <<E"O"F), a line
// that is the delimiter only once its tabs are removed (the guard always removes them, << does
// not), quotes that run over the end of the operator's line, or a here-string with lines after
// it (the splitter reads the last two of <<< as a heredoc operator).
func heredocMisread(text string, kinds []byte) bool {
	for i := 0; i < len(text); i++ {
		if text[i] != '<' || kinds[i] != kindNone {
			continue
		}
		if strings.HasPrefix(text[i:], "<<<") {
			if strings.Contains(text[i:], "\n") {
				return true
			}
			i += 2
			continue
		}
		op := heredocOperator(text[i:])
		if op == 0 {
			continue
		}
		m := plainDelimiter.FindStringSubmatch(text[i+op:])
		if m == nil {
			return true
		}
		if end := strings.IndexByte(text[i:], '\n'); end >= 0 {
			if kinds[i+end] != kindNone {
				return true
			}
			for _, line := range strings.Split(text[i+end+1:], "\n") {
				if op == 2 && strings.HasPrefix(line, "\t") && strings.TrimLeft(line, "\t") == m[1]+m[2]+m[3] {
					return true
				}
			}
		}
		i += op - 1
	}
	return false
}

// heredocContinuation reports whether a heredoc body with an unquoted delimiter holds a
// backslash-newline that is not itself escaped. The shell joins those lines before it compares
// them with the delimiter, so EO\<newline>F ends the body while the guard would read on.
func heredocContinuation(text string, kinds []byte, docs []bool) bool {
	for i := 0; i+1 < len(text); i++ {
		if !docs[i] || kinds[i] != kindDouble || text[i] != '\\' {
			continue
		}
		if text[i+1] == '\n' {
			return true
		}
		i++
	}
	return false
}

// quotesCrossSubstitution reports whether the guard may misread where a substitution or the
// quoting around it ends. quoteKinds does not nest quotes inside $(...) or backquotes, so in
// "$(echo '"')" it takes the " for the end of the double quotes and the ' after it for the start
// of a single quote that runs on; and closingParen does not skip quotes, so in
// "$(echo ')' > f)" it ends the substitution at the quoted ) and reads > f as quoted text.
func quotesCrossSubstitution(text string, kinds []byte) bool {
	for _, sub := range substitutions(text, kinds) {
		if end := min(sub.to, len(text)) - 1; end > sub.from && kinds[end] != kinds[sub.from] {
			return true
		}
		if text[sub.from] != '`' {
			start := sub.from + 2
			if closingParen(text, start) != quotedClosingParen(text, start) {
				return true
			}
		}
	}
	return false
}

// substitutionHeredoc reports whether a $(...), <(...) or >(...) body holds a heredoc operator
// (<< or <<-, not the <<< here-string). Neither closingParen nor quotedClosingParen skips heredoc
// bodies, so a ) on a body line would end the substitution early for the guard and not for zsh.
func substitutionHeredoc(text string, kinds []byte) bool {
	for _, sub := range substitutions(text, kinds) {
		if text[sub.from] == '`' {
			continue
		}
		for i := range len(sub.body) {
			if (i == 0 || sub.body[i-1] != '<') && heredocOperator(sub.body[i:]) > 0 {
				return true
			}
		}
	}
	return false
}

// quotedClosingParen is closingParen as the shell finds it: parentheses inside '...', "..." or
// after a backslash do not count.
func quotedClosingParen(text string, from int) int {
	depth := 1
	for i := from; i < len(text); i++ {
		switch text[i] {
		case '\\':
			i++
		case '\'':
			j := strings.IndexByte(text[i+1:], '\'')
			if j < 0 {
				return len(text)
			}
			i += j + 1
		case '"':
			for i++; i < len(text) && text[i] != '"'; i++ {
				if text[i] == '\\' {
					i++
				}
			}
			if i >= len(text) {
				return len(text)
			}
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return len(text)
}

// foreignSpace reports whether r is whitespace to the command splitter (JavaScript's \s) but
// not to the shell, which splits words only at spaces, tabs and newlines.
func foreignSpace(r rune) bool {
	switch r {
	case '\v', '\f', '\r', 0x00a0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

// StrictPre is SharedPre plus the zsh forms the planning guard checks later, in its Raw step:
// =word and an unquoted ( glued to the character before it (glob qualifiers such as
// *(e:cmd:) and *([1,y]), =(cmd), function definitions), and the for x (a) cmd short form. The
// prd guard has no Raw step.
func StrictPre(g *Guard, command string) string {
	if detail := SharedPre(g, command); detail != "" {
		return detail
	}
	for _, text := range []string{command, joinContinuations(command)} {
		kinds := quoteKinds(text)
		if equalsWord(text, kinds) {
			return EqualsDetail
		}
		if gluedParen(text, kinds) {
			return GlobDetail
		}
		if forParen(text, kinds) {
			return ShortFormDetail
		}
	}
	return ""
}

// LoopHeadDetail judges the for or select head of a simple command's words: the loop variable
// must be a lower-case name that does not end in path, and only `for NAME in LIST` is checked
// (zsh also runs `for x a b cmd`). It returns "" for any other command.
func LoopHeadDetail(texts []string) string {
	for i, text := range texts {
		text = strings.TrimLeft(text, "(")
		if text == "" || reservedWords[text] {
			continue
		}
		if text != "for" && text != "select" {
			return ""
		}
		if i+1 >= len(texts) || !loopVariable.MatchString(texts[i+1]) || strings.HasSuffix(texts[i+1], "path") {
			return LoopVarDetail
		}
		if i+2 < len(texts) && texts[i+2] != "in" {
			return ShortFormDetail
		}
		return ""
	}
	return ""
}

// gluedParen reports whether an unquoted ( is glued to the character before it: a zsh glob
// qualifier (*(e:cmd:), *([1,y]) whose subscript is arithmetic), =(cmd) or a function
// definition (f() { ...; }).
func gluedParen(command string, kinds []byte) bool {
	for i := 1; i < len(command); i++ {
		if command[i] != '(' || kinds[i] != kindNone {
			continue
		}
		prev := command[i-1]
		// An escaped $, <, ; or space is a character of the word, not the start of a substitution
		// or the end of a word. An escaped newline is a line continuation.
		if kinds[i-1] == kindEscape && prev != '\n' || !isJSSpace(rune(prev)) && !strings.ContainsRune("$<>(|&;", rune(prev)) {
			return true
		}
	}
	return false
}

// joinContinuations removes backslash-newline (and backslash-CRLF) line continuations.
func joinContinuations(command string) string {
	if !strings.Contains(command, "\\\n") && !strings.Contains(command, "\\\r\n") {
		return command
	}
	// Only a backslash that is neither single-quoted nor itself escaped starts a continuation,
	// so the joined text keeps the quoting zsh sees.
	kinds := quoteKinds(command)
	var b strings.Builder
	for i := 0; i < len(command); i++ {
		if command[i] == '\\' && kinds[i] != kindSingle && kinds[i] != kindEscape {
			if i+1 < len(command) && command[i+1] == '\n' {
				i++
				continue
			}
			if i+2 < len(command) && command[i+1] == '\r' && command[i+2] == '\n' {
				i += 2
				continue
			}
		}
		b.WriteByte(command[i])
	}
	return b.String()
}

// subscriptExpansion reports whether command, outside single quotes, holds a parameter with
// zsh flags ($~NAME, $^NAME, $=NAME, $+NAME, $##NAME; a lone # as in $#NAME is the length and
// passes) or a parameter followed by a subscript: $NAME[, $#NAME[, $?[, $#[ ... zsh evaluates a
// subscript as arithmetic, reading variable names in it recursively, so $HOME[y] runs code when
// a loop variable y holds NAME[$(cmd)]. ${...} forms are left to the ${NAME} check.
func subscriptExpansion(command string, kinds []byte) bool {
	for i := 0; i+1 < len(command); i++ {
		if command[i] != '$' || (kinds[i] != kindNone && kinds[i] != kindDouble) {
			continue
		}
		j := i + 1
		for j < len(command) && strings.IndexByte("~^=+#", command[j]) >= 0 {
			j++
		}
		if flags := command[i+1 : j]; flags != "" && flags != "#" {
			return true
		}
		switch {
		case j < len(command) && isNameChar(command[j]):
			for j < len(command) && isNameChar(command[j]) {
				j++
			}
		case j < len(command) && strings.IndexByte("?-$!@*", command[j]) >= 0:
			j++
		}
		if j < len(command) && command[j] == '[' {
			return true
		}
		// A history modifier (:h, :s/x/y/, :F:expr:) on an unbraced parameter: :F evaluates its
		// expression as arithmetic, and the rest are not worth telling apart.
		if j > i+1 && j+1 < len(command) && command[j] == ':' && isLetter(command[j+1]) {
			return true
		}
	}
	return false
}

// isLetter reports whether c is an ASCII letter.
func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// isNameChar reports whether c can be part of a parameter name: a letter, digit or _.
func isNameChar(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_'
}

// CommentPre is a Policy.Pre that denies shell comments. Neither the splitter nor quoteKinds
// knows #, so a quote inside a comment (ls #') would open a string that hides every command up
// to the matching quote on a later line. It fails closed: an unquoted # passes only right after
// $ ($#) or an unquoted word character (notes#1); after anything else (a space, an operator, a
// backslash-escaped character, a backslash-newline, `, <, >, {) it counts as a comment.
func CommentPre(_ *Guard, command string) string {
	kinds := quoteKinds(command)
	for i := 0; i < len(command); i++ {
		if command[i] != '#' || kinds[i] != kindNone {
			continue
		}
		if i == 0 || kinds[i-1] != kindNone || !inWordBeforeHash(command[i-1]) {
			return CommentDetail
		}
	}
	return ""
}

// inWordBeforeHash reports whether c, unquoted right before a #, keeps the # inside a word.
func inWordBeforeHash(c byte) bool {
	return c == '$' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' ||
		strings.IndexByte("._-/:=+,@%", c) >= 0
}

// rawWords are the checks of planningRaw on the words of one text. Double quotes around a
// substitution hide its words, so every substitution body is checked in its own quoting too.
func rawWords(g *Guard, command string) string {
	kinds := quoteKinds(command)
	for _, sub := range substitutions(command, kinds) {
		if detail := rawWords(g, sub.body); detail != "" {
			return detail
		}
	}
	// The words are read as written and with line continuations joined, as the shell joins them.
	texts := []string{command}
	if joined := joinContinuations(command); joined != command {
		texts = append(texts, joined)
	}
	for _, text := range texts {
		kinds := quoteKinds(text)
		if braceExpansion(text, kinds) {
			return BraceDetail
		}
		if equalsWord(text, kinds) {
			return EqualsDetail
		}
		if gluedParen(text, kinds) {
			return GlobDetail
		}
		if forParen(text, kinds) {
			return ShortFormDetail
		}
		if globArgs(topLevel(text, kinds)) {
			return GlobArgsDetail
		}
	}
	return ""
}

// planningRaw is Policy.Raw: checks on the command text the splitter cannot make.
func planningRaw(g *Guard, command string) string {
	// storeGrammar leaves a ${ only where it is quoted text.
	for i := 0; i+1 < len(command) && !g.storePlain; i++ {
		if command[i] == '$' && command[i+1] == '{' && !plainBrace.MatchString(command[i:]) {
			return ExpansionDetail
		}
	}
	if detail := rawWords(g, command); detail != "" {
		return detail
	}
	kinds := quoteKinds(command)
	text, textKinds := topLevel(command, kinds)
	if g.cdSeen && (cdChained(text, textKinds) || bodyCdChained(command, kinds)) {
		return CdChainDetail
	}
	if !g.storeSeen {
		return ""
	}
	if g.inputSeen || storeInputText(command, kinds) {
		return StoreInputDetail
	}
	if g.loopSeen || storeExpansion(command, kinds) {
		return StoreDetail
	}
	if g.escapeSeen || producerBackslash(text, textKinds) {
		return StoreDetail
	}
	stripped := strings.NewReplacer("'", "", `"`, "", `\`, "").Replace(command)
	for _, text := range []string{command, stripped} {
		if storeText(text) {
			return StoreDetail
		}
	}
	return ""
}

// braceExpansion reports whether the command holds an unquoted {...} with a , or .. inside and
// no unquoted whitespace, which the shell expands into several words.
func braceExpansion(command string, kinds []byte) bool {
	for i := 0; i < len(command); i++ {
		if command[i] != '{' || kinds[i] != kindNone || (i > 0 && command[i-1] == '$') {
			continue
		}
		list := false
		for j := i + 1; j < len(command); j++ {
			if kinds[j] != kindNone {
				continue
			}
			if command[j] == '}' {
				// A } before any , or .. does not end the expansion: {a}b,c} is a}b and c.
				if list {
					return true
				}
				continue
			}
			if isJSSpace(rune(command[j])) {
				break
			}
			if command[j] == ',' || strings.HasPrefix(command[j:], "..") {
				list = true
			}
		}
	}
	return false
}

// equalsWord reports whether an unquoted word starts with = and a letter or digit: zsh expands
// it to the path of the command of that name.
func equalsWord(command string, kinds []byte) bool {
	for i := 0; i+1 < len(command); i++ {
		if command[i] != '=' || kinds[i] != kindNone || kinds[i+1] != kindNone {
			continue
		}
		if i > 0 && !isJSSpace(rune(command[i-1])) && !strings.ContainsRune(";&|(){<>", rune(command[i-1])) {
			continue
		}
		if c := command[i+1]; c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' {
			return true
		}
	}
	return false
}

// producerBackslash reports whether a command of the top-level text other than a store command
// (sqlite3, python, py) holds a backslash other than a quoted \n or \t whose backslash and
// letter share one quoting. echo and printf %b decode such escapes into the SQL they feed a
// store, and the split words cannot show them: the splitter drops backslashes inside double
// quotes, and an escape can be put together across a quote boundary ('SELECT 1;\'n.shell).
// Store commands never decode escapes, so their own words, Windows paths among them, pass.
func producerBackslash(text string, kinds []byte) bool {
	start := 0
	for i := 0; i <= len(text); i++ {
		if i < len(text) && (kinds[i] != kindNone || !strings.ContainsRune("|;&\n", rune(text[i]))) {
			continue
		}
		if segmentBackslash(text[start:i], kinds[start:i]) {
			return true
		}
		start = i + 1
	}
	return false
}

// segmentBackslash is producerBackslash for one command's raw text.
func segmentBackslash(seg string, kinds []byte) bool {
	i := 0
	for i < len(seg) && strings.ContainsRune(" \t({!", rune(seg[i])) && kinds[i] == kindNone {
		i++
	}
	j := i
	for j < len(seg) && !(kinds[j] == kindNone && (seg[j] == ' ' || seg[j] == '\t')) {
		j++
	}
	name := strings.NewReplacer("'", "", `"`, "").Replace(seg[i:j])
	name = strings.TrimSuffix(strings.ToLower(name), ".exe")
	if name == "sqlite3" || pythonCommand(name) {
		return false
	}
	for k := i; k < len(seg); k++ {
		if seg[k] != '\\' {
			continue
		}
		// Inside double quotes the letter after the backslash is marked as escaped.
		sameQuote := kinds[k] != kindNone && k+1 < len(seg) && (kinds[k+1] == kinds[k] || kinds[k] == kindDouble && kinds[k+1] == kindEscape)
		if sameQuote && (seg[k+1] == 'n' || seg[k+1] == 't') {
			k++
			continue
		}
		return true
	}
	return false
}

// storeText reports whether text holds a dot-command, SQL that touches other files, a
// substitution or an escape: anything that could make a store command run a program.
func storeText(text string) bool {
	for _, m := range dotCommand.FindAllStringSubmatch(text, -1) {
		word := strings.ToLower(m[1])
		for _, name := range dotCommands {
			if strings.HasPrefix(name, word) {
				return true
			}
		}
	}
	if storeSQL.MatchString(text) {
		return true
	}
	for _, s := range []string{"$(", "`", "<(", ">(", "$'"} {
		if strings.Contains(text, s) {
			return true
		}
	}
	return false
}

// storeInputText reports whether the command text feeds input to a store command in a way the
// splitter does not mark: a <> redirect, or a pipe into a compound command ({ ...; }, ( ... ),
// if, while...), whose inner commands could read what the pipe carries.
func storeInputText(command string, kinds []byte) bool {
	for i := 0; i < len(command); i++ {
		if kinds[i] != kindNone {
			continue
		}
		switch {
		case command[i] == '<' && i+1 < len(command) && command[i+1] == '>':
			return true
		case command[i] == '|':
			j := i + 1
			if j < len(command) && command[j] == '&' {
				j++
			}
			for j < len(command) && isJSSpace(rune(command[j])) {
				j++
			}
			if j < len(command) && command[j] == '(' {
				return true
			}
			end := j
			for end < len(command) && !isJSSpace(rune(command[end])) && !strings.ContainsRune("();&|<>", rune(command[end])) {
				end++
			}
			if j < end && reservedWords[command[j:end]] {
				return true
			}
		}
	}
	return false
}

// storeExpansion reports whether a run with a store command holds an expansion the guard
// cannot read: any $ expansion outside single quotes (a variable can hide a dot-command, as in
// "$NOPE.shell ..."), an unquoted brace expansion or an unquoted glob character, any of which
// can build a dot-command from names or values. A $ before whitespace, the end or a " is
// literal.
func storeExpansion(command string, kinds []byte) bool {
	for i := 0; i < len(command); i++ {
		c := command[i]
		switch {
		case c == '$' && (kinds[i] == kindNone || kinds[i] == kindDouble):
			if i+1 >= len(command) || isJSSpace(rune(command[i+1])) || command[i+1] == '"' {
				continue
			}
			return true
		case kinds[i] != kindNone:
		case c == '*' || c == '?':
			return true
		case c == '[':
			// A lone [ is the test command, not a glob.
			if i+1 < len(command) && !isJSSpace(rune(command[i+1])) {
				return true
			}
		case c == '{' && (i == 0 || command[i-1] != '$') && i+1 < len(command) && !isJSSpace(rune(command[i+1])):
			for end := i + 1; end < len(command); end++ {
				if command[end] == '}' && kinds[end] == kindNone {
					inside := command[i+1 : end]
					for k := 0; k < len(inside); k++ {
						if kinds[i+1+k] == kindNone && (inside[k] == ',' || strings.HasPrefix(inside[k:], "..")) {
							return true
						}
					}
					break
				}
			}
		}
	}
	return false
}

// forParen reports whether a for or select head holds an unquoted ( after a space: the zsh
// short form `for x (in) cmd` reads like a `for x in LIST` loop once the splitter drops the
// parentheses.
func forParen(command string, kinds []byte) bool {
	start := 0
	for i := 0; i < len(command); i++ {
		if kinds[i] != kindNone {
			continue
		}
		switch command[i] {
		case ';', '&', '|', '\n', '{':
			start = i + 1
		case '(':
			if i > 0 && isJSSpace(rune(command[i-1])) {
				for _, w := range strings.Fields(command[start:i]) {
					if reservedWords[w] {
						continue
					}
					if w == "for" || w == "select" {
						return true
					}
					break
				}
			}
			start = i + 1
		}
	}
	return false
}

// arithExpansion reports whether the command holds a bash $[...] or $((...)) arithmetic
// expansion outside single quotes: bash evaluates array subscripts in them, which can run
// commands.
func arithExpansion(command string, kinds []byte) bool {
	for i := 0; i+1 < len(command); i++ {
		if command[i] != '$' || (kinds[i] != kindNone && kinds[i] != kindDouble) {
			continue
		}
		if command[i+1] == '[' || strings.HasPrefix(command[i+1:], "((") {
			return true
		}
	}
	return false
}

// topLevel is the command text without heredoc bodies, with the quoting of each kept byte. A
// newline that opens a heredoc body stays, so what follows the body still reads as a new line.
func topLevel(command string, kinds []byte) (string, []byte) {
	text := make([]byte, 0, len(command))
	kept := make([]byte, 0, len(command))
	for i := 0; i < len(command); i++ {
		text = append(text, command[i])
		kept = append(kept, kinds[i])
		// A quoted byte right after an unquoted newline can only be a heredoc body.
		if command[i] == '\n' && kinds[i] == kindNone && i+1 < len(command) && kinds[i+1] != kindNone {
			j := i + 1
			for j < len(command) && kinds[j] != kindNone {
				j++
			}
			i = j - 1
		}
	}
	return string(text), kept
}

// bodyCdChained is cdChained for the substitution bodies of command, nested ones included. Double
// quotes and heredoc bodies hide their text from cdChained, and the shell still runs it.
func bodyCdChained(command string, kinds []byte) bool {
	for _, sub := range substitutions(command, kinds) {
		bodyKinds := quoteKinds(sub.body)
		if cdChained(topLevel(sub.body, bodyKinds)) || bodyCdChained(sub.body, bodyKinds) {
			return true
		}
	}
	return false
}

// cdChained reports whether the top-level text joins commands in a way that lets one run after
// a failed cd: ;, ||, a single &, a ! word, or a newline with more text after it. Only && is
// left. Pipelines are checked by planningStage.
func cdChained(text string, kinds []byte) bool {
	for i := 0; i < len(text); i++ {
		if kinds[i] != kindNone {
			continue
		}
		switch text[i] {
		case ';':
			return true
		case '\n':
			if strings.TrimSpace(text[i+1:]) != "" {
				return true
			}
		case '|':
			if i+1 < len(text) && text[i+1] == '|' {
				return true
			}
		case '&':
			switch {
			case i+1 < len(text) && (text[i+1] == '&' || text[i+1] == '>'):
				i++
			case i > 0 && (text[i-1] == '>' || text[i-1] == '<' || text[i-1] == '|'):
			default:
				return true
			}
		case '!':
			if (i == 0 || isJSSpace(rune(text[i-1]))) && (i+1 == len(text) || isJSSpace(rune(text[i+1]))) {
				return true
			}
		}
	}
	return false
}

// globCommands are the commands whose arguments may not hold an unquoted glob: a file name that
// the glob expands into could be an option such as --target-directory.
var globCommands = set("cp", "mv", "rm", "touch", "tee", "mkdir", "find")

var redirectWord = regexp.MustCompile(`^\d*[<>]`)

// globArgs reports whether one of globCommands in the top-level text takes an unquoted *, ? or
// [ among the words before a -- end-of-options marker.
func globArgs(text string, kinds []byte) bool {
	start := 0
	for i := 0; i <= len(text); i++ {
		if i < len(text) && (kinds[i] != kindNone || !strings.ContainsRune(";&|\n()`", rune(text[i]))) {
			continue
		}
		if segmentGlobs(text[start:i], kinds[start:i]) {
			return true
		}
		start = i + 1
	}
	return false
}

// segmentGlobs is globArgs for one simple command's text.
func segmentGlobs(seg string, kinds []byte) bool {
	named, skipNext := false, false
	for i := 0; i < len(seg); {
		if kinds[i] == kindNone && isJSSpace(rune(seg[i])) {
			i++
			continue
		}
		end := i
		for end < len(seg) && !(kinds[end] == kindNone && isJSSpace(rune(seg[end]))) {
			end++
		}
		word, wordKinds := seg[i:end], kinds[i:end]
		i = end
		if skipNext {
			skipNext = false
			continue
		}
		if redirectWord.MatchString(word) {
			skipNext = strings.Trim(word, "0123456789<>&") == "" && !strings.HasSuffix(word, "&")
			continue
		}
		plain := strings.ToLower(strings.NewReplacer("'", "", `"`, "", `\`, "").Replace(word))
		if !named {
			if assignment.MatchString(plain) || reservedWords[plain] {
				continue
			}
			if !globCommands[strings.TrimSuffix(plain, ".exe")] {
				return false
			}
			named = true
			continue
		}
		if plain == "--" {
			return false
		}
		for k := 0; k < len(word); k++ {
			if wordKinds[k] == kindNone && (word[k] == '*' || word[k] == '?' || word[k] == '[') {
				return true
			}
		}
	}
	return false
}
