# prd-guard

`agi run hook prd-guard` is a Claude Code PreToolUse hook that holds a `/prd` run to writing PRD files. It is modelled on planning-guard and reuses its file, shell, sub-agent and T3 Code checks with a different boundary. It is Go only: there is no TypeScript counterpart.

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

A product is a PRD folder when it is listed in `products.json` (`agi run products list --json`), has a `prd_path`, and that folder is a git checkout with an `origin` remote (`git config --get remote.origin.url` prints a URL). The checkout's own `origin` remote is the check that the folder is a real PRD repository; whether it may be pushed to is decided by the product's `prd_remote` (see the push rule below). A `products.json` that cannot be read gives no PRD folders, and everything is denied.

- File writes (`Write`, `Edit`, `MultiEdit`, `NotebookEdit`) to `.md` files (any letter case) strictly inside such a folder, in sub-folders too. The folder itself is never a write target, and neither is anything under a `.git` folder (any letter case): hooks and config there would run code or move git elsewhere.
- Shell writes (redirects and known writing commands) to the same `.md` files. Every name `cp`, `mv`, `rm`, `touch` and `mkdir` take must end in `.md` and may not be an existing folder, so `cp a.md b.md` passes and `cp a.md docs`, `mkdir docs`, `rm -r docs` and `cp -r old.md new.md` with a folder `old.md` are denied. The Write tool makes the sub-folder of a new file by itself.
- `git add` and `git commit` run in such a checkout (the working directory, a `cd`, or `git -C <dir>` with a plain path); `git push` too, under the push rule below.
- `git push` only to `origin`: the only options are `-u`, `--set-upstream`, `-q`, `--quiet`, `-v` and `--verbose`; `origin` must be written as the first operand (a bare `git push` or `git push -u` is denied); refspecs may not start with `+` (force) or contain `:` (delete or rename).
- Read-only `agent-config` (or `agi`) forms: [`guide`](guide.md), with the words of any page, `run products list --json` and `run prd id`, `run prd find`, `run prd check` and `run prd scan`, plus a plain `--help` or `-h` call: the option stands before a `--`, every word is made of letters, digits, `_`, `.` and `-`, and none is `delegate`, `plan`, `query`, `hook` or `statusline`, which could run and take `--help` as a value or an operand. `query` and `plan` are denied: only `/planning` runs them.
- Read forms of git: `status`, `diff`, `log`, `show`, `rev-parse`, `ls-files`, `ls-tree`, `cat-file`, `blame`, `describe`, `shortlog`, `grep`, `rev-list`, `show-ref`, `check-ignore`, `version`, `var`, and the `branch`, `tag`, `stash` and `worktree` forms the planning checks allow. `git config` passes only with read options (`--get`, `--get-all`, `--get-regexp`, `--list`, `-l`, plus `--show-origin`, `--name-only`, `-z`, `--null`, `--local`); `git remote` only bare, with `-v`, `get-url <name>` or `show [name]`.
- Every tool the planning guard does not guard.

### Why only .md files

A PRD is one `.md` file, and `agi run prd id` and `agi run prd find` read only `.md` files, so a run needs no other name. Other names are dangerous: a folder that holds `HEAD`, `objects/` and `refs/` is a bare repository to git, and a `git status` or `git diff` in it runs the programs its `config` names, such as `core.fsmonitor`. With only `.md` names a run cannot make such a folder, and since it cannot copy or move a folder, not even one named `x.md`, it cannot bring one that is already there, for example under `.plans/`, to another place. For a symlink, both its own name and the file it leads to must end in `.md`.

