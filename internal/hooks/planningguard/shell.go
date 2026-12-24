package planningguard

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// The shell-write rule: checkCommand walks the commands grammar.go parsed, checks what their
// redirects write, follows cd, and hands each command to the guard's policy. The write checks
// below (WriteDetail) are shared by the policies.
//
// Accepted residual: git aliases are not resolved, and git runs with the configuration of the
// checkout. GIT_* variables of the session cannot move where agi writes .plans: internal/gitroot
// strips them all before locating the checkout.

var (
	pythonName = regexp.MustCompile(`^python[0-9.]*$`)
)

func set(items ...string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, s := range items {
		m[s] = true
	}
	return m
}

var (
	// nonFileTargets are redirect targets that are not files on disk.
	nonFileTargets = set("/dev/null", "/dev/stdout", "/dev/stderr", "/dev/tty")
	// sqliteValueOptions take the next word as their value (single- or double-dash spelling).
	sqliteValueOptions = func() map[string]bool {
		m := map[string]bool{}
		for _, name := range []string{"cmd", "init", "separator", "newline", "nullvalue", "vfs",
			"mmap", "maxsize", "lookaside", "pagecache", "heap"} {
			m["-"+name], m["--"+name] = true, true
		}
		return m
	}()
)

// Call is one simple command as a Policy judges it.
type Call struct {
	// Word is the command word as written; Args are the words after it, without redirects.
	Word string
	Args []string
	// Dir is the folder the command runs in, "" when it cannot be known.
	Dir string
	// Feeder holds the words of the command whose output is piped into this one, nil for the
	// first command of a pipeline.
	Feeder []string
}

// checkCommand returns the detail a Bash command run in dir is denied with, or "". A cd moves the
// commands after it: only && follows the pipeline it stands alone in, so they run in the new
// folder or not at all.
func (g *Guard) checkCommand(command, dir string) string {
	list, detail := parseCommand(command, onWindows())
	if detail != "" {
		return detail
	}
	for _, pipeline := range list {
		var feeder []string
		for _, c := range pipeline {
			if onWindows() && opaqueWindows(c.words) {
				return OpaqueShellDetail
			}
			for _, file := range c.outputs {
				if !nonFileTargets[file] && g.outsidePlans(file, dir) {
					return ShellWriteDetail
				}
			}
			if detail := g.policy.Command(g, Call{Word: c.words[0], Args: c.words[1:], Dir: dir, Feeder: feeder}); detail != "" {
				return detail
			}
			if foldedName(c.words[0]) == "cd" {
				// CD and cd.exe are programs that move nothing. zsh reads +N and -N as entries of
				// its directory stack and cd OLD NEW as a rewrite of the current path, and - is
				// the folder before. In a pipeline only zsh keeps the cd of the last command.
				if c.words[0] != "cd" || len(c.words) != 2 || strings.IndexByte("-+~", c.words[1][0]) >= 0 || len(pipeline) > 1 {
					return CdDetail
				}
				dir = g.changeDir(c.words[1], dir)
			}
			feeder = c.words
		}
	}
	return ""
}

// changeDir is the folder after `cd to` in dir; "" when it cannot be known.
func (g *Guard) changeDir(to, dir string) string {
	placed, ok := windowsPath(to)
	if !ok || dir == "" && !filepath.IsAbs(placed) {
		return ""
	}
	if to = g.resolve(dir, placed); processPath(to) {
		return ""
	}
	return to
}

// WriteDetail is the write check of a command by its folded name, for the commands that write the
// files their operands name; "" passes, as every other command does.
func (g *Guard) WriteDetail(name string, args []string, dir string) string {
	switch name {
	case "tee", "cp", "mv", "rm", "mkdir", "touch":
		return detailIf(slices.ContainsFunc(operands(args), func(p string) bool { return g.outsidePlans(p, dir) }))
	}
	return ""
}

// detailIf is ShellWriteDetail for a write outside .plans/.
func detailIf(writes bool) string {
	if writes {
		return ShellWriteDetail
	}
	return ""
}

// operands are the non-option words of a command; a lone - is one, since tee and cp write a file
// of that name.
//
// Words after the first -- are operands even when they start with a dash.
func operands(args []string) []string {
	var out []string
	dashes := false
	for _, a := range args {
		switch {
		case dashes:
			out = append(out, a)
		case a == "--":
			dashes = true
		case !strings.HasPrefix(a, "-"), a == "-":
			out = append(out, a)
		}
	}
	return out
}

// outsidePlans reports whether path is not under .plans/; a relative path is outside once the
// folder is unknown.
func (g *Guard) outsidePlans(path, dir string) bool {
	if dir == "" {
		if windowsFS {
			placed, ok := windowsPath(path)
			return !ok || !filepath.IsAbs(placed) || !g.allowed(placed, g.processCwd())
		}
		return !strings.HasPrefix(path, "/") || !g.allowed(path, g.processCwd())
	}
	return !g.allowed(path, dir)
}

// firstOperand is the index of the first word from `from` that is not an option, skipping the
// values of valueOptions; -1 when none.
func firstOperand(words []string, from int, valueOptions map[string]bool) int {
	for i := from; i < len(words); i++ {
		if !strings.HasPrefix(words[i], "-") {
			return i
		}
		if valueOptions[words[i]] {
			i++
		}
	}
	return -1
}

// sqliteWrites: sqlite3 writes unless its database (the first operand) is a file under .plans/;
// sqlite3 opens `file:` URIs, which can name any path.
func (g *Guard) sqliteWrites(args []string, dir string) string {
	at := firstOperand(args, 0, sqliteValueOptions)
	return detailIf(at == -1 || hasFoldedPrefix(args[at], "file:") || g.outsidePlans(args[at], dir))
}

// hasFoldedPrefix is s.toLowerCase().startsWith(prefix) for an ASCII lower-case prefix: only
// ASCII letters lower to ASCII letters (U+212A KELVIN SIGN aside, which no prefix here holds).
func hasFoldedPrefix(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix) && isASCII(s[:len(prefix)])
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}
