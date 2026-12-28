package planningguard

import (
	"fmt"
	"io/fs"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// refused stands for any refusal of the grammar in a table of wanted details.
const refused = "refused by the grammar"

func isRefused(detail string) bool {
	return strings.HasPrefix(detail, GrammarDetail("x")[:20]) && strings.HasSuffix(detail, grammarSummary)
}

// TestParseCommand pins the words and files of the allowed forms, and the hint of the refused ones.
func TestParseCommand(t *testing.T) {
	for command, want := range map[string]string{
		"ls":                             `[[{["ls"] []}]]`,
		"\n ls  -l\ta \n":                `[[{["ls" "-l" "a"] []}]]`,
		"a|b&&c && d | e":                `[[{["a"] []} {["b"] []}] [{["c"] []}] [{["d"] []} {["e"] []}]]`,
		"a >f 2>> g 1>'h i' 2>&1 b":      `[[{["a" "b"] ["f" "g" "h i"]}]]`,
		"a 2>&1|b":                       `[[{["a"] []} {["b"] []}]]`,
		"a 2 > 1":                        `[[{["a" "2"] ["1"]}]]`,
		"a > 2>&1":                       RedirectHint,
		`a 'b"$c' "d'\"\\\$\n$.e"`:       `[[{["a" "b\"$c" "d'\"\\$\\n$.e"] []}]]`,
		"a 'b\n\tc'":                     `[[{["a" "b\n\tc"] []}]]`,
		"a x=y --b=c %d +e @f g:h i,j -": `[[{["a" "x=y" "--b=c" "%d" "+e" "@f" "g:h" "i,j" "-"] []}]]`,
		"":                               EndHint,
		"a &&":                           EndHint,
		"a >":                            EndHint,
		"a; b":                           JoinHint,
		"a\nb":                           JoinHint,
		"a || b":                         JoinHint,
		"a |& b":                         JoinHint,
		"a &":                            JoinHint,
		"a && && b":                      JoinHint,
		"a $b":                           DollarHint,
		"a \"$b\"":                       DollarHint,
		"a \"`b`\"":                      DollarHint,
		"a $'b'":                         DollarHint,
		"a <<E":                          InputHint,
		"a &>f":                          RedirectHint,
		"a >&2":                          RedirectHint,
		"a >|f":                          RedirectHint,
		"a>f":                            RedirectHint,
		"a 12>f":                         RedirectHint,
		"(a)":                            GroupHint,
		"a {b,c}":                        GroupHint,
		"a *":                            GlobHint,
		"[ -f a ]":                       GlobHint,
		"a \\\n b":                       BackslashHint,
		"a \"b\\\nc\"":                   BackslashHint,
		`a b"c"`:                         PartQuoteHint,
		`a "b"c`:                         PartQuoteHint,
		"a 'b":                           OpenQuoteHint,
		"a ''":                           EmptyWordHint,
		"a #b":                           CommentHint,
		"a 'b\r'":                        ControlHint,
		"a b\r":                          ControlHint,
		"a ~/b":                          OtherHint,
		"a =b":                           OtherHint,
		"a é":                            OtherHint,
		"a b~1":                          OtherHint,
		"! a":                            OtherHint,
	} {
		list, detail := parseCommand(command, false)
		got := fmt.Sprintf("%q", list)
		if detail != "" {
			got = strings.TrimSuffix(strings.TrimPrefix(detail, "this form of command is not one the guard reads. "), grammarSummary)
		}
		if got != want {
			t.Errorf("%q:\ngot  %s\nwant %s", command, got, want)
		}
	}
	for command, ok := range map[string]bool{
		"ls C:/RUNNER~1/a": true, "ls a-~1": true, "ls ~1": false, "ls a=~1": false, "ls C:~1": false, "ls a~b": false, "ls a~": false,
	} {
		if _, detail := parseCommand(command, true); (detail == "") != ok {
			t.Errorf("windows %q: %q", command, detail)
		}
	}
}

// TestEverydayCommands: what planning runs passes. The first group is what the planning skill and
// the planner and ladder agents ask for (content/planning, content/prd, content/design).
func TestEverydayCommands(t *testing.T) {
	root := gitRepo(t)
	for _, c := range []string{
		`agent-config catalog --json`,
		`agi run plan new feat guard-forms "Let the guard allow only simple forms; refuse the rest"`,
		`agi run query --plan 12-2026/x "SELECT * FROM design_coverage;"`,
		`agi run query --json --plan 12-2026/x "SELECT id, title FROM tickets WHERE status = 'todo' ORDER BY id LIMIT 5"`,
		"agi run query --plan 12-2026/x \"UPDATE plan SET kind = 'feat'\n  WHERE json_extract(meta, '$.kind') IS NULL\"",
		`agi run plan export --plan 12-2026/x --out .plans/12-2026/x/plan.sqlite`,
		`agent-config run prd find PRD-ALPHA-1`, `agent-config run products list --json`,

		`git status --short`, `git log --oneline -n 10`, `git log -1 --format=%B`, `git diff --stat origin/main...HEAD`,
		`git log '--format=%h %s' --since=2.weeks`, `git show HEAD:docs/a.md`, `git show 'HEAD~2' --stat`, `git branch --list`,
		`git -C ` + filepath.ToSlash(root) + ` status`, `cd src && git status && git log --oneline | head -5`,
		`ls -la .plans/12-2026`, `ls src && cat docs/a.md`, `cat a.md | head -40`, `wc -l src/a.go docs/a.md`,
		`grep -rn "func New" internal`, `grep -rnE 'foo|bar$' '--include=*.go' internal | head -20`,
		`grep -c '^- \[ \]' .plans/x/plan.md`, `find . -name '*.go' -not -path './vendor/*'`, `find internal -type f | wc -l`,
		`test -f go.mod && echo yes`, `which git`, `command -v sqlite3`, `ls missing 2>/dev/null`, `git status 2>&1 | tail -3`,
		`mkdir -p .plans/12-2026/x && touch .plans/12-2026/x/notes.md`, `echo "# Notes" > .plans/12-2026/x/notes.md`,
		"printf '%s\\n' one two >> .plans/12-2026/x/notes.md", `cp .plans/a.md .plans/b.md`, `mv .plans/b.md .plans/c.md`, `rm .plans/c.md`,
		`echo note | tee -a .plans/12-2026/x/notes.md`,
		`sqlite3 .plans/12-2026/x/plan.sqlite "SELECT 1;"`, `sqlite3 -json .plans/12-2026/x/plan.sqlite .tables`,
		`echo 'SELECT 1;' | python3 -m sqlite3 .plans/12-2026/x/plan.sqlite`,
		`printf 'SELECT 1;\nSELECT 2;\n' | sqlite3 .plans/12-2026/x/plan.sqlite`,
	} {
		if got := ShellWriteRule(New(testHost(root, nil)), bashInput(root, c)); got != "" {
			t.Errorf("%q: denied: %s", c, got)
		}
	}
}

// TestKnownHoles: the forms that got past the guard before it had a grammar (finding
// 942740672251379598 of plan 12-2026/multi-repo-plan-tracking, IPT-79 and IPT-81), and ways around
// the store checks.
func TestKnownHoles(t *testing.T) {
	root, other := filepath.ToSlash(gitRepo(t)), filepath.ToSlash(gitRepo(t))
	const store = `.plans/x/plan.sqlite`
	for command, want := range map[string]string{
		`touch .plans/x/{à,../../a}`:              refused,
		`if (true) touch src/a`:                   refused,
		`if (true) git push`:                      refused,
		`cd .plans && cd +0 && touch ../f`:        CdDetail,
		`cd .plans && cd '+0' && touch ../f`:      CdDetail,
		`cd .plans && cd -0 && touch ../f`:        CdDetail,
		`cd .plans/x && { cd } && touch a`:        refused,
		`echo x | tee <1-9>`:                      refused,
		`{ cp .plans/x/plan.md .plans/..}`:        refused,
		`cd .plans && cd && touch f`:              CdDetail,
		`cd .plans && cd src x && touch f`:        CdDetail,
		`cd .plans | touch f`:                     CdDetail,
		`echo x | cd src && touch .plans/f`:       CdDetail,
		`CD .plans && touch f`:                    CdDetail,
		`ls () (cd .plans && touch f)`:            refused,
		`cd .plans && echo x >!../f`:              refused,
		`cp a .plans/..\`:                         refused,
		`touch "2">&2`:                            refused,
		`echo x >&2/f`:                            refused,
		"ls #'\ntouch src/a\nls #'":               refused,
		`sqlite3 ` + store + ` '. shell id'`:      StoreDetail,
		`sqlite3 ` + store + ` '."\163hell" id'`:  StoreDetail,
		`sqlite3 ` + store + ` '."sh"ell id'`:     StoreDetail,
		`printf '%s.shell id' | sqlite3 ` + store: StoreInputDetail,
		`echo '\x2eshell id' | sqlite3 ` + store:  StoreDetail,
		`echo 'x\n. shell id' | sqlite3 ` + store: StoreDetail,
		`cp --parents ../x .plans/a`:              WriteOptionDetail("cp"),
		`cp -S -- -t../../sub .plans/e`:           WriteOptionDetail("cp"),
		`mv -S -- -t/tmp/out .plans/e`:            WriteOptionDetail("mv"),
		`touch .plans/f -r x`:                     WriteOptionDetail("touch"),
		`cp .plans/a .plans/b -t/tmp`:             WriteOptionDetail("cp"),
		`cd .plans/p/a/b && mv ` + root + `/.plans/p/a/b ` + root + `/.plans/b && echo hi > ../../f`:  MovedDetail,
		`mv .plans/s .plans/t && cd .plans/t && echo x > link`:                                        MovedDetail,
		`mv .plans/a .plans/b | tee .plans/b/f`:                                                       MovedDetail,
		`cd .plans/a && mv ` + root + `/.plans/a ` + root + `/.plans/x/y/a && git -C ../.. status`:    MovedDetail,
		`cd .plans/a && mv ` + root + `/.plans/a ` + root + `/.plans/x/y/a && cd ../.. && git status`: MovedDetail,
		`git config core.hooksPath -l`:                                                                GitWriteDetail,
		`cat x.sql | sqlite3 ` + store:                                                                StoreInputDetail,
		`sqlite3 ` + store + ` "select edit/**/('a','touch f')"`:                                      StoreDetail,
		`sqlite3 ` + store + ` 'select [edit] -- x` + "\n" + `("a","touch f")'`:                       StoreDetail,
		`sqlite3 ` + store + " \"select edit/**/\ufeff(1,'touch f')\"":                                StoreDetail,
		`printf 'select\nedit(1,"touch f");' | sqlite3 ` + store:                                      StoreDetail,
		`printf 'select\tedit(1,"touch f");' | sqlite3 ` + store:                                      StoreDetail,
		`printf 'attach "o.db"\nas q;' | sqlite3 ` + store:                                            StoreDetail,
		`printf 'select 1;\nattach "o.db" as q;' | sqlite3 ` + store:                                  StoreDetail,
		`printf 'vacuum\ninto "o.db";' | sqlite3 ` + store:                                            StoreDetail,
		`printf 'SELECT 1;\n.shell id' | sqlite3 ` + store:                                            StoreDetail,
		`git --attr-source status init src/a`:                                                         GitConfigDetail,
		`echo x | tee -`:                                                                              ShellWriteDetail,
		`cp .plans/a -`:                                                                               ShellWriteDetail,
		`cd .. && echo x > /proc/self/cwd/f`:                                                          ShellWriteDetail,
		`git -C .plans/x status`:                                                                      GitPlansDetail,
		`git -C /.vol/16777220/42 status`:                                                             GitPlansDetail,
		`cd /.vol && git -C 16777220/42 status`:                                                       GitPlansDetail,
		`git -C .Plans/x status`:                                                                      GitPlansDetail,
		`cd .plans/x && git status`:                                                                   GitPlansDetail,
		`cd .plans && git -C /proc/self/cwd status`:                                                   GitPlansDetail,
		`cd .plans && cd /proc/self/cwd && python3 -m sqlite3 ` + root + `/` + store:                  StoreDirDetail,
		`cd ` + other + ` && echo x > .plans/f`:                                                       ShellWriteDetail,
	} {
		if got := ShellWriteRule(New(testHost(root, nil)), bashInput(root, command)); got != want && (want != refused || !isRefused(got)) {
			t.Errorf("%q: got %q, want %q", command, got, want)
		}
	}
}

// grammarPieces build the random commands of TestGrammarMatchesShell: the forms of the grammar
// and what stands next to them in a shell. None holds a path that leaves the working folder, since
// the shell really runs the redirects, and an operator always brings an agi after it, since the
// shell has no other command to run.
var grammarPieces = []string{
	" ", " ", " ", "\t", "\n", "'", "'", `"`, `"`, `\`, "$", "$.", "`", "a", "2", "1", "-", "--", "=", "--out=", ">", ">>", "2>", "2>&1",
	"&1", "&2", "&>", "<", "<<", "<1-9>", "&&agi ", " && agi ", "|agi ", " | agi ", ";", "{", "}", ",", "a..b", "*", "?", "[", "]", "!", "^", "~", "#", "(", ")", "\r", "é", "\u00a0",
	"'a b'", `"a b"`, `"it's"`, `'"'`, `"\""`, `"\\"`, `"\$a"`, `"\n"`, `"'$.a'"`, `""`, "''", "'a\nb'", "\"a\nb\"", "f", "a.b", "'à'", `"!a"`, "'{a,b}'", "'~'", "'=ls'",
	`"<(a "`, `">(a "`, `"$.("`, `"\\$(a "`, `")"`, `")"`, "' $(a '", "'${a'", "%", "+", "@", ":", "a~1", "=~1", ":~1", ">f", ">'g h'", " 1>>f", " 2> 'à'", "> 1",
}

// grammarStub reads NUL-ended commands from $1 and runs each in a folder of its own with an agi
// that appends its arguments to $2: \x1d starts a command, \x1e ends a call and \x1f an argument.
// A newline is logged as \x1c: bash writes at every newline, and the calls of a pipeline share the
// log. zsh keeps $'\x1c' literal inside the replacement, so both characters come from variables.
const grammarStub = `agi() { s=; for a in "$@"; do s="$s$a"$'\x1f'; done; printf '%s\x1e' "${s//$nl/$fs}" >>"$LOG"; }
LOG=$2; nl=$'\n'; fs=$'\x1c'; n=0
while IFS= read -r -d '' c; do printf '\x1d' >>"$LOG"; mkdir "$n"; ( cd "$n"; eval "$c" ) </dev/null >/dev/null 2>&1; n=$((n+1)); done <"$1"`

// TestGrammarMatchesShell: for random commands that parse, the arguments and files the guard
// judges are the ones the shells on this machine pass and write.
func TestGrammarMatchesShell(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the redirect targets are not Windows file names, and bash may be the WSL launcher")
	}
	rnd := rand.New(rand.NewSource(13))
	const want = 600
	seen := map[string]bool{}
	var commands []string
	var guardCalls, guardFiles [][]string
	for tries := 0; len(commands) < want && tries < 2_000_000; tries++ {
		var b strings.Builder
		b.WriteString("agi ")
		for range 1 + rnd.Intn(9) {
			b.WriteString(grammarPieces[rnd.Intn(len(grammarPieces))])
			if rnd.Intn(2) == 0 {
				b.WriteByte(' ')
			}
		}
		c := b.String()
		// The Windows grammar allows everything the other one does.
		list, detail := parseCommand(c, true)
		if detail != "" || seen[c] {
			continue
		}
		seen[c] = true
		var calls, files []string
		for _, s := range slices.Concat(list...) {
			calls = append(calls, strings.Join(append(s.words[1:], ""), "\x1f"))
			files = append(files, s.outputs...)
		}
		slices.Sort(calls)
		slices.Sort(files)
		commands = append(commands, c)
		guardCalls, guardFiles = append(guardCalls, calls), append(guardFiles, slices.Compact(files))
	}
	if len(commands) < want {
		t.Fatalf("only %d commands parse, want %d", len(commands), want)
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
				if fmt.Sprintf("%q", calls) != fmt.Sprintf("%q", guardCalls[i]) {
					t.Errorf("%q: the shell passes %q, the guard judges %q", commands[i], calls, guardCalls[i])
				}
				if files := filesUnder(t, filepath.Join(work, fmt.Sprint(i))); fmt.Sprintf("%q", files) != fmt.Sprintf("%q", guardFiles[i]) {
					t.Errorf("%q: the shell writes %q, the guard judges %q", commands[i], files, guardFiles[i])
				}
			}
		})
	}
	if !ran {
		t.Skip("no bash or zsh")
	}
}

// filesUnder lists the files below dir, sorted, relative to it.
func filesUnder(t *testing.T, dir string) (files []string) {
	t.Helper()
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, path)
			files = append(files, rel)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(files)
	return files
}
