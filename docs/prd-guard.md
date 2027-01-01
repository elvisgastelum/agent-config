# prd-guard

`agi run hook prd-guard` is a Claude Code PreToolUse hook that holds a `/prd` run to writing the PRDs of the team's [plan repo](plan-repo.md#prds). It is modelled on planning-guard and reuses its file, shell, sub-agent and T3 Code checks with a different boundary. It is Go only: there is no TypeScript counterpart.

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

The PRD folders are `prds/<product>/` in agi's clone of the plan repo, for each product of its
[`plan-repo.json`](plan-repo-reference.md#settings-file). The plan repo is the one that the last commit of the code repo names in
`.plans/settings.json`. A repository that is not connected has no PRD folder, so every write is denied.

- File writes (`Write`, `Edit`, `MultiEdit`, `NotebookEdit`) to a `.md` file (any letter case) that exists, directly in a PRD folder, and whose name does not start with a dot. A new PRD is made with `agi run prd new`.
- `agi run prd new` and `agi run prd remove` (also as `agent-config`), without options.
- Read-only forms: [`guide`](guide.md), with the words of any page, `run find`, `run products list`, `run prd id`, `run prd find`, `run prd check` and `run prd scan`, plus a plain `--help` or `-h` call: the option stands before a `--`, every word is made of letters, digits, `_`, `.` and `-`, and none is `delegate`, `plan`, `query`, `hook` or `statusline`. `query` and `plan` are denied: only `/planning` runs them.
- Read forms of git: `status`, `diff`, `log`, `show`, `rev-parse`, `ls-files`, `ls-tree`, `cat-file`, `blame`, `describe`, `shortlog`, `grep`, `rev-list`, `show-ref`, `check-ignore`, `version`, `var`, and the `branch`, `tag`, `stash` and `worktree` forms the planning checks allow. `git config` passes only with read options; `git remote` only bare, with `-v`, `get-url <name>` or `show [name]`.
- Every tool the planning guard does not guard.

agi commits and pushes the PRDs by itself, so `/prd` runs no git command that writes.

### Git under .plans/

Git runs nowhere inside a `.plans/` folder (any letter case, also through a symlink) and in no folder the guard cannot tell: `/planning` may write any file there, so an earlier planning run in the same session could have left a repository whose config runs commands. The sprint guard and the planning guard refuse git there too.

### Bash allow-list

A Bash command must have one of the [allowed command forms](planning-guard.md#allowed-command-forms), the same as while planning: plain or wholly quoted words, joined by `&&` or `|`. A command may write no file, by a redirect either.

In those forms, a simple command may be named only `cd`, `git`, `agent-config`, `agi`, `pwd`, `ls`, `cat`, `head`, `tail`, `wc`, `grep`, `find`, `echo`, `printf` or `test` (lower case, `.exe` trimmed). Everything else is denied with `the command <name> is not on the /prd allow-list: ...`:

- interpreters and shells run code the guard cannot read;
- `sed`, `awk`, `mkdir`, `mv`, `cp`, `rm`, `touch`, `tar`, `make`, `ssh`, `curl`, `xargs`, `eval`, wrappers such as `env` and `sudo`, and launchers such as `npx` can write files or run another program;
- commands run by path (`./x.sh`, `/usr/bin/git`);
- `find` with `-exec`, `-execdir`, `-ok`, `-okdir`, `-delete`, `-fprint`, `-fprint0`, `-fprintf` or `-fls`; `printf -v`;
- git read forms that write files or run commands: any `--output` option, and for `git grep` `-O` and `--open-files-in-pager`.

`printf` and `test` follow the [limits of the planning guard](planning-guard.md#bash-allow-list).

## What it denies

Everything else is refused, with a reason that names what was refused:

- a write to any other file, and a file write to a PRD that does not exist;
- every shell write;
- every git call that is no read, and every git call in a folder inside `.plans/` or in one the guard cannot tell;
- `agi run prd new` and `remove`, and writes to a PRD, when the plan repo is not the one the last commit names, and writes to `.plans/settings.json`;
- any other `agent-config` command;
- a command in any form other than the [allowed ones](planning-guard.md#allowed-command-forms);
- sub-agents that can write (`general-purpose`, `ladder-edit-*`, `ladder-orchestrator`, or no `subagent_type`) and the T3 Code tools that start work in another thread, worktree or schedule.
- the tools of agi's own [MCP server](plan-repo-agents.md#the-mcp-server) that write, which are all but `inbox` and `next`.

A denied call returns a PreToolUse deny decision whose reason starts with `This session is running /prd:` and ends with how to leave the run.

Unexpected hook input, or an error outside a rule, lets the call through: the guard never breaks a session and always exits 0.

## Disable it

Uninstall the `prd` item (`agent-config uninstall`, or remove it with `agent-config install` choices); the hook entry in Claude's `settings.json` and the `/prd` action go with it.

## Tests

`testdata/hooks/prd-guard.json` is a Go-only fixture suite replayed through `agi run hook prd-guard` by `internal/cli/hook_prdguard_test.go`: each case checks the exact decision and reason.
