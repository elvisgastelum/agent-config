# Agents and the plan repo

How a coding agent learns what the team changed in the [plan repo](plan-repo.md), and how it writes there.
`agi install track --tracking plan-repo` installs all of it for your user.

| Part | Runtimes | What it does |
| --- | --- | --- |
| [The inbox](#the-inbox) | all | `agi run inbox` prints what is new to the session |
| [Hooks](#the-inbox-in-claude-code) | Claude Code | show the inbox without anybody asking |
| [MCP server](#the-mcp-server) | Claude Code, OpenCode, Codex, Pi | tools that read the inbox, find a free ticket, claim it and record progress |
| [Actions](#what-the-actions-do-in-a-plan-repo) | those that have the action | `/continue`, `/brief` and `/planning` follow the rules of a plan repo |

## The inbox

`agi run inbox` shows an agent session what it does not know yet about the work of its team, each thing once. It reads
the plans of the plan repo as the [sync](plan-repo.md#sync) before the command left them. No model has a part in it: fixed rules choose
the updates, and the same plans, session and cursor give the same text.

| Update, in this order | Which ones | At most |
| --- | --- | --- |
| Your claims | A [claim](plan-repo.md#claiming-a-ticket) of this session that lost, was taken over or was released by another session. Also one of your other sessions that somebody else took over or released, while somebody else has the ticket and it is not done | 5 |
| Blockers | Tickets that are not done and block one that is not done. For a ticket that this session has claimed, or a ticket of this repository that is yours (by a claim or as its `assignee`): all of them. For any other ticket of this repository: only blockers of another repository | 10 |
| No longer blocked | A blocker that this session was shown is done, or the block is gone | 5 |
| Decisions | Those whose [scope](plans.md#optional-fields) covers this repository, the newest first. Not the ones this session made, and not one that a newer decision for this repository supersedes. One that the session was shown is named again when somebody edited or deleted it, or when its scope does not cover the session any more | 10 |
| Problems | A plan that agi cannot read, or reads only in part | 3 |

A ticket without a `repo` belongs to every repository, and so does a plan without tickets. Archived and cancelled plans,
and plans in which nothing was ever for this repository or session, are left out.

**What does not fit.** One text has at most 8000 bytes. The rest waits for the next inbox, and the text says how much. Only in a
plan that the session sees for the first time, decisions that do not fit, and blockers of tickets that the session has not claimed, are
left out for good, so that a new session does not get the whole history in pieces. The text counts these too.

**Text of teammates is data.** Whoever can push to the plan repo can write any text, and an agent reads it. So agi
puts titles, topics, questions and answers in double quotes with the name of their author, on one line, and cuts them (120, 60, 200
and 400 bytes). Quotes, line breaks, `<`, `>`, backticks and characters that do not show are written as escapes, so no
text can end its quotes or look like something agi says. An id or a name that has no plain form is quoted too.

**Author mismatch.** A record names its author, and [anyone can write another name there](plans.md#who-made-a-change). agi compares it with the
author of the git commit that brought the text, and writes `AUTHOR MISMATCH` with that name when they differ. The handle
must be the git `user.name`, without regard to case, spaces and `.`, `_` and `-`, the [handle agi makes of that name](plans.md#who-made-a-change), or the part of `user.email` before the `@` (for the
private addresses of GitHub and GitLab, the user name in them). When agi flags your own records, set `git config --global
agi.actor` to a handle that fits. Whoever forges the commit too is not found: push access is trust.

**The cursor.** What a session has seen is in `inbox/` in agi's data folder, one file for each session, repository and plan repo,
never in a repository. It holds what the plans said and not which files said it, so a new clone repeats nothing, and a
change that arrives late is not missed. When the file is lost or damaged the inbox starts as for a new session, and says so. A `.context` file
beside it notes when a session [lost its context](#the-inbox-in-claude-code). A file that
was not written for 60 days may be removed. The session is the one that a [change](plans.md#who-made-a-change) records. In a
terminal without an agent there is none, so each `agi run inbox` there shows what counts now, within the same limits.

A [planning session](planning-guard.md) may run it. It exits 0, also without updates, and 2 in a repository without a plan repo.

## The inbox in Claude Code

Hooks can show a session of Claude Code its [inbox](#the-inbox) without anybody asking for it. Install them with
`agi install track --tracking plan-repo`, for your user.
They run `agi run hook inbox-...` from the settings of your user, and work in every repository that is connected to a plan
repo. In any other repository they do nothing.

When they show it is the [`inboxMode`](settings.md#inbox-mode) of your own `config.json`. No file of a repository can set it, so
nobody switches the hooks on for you.

| Mode | When a session is shown what is new to it |
| --- | --- |
| `deltas` (default) | At its start and with each prompt |
| `session-start` | At its start |
| `checkpoints` | At a checkpoint: after a claim (`agi run claim` or the `claim` tool of the [MCP server](#the-mcp-server)), after a commit, after opening a pull request (`gh`, `glab`, `tea`, or a tool of an MCP server), and when the agent stops |
| `off` | Never |

- **Checkpoints stop nothing.** Claude Code gives the agent the text together with the result of the command, so a commit is made by then. The agent reads it before it goes on, such as to a push or a pull request. A text at a stop makes the agent go on once.
- **After the context is gone.** When a session starts, is cleared or is compacted, the agent does not have the earlier texts any more. So what still counts is shown again: at once, or in `checkpoints` at the next checkpoint. A resumed or forked session has its whole conversation and gets only what is new.
- **Same cursor.** The hooks and `agi run inbox` have one cursor, so what one of them showed is not in the other. Inside T3 Code the session is the thread.
- **Sub-agents** and agents of `agi run delegate` are shown nothing, so they do not use up the updates of the session that started them.
- **Planning.** A planning, PRD or sprint session gets the text too.

**How fresh it is.** The hooks never use the network: they read what the last [sync](plan-repo.md#sync) brought to this machine. Every `agi`
command that syncs fetches, in any repository here that is connected to the same plan repo, also one of another session. A session that runs no
`agi` command gets fresh data with `agi run inbox`, which fetches first.

**They never block.** A hook always exits 0, also when `agi` is missing or too old to know it. It waits at most about 3 seconds, at the start of a session 10,
for another `agi` that uses the clone. When it fails or takes longer, your prompt goes through without a text and a later
hook shows it. The reason is on stderr, which `claude --debug` shows.

## The MCP server

`agi install mcp-server` lets an agent work on the plan repo through tools instead of commands. It adds the MCP server `agi` to the
configuration of Claude Code, OpenCode, Codex and Pi, for your user or for one repository with `--project <dir>`. The runtime starts
the server, `agi run mcp`, itself. It talks over stdin and stdout only: no port is opened, and it ends with the runtime.

| Tool that reads | What it gives |
| --- | --- |
| `inbox` | The text of [`agi run inbox`](#the-inbox), with the same cursor. An update counts as seen only once the runtime got the answer |
| `next` | Tickets that can be started now, 5 or up to 10 (`limit`), of all plans or of one (`plan`) |

| Tool that writes | What it does |
| --- | --- |
| `claim` | What [`agi run claim`](plan-repo.md#claiming-a-ticket) does for a `ticket`: claims it, takes it over (`take_over`) or gives it up (`release`) |
| `progress` | Sets the `status` of a `ticket`: `todo`, `in_progress` or `done` |
| `decide` | Records a decision in a `plan`: `topic`, `question`, `answer`, and if needed `why`, `decided_by`, `scope` and `supersedes` |
| `block` | Records that the ticket `blocked` waits until the ticket `blocker` is done. They can be of two repositories, but of one plan |

The first two push nothing and claim nothing, and say to the runtime that they only read.

**Tools that write.** They follow the rules of the commands: each change records your handle, the repository and the session, and a text that
looks like a secret is refused. Beyond that:

- `progress` refuses a ticket that somebody else has claimed, or you in another session. A ticket that nobody has claimed is fine.
- `block` refuses a loop. Two machines can still make one together; the page of the plan in `agi run plan` then shows it.
- `decide` takes a `scope` only for an epic or a ticket that the plan has. A topic has at most 100 characters, each other text 4000.
- Calling a tool again with the same input writes nothing twice, so an agent that got no answer can repeat the call.

**What the answer says.** A tool that writes fetches first, writes, and then pushes, all within the 55 seconds of a call. When the push did not work, the
change stays on this machine and the answer says so; the next `agi` command or call that can push sends it. A claim is then
`pending` and does not count yet. A claim that lost is an error that names who has the ticket. An answer that starts with `nothing was written` names the reason.

**Planning.** In a `/planning`, `/prd` or `/sprint` session of Claude Code the [guard](planning-guard.md) of that action denies every tool
of this server but `inbox` and `next`. OpenCode, Codex and Pi have no such guard: there the text of the action forbids them. After an update of
agi from a version without these tools, the next `agi` command replaces the hook entry by one with the tools in its matcher.

The [Track progress item](settings.md#the-track-progress-item) with `plan-repo` adds the same server. With both items installed there is one
entry, and it stays until both are uninstalled.

**What `next` offers.** Tickets that are not started, that nobody has claimed and that no open ticket blocks, in active plans that are written: it names the drafts it leaves out. Only
those of this repository, and those without a `repo`, which belong to every repository. Tickets assigned to you come first, then those of
nobody, then those of others; within that, by plan, in the order they were made. The answer also counts the tickets that are claimed or blocked.

**Which repository.** The one of the folder that the runtime starts the server in, which is the folder of the session. In a repository
without a plan repo every tool says that there is nothing to work on.

**Fresh data.** Each call fetches first, as the [sync](plan-repo.md#sync) before a command does, for at most `AGENT_CONFIG_SYNC_SECONDS` and never more
than 30 seconds. Calls that come together take turns, and each ends within 55 seconds. When the fetch fails or
has no time left, the answer says that it can be out of date. While a sync that was stopped has replaced only some of the files, the tools and
`agi run inbox` fail; the next sync completes them. Between calls the server holds no lock, so commands work beside it. A message of the sync for you waits for your next `agi` command.

**Which session.** The thread of T3 Code when there is one, else the session that the runtime names: Claude Code in the environment of
the server, Codex and OpenCode in each call. Pi names none, and neither do older versions of Codex and OpenCode, so the inbox there shows what
counts now each time. Claude Code keeps a running server after `/clear`, with the id of the session before, so what that one was shown is not
shown again; `agi run inbox` goes by the new session.

**When the agent calls it.** OpenCode, Codex and Pi also get a short block in their instructions file: call `inbox` at the start and before
closing a ticket, `claim` before starting on one, and no tool that writes while planning. The `mcp-server` item
approves no tool in advance. Whether you are asked before a tool that writes runs is up to the runtime. Claude Code and Codex ask, unless you allow
it there or installed `bypass-permissions`. OpenCode runs every tool without a question unless its permission rules say `ask`, and Pi has no such
question of its own.

**What the actions do.** The `track` item in the mode `plan-repo`, and the `mcp-server` item, also add a section to `/continue`, `/brief`,
`/planning` and its planner agents, where those are installed for the same scope: your user, or the same project. See
[What the actions do in a plan repo](#what-the-actions-do-in-a-plan-repo).

Codex starts a server with few variables, so the entry names the ones that agi and git need, such as `SSH_AUTH_SOCK`. The entry for
your user runs agi's own start script in its data folder, which finds `agi` also when the runtime has a short `PATH`. The entry of a
repository is committed and runs `agi` from the `PATH`. `agi uninstall mcp-server` takes everything out again.

## What the actions do in a plan repo

With the [`track` item](settings.md#the-track-progress-item) in the mode `plan-repo`, or the [`mcp-server` item](#the-mcp-server), the
actions get a section with the rules of a plan repo. It counts only in a repository whose `.plans/settings.json` names a `planRepo`.
Install both at the same scope: a project does not get the section from an item of your user.

| Action | In a plan repo |
| --- | --- |
| `/continue` | reads the [inbox](#the-inbox) at the start and before it closes a ticket, takes tickets of this repository only, [claims](plan-repo.md#claiming-a-ticket) one before it starts, and commits no plan files with the work |
| `/continue` in parallel | the session that starts the workers claims the tickets, before it makes a worktree; a worker claims nothing |
| `/brief` | puts tickets of this repository only in the brief, claims none, and tells the next session to claim |
| `/planning` | makes the plan in the plan repo, sets the `repo` of each ticket when there are several, and claims nothing |

**Tickets of this repository.** Also without a plan repo, `/continue` and `/brief` offer the tickets whose `repo` is this repository, and
those without a `repo`. A ticket that waits for one of another repository is not offered until that one is done.

**A rejected push** stops none of them: a later command shares the change. They stop only at a [conflict](plan-repo.md#conflicts) in the same
lines or on the same page, and let you choose.
