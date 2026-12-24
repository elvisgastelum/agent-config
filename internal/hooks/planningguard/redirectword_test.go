package planningguard

import (
	"io/fs"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/shellsplit"
)

// TestSharedPreForms: each form the guard and a shell read differently gets its own detail, and
// the forms next to it that every shell reads alike pass.
func TestSharedPreForms(t *testing.T) {
	g := bareGuard(testHost(t.TempDir(), nil))
	for detail, commands := range map[string][]string{
		"": {
			"ls 2>f", "ls 2>>f", "ls 0<f", "ls a \\\n2>f", "ls \\\n\\\n2>&1 | cat", "ls 2 <<E\nE", "ls 2<<<a", "ls ${x}\\\n", "ls a${x}\\\nb", "{ ls; }\\\n", "{ ls; \\\n}\\\n | cat", "{ (ls)}\\\n", "ls {}\\\n", "ls HEAD@{1}\\\n a", "ls HEAD@{$(echo 1)}\\\n a", "{ cat <<E\nx\nE\n}\\\n | cat", "ls {a{b}}\\\n", `ls "$"{x}` + "\\\n", "ls ..} \\\n", `ls ..\}` + "\\\n", "ls '..}'\\\n", "ls \"..}\\\n\"", "ls;2>f ls", "(ls)2>f", "ls $(echo a)2>f", "ls a2>f", "ls $x>f", "ls 12 >f",
			`ls "2" >f`, "ls 2 &>f", "ls 12&>f", `ls "2"&>f`, "ls 2& ls", "ls {d} f", "ls {d} 2>f", "ls {}>f", "ls a{d}>f",
			`ls "{d}">f`, "ls ${d}>f", "{ ls; }>f", "{ ls; } >f", "ls > !f", `ls >"!f"`, `ls >\!f`, "ls >f!", "ls >f|cat",
			"ls || ls", "! ls", `ls a\\`, `ls 'a\'`, "ls a\\\n", "ls $()", `ls "()"`, `ls \(\)`, "(ls)", "grep function f",
			"ls >f function", "cat <<- E function f\nE", "cat <<- function\nfunction", "ls \\\n(ls)", "ls; grep function f", "for x in function; do ls; done", `"function" f`, "functions", "ls function.go",
			"cat <<'EOF'\nfunction f () { x >!f; } 12>f {d}>f\nEOF", "cat <<'EOF'\nx\nEOF\ngrep function f",
		},
		ClobberDetail: {
			"ls >|f", "ls >!f", "ls >! f", "ls >>|f", "ls >>!f", "ls &>|f", "ls &>!f", "ls &>>!f", "ls 2>!f", "ls >\\\n!f",
		},
		TrailingBackslashDetail: {`ls \`, `ls a\`, `ls a\\\`, `ls >..\`, "ls\nls a\\"},
		RedirectWordDetail: {
			"ls 12>f", "ls 12<f", "ls 99999999999999999999>&2", `ls "2">f`, "ls '2'>f", `ls \2>f`, `ls 2"">f`, `ls ""2>f`, "ls 1\\\n2>f",
			"12>f ls", "ls;12>f", "ls 12<<'EOF'\nEOF", "ls 12<<<a", "cat <<'EOF'\nx\nEOF\nls 12>f",
			"ls 2&>f", "ls 2&>>f", "2&>f ls",
			"ls a 2\\\n>f", "ls \\\n12>f", "ls \\\n2<<E", "ls \\\n\"2\">f", "ls 2<<E", "ls 2<<-E", "ls 0<<'E'\nE", "2<<E ls",
			"ls {d}>f", "ls {d}<f", "ls {d}>&2", "ls {d}&>f", "ls {d} >f", "ls {d}\t \t<f", "ls {d} &>f", "ls {d} \\\n>f", "ls {1}>f",
			"ls {d[1]}>f", "ls {d[$(ls)]}>f", "{d}>f ls", "ls {d}<<'EOF'\nEOF",
		},
		BraceContinuationDetail: {
			"ls ..}\\\n", "ls ..}\\\n -l", "ls a{b}}\\\n", `ls a\{b}` + "\\\n", `ls a"{"b}` + "\\\n", "ls a\\\n}\\\n", "ls $(a)}\\\n", "ls `echo {`}\\\n ls", "ls \"$(echo \"{\")\"}\\\n ls", "ls \"`echo \"{\"`\"}\\\n ls", "ls x$(echo {)}\\\n ls", "ls {a;b}\\\n", "ls $x}\\\n", "ls ${x}}\\\n", "ls ..}\\\n>f",
		},
		GlobDetail: {
			"time function f { ls; }",
			"ls () { ls; }", "ls() { ls; }", "ls ( ) { ls; }", "ls (\t) (ls)", "ls (\n) { ls; }", "() { ls; }", "ls;() { ls; }", "ls cat () { ls; }",
			"function f { ls; }", "function { ls; }", "function f (ls)", "ls; function f { ls; }", "ls\nfunction f { ls; }", "ls && function f { ls; }",
			"{ function f { ls; }; }", "(function f { ls; })", "! function f { ls; }", "if function f { ls; }; then ls; fi",
			"if (ls) function f { ls; }", "{ ls } function f { ls; }", ">f function f { ls; }", "> f 2>&1 function f { ls; }", "&>f function f { ls; }",
			`ls \$() { ls; }`, `ls \>() { ls; }`, `ls \<() { ls; }`, `ls "$"() { ls; }`, `ls \ () { ls; }`, "ls $$ () { ls; }",
			"<<- E function f { ls; }\nE", "<<-E >&- function f { ls; }\nE", "<<<- function f { ls; }",
			"a=b function f { ls; }", "func\\\ntion f { ls; }", "cat <<'EOF'\nx\nEOF\nfunction f { ls; }",
		},
	} {
		for _, c := range commands {
			if got := SharedPre(g, c); got != detail {
				t.Errorf("SharedPre(%q) = %q, want %q", c, got, detail)
			}
		}
	}
}

