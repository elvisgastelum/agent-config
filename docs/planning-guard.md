# planning-guard

`agent-config hook planning-guard` (`agi hook planning-guard`) is a Claude Code PreToolUse hook that holds a `/planning` session to planning: it may write the plan in `.plans/` and nothing else. It is a port of the TypeScript guard (`assets/planning-guard.mjs`, agent-config 0.26.x); the recorded fixtures in `testdata/hooks/planning-guard.json` are the parity test. Since ACG-51 its Bash check is an allow-list, like [prd-guard](prd-guard.md): the TypeScript block-list let interpreters and wrappers write outside `.plans/`, so the Go guard denies by default and lists what may run. The changes against the recorded behaviour are in `testdata/hooks/planning-guard-overrides.json`.

Claude only. Other runtimes keep the text rule in the planning skill.

## When it is active

The guard reads the session transcript from its first line. It is active once a `/planning` command (`<command-name>/planning</command-name>`) or a `Skill` call of `planning` appears, and it stays active through a compact, a later `/continue`, any other command or a resume. With no planning start in the transcript, every call passes.

A later `/prd` or `/sprint` the user types ends it, and that command's own guard ([prd-guard](prd-guard.md), [sprint-guard](sprint-guard.md)) takes over; a later `/planning` turns it back on. A `Skill` call of `prd` or `sprint` never ends it, since the model makes that call, and neither does a `/prd` or `/sprint` tag inside other text (task notifications, command output, command arguments) or a compact summary retelling one.

To do other work, start a fresh session (`/clear` or a new session) and run `/brief` or `/continue` there.

## What it denies

A denied call returns a PreToolUse deny decision whose reason starts with `This session is in planning mode:`, names what was refused, and says how to leave planning.

- File writes (`Write`, `Edit`, `MultiEdit`, `NotebookEdit`) outside `.plans/` at the repository root, and any write under a `.git` folder inside it (any letter case): a `.git/config` or hook there would run code when git runs in that folder. The same rule applies to shell writes.
- Sub-agents that can write (`general-purpose`, `ladder-edit-*`, `ladder-orchestrator`, or no `subagent_type`). Read-only agents still run.
- T3 Code tools that start work in another thread, worktree or schedule.
- Bash commands that are not on the allow-list below, or that break one of its limits.
- On Windows, every call of the `PowerShell` tool and Bash commands that run `powershell`, `pwsh`, `cmd`, `wsl` and the other launchers listed in [windows.md](windows.md).

## Bash allow-list

A simple command may be named only `cd`, `pwd`, `ls`, `cat`, `head`, `tail`, `wc`, `grep`, `find`, `echo`, `printf`, `test`, `[`, `true`, `false`, `which`, `type`, `git`, `agent-config`, `agi`, `sqlite3`, `python`, `python3` (also `python3.N`), `py`, `mkdir`, `touch`, `cp`, `mv`, `rm` or `tee`, in lower case with `.exe` trimmed (`SQLITE3.EXE` is `sqlite3`). `command -v NAME` and `command -V NAME` (exactly that shape) also pass: they only print where a command is. Everything else is denied with `the command <name> is not on the planning allow-list: ...`.

Writes are checked against `.plans/`: redirects are checked, and `tee`, `cp`, `mv`, `rm`, `touch` and `mkdir` path-check every operand. The check reads the command text; it is not a sandbox, see Residual limits. Words after a `--` are operands even when they start with a dash, so `cd /elsewhere && touch -- -x` and `rm -- -x` are checked as paths.

`$'...'` quoting is denied anywhere in the command: inside it `\'` is a quote, which the guard would read as the end of the string, so the commands after it would look quoted. So is `$"..."` outside quotes: the shell drops the `$` and the guard would keep it, so `find . $"-delete"` would not look like an option.

