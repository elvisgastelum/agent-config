# planning-guard

`agi run hook planning-guard` is a Claude Code PreToolUse hook that holds a `/planning` session to planning: it may write the plan in `.plans/` and nothing else. It is a port of the TypeScript guard (`assets/planning-guard.mjs`, agent-config 0.26.x); the recorded fixtures in `testdata/hooks/planning-guard.json` are the parity test. Since ACG-51 its Bash check is an allow-list, like [prd-guard](prd-guard.md): the TypeScript block-list let interpreters and wrappers write outside `.plans/`, so the Go guard denies by default and lists what may run. The changes against the recorded behaviour are in `testdata/hooks/planning-guard-overrides.json`.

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
- The tools of agi's own [MCP server](plan-repo-agents.md#the-mcp-server) that write (`claim`, `progress`, `decide`, `block`), and any tool of it that the guard does not know. `inbox` and `next` only read and still run.
- Bash commands that are not on the allow-list below, or that break one of its limits.
- On Windows, every call of the `PowerShell` tool and Bash commands that run `powershell`, `pwsh`, `cmd`, `wsl` and the other launchers listed in [windows.md](windows.md).

## Allowed command forms

The guard does not read all of the shell language. It parses a Bash command with one small grammar of forms that bash and zsh read alike, and refuses everything else, so the words it judges are the words the shell runs. There is no list of bad forms: what does not parse is refused. [prd-guard](prd-guard.md) and [sprint-guard](sprint-guard.md) use the same grammar.

```
command  = simple { ( "&&" | "|" ) simple }
simple   = word { blank ( word | redirect ) }
word     = plain | quoted
plain    = letters, digits and _ . / : , @ % + - =   (not starting with =)
quoted   = '...' or "..." around the whole word, not empty
redirect = ( ">" | ">>" | "1>" | "1>>" | "2>" | "2>>" ) [ blank ] word  |  "2>&1"
blank    = spaces and tabs
```

- Blanks around `&&` and `|` are optional, and blank lines before and after the command are dropped.
- A quoted word may hold newlines and tabs, but no other control character. In double quotes there may be no backquote, no backslash right before a newline, and no `$` except right before a dot (`"... '$.a' ..."` in SQL) or after a backslash. In single quotes everything is plain text.
- On Windows a plain word may also hold an 8.3 short name (`C:/Users/RUNNER~1/repo`): a `~` between a letter, digit, `_` or `-` and a digit. Quote a path with backslashes (`'C:\repo'`), since Git Bash drops them unquoted.
- `cd` takes one folder that does not start with `-`, `+` or `~`, is spelled exactly `cd`, and stands alone in its pipeline. Since only `&&` follows a pipeline, a failed `cd` stops the command.

A refusal names the form and the plain way to write it:

| Refused | Write instead |
| --- | --- |
| `a; b`, `a \|\| b`, `a &`, `a \|& b`, a newline between commands | join with `&&`, or one Bash call per command; `a 2>&1 \| b` |
| `for`, `while`, `if`, `case`, `( ... )`, `{ ...; }`, function definitions | one Bash call per command |
| `$NAME`, `${NAME}`, `$(...)`, backquotes, `$((...))`, `$'...'`, `$"..."` | run the inner command first and write its value out; put a literal `$` in single quotes |
| `<<EOF`, `<<<`, `< file`, `<(...)` | name the file as an argument; quote the SQL or text as one argument (it may hold newlines); `echo '...' \| command`; write a file with the `Write` tool |
| `&> f`, `>& f`, `>&2`, `>\| f`, `>! f`, `12> f`, `{fd}> f`, `echo x>f` | `> f 2>&1`, `> /dev/stderr`, `> f`, with a space before the redirect |
| unquoted `*`, `?`, `[...]` | quote a pattern for `find -name` or `grep`, or name the files |
| `[ -f x ]`, `[[ ... ]]` | `test -f x` |
| `{a,b}`, `HEAD@{1}`, `HEAD~1`, `HEAD^`, `notes#1`, `é.md`, `=x` | quote the word: `'HEAD~1'` |
| `~/x` | the full path |
| `--format="%h %s"`, `a"b"` (a word quoted in part) | quote the whole word: `'--format=%h %s'` |
| `''`, `""` | leave the empty word out |
| a backslash outside quotes, `\` at a line end | one line, with the word in quotes |
| `# comment` | leave it out |
| `FOO=1 cmd` | run the command without the assignment |