// runInShells runs script with args in each shell of this machine, in a new folder a shell, and
// then calls check with the folder. It skips the test when there is no shell.
func runInShells(t *testing.T, commands []string, script string, check func(t *testing.T, dir string)) {
	t.Helper()
	ran := false
	for _, shell := range [][]string{{"bash", "--norc", "--noprofile"}, {"zsh", "-f"}} {
		bin, err := exec.LookPath(shell[0])
		if err != nil {
			continue
		}
		ran = true
		t.Run(shell[0], func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "list"), []byte(strings.Join(commands, "\x00")+"\x00"), 0o644); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(bin, append(slices.Clone(shell[1:]), "-c", script)...)
			cmd.Dir = dir
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			check(t, dir)
		})
	}
	if !ran {
		t.Skip("no bash or zsh")
	}
}

// randomCommands returns want different commands of pieces after prefix that SharedPre passes.
func randomCommands(t *testing.T, seed int64, want int, prefix string, pieces []string, keep func(string) bool) []string {
	t.Helper()
	rnd := rand.New(rand.NewSource(seed))
	g := bareGuard(testHost(t.TempDir(), nil))
	seen := map[string]bool{}
	var commands []string
	for tries := 0; len(commands) < want && tries < 1_000_000; tries++ {
		c := prefix
		for range 1 + rnd.Intn(6) {
			c += pieces[rnd.Intn(len(pieces))]
		}
		if seen[c] || !keep(c) || SharedPre(g, c) != "" {
			continue
		}
		seen[c] = true
		commands = append(commands, c)
	}
	if len(commands) < want {
		t.Fatalf("only %d commands pass, want %d", len(commands), want)
	}
	return commands
}

