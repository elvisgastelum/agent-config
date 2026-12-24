package planningguard

import (
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/elvisgastelum/agent-config/internal/shellsplit"
)

// grammarPieces build the random commands of TestStoreGrammarMatchesShell. They hold no path that
// leaves the working folder, since the shell really runs the redirects, and an operator always
// brings an agi after it, since the shell has no other command to run.
var grammarPieces = []string{
	" ", " ", " ", "\t", "\n", "'", "'", `"`, `"`, `\`, "$", "$.", "`", "a", "2", "1", "-", "--", "=", "--out=", ">", ">>", "2>", "2>&1",
	"&1", "<", "<<", "&&agi ", " && agi ", "|agi ", " | agi ", ";", "{", "}", ",", "a..b", "*", "?", "[", "]", "!", "~", "#", "(", ")", "\r", "é", "\u00a0",
	"'a b'", `"a b"`, `"it's"`, `'"'`, `"\""`, `"\\"`, `"\$a"`, `"\n"`, `"'$.a'"`, `""`, "''", "'a\nb'", "\"a\nb\"", "f", "a.b",
	`"<(a "`, `">(a "`, `"$.("`, `"\\$(a "`, `")"`, `")"`, "' $(a '", "'${a'", "%", "+", "@", ":", "a~1", "=~1", ":~1",
}

// grammarStub reads NUL-ended commands from $1 and runs each with an agi that appends its
// arguments to $2: \x1d starts a command, \x1e ends a call and \x1f an argument. A newline is
// logged as \x1c: bash writes at every newline, and the calls of a pipeline share the log. zsh
// keeps $'\x1c' literal inside the replacement, so both characters come from variables.
const grammarStub = `agi() { s=; for a in "$@"; do s="$s$a"$'\x1f'; done; printf '%s\x1e' "${s//$nl/$fs}" >>"$LOG"; }
LOG=$2; nl=$'\n'; fs=$'\x1c'
while IFS= read -r -d '' c; do printf '\x1d' >>"$LOG"; ( eval "$c" ) </dev/null >/dev/null 2>&1; done <"$1"`

// TestStoreGrammarMatchesShell: for random commands that parse as the grammar, the arguments the
// guard judges are the ones the shells on this machine pass, and the guard masks none of the text.
// It draws from storeGrammarWindows, which allows everything storeGrammar does.
func TestStoreGrammarMatchesShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the redirect targets are not Windows file names, and bash may be the WSL launcher")
	}
	rnd := rand.New(rand.NewSource(13))
	const want = 4000
	seen := map[string]bool{}
	var commands []string
	for tries := 0; len(commands) < want && tries < 5_000_000; tries++ {
		var b strings.Builder
		b.WriteString("agi ")
		for range 1 + rnd.Intn(9) {
			b.WriteString(grammarPieces[rnd.Intn(len(grammarPieces))])
			if rnd.Intn(2) == 0 {
				b.WriteByte(' ')
			}
		}
		if c := b.String(); !seen[c] && storeGrammarWindows.MatchString(c) {
			seen[c] = true
			commands = append(commands, c)
		}
	}
	if len(commands) < want {
		t.Fatalf("only %d commands parse, want %d", len(commands), want)
	}
	guard := make([][]string, len(commands))
	for i, c := range commands {
		text := shellText(c)
		kinds := quoteKinds(text)
		if found := substitutions(text, kinds); len(found) > 0 || maskUnknowns(text, kinds, found) != text {
			t.Errorf("%q: the guard masks a part of it: %d substitutions", c, len(found))
		}
		for _, pipeline := range shellsplit.Parse(text, nil) {
			for _, words := range pipeline {
				if len(words) == 0 {
					continue // after a final newline
				}
				call := ""
				for k, w := range words {
					if k > 0 && !w.Output && !w.Input {
						call += w.Text + "\x1f"
					}
				}
				guard[i] = append(guard[i], call)
			}
		}
		slices.Sort(guard[i])
	}
	ran := false
	for _, shell := range [][]string{{"bash", "--norc", "--noprofile"}, {"zsh", "-f"}} {
		bin, err := exec.LookPath(shell[0])
		if err != nil {
			continue
		}
		ran = true
		t.Run(shell[0], func(t *testing.T) {
			dir := t.TempDir()
			work := filepath.Join(dir, "work")
			in, log := filepath.Join(dir, "in"), filepath.Join(dir, "log")
			if err := os.Mkdir(work, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(in, []byte(strings.Join(commands, "\x00")+"\x00"), 0o644); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(bin, append(slices.Clone(shell[1:]), "-c", grammarStub, shell[0], in, log)...)
			cmd.Dir = work
			if out, err := cmd.CombinedOutput(); err != nil && len(out) > 0 {
				t.Fatalf("%v: %s", err, out)
			}
			data, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}
			runs := strings.Split(strings.ReplaceAll(string(data), "\x1c", "\n"), "\x1d")[1:]
			if len(runs) != len(commands) {
				t.Fatalf("%d commands ran, want %d", len(runs), len(commands))
			}
			for i, run := range runs {
				calls := strings.Split(strings.TrimSuffix(run, "\x1e"), "\x1e")
				slices.Sort(calls) // the commands of a pipeline run at once
				if fmt.Sprintf("%q", calls) != fmt.Sprintf("%q", guard[i]) {
					t.Errorf("%q: the shell passes %q, the guard judges %q", commands[i], calls, guard[i])
				}
			}
		})
	}
	if !ran {
		t.Skip("no bash or zsh")
	}
}
