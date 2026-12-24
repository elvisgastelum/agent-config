# sprint-guard

`agent-config hook sprint-guard` (`agi hook sprint-guard`) is a Claude Code PreToolUse hook that holds a `/sprint` run to writing the sprint pages, the roadmap and the PRD frontmatter. It is a copy of [prd-guard.md](prd-guard.md) with a different boundary, and reuses planning-guard's file, shell, sub-agent and T3 Code checks. It is Go only: there is no TypeScript counterpart.

Claude only. The `sprint` item installs it; other runtimes (OpenCode, Codex, Pi) keep the text rule in the `/sprint` action, and no hook is installed for them.

## When it is active

The guard reads the session transcript and is active only while `/sprint` is the most recently invoked action.

- The latest slash command the user typed decides: `/sprint` then `/prd` is inactive, `/prd` then `/sprint` is active.
- Built-in maintenance commands do not count as an action, so `/sprint` then `/compact` stays active. They are `/add-dir`, `/agents`, `/bug`, `/clear`, `/compact`, `/config`, `/context`, `/cost`, `/doctor`, `/exit`, `/export`, `/feedback`, `/help`, `/hooks`, `/ide`, `/login`, `/logout`, `/mcp`, `/memory`, `/model`, `/output-style`, `/permissions`, `/privacy-settings`, `/release-notes`, `/resume`, `/rewind`, `/status`, `/statusline`, `/terminal-setup`, `/theme`, `/todos`, `/usage` and `/vim`. Any other slash command ends the run.
- Only the command the user typed counts: the first command tag of a user entry that opens with the command envelope (`<command-message>` or `<command-name>`). A command tag inside other text (a task notification, command output, or another command's arguments) changes nothing, because the model can control that text.
- A `Skill` call by the assistant never turns the guard on or off, `sprint` included: only the user starts a `/sprint` run. During a `/planning` run, a `sprint` Skill call leaves this guard off and planning-guard on; a `/sprint` the user types turns this guard on and ends the planning run ([planning-guard's end rule](planning-guard.md#when-it-is-active)), so planning-guard turns off.
- Entries marked `isMeta` (skill expansions) or `isCompactSummary` (the summary `/compact` writes) are ignored.
- With no `/sprint` in the transcript, the guard lets every call through.

To do other work after `/sprint`, start a fresh session (`/clear` or a new session) or run another slash command that is not a maintenance command.

## What it allows

The guard reads `products.json` (`agent-config company show --json`, `agent-config products list --json`). A folder qualifies when it is the `company.path` or a product's `prd_path` and is a git checkout with an `origin` remote (`git config --get remote.origin.url` prints a URL). A `products.json` that cannot be read gives no folders, and everything is denied.

- File writes (`Write`, `Edit`, `MultiEdit`, `NotebookEdit`) to the sprint pages (`sprint-*.md`) and `roadmap.md` directly in `company.path`, in any letter case and not in sub-folders (`sprint-.md`, `sprint.md`, `notes.md` and `sub/sprint-2026-07.md` are denied), and to `.md` files strictly inside a product's `prd_path` (the PRD frontmatter). The folders themselves are never a write target, and neither is anything under a `.git` folder (any letter case).
- Shell writes (redirects and known writing commands) to the same files.
- `git add` and `git commit` run in the company checkout or a PRD checkout (the working directory, a `cd`, or `git -C <dir>` with a plain path); `git push` too, under the push rule below.
- `git push` only to `origin`, with the same rules as prd-guard: the only options are `-u`, `--set-upstream`, `-q`, `--quiet`, `-v` and `--verbose`; `origin` must be written as the first operand (a bare `git push` or `git push -u` is denied); refspecs may not start with `+` (force) or contain `:` (delete or rename).
- Read-only `agent-config` (or `agi`) forms: `products list [--json]`, `company show [--json]`, `sprint next [--json]`, `sprint tally [--json]` and `prd id`, `prd find`, `prd check` and `prd scan`, plus a plain `--help` or `-h` call: the option stands before a `--`, every word is made of letters, digits, `_`, `.` and `-`, and none is `delegate`, `plan`, `query`, `hook` or `statusline`, which could run and take `--help` as a value or an operand. `query` and `plan` are denied: only `/planning` runs them.
- Read forms of git, as in prd-guard (`status`, `diff`, `log`, `show`, ... , read-only `git config` and `git remote`).
- Every tool the planning guard does not guard.

If `company.path` is nested in a `prd_path` (or the reverse), either rule may allow a write: a file that is a sprint page of the company folder or a `.md` file of a PRD folder passes.

### Push rule

`git push` (always `git push origin ...` without force or delete, as above) is allowed only when:

- `company.remote` is set in `products.json`. An unset `company.remote` denies every push, PRD pushes included (fail closed);
- every folder that owns the checkout has its remote. The owner is the folder (company or PRD) that is the deepest holding the repository root; when several share it, every one must pass. The company checkout needs `company.remote`, a PRD checkout the product's `prd_remote`;
- every push URL of `origin`, as `git remote get-url --push --all origin` reports it (`pushurl` and `insteadOf` rewrites applied), equals that remote by the comparison rules of [Remote URL comparison](products.md#remote-url-comparison).

An unset `company.remote` denies the push and says how to set it:

```
git push needs company.remote in products.json, and it is not set: the user sets remote in the company block of products.json (see docs/products.md).
```

A push from the company checkout whose push URL does not equal `company.remote` is denied:

```
git push goes only to company.remote (<company.remote>), and origin pushes to <origin host/path or "an unsupported URL">: the user fixes the origin remote or company.remote (see docs/products.md).
```

An unset `prd_remote` denies a push from a PRD checkout:

```
git push needs the prd_remote of product <id> in products.json, and it is not set: the user sets it with agent-config products set <id> --prd-remote <url> (see docs/products.md).
```

A PRD checkout push URL that does not equal `prd_remote` is denied:

```
git push goes only to the prd_remote of product <id> (<prd_remote>), and origin pushes to <origin host/path or "an unsupported URL">: the user fixes the origin remote or prd_remote (see docs/products.md).
```

`origin` is shown as `host/path` (its key), never as the raw URL, so credentials never reach the transcript. It is `an unsupported URL` when the URL has no such form, or when `git remote get-url --push --all origin` fails or prints nothing. File writes, `git add` and `git commit` still need only an `origin` remote.

### Bash allow-list

Bash is an allow-list: a simple command may be named only `cd`, `git`, `agent-config`, `agi`, `pwd`, `ls`, `cat`, `head`, `tail`, `wc`, `grep`, `find`, `echo`, `printf`, `test` or `[` (lower case, `.exe` trimmed). Unlike `/prd` there is no `mkdir`, `mv`, `cp`, `rm` or `touch`: a `/sprint` run writes its files with the Write and Edit tools.

Everything else is denied with `the command <name> is not on the /sprint allow-list: ...`, and the same classes of command as in prd-guard are denied: interpreters, shells and wrappers, commands run by path, assignments in command position (`PATH=` anywhere), `find` with `-exec`, `-execdir`, `-ok`, `-okdir`, `-delete`, `-fprint`, `-fprint0`, `-fprintf` or `-fls`, `printf -v`, and git read forms that write files or run commands (`--output`, `git grep -O`, `--open-files-in-pager`).

## What it denies

Everything else the planning guard refuses, with a reason that names what was refused:

- file and shell writes outside the files above, or inside a folder without an origin remote;
- `git add`, `git commit` or `git push` in a Bash command that runs anything besides `cd` and `git`: the git write runs in a call of its own;
- `git add`, `git commit` or `git push` anywhere else, with `-c`, `--git-dir`, `--work-tree`, `--namespace`, `--config-env` or `--exec-path`, with a non-literal folder or argument, or any push other than the form above;
- every git subcommand not on the read list: `init`, `clone`, `pull`, `fetch`, `reset`, `checkout`, `submodule`, `remote add` or `set-url`, `config` writes, and so on;
- any `agent-config` command outside the read-only forms above;
- `$"..."` quoting, and a heredoc or here-string whose end the guard and the shell could read differently (see [planning-guard.md](planning-guard.md#bash-allow-list));
- a `>&` or `<&` redirect with anything glued to the descriptor (`>&2/path`, which the shell reads as a file), a `>&` whose file name is not one plain unquoted word (`>&'$(cmd)'` runs `cmd` in older bash), and, in a command that also holds a `cd`, a substitution that would write to a relative path (see [planning-guard.md](planning-guard.md#bash-allow-list));
- the redirect, end-of-command and function forms the shells read differently from the guard: `>|` and `>!`, a word such as `12`, `"2"` or `{name}` touching a redirect, a backslash at the end of the command, and function definitions (`ls () (...)`, `function ls {...}`) (see [planning-guard.md](planning-guard.md#bash-allow-list));
- a command whose name comes from a variable or substitution;
- any Bash command that uses `$'...'` quoting, mentions `HOME=`, `XDG_` or `GIT_*` (after quotes and backslashes are removed), or has a word with a `$` before its first `=`;
- sub-agents that can write (`general-purpose`, `ladder-edit-*`, `ladder-orchestrator`, or no `subagent_type`) and the T3 Code tools that start work in another thread, worktree or schedule.

A denied call returns a PreToolUse deny decision whose reason starts with `This session is running /sprint:` and ends with how to leave the run.

Unexpected hook input, or an error outside a rule, lets the call through: the guard never breaks a session and always exits 0.

## Disable it

Uninstall the `sprint` item (`agent-config uninstall`, or remove it with `agent-config install` choices); the hook entry in Claude's `settings.json` and the `/sprint` action go with it.

## Tests

`testdata/hooks/sprint-guard.json` is a Go-only fixture suite replayed through `agi hook sprint-guard` by `internal/cli/hook_sprintguard_test.go`: each case builds sandbox repositories (with or without an origin remote), a `products.json` and a transcript, then checks the exact decision and reason. Unit tests are in `internal/hooks/sprintguard/sprintguard_test.go`, and the hook entry the item installs is pinned by the golden `internal/items/sprint/testdata/claude/sprint-guard-hook.json`.