// redirectWordPieces build the commands of TestRedirectWordsMatchShell. The shells really run
// them, so none can name a file outside the working folder.
var redirectWordPieces = []string{"2", "1", "12", "9", "f", " ", " ", "\t", ">", ">", "<", ">>", "&>", ">&2", "<&0", "|", "!", `"2"`, "'1'", `""`, `\`, `\2`, "\\\n",
	"{d}", "{d}", "{", "}", "{1}", "'{d}'", "a", "-", " >f", " 2>f", "<<f", "<<<a", "}\\\n", "`echo {`", "\"$(echo {)\""}

// TestRedirectWordsMatchShell: a random command with redirects that passes the raw checks gives its
// program the arguments the guard judges, and writes only the files the guard judges, in the shells
// on this machine.
func TestRedirectWordsMatchShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the redirect targets are not Windows file names, and bash may be the WSL launcher")
	}
	commands := randomCommands(t, 81, 1200, "p ", redirectWordPieces, func(c string) bool { return strings.ContainsAny(c, "<>") })
	// PATH is empty, so no program of this machine runs. p logs its arguments; a command whose redirect or syntax fails logs nothing.
	const script = `p() { printf '%s\x1f' "$@" >../../a/"$n"; }; mkdir a w; n=0
while IFS= read -r -d '' c; do mkdir w/$n; ( cd w/$n && PATH= && { eval "$c"; wait; } ) </dev/null >/dev/null 2>&1; n=$((n+1)); done <list`
	runInShells(t, commands, script, func(t *testing.T, dir string) {
		ran, wrote := 0, 0
		for n, c := range commands {
			var args string
			var files []string
			text := shellText(c)
			kinds := quoteKinds(text)
			for i, pipeline := range shellsplit.Parse(maskUnknowns(text, kinds, substitutions(text, kinds)), nil) {
				for j, words := range pipeline {
					for k, w := range words {
						// Every substitution of redirectWordPieces prints a {.
						w.Text = strings.ReplaceAll(w.Text, unknownValue, "{")
						switch {
						case w.Output:
							files = append(files, filepath.Clean(w.Text))
						case !w.Input && i == 0 && j == 0 && k > 0:
							args += w.Text + "\x1f"
						}
					}
				}
			}
			if got, err := os.ReadFile(filepath.Join(dir, "a", strconv.Itoa(n))); err == nil {
				ran++
				if args == "" {
					args = "\x1f" // printf with no argument
				}
				// The splitter drops an empty word, which no check reads as a path.
				if empty := regexp.MustCompile(`(^|\x1f)\x1f+`); empty.ReplaceAllString(string(got), "$1") != empty.ReplaceAllString(args, "$1") {
					t.Errorf("%q passes %q, the guard judges %q", c, got, args)
				}
			}
			work := filepath.Join(dir, "w", strconv.Itoa(n))
			if err := filepath.WalkDir(work, func(p string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				wrote++
				if rel, _ := filepath.Rel(work, p); !slices.Contains(files, rel) {
					t.Errorf("%q writes %q, the guard judges %q", c, rel, files)
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
		}
		if ran < len(commands)/10 || wrote == 0 {
			t.Errorf("only %d of %d commands ran, %d files written", ran, len(commands), wrote)
		}
	})
}

// functionPieces build the commands of TestNoFunctionIsDefined.
var functionPieces = []string{"function", "function ", "true", "g", " g ", " ", " ", "()", " () ", "(", ")", "( )", "{ :; }", "{ :; }", " { :; }", "{", "}", "(:)", ";", "\n", "&&", "|",
	"!", "if ", "then ", "; fi", "time ", ">f", "2>f", "a=b ", "'function'", `\`, `\$`, `\>`, `\<`, `\ `, "$", "\\\n", "true <<E\nx\nE\n"}

// TestNoFunctionIsDefined: a random command that passes the raw checks defines no function in the
// shells on this machine.
func TestNoFunctionIsDefined(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("bash may be the WSL launcher")
	}
	commands := randomCommands(t, 82, 1500, "", functionPieces, func(string) bool { return true })
	// PATH is empty, so no program of this machine runs. typeset +f lists the names of the functions
	// in zsh, and declare -F in bash.
	const script = `mkdir w; n=0
while IFS= read -r -d '' c; do ( cd w && PATH=; eval "$c" </dev/null >/dev/null 2>&1; if [ -n "$ZSH_VERSION" ]; then typeset +f; else declare -F; fi >../"d$n" ) 2>/dev/null; n=$((n+1)); done <list`
	runInShells(t, commands, script, func(t *testing.T, dir string) {
		for n, c := range commands {
			if got, err := os.ReadFile(filepath.Join(dir, "d"+strconv.Itoa(n))); err == nil && len(got) > 0 {
				t.Errorf("%q defines %q", c, got)
			}
		}
	})
}