The sprint guard has the same limit. The planning guard lets a run write other files under `.plans/`, so all three guards refuse git there (see [Git under .plans/](#git-under-plans)).

### Git under .plans/

Git runs nowhere inside a `.plans/` folder (any letter case, also through a symlink) and in no folder the guard cannot tell: `/planning` may write any file there, so an earlier planning run in the same session could have left a repository whose config runs commands. A `prd_path` that itself lies under a `.plans/` folder therefore takes file writes but no git call, so its PRDs can be neither committed nor pushed: keep the checkout outside `.plans/`.

### Push rule

`git push` (always `git push origin ...` without force or delete, as above) is allowed only when:

- the product that owns the checkout has `prd_remote` set in `products.json`. The owner is the product whose `prd_path` is the deepest folder holding the repository root; when several products share that folder, every one of them must pass;
- every push URL of `origin`, as `git remote get-url --push --all origin` reports it (`pushurl` and `insteadOf` rewrites applied), equals `prd_remote` by the comparison rules of [Remote URL comparison](products.md#remote-url-comparison): `https://gitlab.com/gueyp/yoomi/prds` equals `git@gitlab.com:gueyp/yoomi/prds.git`.

An unset `prd_remote` denies the push and says how to set it:

```
git push needs the prd_remote of product <id> in products.json, and it is not set: the user sets it with agent-config run products set <id> --prd-remote <url> (see docs/products.md).
```

A push URL that does not equal `prd_remote` denies it:

```
git push goes only to the prd_remote of product <id> (<prd_remote>), and origin pushes to <origin host/path or "an unsupported URL">: the user fixes the origin remote or prd_remote (see docs/products.md).
```

`origin` is shown as `host/path` (its key), never as the raw URL, so credentials never reach the transcript. It is `an unsupported URL` when the URL has no such form, or when `git remote get-url --push --all origin` fails or prints nothing. File writes, `git add` and `git commit` are unchanged: they still need only an `origin` remote.

### Bash allow-list

A Bash command must have one of the [allowed command forms](planning-guard.md#allowed-command-forms), the same as while planning: plain or wholly quoted words, joined by `&&` or `|`, with `>` and `>>` redirects. Everything else is refused with the plain way to write it: `;`, `||`, variables, substitutions, heredocs, globs, loops, comments, assignments.

In those forms, a simple command may be named only `cd`, `git`, `agent-config`, `agi`, `pwd`, `ls`, `cat`, `head`, `tail`, `wc`, `grep`, `find`, `mkdir`, `mv`, `cp`, `rm`, `touch`, `echo`, `printf` or `test` (lower case, `.exe` trimmed). Each keeps the path rules above: writes only to `.md` files strictly inside a PRD folder, redirects checked, nothing under `.git`.

Everything else is denied with `the command <name> is not on the /prd allow-list: ...`:

- interpreters and shells (`python3`, `node`, `perl`, `bash`, `sh`, ...) run code the guard cannot read;
- `sed` and `awk` (`sed -i`, `w` commands, `system()`), `tar`, `make`, `ssh`, `scp`, `rsync`, `curl`, `wget`, `xargs`, `eval`, `source`, `.`, `export`, `alias`, `npx` and `pnpm` launchers, and every wrapper (`env`, `sudo`, `exec`, `command`, `nohup`, `time`, ...) can write elsewhere or run another program;
- commands run by path (`./x.sh`, `/usr/bin/git`, `dir/x`): the file behind the path cannot be checked, so name the allow-listed command instead;
- `find` with `-exec`, `-execdir`, `-ok`, `-okdir`, `-delete`, `-fprint`, `-fprint0`, `-fprintf` or `-fls`; `printf -v` (it sets a variable);
- git read forms that write files or run commands: any `--output` option (git log, diff and show write the file it names; abbreviations such as `--outp` count), and for `git grep` `-O` (also inside a cluster such as `-nOless`) and `--open-files-in-pager`.

`cp`, `mv`, `rm`, `touch` and `mkdir` take only the options the [planning guard](planning-guard.md#bash-allow-list) lists, before the file names, after a `mv` only commands that read (not `git`) may follow in the same call, and `cp -r` refuses a folder that holds a symlink. `printf` and `test` follow the [limits of the planning guard](planning-guard.md#bash-allow-list), since zsh evaluates some of their operands as arithmetic, which can run commands.

## What it denies

Everything else the planning guard refuses, with a reason that names what was refused:

- file and shell writes outside a PRD folder, inside a folder without an origin remote, or to a name that does not end in `.md`;
- `git add`, `git commit` or `git push` in a Bash command that runs anything besides `cd` and `git` (for example `agi run prd scan a.md && git commit ...`): the git write runs in a call of its own;
- `git add`, `git commit` or `git push` anywhere else, with a global option other than the [plain ones](planning-guard.md#git), or any push other than the form above;
- every git call in a folder inside `.plans/`, or in one the guard cannot tell;
- every git subcommand not listed above (an allowlist): `init`, `clone`, `pull`, `fetch`, `reset`, `checkout`, `submodule`, `notes`, `gc`, `remote add` or `set-url`, `config` writes such as `core.hooksPath`, and so on;
- any `agent-config` command outside the read-only forms above (launchers such as `npx` and `pnpm`, and wrappers such as `env` and `xargs`, are not on the Bash allow-list);
- a command in any form other than the [allowed ones](planning-guard.md#allowed-command-forms);
- sub-agents that can write (`general-purpose`, `ladder-edit-*`, `ladder-orchestrator`, or no `subagent_type`) and the T3 Code tools that start work in another thread, worktree or schedule.

A denied call returns a PreToolUse deny decision whose reason starts with `This session is running /prd:` and ends with how to leave the run.

Unexpected hook input, or an error outside a rule, lets the call through: the guard never breaks a session and always exits 0.

## Disable it

Uninstall the `prd` item (`agent-config uninstall`, or remove it with `agent-config install` choices); the hook entry in Claude's `settings.json` and the `/prd` action go with it.

## Tests

`testdata/hooks/prd-guard.json` is a Go-only fixture suite replayed through `agi run hook prd-guard` by `internal/cli/hook_prdguard_test.go`: each case builds sandbox repositories (with or without an origin remote), a `products.json` and a transcript, then checks the exact decision and reason.