An unquoted carriage return, vertical tab, form feed or Unicode space (no-break space, ideographic space and the like) is denied: the guard's splitter ends a word there and the shell does not, so `echo a >.plans/x/f<CR>/../../../src/b` would be judged as a write to `.plans/x/f` while the shell writes `src/b`. Quoted, they pass. Before splitting, the guard reads backslashes the way the shell does: a backslash-newline outside single quotes joins the lines, and inside double quotes a backslash stays unless `$`, `` ` ``, `"`, `\` or a newline follows, so `mkdir "\.plans"` is judged as the folder `\.plans` outside `.plans/`. Substitution bodies keep their own quoting. A backslash inside a backquote substitution is denied (the shell removes a level of escapes there first; use `$(...)`), and so is a backslash-newline inside a heredoc whose delimiter is unquoted (the shell joins the lines before it looks for the delimiter, so `EO\<newline>F` ends the body). A substitution inside double quotes whose quotes leave the guard unsure where the double quotes end (`"$(echo '"')"`) is denied too: the guard does not nest quotes inside substitutions, so it would read the rest of the command as quoted; and so is a substitution with a quoted `)` (`$(echo ')' > f)`), whose end the guard would misplace, and a heredoc inside `$(...)`, `<(...)` or `>(...)` (a `)` on a body line would end the substitution early for the guard; a `<<<` here-string passes).

A `>&` or `<&` redirect whose target is a descriptor with anything glued to it is denied: the shell reads `>&2/path` as a file, and the guard's splitter would read a copy of descriptor 2 and a separate word. After `>&` or `<&` a descriptor of one or two digits or a `-` passes only as a whole word (`2>&1`, `>&2`, `>&-`), followed by the end, whitespace, `;`, `&`, `|`, `)` or a closing backquote. A `<` or `>` right after it is denied, since `>&2<(cmd)/path` is one word to the shell: write `2>&1 >f` with a space. Otherwise `>&` takes only a plain file name: one unquoted word of letters, digits and `_ . / : , @ % + -`, which starts with a letter, `_`, `.` or `/` (or, after a space or tab, a digit), and it is checked like any other write. Quotes, a backslash, `$` and a backquote are denied there, because bash before 5.3 (macOS has 3.2) reads the word after `>&` twice, so `echo x >&'$(cmd)'` runs `cmd`: use `> file 2>&1` or `&> file` for such a name. `<&` takes nothing but a descriptor. zsh's `>>&2` (a file named `2`), `>&|` and `>&!` are denied.

These forms are denied too, because the shells disagree with each other, or with the guard's splitter, on what they mean:

- `>` followed by `|` or `!` (`>|f`, `>!f`, `>>!f`, `>>|f`, `&>!f`): zsh writes or appends to `f` for each, so `cd .plans && echo x >!../../f` writes outside `.plans/`, while the splitter reads a pipe or a file named `!../../f`. Write `> file`; `> !f` (with a space) and `>'!f'` pass.
- A word before a redirect that only some shells take for its descriptor. Only one plain digit may touch a `<` or `>` (`2>f`, `0<f`). Several digits (`12>f`), quoted or escaped digits (`"2">f`, `\2>f`) and one digit before `&>` or a heredoc (`2&>f`, `2<<EOF`) are denied: the word is dropped by one reader and kept by another, so `touch "2">&2` would create a file the guard does not see. So is a `{name}` before `<`, `>` or `&>`, also with blanks between them: it is a variable that receives the descriptor (in zsh, and in bash from 4.1 on when it touches the redirect), so `cd {d}>&2` goes to the home folder. `echo 12 >f` and `echo '{d}' >f` pass.
- A backslash at the very end of the command: bash keeps it in the last word and zsh drops it, so `cp a .plans/..\` writes outside `.plans/` in zsh. `a\\` and `'a\'` pass. An unquoted `}` with no `{` before it in its word is denied right before a backslash-newline too (`.plans/..}\`), since zsh drops it there; `${NAME}`, `HEAD@{1}` and a `}` that closes a group pass.
- A function definition: an unquoted `(` closed with only whitespace after it (`ls () (cd x)`, `() { ls; }`), or the word `function` where a command starts. The guard would read the body as commands of the line, so a `cd` in it would count for the commands after it. `grep function f` and an empty `$()` pass.

