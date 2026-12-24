package planningguard

import (
	"errors"
	"io/fs"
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
			name := foldedName(c.words[0])
			moves := name == "mv"
			if g.moved && (len(c.outputs) > 0 || !readers[name]) || moves && len(pipeline) > 1 {
				return MovedDetail
			}
			for _, file := range c.outputs {
				if !nonFileTargets[file] && g.outsidePlans(file, dir) {
					return ShellWriteDetail
				}
			}
			if detail := g.policy.Command(g, Call{Word: c.words[0], Args: c.words[1:], Dir: dir, Feeder: feeder}); detail != "" {
				return detail
			}
			if name == "cd" {
				// CD and cd.exe are programs that move nothing. zsh reads +N and -N as entries of
				// its directory stack and cd OLD NEW as a rewrite of the current path, and - is
				// the folder before. In a pipeline only zsh keeps the cd of the last command.
				if c.words[0] != "cd" || len(c.words) != 2 || strings.IndexByte("-+~", c.words[1][0]) >= 0 || len(pipeline) > 1 {
					return CdDetail
				}
				dir = g.changeDir(c.words[1], dir)
			}
			g.moved = g.moved || moves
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
	if _, ok := g.target(dir, placed); !ok {
		return ""
	}
	return g.resolve(dir, placed)
}

// writeOptions are the options the commands that write files may take. Others name a destination
// (-t, --parents), take the next word as their value (-S) or make links (-s, -l).
var writeOptions = map[string]*regexp.Regexp{
	"cp":    regexp.MustCompile(`^-[aRrfnpv]+$`),
	"mv":    regexp.MustCompile(`^-[fnv]+$`),
	"rm":    regexp.MustCompile(`^-[Rrdfv]+$`),
	"mkdir": regexp.MustCompile(`^-[pv]+$`),
	"touch": regexp.MustCompile(`^-[acm]+$`),
	"tee":   regexp.MustCompile(`^-[ai]+$`),
}

// WriteOptionDetail is the detail a command that writes files is denied with for an option that is
// not in writeOptions.
func WriteOptionDetail(name string) string {
	letters := writeOptions[name].String()
	return name + " takes only the short options " + letters[3:len(letters)-3] + ", before the file names: put -- before a name that starts with -, and name the destination as the last word."
}

// WriteDetail is the write check of a command by its folded name, for the commands that write the
// files their operands name; "" passes, as every other command does.
func (g *Guard) WriteDetail(name string, args []string, dir string) string {
	if writeOptions[name] == nil {
		return ""
	}
	files, ok := operands(name, args)
	if !ok {
		return WriteOptionDetail(name)
	}
	recursive := func(a string) bool { return strings.HasPrefix(a, "-") && strings.ContainsAny(a, "aRr") }
	if name == "cp" && slices.ContainsFunc(args, recursive) &&
		slices.ContainsFunc(files, func(p string) bool { return !g.outsidePlans(p, dir) && g.holdsLink(p, dir) }) {
		return CopyLinkDetail
	}
	if (name == "cp" || name == "mv") && len(files) > 1 {
		// Into an existing folder, the file written is the one of the same name there, maybe a link.
		to := files[len(files)-1]
		for _, from := range files[:len(files)-1] {
			files = append(files, to+"/"+baseOf(filepath.Clean(from)))
		}
	}
	return detailIf(slices.ContainsFunc(files, func(p string) bool { return g.outsidePlans(p, dir) }))
}

// holdsLink reports whether the tree at path, as named from dir, is or holds a symlink, or cannot be
// read; a path that does not exist holds none.
func (g *Guard) holdsLink(path, dir string) bool {
	placed, ok := windowsPath(path)
	if !ok || dir == "" && !filepath.IsAbs(placed) {
		return true
	}
	err := filepath.WalkDir(g.resolve(dir, placed), func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			return fs.ErrInvalid
		}
		return err
	})
	return err != nil && !errors.Is(err, fs.ErrNotExist)
}

// readers are the commands that write nothing by themselves, for the commands after a mv. git is not one: it
// runs what the config of the folder it stands in names, and the mv may have moved that folder.
var readers = set("cd", "pwd", "ls", "cat", "head", "tail", "wc", "grep", "find", "echo", "printf",
	"test", "true", "false", "which", "type", "command")

// detailIf is ShellWriteDetail for a write outside .plans/.
func detailIf(writes bool) string {
	if writes {
		return ShellWriteDetail
	}
	return ""
}

// operands are the files a command that writes names, and false when it has an option that is not in
// writeOptions or one after a file, which GNU reads as an option and macOS as a file.
func operands(name string, args []string) ([]string, bool) {
	option := func(a string) bool { return strings.HasPrefix(a, "-") && a != "-" }
	i := 0
	for ; i < len(args) && option(args[i]); i++ {
		if args[i] == "--" {
			return slices.Clone(args[i+1:]), true
		}
		if !writeOptions[name].MatchString(args[i]) {
			return nil, false
		}
	}
	return slices.Clone(args[i:]), !slices.ContainsFunc(args[i:], option)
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
