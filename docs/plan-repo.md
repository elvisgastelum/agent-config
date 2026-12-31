# Plan repo

A plan repo is one git repository in which a team keeps the plans, PRDs and sprint pages of all its
code repos. A code repo is connected to it by [`planRepo`](settings.md#plan-repo) in its settings, and each
machine has one clone of it, which agi manages.

## Start

Install the commands and what your agents need, once per machine, with `agi install track --tracking plan-repo`: the rules, the
[inbox hooks](#the-inbox-in-claude-code) and the [MCP server](#the-mcp-server), for your user. It names the steps below that are
missing. See [The Track progress item](settings.md#the-track-progress-item).

**1. Make the plan repo**, once per team. Make an empty repository on your git server, without a README, a
license or a `.gitignore`. Then run this in a terminal of your own, with one `--product` for each product:

```sh
agi run plan repo create git@github.com:team/plans.git --product web="Web shop" --product api
```

agi writes [`plan-repo.json`](#settings-file), pushes it as the first commit to the branch `main`, and makes
[its clone](#the-clone-on-a-machine). Then [set up the plan branch](#set-up-the-plan-branch).

- A remote that holds a plan repo already is not changed, and agi says so. So when two people do this at once, there is one plan repo, and both have a clone of it.
- A remote with anything else in it, also only a tag, is refused.
- Other machines use the default branch of the remote. GitHub, GitLab and Gitea take the first branch that is pushed. A plain bare repository keeps its own, often `master`: agi then says so, and until you run `git symbolic-ref HEAD refs/heads/main` in it on the server, nobody else can connect.
- `--host <host>=<kind>` names the kind of a git server, as in [`hosts`](#settings-file). agi reads pull requests with the tool of GitHub on a host that is not listed. So gitlab.com, and your own GitLab or Gitea, need an entry, which is the host of the code repos. agi adds gitlab.com by itself when the plan repo is there.
- In a [planning session](planning-guard.md) agi refuses the command, since it pushes.

**2. Connect each code repo**, once per team:

```sh
agi run plan repo connect git@github.com:team/plans.git --product web
```

agi checks that the plan repo has the product, and writes [`planRepo`](settings.md#plan-repo) into
`.plans/settings.json`. The other settings in it stay. When the plan repo has only one product you can leave `--product` out.
**Commit the file yourself** and merge it into the default branch: agi never commits in a code repo. `agi` v0.36.0
and older cannot read a settings file with `planRepo`, so update every machine and CI first.

A repository that is connected already is not changed. To move it to another plan repo or product, edit `planRepo` by hand.

**3. On every other machine**, run it in the code repo without arguments. It makes the clone that the settings name:

```sh
agi run plan repo connect
```

The first time on a machine, both commands [ask you to confirm the remote](#confirming-a-remote).

The [Repository tab](settings.md#repository-tab) of the Configuration screen also offers to create or connect, when you choose `plan-repo`.

**To add a product or a host later**, change `plan-repo.json` in your own clone of the plan repo and push it. agi does
not commit that file, except for the products that [`agi run plan move --pages`](#moving-old-prds-and-sprint-pages) adds.

## Layout

These paths are a contract between all versions of agi that read format 1:

| Path | Holds |
| --- | --- |
| `plan-repo.json` | the [settings](#settings-file) |
| `plans/<MM-yyyy>/<slug>/` | one plan, with the files that a [JSON plan](plans.md) has in a code repo |
| `prds/<product>/` | the [PRDs](#prds) of one product, named by its `id` |
| `sprints/` | the [sprint pages](sprint.md) and the roadmap |

The plans are in `plans` and not in `.plans`, so agi never takes your own clone of the plan repo for a
code repo with plans in it, where it would write them without events. Plans there record every change
as an [event](plans.md#who-made-a-change), so a write needs your handle; reading does not.

## The clone on a machine

All code repos of a machine that name one plan repo share one clone, whichever form of the URL each
one uses. It is in agi's data folder, `~/.local/share/agent-config` or `$XDG_DATA_HOME/agent-config`,
under `plan-repos/<name>/`, which only you can open:

| Path | Holds |
| --- | --- |
| `clone/` | the git clone |
| `engines/<MM-yyyy>/<slug>/` | the `plan.sqlite` engine of a plan, and an `export.sqlite` made without `--out` |
| `lock`, `network.lock` | the lock of the clone, and the one under which agi reaches the remote |
| `fetched`, `no-answer` | empty files whose time says when agi last fetched, and when the remote last did not answer in time |
| `sync-*` | temporary files of a running [sync](#sync) |
| `claims-read` | which events and snapshots are not about a [claim](#claiming-a-ticket), so agi reads those once. It may be deleted |
| `claims-pushed` | takeovers of claims that agi saw in the remote. It may be deleted |
| `moved` | which plans this machine [moved](#moving-existing-plans), with a hash of their files. It may be deleted |
| `move/` | temporary files of a running move |
| `confirmed.json` | the remotes that you [confirmed](#confirming-a-remote) on this machine |
| `allowed-secrets.json` | hashes of the texts that you said are [no secrets](#when-it-is-no-secret) |

`<name>` is the end of `host/path` of the remote, then a hash of all of it. Nothing in
`.plans/settings.json` can lead agi to another folder. Two spellings of a path that differ in case
count as two plan repos. The engines are outside the clone, so git never sees them.

> **Do not delete, move or rename files in the managed clone, and do not run git in it.** Remove things
> through agi: only then does the removal reach the other machines. The one thing to edit there by hand is the text of
> [bodies](plans.md#bodies) and pages. Take a [secret](#secrets) out of any file there. The one use of git is what a message of agi tells you (make a PRD with `agi run prd new` and a sprint page with `agi run sprint new`). Do not delete `plan-repos` either: plans that were not pushed yet are only there.

| To remove | Run |
|---|---|
| a ticket, an epic, a fact, a decision, a finding | `agi run query --plan <plan> "DELETE FROM tickets WHERE id = 'T1'"`, or the same with `epics`, `facts`, `decisions` or `findings` |
| a block | `agi run query --plan <plan> "DELETE FROM blocks WHERE blocker = 'T1' AND blocked = 'T2'"` |
| a body | `agi run query --plan <plan> "UPDATE tickets SET body = NULL WHERE id = 'T1'"`, or the same with `epics`; `UPDATE plan SET body = NULL` for the plan |
| a whole plan | `agi run query --plan <plan> "UPDATE plan SET state = 'archived'"`, or `'cancelled'` |
| a PRD | `agi run prd remove <id>`, see [PRDs](#prds) |
| a sprint page or the roadmap | `agi run sprint remove <label\|roadmap\|page>`, see [Sprint commands](sprint.md#agi-run-sprint-remove) |

The files of a deleted record stay in the plan repo beside an event that says it is gone.

**The lock.** One lock covers the whole clone. Every agi command that reads or writes a plan there
holds it, so commands take turns, also in different terminals. A command waits up to 30 seconds, then
stops with a message and changes nothing. The system releases the lock when a command ends or
crashes, so a leftover `lock` file blocks nobody. agi does not hold it while it waits for the remote.

## Sync

Nobody pulls or pushes a plan repo by hand. Every `agi` command that runs in a connected repository
syncs the clone, whatever it does:

1. **Before the command** agi commits what is left in the clone, such as a body that an editor wrote. Then it fetches, and puts your unpushed changes on top of the newest commit.
2. **After the command** agi commits what the command changed, and pushes it when there is something to push. When another machine was faster, agi fetches, merges and tries again, up to 5 times.

Nothing runs in the background. A command in a repository without a plan repo, or on a machine without
the clone, does nothing of this. Neither do `agi guide`, `agi run hook`, `agi run statusline`, `--help`, `--version`,
`agi run` without a command, and a `--dry-run`. `agi run plan repo create` and `connect` only fetch into a clone that is there, and `allow-secret` does not sync. The plan screens sync when they open and when you leave them. `agi run mcp` syncs at each call of a tool, and pushes only for a tool that writes, see [the MCP server](#the-mcp-server).

A sync that fails prints a `warning:` line on stderr. The command still runs, on the plans that this
machine has, and its output and exit code stay the same. Only Ctrl-C during the first half ends the command.

**When it does not push:**

- **Offline, or the server refuses:** your changes are committed in the clone, and a later command pushes them.
- **In a [planning session](planning-guard.md) of Claude Code:** agi commits and fetches, and never pushes. The next command after planning does. agi reads the transcript of the session as the guard does. When it cannot find the transcript, it does not push and says so. The other runtimes have no planning guard, so there agi pushes as always.
- **A file looks like it holds a secret:** see [Secrets](#secrets).
- **Something needs a person:** see below.

**Time.** Each half waits at most 15 seconds for the remote and for other `agi` processes. Set
`AGENT_CONFIG_SYNC_SECONDS` (1 to 600) for a slow connection. After a remote did not answer in time, agi leaves it alone
for a minute, so the next commands do not wait too. A sync never asks for anything: load an ssh key that has
a passphrase into `ssh-agent`, and connect to a new ssh host once yourself. Your own ssh command, askpass
program and credential helper stay in use.

Commits that wait for their push become one commit, also those made by hand in the clone.

**What it commits.** Records and events (`.json`), [bodies](plans.md#bodies), and the pages in `prds/` and
`sprints/` that git already knows. Everything else stays on this machine and is named in a `warning:` line,
except files whose name starts with a dot or ends with `~`: unknown files, a new page that was not added to git,
`plan-repo.json`, JSON or text that is damaged, and a new body whose record is missing or not shared. agi never deletes a record: one that is missing on this
machine, or that a commit made by hand deleted, comes back with its body, and a `warning:` line says so and names the command to use. The one exception is the file of an event that a [compaction](#compacting-a-plan) folded. The text is
the last one that git had on this machine, also when it was never pushed or only staged. A version that agi could not share,
such as one that is not valid JSON, does not come back; agi takes the one before it. A body
that you delete while its record stays, and a page that you delete, are deleted for everyone. A `warning:` line names the
file, how to see its text, and the command to use instead. Whenever a deleted text was never shared and does not come back, a `warning:` line names the git command that
shows it. The same goes for a text that agi had committed and that you dropped with `git reset` or an amended
commit. It also goes for your side of a conflict, when the file has a version of the plan repo again. A folder or file name that agi knows, such as `tickets`, gets its lower case back when a commit changed it.

An ignore file on this machine, such as `.gitignore` or `.git/info/exclude`, does not keep these files from being
shared. It only silences the warning about files that agi does not share anyway.
The author is the `user.name` and `user.email` of your git, as for any commit. Without them agi commits
nothing and says how to set them.

### Conflicts

Records and events never conflict. Bodies merge line by line, as in git. Two cases need a person:

- both sides changed **the same lines of one body**;
- both sides changed **the same page**, also in different lines.

agi then writes both versions into that file, between `<<<<<<< this machine 3f2a9c1d` and `>>>>>>> plan repo 3f2a9c1d`, and names it
after every command. The number tells these lines from an example, so agi never shares a file that has them, also when
they are inside a code block or you committed them. No text is lost, and the version in the plan repo stays as it is. To settle it, edit the
file: keep the right text and remove the marker lines. The next command shares it. Until then a body reads as
empty (`NULL`), the file stays on this machine, and everything else is synced. Only when the same file changes in the plan repo again, agi stops
taking in changes until you settle it.

When one side deleted a file and the other changed it, agi keeps the changed file and says so. With a changed body it
keeps the record too.

agi stops without a change, and says what to do, when a record changed on both sides after all, when somebody
started a rebase or merge in the clone by hand, when the history of the plan repo was rewritten or its branch
deleted, when the newest commit holds [a path it refuses](#files), and when its `plan-repo.json` needs a newer `agi`. Your plans stay readable, and your
changes stay committed on this machine.

agi never runs `git rebase` in the clone. It works out the result first and then replaces each file in one step, so a crash
leaves whole files, and the next command finishes the work.

## Moving existing plans

A repository keeps the plans that it has in `.plans` when it is connected. This copies them into the plan repo:

```sh
agi run plan move --dry-run
agi run plan move
```

Run it on the up-to-date default branch: it takes the plans of the checkout it runs in, and not those that only another
branch has. `--plan <name>` moves one plan. `--dry-run` writes nothing and does not sync, so it compares with the plan
repo as this machine fetched it last.

**What is copied.** The records, [bodies](plans.md#bodies) and progress events of a plan, as they are, under the same
`<MM-yyyy>/<slug>`. Events that only the `plan.sqlite` of this machine has, for example from another worktree, go with them. So the
plan in the plan repo reads the same as before. This holds for archived and cancelled plans too, and for the `ticket_sessions`, which hold ids of
agent sessions and times. The old events and decisions do not say who made them. Other files in the folder of a plan
are not copied, and a `warning:` line names them.

**Nothing in `.plans` is changed**, and agi uses the copy in the plan repo from then on. Once the whole team is connected and
has the plan, remove its folder from `.plans` in a commit of your own.

The command prints one line for each plan. It exits 1 when one of them is not in the plan repo as it is in `.plans`:

| Line | Meaning |
| --- | --- |
| `copied` | All files of the plan are in the clone, and the sync after the command shares them. Without a connection a later command does |
| `already there` | The plan repo has every file of the plan, so nothing was written. It may have later work too |
| `left out` | Only this machine has the plan, because git ignores it or it is only a SQLite file, and you did not name it. To share an ignored plan, name it with `--plan`. [Import](plans.md#agi-run-plan-import---plan-name---project-dir) a SQLite plan first |
| `not copied` | The line says why. The other plans are moved |

**A [secret](#secrets) in one plan stops the whole move**, and nothing is copied. Take it out, or move the other plans one by one with `--plan`.

**agi never writes over a plan in the plan repo.** When it has a plan with the same name that lacks a file of yours, or has another version of
it, the line `not copied` names those files. This happens when

- somebody changed the plan in `.plans` after it was moved, for example on a branch that was merged later. Make that change again in the plan repo, with `agi run query`;
- somebody edited a body in the plan repo after the move. There is nothing to do then;
- two code repos have different plans with one name. Rename the folder of yours in `.plans`, commit that, and move it again.

When two people move one plan at the same moment, the copy that is pushed first stays. If the other copy is not the same, agi
takes it out of the clone of that machine and says so in a `warning:` line; its files are still in `.plans`. If somebody had worked in that copy before
it was pushed, agi merges the two instead, as in [Conflicts](#conflicts), and may stop for a person.

A move that is interrupted leaves whole plans only. Run it again to copy the rest.

## Moving old PRDs and sprint pages

Before the plan repo, `/prd` and `/sprint` kept their pages in folders that [`products.json`](products.md#productsjson)
of each machine names. This copies them into the plan repo. Run it in any repository that is connected to it:

```sh
agi run plan move --pages --dry-run
agi run plan move --pages
```

It takes everything that `products.json` lists, also products of another team. **So read the dry run first.** `--product <id>`, which repeats,
moves only the settings and PRDs of that product, and no sprint pages. Plans are not part of it, see [above](#moving-existing-plans).

| From | To |
| --- | --- |
| `id`, `name` and `url_template` of a product | `products` in [`plan-repo.json`](#settings-file). agi adds products and keys that are missing, changes no value, and shares the file itself this once |
| the PRDs, `<prd_path>/*.md` with an `id` | `prds/<product>/` |
| `sprint-*.md` and `roadmap.md` in `company.path` | `sprints/` |

A plan repo has no place for `saas_default` and the `url_template` of `company`, so a line names those that are left behind. Folders and
other files are not copied, and a `warning:` line names them.

**The old folders and `products.json` are not changed.** agi takes the files as they are in the folder, also changes that are not
committed. The command says which branch each folder has checked out, how far it is behind its remote as last
fetched, and how many pages have such changes. Pull first, on the default branch. A page that git ignores there is left out,
and a folder inside `.plans` is not read.

The command prints one line for each product and page, and exits 1 when something is not in the plan repo as it should be. These lines start with `not`:

- **Two PRDs with one id.** agi copies neither when both are in the old folders, and not the old one when the plan repo has the other. It never changes the id for you: give one of them another id, commit that, and move again. Only when somebody else pushes a PRD with the same id at the same moment, the [later one gets the next number](#prds).
- **A folder that agi cannot read** (`not read`): it is missing, or git cannot read the checkout that it is in, so agi cannot tell what git ignores there. Repair it, then move again.
- **Another page with the same name** in the plan repo. agi does not write over it.
- **Another `name` or `urlTemplate`** of the product in the plan repo. It stays. Nothing is left to do when it is the right one.
- **A PRD without a readable id**, a page with a merge conflict, or a name that Windows cannot have. Repair the file, then move again.

A second run copies nothing twice. A page that somebody changed in the plan repo since is `already there`, and one that was removed or
renamed there does not come back: it is `left out`. A [secret](#secrets) in one page stops the whole move, and nothing is copied.

When two people move the same pages at the same moment, the copy that is pushed first stays, as with plans. Once the whole team uses the
plan repo, archive the old repositories.

## Claiming a ticket

`agi run claim <ticket>` says that your session works on a ticket. `<ticket>` is its number in the tracker or its id.
Two people can claim one ticket at the same moment, so **a claim counts only once it is pushed, and the claim that was
pushed first wins**. The command prints the result after its own push:

| First word | Exit code | Meaning |
| --- | --- | --- |
| `claimed` | 0 | The ticket is yours |
| `pending` | 0 | The claim is only on this machine, for example because you are offline. It does not count yet, and somebody else can still be first. The next command that can push sends it. You see this too for a claim that was pushed when agi could push nothing of your session for 24 hours: the others see a stale claim, and somebody may have taken it over |
| `error: lost` | 1 | Another claim was pushed first. Yours is released |

When somebody has the ticket already, the command writes nothing, names the owner and exits 1. When you have it, it keeps
your claim.

| Command | What it does |
| --- | --- |
| `agi run claim` | lists the open claims of tickets that are not done: `claimed`, `pending` or `stale`, with the owner and when they were last seen |
| `agi run claim <ticket>` | claims the ticket |
| `agi run claim <ticket> --release` | gives your claim up, also one of another session of yours |
| `agi run claim <ticket> --take-over` | takes the ticket from a stale claim, or from another session of yours, and says whose claim it was |

`--plan <name>` picks a plan when two of them have the ticket.

**Who has it.** A claim belongs to a [person and an agent session](plans.md#who-made-a-change); in a terminal without an agent there is
no session. A claim does not change the `assignee` or the `status` of a ticket.

**Who was first.** agi takes the order from the commits on the plan branch, never from a clock: the times and ids of events come from
the machines that made them. When a sync brings in two open claims of one ticket, it releases each one that lost, with an
event that names the winner, and a `warning:` line tells the loser. Two claims in one commit, which happens only when somebody
edits the clone by hand, have a fixed winner: the one whose id has the smallest SHA-256.

**Stale claims.** A claim is stale when its session changed nothing in the plan for 24 hours. Any change counts, such as a new
status or `last_seen_at` of `ticket_sessions`; so does running `agi run claim <ticket>` again. Nobody loses a ticket by
that alone: only `--take-over` takes it. When two people take over one claim, the first push wins. When the owner is
seen again before the takeover is pushed, the owner keeps the ticket, unless they moved the claim to another session in the meantime: then the first push wins. The owner of a claim that was taken over reads it in
their [inbox](#the-inbox); `agi run claim` lists who has the ticket, and claiming it again names the new owner.

## The inbox

`agi run inbox` shows an agent session what it does not know yet about the work of its team, each thing once. It reads
the plans of the plan repo as the [sync](#sync) before the command left them. No model has a part in it: fixed rules choose
the updates, and the same plans, session and cursor give the same text.

| Update, in this order | Which ones | At most |
| --- | --- | --- |
| Your claims | A [claim](#claiming-a-ticket) of this session that lost, was taken over or was released by another session. Also one of your other sessions that somebody else took over or released, while somebody else has the ticket and it is not done | 5 |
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
must be the git `user.name`, without regard to case, spaces and `.`, `_` and `-`, or the part of `user.email` before the `@` (for the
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

**How fresh it is.** The hooks never use the network: they read what the last [sync](#sync) brought to this machine. Every `agi`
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
| `claim` | What [`agi run claim`](#claiming-a-ticket) does for a `ticket`: claims it, takes it over (`take_over`) or gives it up (`release`) |
| `progress` | Sets the `status` of a `ticket`: `todo`, `in_progress` or `done` |
| `decide` | Records a decision in a `plan`: `topic`, `question`, `answer`, and if needed `why`, `decided_by`, `scope` and `supersedes` |
| `block` | Records that the ticket `blocked` waits until the ticket `blocker` is done. They can be of two repositories, but of one plan |

The first two push nothing and claim nothing, and say to the runtime that they only read.

**Tools that write.** They follow the rules of the commands: each change records your handle, the repository and the session, and a text that
looks like a secret is refused. Beyond that:

- `progress` refuses a ticket that somebody else has claimed, or you in another session. A ticket that nobody has claimed is fine.
- `block` refuses a loop. Two machines can still make one together; `agi run plan show` then names it.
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
nobody, then those of others; within that, by plan and ticket id. The answer also counts the tickets that are claimed or blocked.

**Which repository.** The one of the folder that the runtime starts the server in, which is the folder of the session. In a repository
without a plan repo every tool says that there is nothing to work on.

**Fresh data.** Each call fetches first, as the [sync](#sync) before a command does, for at most `AGENT_CONFIG_SYNC_SECONDS` and never more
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
| `/continue` | reads the [inbox](#the-inbox) at the start and before it closes a ticket, takes tickets of this repository only, [claims](#claiming-a-ticket) one before it starts, and commits no plan files with the work |
| `/continue` in parallel | the session that starts the workers claims the tickets, before it makes a worktree; a worker claims nothing |
| `/brief` | puts tickets of this repository only in the brief, claims none, and tells the next session to claim |
| `/planning` | makes the plan in the plan repo, sets the `repo` of each ticket when there are several, and claims nothing |

**Tickets of this repository.** Also without a plan repo, `/continue` and `/brief` offer the tickets whose `repo` is this repository, and
those without a `repo`. A ticket that waits for one of another repository is not offered until that one is done.

**A rejected push** stops none of them: a later command shares the change. They stop only at a [conflict](#conflicts) in the same
lines or on the same page, and let you choose.

## Compacting a plan

Every change of a plan is an event with a file of its own, so a busy plan gets thousands of small files.
`agi run plan compact` folds them into a snapshot. **Nothing else starts a compaction**, and the plan reads the same
before and after it, on every machine.

| Command | What it does |
| --- | --- |
| `agi run plan compact --plan <name>` | folds the events that no snapshot has yet, and deletes the files of the events that were folded longer ago than `eventRetentionDays` of the [settings](#settings-file), 30 days by default |
| `agi run plan compact --plan <name> --dry-run` | says what that would do, by what this machine fetched last, and changes nothing |

So one run makes the snapshot, and the files go with a run after the retention period:

```
compacted 12-2026/shop
  folded 412 events into 1 snapshot; 96 still count
  the files of 412 folded events stay; a compaction deletes each once it was folded 30 days ago
```

**What a snapshot holds.** `progress/snapshots/<id>.json` of the plan names each event that it folded with the hash of
its content, and holds the text of those that still count: the newest event of each field and row, every claim and its
end, and the last sign of each session, which decides whether a [claim is stale](#claiming-a-ticket). It keeps who made
them and when. agi never changes a snapshot, and it stays for good. The only edit by hand that agi shares is another
text in the value of an event, to [take out a secret](#when-a-secret-was-pushed). With any other change the file stays on this machine, and a
`warning:` line says so.

**What is lost.** Once the files are deleted, the plan has the current value of a field and who set it, but not the
values before it. git still has them: `git log -p -- plans/<MM-yyyy>/<slug>/progress/events` in your own clone of the
plan repo.

**Several machines.** Two people can compact a plan at the same moment, and somebody can be offline for months. Snapshots
and events are read together, and the newest event of a field wins wherever it is, so nothing has to be merged by hand
and a change that arrives late counts as if nobody had compacted. Who claimed a ticket first still comes from the commits. [The inbox](#the-inbox) of a session
repeats nothing after a compaction, and names who committed a snapshot when a text in it is not the one that the event had.

**What it leaves alone:**

- Events that are not pushed yet, and the files of events whose snapshot is not pushed yet.
- An event that looks like it holds a [secret](#secrets), has a time in the future, or is larger than 1 MiB.
- A plan in which a ticket has two open claims. Only a sync that reaches the remote settles those, so run the command again after one.
- Plans in `.plans` of a code repo. Every branch there has its own copy of the events, and agi v0.36.0 and older would read the plan without its snapshots.

The sync shares the deletion of an event file only when a snapshot in the plan repo folded that event with exactly that
content and no snapshot has another text for it. Any other event that is gone comes back, as every record does, and so does a snapshot. A plan with a damaged
snapshot is refused with a message that names the file, and never shown without it.

## PRDs

A PRD is one file, `prds/<product>/<slug>.md`, in [the clone](#the-clone-on-a-machine). `<product>` is the `id` of a
product in [`plan-repo.json`](#settings-file). The [prd commands](prd.md) number, find, check, make and remove PRDs.

- **Make one** with `agi run prd new <product> <slug> [<title>]`, then edit the file. Any `agi` command [shares](#sync) it, drafts too.
- **Two people who changed the same page** get both versions in the file, see [Conflicts](#conflicts).
- **Two PRDs with one id.** Two people can take the same id at once. Each sync looks for this before it pushes. The page
  whose push came first keeps the id. The later one gets the next number everywhere in its own file, and a `warning:`
  line names the other files of the plan repo that mention the old id. agi does not search code repos or trackers.
- **Secrets.** In a PRD, agi also blocks the shapes that [`agi run prd scan`](prd-scan.md) knows, such as `DB_PASSWORD=` with a value. The rest of [Secrets](#secrets) holds for them too.
- **When agi cannot change an id**, it does not push until you edit the line that it names. When both pages were pushed
  with the id already, it only warns.
- **Two pages that were pushed with one id without agi** are settled the same way, and every machine finds the same new number.
- **Remove one** with `agi run prd remove <id>`. The text stays in the git history. Prefer the status `archived`: the
  number of a removed newest PRD can be given again.
- **A repository that is not connected** to a plan repo keeps the PRDs that the old [`products.json`](products.md#productsjson)
  lists. agi can list, number and find them there, and changes and deletes none of them. `/prd` writes nothing there. [Move them](#moving-old-prds-and-sprint-pages) once it is connected.

## Secrets

A secret that is pushed once stays in the history of the plan repo, for everyone who can read it. So agi looks at the
exact text of every change before it commits it, again after it merged two versions, and once more before each push, which
also covers the commits that you made by hand in the clone, with their messages. It looks for the
[shapes of known secrets](plans.md#agi-run-plan-publish---plan-name---project-dir---to-upstreamorigin) and for the credentials that agi itself stores, in the text
and in the name of each file. **It knows only those shapes.** A password in a sentence passes, so do not write one down.

A message names the file, the line and the kind, and never shows the secret. It names up to 50 files and counts the rest.

**In a command.** `agi run query`, `agi run plan new` and the plan screens refuse a write that holds a secret, and change nothing. Write it
again without the value, and say where the value is kept instead.

**In a file**, such as a body or a page that you edited: agi commits nothing on this machine and takes nothing in
until it is settled, and every command says so. Your changes wait in the clone. Take the value out with an editor and keep the rest of the line. That is also right
for a `.json` file, such as an event that an older agi wrote, although such files are otherwise not edited by hand: a
new write leaves the old event as it is. When the secret is in the *name* of a file that was never shared, rename or
delete that file.

What a file already has in the plan repo does not stop it again.

### When it is no secret

Reword the text if you can, since an agent cannot allow it. Otherwise a person allows it, in a terminal outside any agent session:

```sh
agi run plan repo allow-secret <file>
```

agi asks about each text in that file that it takes for a secret. The file can be the one from the message, or any
file into which you put the text of a refused command. The answer counts on this machine, for that exact text in every file, and is kept as a
hash in `allowed-secrets.json` beside the clone. The rest of the team need not allow it: once the
text is in the plan repo, it does not stop that file on their machines. Whoever writes it into another file is asked to allow it too.
For the first line of a private key, given as an example, agi asks again when a link, path or name of 40 or more characters comes after it.
A credential that agi stores cannot be allowed.

As with [confirming a remote](#confirming-a-remote), this stops mistakes and not a hostile agent that has your shell.

### When a secret was pushed

1. **Rotate it first.** Revoke the value where it was issued and make a new one. Every clone and every backup may have a copy, and
   nothing below takes those back. Then the leaked value is worth nothing, and the other steps only tidy up.
2. **Look at what it was used for** since the push, in the logs of that service.
3. **Take it out of the current files.** Find them with `git -C <clone> grep -l <part of the value>`. Edit each of
   them in the clone, also the `.json` ones, and keep the rest of the line. A [snapshot](#compacting-a-plan) can hold the value too. The text that you edit in it
   also wins over the old text in a snapshot that somebody made offline before. The next `agi` command brings the edit to every machine.
   Search again once everyone who was offline has synced: their old events can still have the value.
4. **Take it out of the history only if you must**, for example because the value cannot be rotated. Everyone has to stop using the plan repo meanwhile:
   1. Every member runs an `agi` command, such as `agi status`, until nothing waits on their machine.
   2. One person makes a fresh clone somewhere else, rewrites it with [`git filter-repo --replace-text`](https://github.com/newren/git-filter-repo), allows
      force pushes on the plan branch for a moment, pushes with `--force`, and turns the [protection](#set-up-the-plan-branch) on again.
   3. Each machine now says that the history was rewritten and changes nothing. Move its folder under `plan-repos/` away and run `agi run plan repo connect`. Delete the old folder afterwards: it still has the secret.
   4. Ask the git server to remove its cached copies. GitHub, for example, keeps the old commits reachable by their id until its support removes them.

## Set up the plan branch

The plan branch is the default branch of the plan repo. **It must refuse force pushes and deletion.** When
two people claim one ticket, the first claim in the pushed history wins, so somebody who can rewrite that
history can change who owns a ticket, and can remove a decision without a trace. agi itself never pushes
by force. Members must still be able to push to the branch without a pull request:

- **GitHub:** Settings > Rules > Rulesets, a branch ruleset for the default branch with "Restrict deletions" and "Block force pushes".
- **GitLab:** Settings > Repository > Protected branches, protect the branch with "Allowed to push and merge" set to Developers + Maintainers and "Allowed to force push" off. A protected branch cannot be deleted with git.
- **Gitea:** Settings > Branches, add a protection rule for the branch with push enabled and force push disabled. A protected branch cannot be deleted.

In this version everyone who can push to the plan repo is trusted to write any plan in it.

## What agi trusts

Everyone who can push to the plan repo, or to a code repo that names one, writes data that agi and git
read on your machine. These rules keep that data from starting a program, leaving the clone or
sending your credentials somewhere else. They need git 2.34 or newer.

### Confirming a remote

Before agi contacts a plan repo for the first time on a machine, a person must agree to its URL in a
terminal. The answer is kept in agi's data folder and covers the `https` and the `ssh` URL of the same
`host/path`; a URL with another port is asked for again. Without a terminal, and in the shell of an agent
session, agi does not ask: it stops and names the command that you must run in a terminal of your own. No flag answers for you.
A [planning session](planning-guard.md#with-a-plan-repo) may not write the file with the answers. An
agent with full access to your shell could write it, as it could any file of yours, so this stops
mistakes and surprises, not a hostile agent.

### Remotes and git

- Only `https` and `ssh` URLs without a password are used. git applies this rule after its own rewriting (`url.<base>.insteadOf`). `GIT_ALLOW_PROTOCOL` can only narrow it.
- Redirects are not followed. When the plan repo was moved or renamed, name its new URL; some servers also redirect a URL without `.git` at the end, and agi then stops and says so.
- Your own git config counts, with its credential helper, ssh command and proxy. The config in the clone may hold only what agi writes there. Any other line stops agi with its line number.
- No hook runs in the clone, also none of your own (except with git 2.54, where hooks defined in your own git config still run), and no filter such as Git LFS, merge driver, editor, pager or signing program. Attributes in a `.gitattributes` have no effect. Submodules are never fetched. Commits there are not signed.

### Files

agi checks the list of files of the newest commit each time it fetches one, before any of them is written to disk.
It refuses the whole commit when one path

- is a symbolic link or a submodule;
- could name the `.git` folder on any system, leaves its folder, or holds an invisible character;
- is a `.gitignore`: git would silently leave out the plans that it matches;
- cannot exist on Windows: a device name such as `con` or `nul.md`, a dot or a space at the end, or one of `< > : " \ | ? *`;
- differs from another path only in case or in the way an accent is written;
- is damaged: not in the order of its folder, or listed as a file and none;
- is longer than 400 bytes, or is a file larger than 10 MiB.

The same holds for more than 100,000 files and folders or more than 1 GiB in one commit. The message
names the path. The clone stays at the last good commit, so your plans remain usable. Somebody who can
push must remove or rename the path in the plan repo; the next fetch then works. agi checks its own
commits in the same way before it pushes them.

On each use agi also checks the config of the clone, and that the clone holds only plain files and
folders, so a link that was put there on your machine is refused too.

## How agi finds the plans

`agi run query`, `agi run plan` and the plan screens read `planRepo` from `.plans/settings.json` of the
checkout they run in. The main checkout and every worktree whose branch has that setting see the same
plans at once, whatever their branch.

- **No plan repo is named:** plans are in `.plans`, as before. When `agi` may not read the settings file,
  the command stops, because the file could name one.
- **A plan repo is named:** its plans are listed together with the ones in `.plans`. New plans start in
  the plan repo. The plans in `.plans` work as before.
- **A plan is in both with one `<MM-yyyy>/<slug>`:** agi uses the one in the plan repo and says so in a
  `warning:` line.
- **The machine has no clone, or this agi [may not use it](#which-agi-may-use-it):** the command stops
  and says why and what to run, also for a plan in `.plans`, because the list of plans would not be complete.

`agi run plan publish` works only for plans in `.plans`. A plan of the plan repo cannot be deleted from
the plan screens: set its state to archived or cancelled.

## Settings file

`plan-repo.json` at the root of the plan repo, committed:

```json
{
  "format": 1,
  "minAgiVersion": "0.37.0",
  "products": [
    { "id": "yoomi", "name": "Yoomi", "urlTemplate": "https://prd.example.com/{product}/{slug}" }
  ],
  "hosts": { "github.com": "github", "gitlab.example.com": "gitlab" },
  "sprintDays": 14,
  "eventRetentionDays": 30
}
```

| Key | Required | Default | Meaning |
| --- | --- | --- | --- |
| `format` | yes | | The format of the plan repo. This `agi` reads format 1 |
| `minAgiVersion` | yes | | The oldest `agi` that may read or write the plan repo, written as in [Minimum agi version](settings.md#minimum-agi-version) |
| `products` | no | none | The products of the team. `id` is required and unique: 1 to 32 lowercase letters, digits and hyphens, starting with a letter and not ending with a hyphen. It names a folder, so names that Windows reserves, such as `con`, are refused. `name` has at most 100 characters. `urlTemplate` is the page of a PRD: an http or https URL that contains `{slug}` and may contain `{product}` |
| `hosts` | no | none | The kind of git server behind a host: `github`, `gitlab`, `gitea`, or `git` for plain git. Write the host in lower case, without a port |
| `sprintDays` | no | 14 | The length of a sprint, from 1 to 366 days |
| `eventRetentionDays` | no | 30 | How long the files of folded events are kept after a [compaction](#compacting-a-plan), from 1 to 3650 days |

The file is refused when it holds an unknown key, a key that is set twice or a value of the wrong
type, when it is larger than 256 KiB, and when it is not a regular file.

A code repo names its plan repo and its product with [`planRepo`](settings.md#plan-repo).

## Which agi may use it

`agi` checks `format` and `minAgiVersion` before anything else in the file. It neither reads nor
writes the plan repo when it is older than the minimum, and says which version is needed, which one
is running, and the channel to switch to with the command. It also refuses a newer `format`: the
message names both format numbers and `agi self-update`.

Raise `minAgiVersion` when the team starts to use something that older versions do not know, and
update every machine first.

An untagged build, such as one from a plain `go build`, or a snapshot has no release version to
compare. It may use a plan repo whose `format` it knows, and says each time that it was not checked
against the minimum. A `make install` build from a clone with tags counts as the release it starts
from, and is checked.