A heredoc or here-string whose end the guard and the shell could read differently is denied, because it would hide the commands after it: a delimiter that is not one plain word (`<<''`, `<<E"O"F`; `EOF`, `'EOF'`, `"EOF"` and `\EOF` pass), a body line that is the delimiter after leading tabs when the operator is `<<` and not `<<-`, quotes that run past the end of the operator's line, and any line after a here-string (`<<<`).

Outside single quotes, a parameter with zsh flags (`$~NAME`, `$^NAME`, `$=NAME`, `$+NAME`, `$##NAME`; the length form `$#NAME` passes) or followed by a subscript (`$NAME[`, `$#NAME[`, `$1[`, `$@[`, `$?[`, `$#[`) or a history modifier (`$NAME:h`, `$NAME:F:expr:`) is denied, on the text both as written and with line continuations joined (outside single quotes, and only where the backslash is not itself escaped): zsh evaluates a subscript as arithmetic and reads variable names in it recursively, so `for y in 'HOME[$(touch F)]'; do echo $HOME[y]; done` runs `touch`. `${...}` other than `${NAME}` is denied too.

A shell comment is denied: an unquoted `#` passes only right after `$` (`$#`) or an unquoted letter, digit or one of `._-/:=+,@%` (`notes#1`); anywhere else (`ls #note`, `# note`, after an escaped character, a backslash-newline, `}`, `<` or `>`) it counts as a comment. The guard does not read comments, so a quote inside one (`ls #'`) would hide every command up to the matching quote on a later line. A quoted `#` passes.

Limits of the listed commands:

| Command | Limit |
| --- | --- |
| `cp`, `mv` | no `-t` or `--target-directory`, in any abbreviation or glued form (`-t/tmp`, `-t$OUT`, `--target-directory=dir`): name the destination as the last operand. |
| `cp` | no `-s`, `-l`, `--symbolic-link` or `--link`, in a short-option cluster (`-Rs`) or any abbreviation (`--sy`, `--l`): a link could send a later write outside `.plans/`. |
| `cp`, `mv`, `rm`, `touch`, `tee`, `mkdir`, `find` | no unquoted `*`, `?` or `[` among the arguments before a `--`: a file name the glob expands into could be an option such as `--target-directory`. Quote the pattern (`find . -name '*.go'`). |
| `find` | no `-exec`, `-execdir`, `-ok`, `-okdir`, `-delete`, `-fprint`, `-fprint0`, `-fprintf` or `-fls`. |
| `printf` | no `-v` (it sets a variable), and the format must be written out (no substitution or `${...}`) and use only `%s`, `%b`, `%c`, `%q` and `%%`, with flags, digit widths, precisions and `n$` positions but no `*` and no octal, hex or unicode escape (`$'\045d'` reaches printf as `%d`): zsh evaluates the argument of `%d`, `%f`, `%x` and the like, and of a `*` width, as arithmetic, recursively through variable names, so `printf '%d' 'HOME[$(touch F)]'` and `printf '%d' x` with `x` holding that text run code. |
| `test`, `[` | no `-eq`, `-ne`, `-lt`, `-le`, `-gt`, `-ge`, `-t` or `-v`, no variable or substitution in any argument (its value could be one of those operators, as in `test $(echo -v) x`, or an operand such as `x[$(touch F)]`), and no `$(`, backquote or `[` in any argument: the shell evaluates their operands as arithmetic, so `[ 1 -eq 'x[$(touch F)]' ]` runs code. `[[` is not on the list for the same reason. |
| `git` | read forms only, see below. |
| `agent-config`, `agi` | `query` and `plan new`, `plan import`, `plan export` and `plan progress`, see [below](#agi-query-and-agi-plan); the read-only forms `catalog ...`, `products list [--json]`, `prd id`, `prd find`, `prd check`, `prd scan`, `--version [--json]`, `version` and `help`; and a `--help` or `-h` before a `--` when every word is made of letters, digits, `_`, `.` and `-` and none is `delegate`, `hook` or `statusline`. In the read-only forms a variable or substitution among the arguments is denied, and so is any argument starting with `-` other than `--json`, `--help` and `-h` (and a leading `--version`) before a `--` (`agi catalog --json --yes`, `agi prd scan --dry-run` and `agi catalog --project /tmp` are denied). `delegate` is denied: it starts a headless agent this guard does not see. `hook`, `statusline` and `-v` are denied too. Anything else gets `agent-config runs only query, plan new, import, export and progress, and its read-only forms while planning`. |
| `cd` | one operand: `cd OLD NEW` is denied, because zsh rewrites the current path with it. |
| `sqlite3`, `python` | the store rules, see below. |

Loops and builtins:

- `for` and `select` need a variable name of lower-case letters, digits and `_` that does not end in `path`: zsh ties `path`, `cdpath`, `fpath`, `manpath` and `module_path` to `PATH`-like variables, so `for path in ...` would change which program runs.
- `case` statements are denied: every word inside one can start a command. Run each command on its own.
- zsh short forms are denied: `for x (a b) cmd`, `select x (a) cmd`, a `]` or `]]` followed by more words (`if [[ 1 ]] cmd`, `[ -d x ] cmd`) and a `}` followed by more words (`{ true; } cmd`). Use `for x in ...; do ... done` and `then ... fi`.
- `$[...]` and `$((...))` arithmetic is denied anywhere, unquoted or in double quotes (single quotes are literal): bash evaluates array subscripts in them, so `for x in 'a[$(touch z)]'; do echo $((x)); done` runs code.
- `cd` tracking assumes the `cd` succeeds. In a run with a `cd`, commands may be joined with `&&` only: a `;`, `||`, a single `&` (not `&&`, `&>`, `>&`, `2>&1`), a `!` word, a newline followed by more text, or a `cd` in a pipeline with more than one stage is denied (`cd .plans/nope; echo hi > sqlite3.py`, `true || cd .plans && ...`). Text inside quotes and heredoc bodies does not count, except the inside of a substitution, which the shell runs (`echo "$(cd .plans/nope; ...)"` is denied); a command after a heredoc body does. Join with `&&`.
- A substitution (`$(...)`, a backquote, `<(...)` or `>(...)`) in a command that also holds a `cd` at the same level must pass both in the starting folder and in an unknown one, since the guard does not track which of them the shell runs first. So `cd src && echo "$(git status)"` is denied, as is a relative write inside the substitution, while `cd src && echo "$(cat a.md)"` passes. A substitution among the words of a `cd` that starts the command runs before any `cd`, so it is judged in the starting folder only (`cd "$(git rev-parse --show-toplevel)" && ls` passes). Run git on its own (`cd src && git status`) or name the folder (`git -C /full/path status`).
- Unquoted brace expansion is denied in every command (`{a,b}`, `{1..3}`, `{-exec,touch}`): a `{...}` holding `,` or `..` with no unquoted whitespace inside turns one word into several, which can be an option or a path outside `.plans/`. Quote it (`echo '{a,b}'`). The brace, `=name` and glob checks also read the inside of a substitution, quoted or not (`"$(find . {-delete,-ls})"`).
- An unquoted word starting with `=` and a letter or digit (`=ls`, `=mymark`) is denied: zsh expands it to the path of that command. `a=b` and `--opt=v` are not word-initial and are not affected by this rule.
- `while` and `until` pass, but a loop together with a store command is denied (see below).

### Denied classes

| Class | Examples |
| --- | --- |
| Interpreters and shells | `python3 -c`, `node -e`, `perl`, `awk 'BEGIN{system(...)}'`, `ruby`, `bash x.sh`, `sh -c`, `zsh -c`, `eval` |
| Commands run by path | `./x.sh`, `/usr/bin/touch`, `.plans/x.sh`, `dir/x` |
| Source | `source x`, `. x` |
| Wrappers | `env`, `exec`, `nohup`, `sudo`, `time`, `timeout`, `nice`, `xargs`, `builtin`, and `command` outside `command -v NAME` |
| Assignments in command position | `PATH=.plans:$PATH ls`, `FOO=1 ls`, a standalone `FOO=1` |
| Shell state | `set`, `export`, `read`, `declare`, `alias` |
| Editors and mode changers | `sed` (also `sed -n`), `chmod`, `ln`, `patch` |
| Launchers and archivers | `npx`, `pnpm dlx`, `npm`, `tar -C`, `make`, `curl` |
| Names the guard cannot know | `$cmd args`, `$(echo touch) x` |
| Parameter expansions other than `${NAME}` | `${CDPATH:=/}`, `${(e)x}`: they assign variables or run code |
| zsh glob qualifiers, `=(...)` and function definitions | `ls *(e:'touch /tmp/x':)`, `cat =(touch /tmp/x)`, `f() { ls; }` |

The glob check reads the raw command: an unquoted `(` glued to the character before it (not whitespace, the start of the command, or one of `$ < > ( | & ;`) is denied. That also denies an unquoted `%(refname)` in `git branch --format %(refname)`; quote the format (`'%(refname)'`).

## git

Only read forms run, in a folder outside `.plans/`.

- Subcommands: `status`, `diff`, `log`, `show`, `rev-parse`, `ls-files`, `ls-tree`, `cat-file`, `blame`, `describe`, `shortlog`, `grep`, `rev-list`, `show-ref`, `check-ignore`, `version`, `var`, and the `branch`, `tag`, `stash` and `worktree` list forms. `git config` passes only with read options (`--get`, `--get-all`, `--get-regexp`, `--list`, `-l`, plus `--show-origin`, `--name-only`, `-z`, `--null`, `--local`); `git remote` only bare, with `-v`, `get-url <name>` or `show [name]`. Every other subcommand (`init`, `clone`, `fetch`, `archive`, `commit`, `push`, `add`, `config` writes, ...) is denied as a git change.
- Global options `-c`, `--git-dir`, `--work-tree`, `--namespace`, `--config-env`, `--exec-path`, `--super-prefix` and `--bare` (also glued, or as `--name=value`) are denied: they point git at other state or run commands.
- `--output` (any abbreviation), `git grep -O` (also inside a cluster such as `-nOless`) and `--open-files-in-pager` are denied: they write a file or run a command.
- The folder git runs in (the working directory, a `cd`, or `-C <dir>` with a plain path) must be known and must not be inside `.plans/`: a repository written under `.plans/` could carry a config that runs commands. `git -C $DIR log`, `git -C .plans/x log` and `cd .plans && git log` are denied.

## agi query and agi plan

The planning skill creates its plan with `agi plan new` and reads and writes it with `agi query`. Both write only the `.plans/` store, so they pass (also as `agent-config`), with these limits:

- `plan` runs only `new`, `import`, `export` and `progress`. `plan publish` commits and pushes, so it is denied, as are a bare `plan` and any other subcommand.
- `--out` must name a file under `.plans/`, outside any `.git` folder.
- `--project` must name the checkout of the folder the command runs in, and that folder must be known: `agi query --project /other ...` is denied.
- Before the command only `--json`, `--project <dir>`, `--version`, `-v`, `--help` and `-h` may stand, and no `--`. The limits hold after them too: `agi --version plan publish` is denied.
- The whole Bash command must have the plain form below.

### The plain form

A Bash command that names `agi` or `agent-config` with the word `query` or `plan` after it must parse, as raw text, as this grammar. Anything else is denied, so the words the guard judges are the words the shell runs.

- One or more simple commands joined by `&&` or a single `|`.
- Each command is a word followed by words and redirects, separated by spaces or tabs.
- A word is plain (letters, digits and `_ . / : , @ % + - =`, not starting with `=`), or wholly inside one pair of single or double quotes and not empty. `--plan="x"` and `"a"b` are not words: write `--plan x`. On Windows a plain word may also hold an 8.3 short name (`C:/Users/RUNNER~1/repo`): a `~` between a letter, digit, `_` or `-` and a digit. Quote a path with backslashes (`'C:\repo'`), since Git Bash drops them unquoted.
- Quoted words may hold newlines. Double quotes may not hold a backquote or a `$`, except a `$` right before a dot (`'$.a'` in SQL) or after a backslash; and no backslash right before a newline.
- A simple redirect is `> file`, `>> file`, `1> file`, `1>> file`, `2> file`, `2>> file` or `2>&1`, after a space or tab. The space before the file is optional and the file is one word. Input redirects, `&>`, `>&2` and `>|` are not simple. The file must still be under `.plans/` or `/dev/null`.

So these are denied beside `agi query` or `agi plan`: `;`, `||`, `&`, a newline between commands, subshells, loops, substitutions, variables, heredocs, line continuations, globs, braces, `~` (except in a Windows short name), comments, empty words and unquoted backslashes. `cd` is denied too, before or after the call: run `agi` from the checkout. The rule reads text, so a command that only mentions such a call is held to it as well, such as a heredoc that writes "run agi plan new" to a file: use the `Write` tool for that. The denial starts with `a command that names agi query or agi plan may hold only plain words`.

`agi query` itself refuses SQL that leaves the plan, such as `ATTACH` and `VACUUM INTO`, so the guard does not read the SQL. A refused call gets `shell commands may write only under .plans/ at the repository root`. The rules of the whole allow-list still apply: `FOO=1 agi query ...`, `/usr/bin/agi query ...`, `env agi ...` and the old name `model-ladder` are denied.

## The store

This section is about direct access to a SQLite store file, not `agi query`.


A SQLite store (`.plans/<name>/plan.sqlite`) can be read and written with `sqlite3`, or with `python3 -m sqlite3` when `sqlite3` is missing.

- `sqlite3` needs its database to be a file under `.plans/` (no `file:` URI). Only these options pass (a leading `--` reads as `-`, as in sqlite3): `-ascii`, `-box`, `-column`, `-csv`, `-html`, `-json`, `-line`, `-list`, `-markdown`, `-quote`, `-table`, `-tabs`, `-header`, `-noheader`, `-bail`, `-batch`, `-echo`, `-readonly`, `-safe`, `-nofollow`, `-version`, `-help`, and with a value `-cmd`, `-separator`, `-newline`, `-nullvalue`. Any other option (`-init`, `-A...`, `-archive`, `-vfs`, `-lookaside`, `-nonce`, `-escape`, `-deserialize`, ...) is denied, as is any argument starting with `-` that is not one of these.
- `python`, `python3`, `python3.N` and `py` run only as `[-3 or -3.N, for py] [-I -E -s -B -P] -m sqlite3 STORE` (or `-msqlite3 STORE`): exactly one operand, not an option, not `file:`, under `.plans/`. Any other form (`python3 -c`, `python3 x.py`, `-m json.tool`, extra operands) is denied. It must run from a folder outside `.plans/` and known to the guard, because Python puts the current folder first on its path: a `sqlite3.py` written under `.plans/` would run.
- SQL comes only from the arguments, a heredoc, a here-string, or a single `echo` or `printf` piped in. A `<` redirect from a file, or any other producer (`cat x.sql | sqlite3 ...`), is denied; so is `printf` with more than one word besides the format (it can join pieces such as `.sh` and `ell`) and `echo` or `printf` with an option other than `-n`. In a run with a store command, no command may have a `<` or `<>` redirect, and a pipe may not feed a compound command (`cat x | { sqlite3 ...; }`, `| ( ... )`, `| if ...`).
- In a run with a store command, no `$` expansion outside single quotes passes (`$NAME`, `${NAME}`, `$1`, `$@`, ...; only a `$` before whitespace, the end or a `"` is literal), nor do unquoted brace expansions (`{a,b}`, `{1..3}`) or unquoted `*`, `?` or `[` globs: a variable can hide a dot-command (`"$NOPE.shell ..."`), and the others can build a dot-command or a file name holding one.
- The command text is checked, with and without its quotes and backslashes, case-insensitively. These are denied: a sqlite3 dot-command or any prefix of one that runs programs or touches files (`.shell`, `.system`, `.output`, `.once`, `.read`, `.import`, `.open`, `.save`, `.backup`, `.load`, `.log`, `.cd`, `.excel`, `.recover`, `.www`, `.session`, `.selftest`, `.testcase`, `.check`, ... so `.sh` counts); `load_extension`, `writefile`, `edit(`, `fts3_tokenizer`, `zipfile`, `ATTACH ... AS`, `VACUUM ... INTO`; `$(`, backticks, `<(`, `>(`, `$'`; and any `for`, `select`, `while` or `until` loop in the same command.
- Escapes are checked only outside the store commands, because `sqlite3` and `python -m sqlite3` never decode them (a Windows path such as `C:\Users\x\.plans\p.sqlite` passes). In any other command of the run, such as an `echo` or `printf` feeding the store, an argument holding `\x`, `\u`, `\U` or `\0`-`\7` is denied, and so is any backslash in its raw text except a `\n` or `\t` inside single or double quotes: double quotes keep backslashes the splitter drops, and an escape can be built across a quote boundary (`'SELECT 1;\'n.shell`).

## Residual limits

The guard is a text check of the command, not a sandbox. It narrows what a planning session can write; it does not prove that no write can leave `.plans/`.

- The `Write` and `Edit` tools can still write any file under `.plans/` (except `.git`). The guard keeps planning inside `.plans/`, not inside the plan's own files.
- The store text checks are heuristics on the command text. They close the known routes (dot-commands, file SQL, substitutions, loops, escapes) but the guard does not parse SQL, so a route they do not name could still reach a program through sqlite3.
- Shells differ (the command may run under bash or zsh) and each has expansions the guard does not model; the rules above close the routes found so far (brace expansion, `=name`, `cd OLD NEW`, glob arguments, sqlite3 options), and a route not named could remain.
- `agi catalog` and the other read-only forms run the CLI start-up, which re-applies the saved configuration once after a package-manager upgrade, so the first such call after an upgrade can write the installed files. `query` and `plan` skip that start-up.
- Variables are not expanded: a path holding one counts as outside `.plans/`, and a variable among the SQL arguments is not checked beyond the rules above.
- A `cd` inside a subshell does not last, so the folder after one is unknown and writes there are denied.
- Build tools and scripts are not on the list, so they cannot run at all.
- Unexpected hook input, or an error outside a rule, lets the call through: the guard never breaks a session and always exits 0.

## Tests

- `testdata/hooks/planning-guard.json` is the frozen parity suite recorded from the TypeScript guard. `testdata/hooks/planning-guard-overrides.json` lists the recorded cases whose result changed with the allow-list, each with the new detail and the reason; the tests expect the override and fail if a case does not exist or its recorded result already was that.
- `TestStoreGrammarMatchesShell` runs 4000 random commands of [the plain form](#the-plain-form) in bash, and in zsh when it is installed, and compares the arguments they pass with the ones the guard judges.
- `TestDescriptorTargetsMatchShell` runs 1500 random `>&` redirects the guard lets through in bash, and in zsh when it is installed, and checks that they write only the files the guard judges.
- `TestRedirectWordsMatchShell` runs 1200 random commands with redirects that the guard's raw checks let through in bash, and in zsh when it is installed, and compares the arguments and the files they write with the ones the guard judges. `TestNoFunctionIsDefined` does the same with 1500 random commands and checks that none defines a function.
- `testdata/hooks/planning-guard-allowlist.json` is a Go-only probe suite (one case per probe above, allowed and denied), replayed by `TestAllowListProbes` in `internal/hooks/planningguard`.

## Disable it

Uninstall the `planning` item (`agent-config uninstall`, or remove it with `agent-config install` choices); the hook entry in Claude's `settings.json` goes with it. The planning skill keeps its text rule.
