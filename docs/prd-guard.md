# prd-guard

`agent-config hook prd-guard` (`agi hook prd-guard`) is a Claude Code PreToolUse hook that holds a `/prd` run to writing PRD files. It is modelled on planning-guard and reuses its file, shell, sub-agent and T3 Code checks with a different boundary. It is Go only: there is no TypeScript counterpart.

Claude only. Other runtimes (OpenCode, Codex, Pi) keep the text rule in the `/prd` action; no hook is installed for them.

## When it is active

The guard reads the session transcript and is active only while `/prd` is the most recently invoked action.

- The latest slash command the user typed decides: `/prd` then `/brief` is inactive, `/brief` then `/prd` is active.
- A `Skill` call of `prd` by the assistant also counts as `/prd`.
- Entries marked `isMeta` (skill expansions) are ignored.
- A `Skill` call of any other skill does not change the state, so helper skills a `/prd` run loads (for example `commit`) do not end it.
- With no `/prd` in the transcript, the guard lets every call through.

To do other work after `/prd`, start a fresh session (`/clear` or a new session) or run another slash command.

## What it allows

A product is a PRD folder when it is listed in `products.json` (`agent-config products list --json`), has a `prd_path`, and that folder is a git checkout with an `origin` remote (`git config --get remote.origin.url` prints a URL). `products.json` has no remote field, so the checkout's own remote is the check that the folder is a real, pushable PRD repository. A `products.json` that cannot be read gives no PRD folders, and everything is denied.

- File writes (`Write`, `Edit`, `MultiEdit`, `NotebookEdit`) strictly inside such a folder. The folder itself is never a write target, and neither is anything under a `.git` folder (any letter case): hooks and config there would run code or move git elsewhere.
- Shell writes (redirects and known writing commands) strictly inside such a folder.
- `git add`, `git commit` and `git push` run in such a checkout (the working directory, a `cd`, or `git -C <dir>` with a plain path).
- `git push` only to `origin`: the only options are `-u`, `--set-upstream`, `-q`, `--quiet`, `-v` and `--verbose`; the first operand must be `origin`; refspecs may not start with `+` (force) or contain `:` (delete or rename).
- Read-only `agent-config` (or `agi`) forms: `products list --json` and `prd id`, `prd find`, `prd check` and `prd scan`, plus `--help` and `-h`.
- Read forms of git: `status`, `diff`, `log`, `show`, `rev-parse`, `ls-files`, `ls-tree`, `cat-file`, `blame`, `describe`, `shortlog`, `grep`, `rev-list`, `show-ref`, `check-ignore`, `help`, `version`, `var`, and the `branch`, `tag`, `stash` and `worktree` forms the planning checks allow. `git config` passes only with read options (`--get`, `--get-all`, `--get-regexp`, `--list`, `-l`, plus `--show-origin`, `--name-only`, `-z`, `--null`, `--local`); `git remote` only bare, with `-v`, `get-url <name>` or `show [name]`.
- Every tool the planning guard does not guard.

## What it denies

Everything else the planning guard refuses, with a reason that names what was refused:

- file and shell writes outside a PRD folder, or inside a folder without an origin remote;
- `git add`, `git commit` or `git push` in a Bash command that runs anything besides `cd` and `git` (for example `agent-config prd scan a.md && git commit ...`): whatever else runs could set up git's environment (`set -a` with `read` or `printf -v`, `source`, ...), so the git write runs in a call of its own;
- `git add`, `git commit` or `git push` anywhere else, with `-c`, `--git-dir`, `--work-tree`, `--namespace`, `--config-env` or `--exec-path`, with a non-literal folder or argument, or any push other than the form above;
- every git subcommand not listed above (an allowlist): `init`, `clone`, `pull`, `fetch`, `reset`, `checkout`, `submodule`, `notes`, `gc`, `remote add` or `set-url`, `config` writes such as `core.hooksPath`, and so on; read subcommands with `-c`, `--git-dir` or the like are denied too;
- a git command with a variable or substitution among its words, such as `echo ... | xargs git -C`;
- any `agent-config` command outside the read-only forms above, also when a launcher runs it (`npx agent-config ...`, `pnpm dlx agent-config@latest ...`, `env`, `xargs`): the words after a word named `agent-config`, `agi`, `agent-config@...` or `@elvisgastelum/agent-config...` must be an allowed form;
- a command whose name comes from a variable or substitution (`a=agi; $a products add x`), which cannot be checked;
- command names are matched in lower case without `.exe`, so `Git`, `GIT` and `AGI` are checked like `git` and `agi`; `node .../agi.js` and any word holding `elvisgastelum/agent-config` (the npm package or Go module path) count as agent-config too;
- any Bash command that uses `$'...'` quoting (it can spell any name by code), mentions `HOME=` or `XDG_`, or has a word with a `$` before its first `=` (a variable-built assignment name such as `${G}T_DIR=x`);
- any Bash command that mentions `GIT_*` after quotes and backslashes are removed (`GI"T_DIR"=x` counts), and `export`, `declare`, `typeset`, `readonly` or `local` with a variable, `GIT_*`, `HOME` or `XDG_*` argument (an assignment like `GIT_DIR=x git commit` would point git at other state);
- sub-agents that can write (`general-purpose`, `ladder-edit-*`, `ladder-orchestrator`, or no `subagent_type`) and the T3 Code tools that start work in another thread, worktree or schedule.

A denied call returns a PreToolUse deny decision whose reason starts with `This session is running /prd:` and ends with how to leave the run.

Unexpected hook input, or an error outside a rule, lets the call through: the guard never breaks a session and always exits 0.

## Disable it

Uninstall the `prd` item (`agent-config uninstall`, or remove it with `agent-config install` choices); the hook entry in Claude's `settings.json` goes with it. The `/prd` action itself keeps its text rule.

## Tests

`testdata/hooks/prd-guard.json` is a Go-only fixture suite replayed through `agi hook prd-guard` by `internal/cli/hook_prdguard_test.go`: each case builds sandbox repositories (with or without an origin remote), a `products.json` and a transcript, then checks the exact decision and reason.