The forms come from what planning, `/prd` and `/sprint` really run. Their skills and agents ask for plain words, quoted SQL and text, one pipe, and `git` with `cd` or `-C`; none of them asks for a heredoc, a variable, a substitution, a glob or a loop.

## Bash allow-list

The first word of every simple command must be `cd`, `pwd`, `ls`, `cat`, `head`, `tail`, `wc`, `grep`, `find`, `echo`, `printf`, `test`, `true`, `false`, `which`, `type`, `git`, `agent-config`, `agi`, `sqlite3`, `python`, `python3` (also `python3.N`), `py`, `mkdir`, `touch`, `cp`, `mv`, `rm` or `tee`, in lower case with `.exe` trimmed (`SQLITE3.EXE` is `sqlite3`; only `cd` must be spelled as it is). `command -v NAME` and `command -V NAME` (exactly that shape) also pass: they only print where a command is. Everything else is denied with `the command <name> is not on the planning allow-list: ...`: interpreters and shells (`node`, `perl`, `awk`, `bash`, `eval`), wrappers (`env`, `exec`, `sudo`, `time`, `xargs`), commands run by path (`./x.sh`, `/usr/bin/touch`), `source`, assignments, shell state (`set`, `export`, `read`), editors (`sed`), launchers and build tools (`npx`, `make`, `curl`).

Writes are checked against `.plans/`: redirect targets are checked, and `tee`, `cp`, `mv`, `rm`, `touch` and `mkdir` path-check every operand. Words after a `--` and a lone `-` are operands, so `rm -- -x` and `tee -` are checked as paths. The `.plans/` that counts is the one of the repository the call starts in: a `cd` to another checkout does not open that one's. A path with a `..` after a symlink is refused when it leads elsewhere on disk than as text. A path through `/proc` or `/dev/fd` is never followed, since it means another file to the shell than to the guard. Neither is a path through `/.vol` on macOS, which names any file by number. The check reads the command text; it is not a sandbox, see Residual limits.

Limits of the listed commands:

