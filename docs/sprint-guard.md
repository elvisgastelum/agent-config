# sprint-guard

`agi run hook sprint-guard` is a Claude Code PreToolUse hook that holds a `/sprint` run to writing the sprint pages, the roadmap and the PRDs of the team's [plan repo](plan-repo.md). It is a copy of [prd-guard.md](prd-guard.md) with a different boundary, and reuses planning-guard's file, shell, sub-agent and T3 Code checks. It is Go only: there is no TypeScript counterpart.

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

The plan repo is the one that the last commit of the code repo names in `.plans/settings.json`. A repository that is not
connected has no page a run may write, so every write is denied. The guard does not read `products.json`.

- File writes (`Write`, `Edit`, `MultiEdit`, `NotebookEdit`) to a `.md` file (any letter case) that exists, in agi's clone:
  - a sprint page (`sprint-*.md`) or `roadmap.md`, in any letter case, directly in `sprints/`. `sprint-.md`, `sprint.md`, `notes.md` and `sub/sprint-2026-07.md` are denied;
  - a PRD, directly in `prds/<product>/` for a product of [`plan-repo.json`](plan-repo-reference.md#settings-file), with a name that does not start with a dot.
- A new sprint page is made with `agi run sprint new`, a new roadmap with `agi run sprint roadmap` and a new PRD in a `/prd` session.
- `agi run sprint new`, `roadmap`, `take`, `drop` and `remove` (also as `agent-config`), without options.
- Read-only forms: [`guide`](guide.md), with the words of any page, `run find <id> [--json]`, `run products list [--json]`, `run company show [--json]`, `run sprint next [--json]`, `run sprint backlog [--json]`, `run sprint tally [<label>] [--json]` and `run prd id`, `run prd find`, `run prd check` and `run prd scan`, plus a plain `--help` or `-h` call: the option stands before a `--`, every word is made of letters, digits, `_`, `.` and `-`, and none is `delegate`, `plan`, `query`, `hook` or `statusline`, which could run and take `--help` as a value or an operand. `query` and `plan` are denied: only `/planning` runs them.
- Read forms of git, as in [prd-guard](prd-guard.md#what-it-allows).
- Every tool the planning guard does not guard.

agi commits and pushes the pages by itself, so `/sprint` runs no git command that writes.

### Git under .plans/

Git runs nowhere inside a `.plans/` folder (any letter case, also through a symlink) and in no folder the guard cannot tell: `/planning` may write any file there, so an earlier planning run in the same session could have left a repository whose config runs commands.

### Bash allow-list

A Bash command must have one of the [allowed command forms](planning-guard.md#allowed-command-forms), the same as while planning: plain or wholly quoted words, joined by `&&` or `|`. A command may write no file, by a redirect either.

In those forms, a simple command may be named only `cd`, `git`, `agent-config`, `agi`, `pwd`, `ls`, `cat`, `head`, `tail`, `wc`, `grep`, `find`, `echo`, `printf` or `test` (lower case, `.exe` trimmed). There is no `mkdir`, `mv`, `cp`, `rm` or `touch`: a `/sprint` run changes its files with the Write and Edit tools and makes them with agi.

Everything else is denied with `the command <name> is not on the /sprint allow-list: ...`, and the same classes of command as in prd-guard are denied: interpreters, shells and wrappers, commands run by path, `find` with `-exec`, `-execdir`, `-ok`, `-okdir`, `-delete`, `-fprint`, `-fprint0`, `-fprintf` or `-fls`, `printf -v`, and git read forms that write files or run commands (`--output`, `git grep -O`, `--open-files-in-pager`).

## What it denies

Everything else is refused, with a reason that names what was refused:

- a write to any other file, and a file write to a page or a PRD that does not exist;
- every shell write;
- every git call that is no read, and every git call in a folder inside `.plans/` or in one the guard cannot tell;
- `agi run sprint new`, `roadmap`, `take`, `drop` and `remove`, and writes to pages and PRDs, when the plan repo is not the one the last commit names, and writes to `.plans/settings.json`;
- any other `agent-config` command;
- a command in any form other than the [allowed ones](planning-guard.md#allowed-command-forms);
- sub-agents that can write (`general-purpose`, `ladder-edit-*`, `ladder-orchestrator`, or no `subagent_type`) and the T3 Code tools that start work in another thread, worktree or schedule.
- the tools of agi's own [MCP server](plan-repo-agents.md#the-mcp-server) that write, which are all but `inbox` and `next`.

A denied call returns a PreToolUse deny decision whose reason starts with `This session is running /sprint:` and ends with how to leave the run.

Unexpected hook input, or an error outside a rule, lets the call through: the guard never breaks a session and always exits 0.

## Disable it

Uninstall the `sprint` item (`agent-config uninstall`, or remove it with `agent-config install` choices); the hook entry in Claude's `settings.json` and the `/sprint` action go with it.

## Tests

`testdata/hooks/sprint-guard.json` is a Go-only fixture suite replayed through `agi run hook sprint-guard` by `internal/cli/hook_sprintguard_test.go`: each case checks the exact decision and reason in a sandbox with a repository connected to a plan repo, a plain repository and a repository connected to another plan repo. Unit tests are in `internal/hooks/sprintguard/sprintguard_test.go`, and the hook entry the item installs is pinned by the golden `internal/items/sprint/testdata/claude/sprint-guard-hook.json`.
