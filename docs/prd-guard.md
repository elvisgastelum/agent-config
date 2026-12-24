# prd-guard

`agent-config hook prd-guard` (`agi hook prd-guard`) is a Claude Code PreToolUse hook that holds a `/prd` run to writing PRD files. It is modelled on planning-guard and reuses its file, shell, sub-agent and T3 Code checks with a different boundary. It is Go only: there is no TypeScript counterpart.

Claude only. Other runtimes (OpenCode, Codex, Pi) keep the text rule in the `/prd` action; no hook is installed for them.

## When it is active

The guard reads the session transcript and is active only while `/prd` is the most recently invoked action.

- The latest slash command the user typed decides: `/prd` then `/brief` is inactive, `/brief` then `/prd` is active.
- Built-in maintenance commands do not count as an action, so `/prd` then `/compact` stays active. They are `/add-dir`, `/agents`, `/bug`, `/clear`, `/compact`, `/config`, `/context`, `/cost`, `/doctor`, `/exit`, `/export`, `/feedback`, `/help`, `/hooks`, `/ide`, `/login`, `/logout`, `/mcp`, `/memory`, `/model`, `/output-style`, `/permissions`, `/privacy-settings`, `/release-notes`, `/resume`, `/rewind`, `/status`, `/statusline`, `/terminal-setup`, `/theme`, `/todos`, `/usage` and `/vim`. Any other slash command ends the run.
- Only the command the user typed counts: the first command tag of a user entry that opens with the command envelope (`<command-message>` or `<command-name>`). A command tag inside other text (a task notification, command output, or another command's arguments) changes nothing, because the model can control that text.
- A `Skill` call by the assistant never turns the guard on or off, `prd` included: only the user starts a `/prd` run. During a `/planning` run, a `prd` Skill call leaves this guard off and planning-guard on; a `/prd` the user types turns this guard on and ends the planning run ([planning-guard's end rule](planning-guard.md#when-it-is-active)), so planning-guard turns off.
- Entries marked `isMeta` (skill expansions) or `isCompactSummary` (the summary `/compact` writes) are ignored.
- With no `/prd` in the transcript, the guard lets every call through.

To do other work after `/prd`, start a fresh session (`/clear` or a new session) or run another slash command that is not a maintenance command. `/clear` ends the run because it starts a new transcript, not because it counts as an action.

## What it allows

A product is a PRD folder when it is listed in `products.json` (`agent-config products list --json`), has a `prd_path`, and that folder is a git checkout with an `origin` remote (`git config --get remote.origin.url` prints a URL). The checkout's own `origin` remote is the check that the folder is a real PRD repository; whether it may be pushed to is decided by the product's `prd_remote` (see the push rule below). A `products.json` that cannot be read gives no PRD folders, and everything is denied.

- File writes (`Write`, `Edit`, `MultiEdit`, `NotebookEdit`) strictly inside such a folder. The folder itself is never a write target, and neither is anything under a `.git` folder (any letter case): hooks and config there would run code or move git elsewhere.
- Shell writes (redirects and known writing commands) strictly inside such a folder.
- `git add` and `git commit` run in such a checkout (the working directory, a `cd`, or `git -C <dir>` with a plain path); `git push` too, under the push rule below.
- `git push` only to `origin`: the only options are `-u`, `--set-upstream`, `-q`, `--quiet`, `-v` and `--verbose`; `origin` must be written as the first operand (a bare `git push` or `git push -u` is denied); refspecs may not start with `+` (force) or contain `:` (delete or rename).
- Read-only `agent-config` (or `agi`) forms: `products list --json` and `prd id`, `prd find`, `prd check` and `prd scan`, plus a plain `--help` or `-h` call: the option stands before a `--`, every word is made of letters, digits, `_`, `.` and `-`, and none is `delegate`, `plan`, `query`, `hook` or `statusline`, which could run and take `--help` as a value or an operand. `query` and `plan` are denied: only `/planning` runs them.
- Read forms of git: `status`, `diff`, `log`, `show`, `rev-parse`, `ls-files`, `ls-tree`, `cat-file`, `blame`, `describe`, `shortlog`, `grep`, `rev-list`, `show-ref`, `check-ignore`, `help`, `version`, `var`, and the `branch`, `tag`, `stash` and `worktree` forms the planning checks allow. `git config` passes only with read options (`--get`, `--get-all`, `--get-regexp`, `--list`, `-l`, plus `--show-origin`, `--name-only`, `-z`, `--null`, `--local`); `git remote` only bare, with `-v`, `get-url <name>` or `show [name]`.
- Every tool the planning guard does not guard.

### Push rule

`git push` (always `git push origin ...` without force or delete, as above) is allowed only when:

- the product that owns the checkout has `prd_remote` set in `products.json`. The owner is the product whose `prd_path` is the deepest folder holding the repository root; when several products share that folder, every one of them must pass;
- every push URL of `origin`, as `git remote get-url --push --all origin` reports it (`pushurl` and `insteadOf` rewrites applied), equals `prd_remote` by the comparison rules of [Remote URL comparison](products.md#remote-url-comparison): `https://gitlab.com/gueyp/yoomi/prds` equals `git@gitlab.com:gueyp/yoomi/prds.git`.

An unset `prd_remote` denies the push and says how to set it:

```
git push needs the prd_remote of product <id> in products.json, and it is not set: the user sets it with agent-config products set <id> --prd-remote <url> (see docs/products.md).
```

A push URL that does not equal `prd_remote` denies it:

```
git push goes only to the prd_remote of product <id> (<prd_remote>), and origin pushes to <origin host/path or "an unsupported URL">: the user fixes the origin remote or prd_remote (see docs/products.md).
```

`origin` is shown as `host/path` (its key), never as the raw URL, so credentials never reach the transcript. It is `an unsupported URL` when the URL has no such form, or when `git remote get-url --push --all origin` fails or prints nothing. File writes, `git add` and `git commit` are unchanged: they still need only an `origin` remote.

### Bash allow-list

Bash is an allow-list: a simple command may be named only `cd`, `git`, `agent-config`, `agi`, `pwd`, `ls`, `cat`, `head`, `tail`, `wc`, `grep`, `find`, `mkdir`, `mv`, `cp`, `rm`, `touch`, `echo`, `printf`, `test` or `[` (lower case, `.exe` trimmed). Each keeps the path rules above: writes only strictly inside a PRD folder, redirects checked, nothing under `.git`.

Everything else is denied with `the command <name> is not on the /prd allow-list: ...`:

- interpreters and shells (`python3`, `node`, `perl`, `bash`, `sh`, ...) run code the guard cannot read;
- `sed` and `awk` (`sed -i`, `w` commands, `system()`), `tar`, `make`, `ssh`, `scp`, `rsync`, `curl`, `wget`, `xargs`, `eval`, `source`, `.`, `export`, `declare`, `alias`, `hash`, `builtin`, `npx` and `pnpm` launchers, and every wrapper (`env`, `sudo`, `exec`, `command`, `nohup`, `time`, ...) can write elsewhere or run another program;
- commands run by path (`./x.sh`, `/usr/bin/git`, `dir/x`): the file behind the path cannot be checked, so name the allow-listed command instead;
- an assignment in command position, standalone or before a command (`FOO=1 ls`, `PATH=dir:$PATH git push origin`, `PATH+=...`): it can change which program a name runs. Any `PATH=` or `PATH+=` anywhere in the command is denied too (this includes `MANPATH=` and `GOPATH=`);
- `find` with `-exec`, `-execdir`, `-ok`, `-okdir`, `-delete`, `-fprint`, `-fprint0`, `-fprintf` or `-fls`; `printf -v` (it sets a variable);
- git read forms that write files or run commands: any `--output` option (git log, diff and show write the file it names; abbreviations such as `--outp` count), and for `git grep` `-O` (also inside a cluster such as `-nOless`) and `--open-files-in-pager`;
- brace groups and `case` statements may be denied: every word inside them can start a command, so each word is checked as a command name.

## What it denies

Everything else the planning guard refuses, with a reason that names what was refused:

- file and shell writes outside a PRD folder, or inside a folder without an origin remote;
- `git add`, `git commit` or `git push` in a Bash command that runs anything besides `cd` and `git` (for example `agent-config prd scan a.md && git commit ...`): whatever else runs could set up git's environment (`set -a` with `read` or `printf -v`, `source`, ...), so the git write runs in a call of its own;
- `git add`, `git commit` or `git push` anywhere else, with `-c`, `--git-dir`, `--work-tree`, `--namespace`, `--config-env` or `--exec-path`, with a non-literal folder or argument, or any push other than the form above;
- every git subcommand not listed above (an allowlist): `init`, `clone`, `pull`, `fetch`, `reset`, `checkout`, `submodule`, `notes`, `gc`, `remote add` or `set-url`, `config` writes such as `core.hooksPath`, and so on; read subcommands with `-c`, `--git-dir` or the like are denied too;
- a git command with a variable or substitution among its words, such as `echo ... | xargs git -C`;
- any `agent-config` command outside the read-only forms above (launchers such as `npx` and `pnpm`, and wrappers such as `env` and `xargs`, are not on the Bash allow-list);
- `$"..."` quoting, and a heredoc or here-string whose end the guard and the shell could read differently (see [planning-guard.md](planning-guard.md#bash-allow-list));
- a `>&` or `<&` redirect with anything glued to the descriptor (`>&2/path`, which the shell reads as a file), a `>&` whose file name is not one plain unquoted word (`>&'$(cmd)'` runs `cmd` in older bash), and, in a command that also holds a `cd`, a substitution that would write to a relative path (see [planning-guard.md](planning-guard.md#bash-allow-list));
- the redirect, end-of-command and function forms the shells read differently from the guard: `>|` and `>!`, a word such as `12`, `"2"` or `{name}` touching a redirect, a backslash at the end of the command, and function definitions (`ls () (...)`, `function ls {...}`) (see [planning-guard.md](planning-guard.md#bash-allow-list));
- a command whose name comes from a variable or substitution (`a=agi; $a products add x`), which cannot be checked;
- command names are matched in lower case without `.exe`, so `Git`, `GIT` and `AGI` are checked like `git` and `agi`;
- any Bash command that uses `$'...'` quoting (it can spell any name by code), mentions `HOME=` or `XDG_`, or has a word with a `$` before its first `=` (a variable-built assignment name such as `${G}T_DIR=x`);
- any Bash command that mentions `GIT_*` after quotes and backslashes are removed (`GI"T_DIR"=x` counts; an assignment like `GIT_DIR=x git commit` would point git at other state);
- sub-agents that can write (`general-purpose`, `ladder-edit-*`, `ladder-orchestrator`, or no `subagent_type`) and the T3 Code tools that start work in another thread, worktree or schedule.

A denied call returns a PreToolUse deny decision whose reason starts with `This session is running /prd:` and ends with how to leave the run.

Unexpected hook input, or an error outside a rule, lets the call through: the guard never breaks a session and always exits 0.

## Disable it

Uninstall the `prd` item (`agent-config uninstall`, or remove it with `agent-config install` choices); the hook entry in Claude's `settings.json` and the `/prd` action go with it.

`cp` and `mv` may not use `-t` or `--target-directory` (in any abbreviation or glued form): name the destination as the last operand. For `cp`, `mv`, `rm`, `touch` and `mkdir`, every word after a `--` is a write target and is path-checked against the PRD folders.

A shell comment (an unquoted `#` at the start of a word) is denied, as in the planning guard: a quote inside one would hide the commands after it. So are, on the text both as written and with line continuations joined (a backslash-newline joins only outside single quotes and when the backslash is not itself escaped), `$'...'` quoting, `$[...]` and `$((...))`, `${...}` other than `${NAME}`, zsh parameter flags, subscripts and history modifiers (`$~NAME`, `$NAME[...]`, `$?[...]`, `$NAME:F:expr:`), which zsh evaluates as arithmetic, `=word`, and an unquoted `(` glued to the text before it (glob qualifiers such as `*(e:cmd:)`, `=(cmd)`, function definitions), and the zsh loop short forms `for x (a) cmd` and `for x a b cmd`. Loop variables must be lower-case names that do not end in `path`. The planning guard runs the same checks; prd-guard runs them in `planningguard.StrictPre` and `planningguard.LoopHeadDetail`.

`cp` may not use `-s`, `-l`, `--symbolic-link` or `--link`: a link could send a later write outside the PRD folder. `printf`, `test` and `[` follow the planning guard's arithmetic rules (see [planning-guard.md](planning-guard.md)): `printf` formats use only `%s`, `%b`, `%c`, `%q` and `%%`, and `test` and `[` may not use `-eq`, `-ne`, `-lt`, `-le`, `-gt`, `-ge`, `-t` or `-v` or carry `$(`, a backquote or `[` in an argument, because zsh evaluates those operands as arithmetic, which can run commands.

## Tests

`testdata/hooks/prd-guard.json` is a Go-only fixture suite replayed through `agi hook prd-guard` by `internal/cli/hook_prdguard_test.go`: each case builds sandbox repositories (with or without an origin remote), a `products.json` and a transcript, then checks the exact decision and reason.