| Command | Limit |
| --- | --- |
| `cp`, `mv`, `rm`, `mkdir`, `touch`, `tee` | only these short options, before the file names: `cp -aRrfnpv`, `mv -fnv`, `rm -Rrdfv`, `mkdir -pv`, `touch -acm`, `tee -ai`. Others name a destination (`-t`, `--parents`), take the next word as their value (`-S`) or make links (`-s`, `-l`) that could send a later write outside `.plans/`. For `cp` and `mv` the file of the same name in the destination folder is checked too. |
| `mv` | not in a pipe, and only commands that read may follow it in the same call, `git` not among them: a moved folder changes where a later path leads. |
| `cp -r` | not from or to a folder that holds a symlink, since a copy could land where the link leads. |
| `find` | no `-exec`, `-execdir`, `-ok`, `-okdir`, `-delete`, `-fprint`, `-fprint0`, `-fprintf` or `-fls`. |
| `printf` | no `-v` (it sets a variable), and the format may use only `%s`, `%b`, `%c`, `%q` and `%%`, with flags, digit widths, precisions and `n$` positions but no `*` and no octal, hex or unicode escape: zsh evaluates the argument of `%d`, `%f`, `%x` and the like, and of a `*` width, as arithmetic, recursively through variable names, so `printf '%d' 'HOME[$(touch F)]'` runs code. |
| `test` | no `-eq`, `-ne`, `-lt`, `-le`, `-gt`, `-ge`, `-t` or `-v`, and no `$(`, backquote or `[` in any argument: the shell evaluates their operands as arithmetic, so `test 1 -eq 'x[$(touch F)]'` runs code. |
| `git` | read forms only, see below. |
| `agent-config`, `agi` | `run query` and `run plan new`, `run plan import`, `run plan export` and `run plan progress`, see [below](#agi-run-query-and-agi-run-plan); the read-only commands `catalog`, [`guide`](guide.md), `run find`, `run inbox`, `run products list`, `run prd id`, `run prd find`, `run prd check` and `run prd scan`; `--version [--json]`; and a `--help` or `-h` before a `--` when every word is made of letters, digits, `_`, `.` and `-` and none is `delegate`, `hook`, `statusline`, `plan`, `query`, `claim`, `find`, `inbox` or `mcp`. The guard takes the commands from the command table in `internal/commands`: those that only read and belong to the `planning` or `prd` item, and the core commands that only read and start without the re-apply, which are `catalog` and `guide`. `status`, `doctor` and `config` may re-apply the saved items when they start, so they are denied. A read-only command takes only its own options (`--json` for `catalog`, `run find` and `run products list`), and words after it only where it reads them (`run find`, `run prd ...`, and `guide`, which prints the page the words name and never runs them). `guide --serve` and `guide --epub` are denied, also with `--help`: one keeps a server running, the other writes a file. `guide --help` describes both. An option between `run` and a read-only command, or a `--` after `run`, is denied. `run delegate` is denied: it starts a headless agent this guard does not see. `run claim` and `run mcp` are denied: one pushes a claim, and the other runs whatever tool its stdin names. `run hook`, `run statusline`, a bare `run` and `-v` are denied too. A name without its `run` is judged the same way; the CLI refuses it and names the new command (`claim`, `find`, `inbox` and `mcp` never had such a name, so there it is an unknown command). Anything else gets `agent-config runs only run query, run plan new, import, export and progress, and its read-only forms while planning`. |
| `sqlite3`, `python` | the store rules, see below. |

## git

Only read forms run, in a folder outside `.plans/`.

- Subcommands: `status`, `diff`, `log`, `show`, `rev-parse`, `ls-files`, `ls-tree`, `cat-file`, `blame`, `describe`, `shortlog`, `grep`, `rev-list`, `show-ref`, `check-ignore`, `version`, `var`, and the `branch`, `tag`, `stash` and `worktree` list forms. `git config` passes only with read options before the name (`--get`, `--get-all`, `--get-regexp`, `--list`, `-l`, plus `--show-origin`, `--name-only`, `-z`, `--null`, `--local`); `git remote` only bare, with `-v`, `get-url <name>` or `show [name]`. Every other subcommand (`init`, `clone`, `fetch`, `archive`, `commit`, `push`, `add`, `config` writes, ...) is denied as a git change.
- Before the subcommand only `-C <dir>`, `--no-pager`, `-P`, `--no-optional-locks`, `--version`, `-v`, `--help` and `-h` pass. Every other global option (`-c`, `--git-dir`, `--work-tree`, `--attr-source`, ...) is denied: it can point git at other state, run commands or take the next word as its value.
- `--output` (any abbreviation), `git grep -O` (also inside a cluster such as `-nOless`) and `--open-files-in-pager` are denied: they write a file or run a command.
- The folder git runs in (the working directory, a `cd`, or `-C <dir>` with a plain path) must be known and must not be inside `.plans/`: a repository written under `.plans/` could carry a config that runs commands. `git -C .plans/x log` and `cd .plans && git log` are denied. [agi's own git calls](#agis-own-git-calls) keep out of `.plans/` too.

## agi run query and agi run plan

The planning skill creates its plan with `agi run plan new` and reads and writes it with `agi run query`. Both write only the `.plans/` store, so they pass (also as `agent-config`), with these limits:

- `plan` runs only `new`, `import`, `export` and `progress`. `agi run plan publish` commits and pushes, so it is denied, as are a bare `plan` and any other subcommand. `agi run plan progress` only reads, and takes only `--plan`, `--project` and `--help`, and no other word.
- `--out` must name a file under `.plans/`, outside any `.git` folder.
- The folder the command runs in must be known and must not be inside `.plans/`, for the same reason as [git](#git): run `agi` from the project root or a worktree. The refusal is `agi run query and agi run plan may not run inside .plans/ or in a folder the guard cannot tell`.
- `--project` must name the checkout of the folder the command runs in, and no folder inside `.plans/`: `agi run query --project /other ...` is denied.
- Between `plan` and its subcommand only `--plan`, `--project`, `--out` and `--to` may stand, each with its value.
- Before the command, on either side of `run`, only `--json`, `--project <dir>`, `--version`, `-v`, `--help` and `-h` may stand, and no `--`. The limits hold after them too: `agi --version run plan publish` is denied.
- No `cd` may stand in the same Bash command, before or after the call: run `agi` from the checkout.

`agi run query` itself refuses SQL that leaves the plan, such as `ATTACH` and `VACUUM INTO`, so the guard does not read the SQL. `agi run inbox` has the same limits on its folder and on `cd`, and takes only `--help` or `-h` and no word after it.

A refused call gets `shell commands may write only under .plans/ at the repository root`. The rules of the allow-list still apply: `FOO=1 agi run query ...`, `/usr/bin/agi run query ...`, `env agi ...` and the old name `model-ladder` are denied.

### With a plan repo

In a repository connected to a [plan repo](plan-repo.md), `agi run query` and `agi run plan` work on the plans in agi's clone of it, outside the checkout. They pass under the limits above, `--project` included: the guard and the commands find the clone with the same code, and no command names it.

The file tools may also write there, but only a [body](plans.md#bodies): `plan.md`, `epics/<id>.md` or `tickets/<id>.md` in the folder of a plan, beside a record that exists. Links are followed first, so a link that leaves the clone or leads into `.git` is denied. Every other file of the clone is denied to the file tools, and the whole clone to shell commands such as `cp`, `tee` and redirects.

Planning cannot pick a plan repo. On a machine with the clone of any plan repo it may not write `.plans/settings.json`, in any repository. `agi run query`, `agi run plan` and the bodies are denied when the `planRepo` in that file is not the one in the last commit, or when the file is a link. A session that starts inside the clone may write nothing there.

Planning cannot [confirm a remote](plan-repo-reference.md#confirming-a-remote) either: the file with the confirmed remotes is beside the clone, where no write passes.

The guard reads the settings file, compares it with the committed one through git, looks whether the clone is there and checks its git config. It never uses the network and never waits for the lock.

## agi's own git calls

`agi` runs git itself, also in read-only commands such as `agi run statusline`, and git runs the programs that a repository's config names. So `agi` never runs git, or `gh`, inside a `.plans` folder, whoever starts it:

- For a folder inside `.plans/` (symlinks resolved, any letter case), it runs git in the folder that holds `.plans` instead. The status line then shows the branch of the project, and `agi run plan` and `agi run query` work on the project's plans. A repository below a `.plans` folder is never used, also not one you put there yourself. This does not depend on the git version.
- It also passes `safe.bareRepository=explicit`, so a bare repository among the files of a project is not used either: inside one, the status line shows no branch. git before 2.38 ignores this setting; for those versions only the first rule holds.

The status line, the guards, `agi run plan`, `agi run query`, the plan settings and `agi run delegate` work this way. Two commands run git in a folder that no session chooses: `agi finish-upgrade` in the TypeScript checkout that a wrapper on `PATH` names, and `agi self-update --branch` in its own clone or in the checkout you ask it to build.

## The store

This section is about direct access to a SQLite store file, not `agi run query`.

A SQLite store (`.plans/<name>/plan.sqlite`) can be read and written with `sqlite3`, or with `python3 -m sqlite3` when `sqlite3` is missing.

- `sqlite3` needs its database to be a file under `.plans/` (no `file:` URI). Only these options pass (a leading `--` reads as `-`, as in sqlite3): `-ascii`, `-box`, `-column`, `-csv`, `-html`, `-json`, `-line`, `-list`, `-markdown`, `-quote`, `-table`, `-tabs`, `-header`, `-noheader`, `-bail`, `-batch`, `-echo`, `-readonly`, `-safe`, `-nofollow`, `-version`, `-help`, and with a value `-cmd`, `-separator`, `-newline`, `-nullvalue`. Any other option (`-init`, `-A...`, `-archive`, `-vfs`, `-lookaside`, `-nonce`, `-escape`, `-deserialize`, ...) is denied, as is any argument starting with `-` that is not one of these.
- `python`, `python3`, `python3.N` and `py` run only as `[-3 or -3.N, for py] [-I -E -s -B -P] -m sqlite3 STORE` (or `-msqlite3 STORE`): exactly one operand, not an option, not `file:`, under `.plans/`. Any other form (`python3 -c`, `python3 x.py`, `-m json.tool`, extra operands) is denied. It must run from a folder outside `.plans/` and known to the guard, because Python puts the current folder first on its path: a `sqlite3.py` written under `.plans/` would run.
- SQL comes only from the arguments, or from a single `echo` or `printf` piped in. Any other producer (`cat x.sql | sqlite3 ...`) is denied; so is `echo` or `printf` with an option other than `-n`, `printf` with more than its format (it can join pieces such as `.sh` and `ell`), and a `%` in that format (`%s` without an argument prints nothing, so `%s.shell` prints `.shell`).
- The command text is checked, with and without its quotes and backslashes, case-insensitively. These are denied: a sqlite3 dot-command or any prefix of one that runs programs or touches files (`.shell`, `.system`, `.output`, `.once`, `.read`, `.import`, `.open`, `.save`, `.backup`, `.load`, `.log`, `.cd`, `.excel`, `.recover`, `.www`, `.session`, `.selftest`, `.testcase`, `.check`, ... so `.sh` counts, and so does `. shell`); a line that starts with a dot and a quote (sqlite3 decodes `."\163hell"` to `.shell`); `load_extension`, `writefile`, `edit(` (also with quotes, blanks or comments before the parenthesis), `fts3_tokenizer`, `zipfile`, `ATTACH ... AS` and `VACUUM ... INTO`.
- An `echo` or `printf` that feeds the store may hold no backslash except in `\n` or `\t`: it would decode an escape such as `\x2e` into SQL the check does not see. `sqlite3` and `python -m sqlite3` do not decode escapes in SQL, so a Windows path such as `C:\Users\x\.plans\p.sqlite` passes there.

## Residual limits

The guard is a text check of the command, not a sandbox. It narrows what a planning session can write; it does not prove that no write can leave `.plans/`.

- The `Write` and `Edit` tools can still write any file under `.plans/` (except `.git`). The guard keeps planning inside `.plans/`, not inside the plan's own files.
- The store text checks are heuristics on the command text. They close the known routes (dot-commands, file SQL, escapes) but the guard does not parse SQL, so a route they do not name could still reach a program through sqlite3.
- The grammar covers how bash and zsh read a command without user settings. An alias, a function or an option set in the user's shell start-up files, or an exported `CDPATH`, can still change what a listed name does.
- `agi run products list` and the `agi run prd` commands run the CLI start-up, which re-applies the saved configuration once after a package-manager upgrade, so the first such call after an upgrade can write the installed files. `agi catalog`, `agi guide`, `run query` and `run plan` skip it.
- Build tools and scripts are not on the list, so they cannot run at all.
- Unexpected hook input, or an error outside a rule, lets the call through: the guard never breaks a session and always exits 0.

## Tests

- `testdata/hooks/planning-guard.json` is the frozen parity suite recorded from the TypeScript guard. `testdata/hooks/planning-guard-overrides.json` lists the recorded cases whose result changed with the allow-list or the grammar, each with the new detail and the reason; the tests expect the override and fail if a case does not exist or its recorded result already was that.
- `TestGrammarMatchesShell` runs hundreds of random commands of [the allowed forms](#allowed-command-forms) in bash, and in zsh when it is installed, and compares the arguments they pass and the files their redirects write with the ones the guard judges.
- `TestEverydayCommands` lists commands planning needs, which must pass, and `TestKnownHoles` the holes that led to the grammar, which must not.
- `testdata/hooks/planning-guard-allowlist.json` is a Go-only probe suite (one case per probe above, allowed and denied), replayed by `TestAllowListProbes` in `internal/hooks/planningguard`.

## Disable it

Uninstall the `planning` item (`agent-config uninstall`, or remove it with `agent-config install` choices); the hook entry in Claude's `settings.json` goes with it. The planning skill keeps its text rule.
