# Plan repo

A plan repo is one git repository in which a team keeps the plans, PRDs and sprint pages of all its code repos. A
ticket in one code repo can wait for a ticket in another, and everybody sees who works on what. There is no server:
agi keeps a clone on each machine and syncs it, and nobody runs git in it.

This page is the guide: read it from the top to set one up. Three more pages go with it:

- [Moving into a plan repo](plan-repo-moving.md): the plans, PRDs and sprint pages you have already.
- [Agents and the plan repo](plan-repo-agents.md): the inbox, the hooks, the MCP server, and what `/continue`, `/brief` and `/planning` do.
- [Plan repo reference](plan-repo-reference.md): the settings file, the folders, and what agi checks before it trusts anything.

## Before you start

- **Every machine and CI needs an `agi` newer than v0.36.0.** v0.36.0 and older cannot read a `.plans/settings.json` that names a plan repo or has `"tracking": "plan-repo"`, so update first and commit such a file afterwards.
- **git 2.34 or newer**, and a remote with an `https` or `ssh` URL that your git reaches without a question. A sync never asks for anything: load an ssh key that has a passphrase into `ssh-agent`, and connect to a new ssh host once yourself.
- **Everyone needs a handle**, which every change records. agi makes it from git's `user.name`: `ana` stays `ana`, and `Ana López` is `ana-lopez`. Only when the name is an email address or has letters that are not Latin, set one: `git config --global agi.actor <handle>`. It should fit your commits, or your teammates see an [`AUTHOR MISMATCH`](plan-repo-agents.md#the-inbox) beside your records.
- **Everyone who can read the plan repo reads all of it, and everyone who can push to it is trusted** to write any plan in it.

## Start

**1. Install the commands**, on each machine:

```sh
agi install track --tracking plan-repo
```

For your user, this installs the rules, the [inbox hooks](plan-repo-agents.md#the-inbox-in-claude-code) and the
[MCP server](plan-repo-agents.md#the-mcp-server), and it names the steps below that are missing.

**2. Make the plan repo**, once per team. Make an empty repository on your git server, without a README, a license or a
`.gitignore`. Then run this in a terminal of your own, with one `--product` for each product:

```sh
agi run plan repo create git@github.com:team/plans.git --product web="Web shop" --product api
```

agi asks whether you [trust this remote](plan-repo-reference.md#confirming-a-remote), writes
[`plan-repo.json`](plan-repo-reference.md#settings-file), pushes it as the first commit to the branch `main`, and makes its clone.

- Write the URL that works for everyone, with the real name of the host and not an ssh alias of yours: step 4 puts it into a committed file.
- Is the code on GitLab, Gitea or a plain git server? Add `--host <host>=<kind>`, see [Add a product or a git server](#add-a-product-or-a-git-server). You can also do that later.
- A remote that holds a plan repo already is not changed, and agi says so. When two people do this at once, there is one plan repo, and both have a clone of it.
- A remote with anything else in it, also only a tag, is refused.
- Other machines use the default branch of the remote. GitHub, GitLab and Gitea take the first branch that is pushed. A plain bare repository keeps its own, often `master`: agi then says so, and until you run `git symbolic-ref HEAD refs/heads/main` in it on the server, nobody else can connect.
- In a [planning session](planning-guard.md) agi refuses the command, since it pushes.

**3. Protect the plan branch**, before anybody else connects. See [Set up the plan branch](#set-up-the-plan-branch).

**4. Connect each code repo**, once per team. Run this in the code repo:

```sh
agi run plan repo connect git@github.com:team/plans.git --product web
```

agi checks that the plan repo has the product, and writes [`planRepo`](settings.md#plan-repo) into
`.plans/settings.json`. **Commit that file yourself** and merge it into the default branch: agi never commits in a code
repo, and a branch without the file is not connected. With only one product you can leave `--product` out.

A repository that is connected already is not changed. To move it to another plan repo or product, edit `planRepo` by hand.

**5. On every other machine**, install as in step 1, pull the code repo and run this in it, in a terminal:

```sh
agi run plan repo connect
```

It asks the same question about the remote and makes the clone. That is needed once per machine: all code repos that name
this plan repo share the clone.

**6. Bring the work you have**: `agi run plan move` copies the plans in `.plans` of a code repo, and
`agi run plan move --pages` the old PRDs and sprint pages. See [Moving into a plan repo](plan-repo-moving.md).

The [Repository tab](settings.md#repository-tab) of the Configuration screen also offers to create or connect, when you choose `plan-repo`.

### Set up the plan branch

The plan branch is the default branch of the plan repo. **It must refuse force pushes and deletion.** When two people
claim one ticket, the first claim in the pushed history wins. So somebody who can rewrite that history can change who owns
a ticket, and can remove a decision without a trace. agi itself never pushes by force. Members must still be able to push
to the branch without a pull request:

- **GitHub:** Settings > Rules > Rulesets, a branch ruleset for the default branch with "Restrict deletions" and "Block force pushes".
- **GitLab:** Settings > Repository > Protected branches, protect the branch with "Allowed to push and merge" set to Developers + Maintainers and "Allowed to force push" off. A protected branch cannot be deleted with git.
- **Gitea:** Settings > Branches, add a protection rule for the branch with push enabled and force push disabled. A protected branch cannot be deleted.
- **Plain git:** in the bare repository on the server, `git config receive.denyNonFastForwards true` and `git config receive.denyDeletes true`.

### Add a product or a git server

Change [`plan-repo.json`](plan-repo-reference.md#settings-file) in a clone of your own, not in the one agi manages, and
push it. agi does not commit that file, except for the products that
[`agi run plan move --pages`](plan-repo-moving.md#moving-old-prds-and-sprint-pages) adds.

`hosts` says which kind of git server a **code repo** is on. `agi run plan progress` needs it to read pull requests in the
mode `shared`; in the mode `plan-repo` the status comes from the plans. A host that is not listed is read with the tool of GitHub:

| Host | Entry | Tool on your machine |
| --- | --- | --- |
| github.com, or a GitHub Enterprise host | none | `gh` |
| gitlab.com | `"gitlab.com": "gitlab"` | `glab` |
| your own GitLab | `"gitlab.example.com": "gitlab"` | `glab` |
| Gitea | `"git.example.com": "gitea"` | `tea` 0.12.0 or newer. For an ssh alias in `origin`, set `ssh_host` of its login |
| plain git | `"git.example.com": "git"` | none: the status comes from the branches |

`agi run plan repo create` takes the same as `--host <host>=<kind>`, and adds gitlab.com by itself when the plan repo is
there. See [Which provider](progress.md#which-provider).

## The four modes

`track` has four modes, and a plan repo is one of them:

| Mode | Saved as `tracking` | Where the progress of a plan is |
| --- | --- | --- |
| `solo` (default) | `local` | In `.plans` on this machine |
| `shared` | `git` | In `.plans`, which you commit with the code, and in the branches and pull requests |
| `plan-repo` | `plan-repo` | In the plan repo |
| `kaneo` | `kaneo` | In [Kaneo](kaneo.md#the-kaneo-mode) |

The setting has three places, and a later one wins:

1. **Your user:** `plans.tracking` in `config.json`. `agi install track --tracking <mode>` and the Global tab write it.
2. **The repository:** `tracking` in the committed `.plans/settings.json`. `agi install track --tracking <mode> --project <dir>` and the Repository tab write it. Use this to give the whole team one mode.
3. **You, in one repository:** `.plans/settings.local.json`, which git ignores. The Repository tab writes it.

**The mode and the connection are two settings.** The mode chooses the rules, hooks and servers that your agents get, and
how progress is read. [`planRepo`](settings.md#plan-repo), which `connect` writes, says where the plans are. So with the
mode `plan-repo` and no `planRepo`, plans stay in `.plans`.

agi copies nothing between a plan repo and Kaneo. The item `kaneo` of v0.36.0 and older became the mode `kaneo`, and the
update moves it over: see [From the kaneo item](upgrading.md#from-the-kaneo-item).

## Working in it

You and your agents use the same commands as with plans in `.plans`. Only the place is another one:

```sh
agi run plan new epic shop "Build the shop"     # or /planning, which fills the plan too
agi run inbox                                   # what the team changed
agi run claim T1                                # this ticket is mine
agi run query --plan shop "UPDATE tickets SET status = 'done' WHERE id = 'T1'"
```

- **Name the code repo of each ticket** when a plan has several: `repo` holds it as `host/path`, such as `github.com/team/app`. A ticket without one belongs to every repository. `blocks` joins tickets of different repositories in one plan. See [Optional fields](plans.md#optional-fields).
- **A decision never changes.** Add a new one with `supersedes`. Its `scope` says whom it concerns.
- **Agents** claim, record and decide with the [MCP server](plan-repo-agents.md#the-mcp-server) or the same commands.

### Removing things

**Nobody deletes, moves or renames shared files in agi's clone, or runs git there.** Remove things through agi: only then does the removal reach the other machines.

| To remove | Run |
|---|---|
| a ticket, an epic, a fact, a decision, a finding | `agi run query --plan <plan> "DELETE FROM tickets WHERE id = 'T1'"`, or the same with `epics`, `facts`, `decisions` or `findings` |
| a block | `agi run query --plan <plan> "DELETE FROM blocks WHERE blocker = 'T1' AND blocked = 'T2'"` |
| a body | `agi run query --plan <plan> "UPDATE tickets SET body = NULL WHERE id = 'T1'"`, or the same with `epics`; `UPDATE plan SET body = NULL` for the plan |
| a whole plan | `agi run query --plan <plan> "UPDATE plan SET state = 'archived'"`, or `'cancelled'` |
| a PRD | `agi run prd remove <id>`, see [PRDs](#prds) |
| a sprint page or the roadmap | `agi run sprint remove <label\|roadmap\|page>`, see [Sprint commands](sprint.md#agi-run-sprint-remove) |

The files of a deleted record stay in the plan repo beside an event that says it is gone, and git keeps every old text.

What you may edit in the clone is the **text** of a file, with an editor: [bodies](plans.md#bodies), PRDs and sprint
pages, the lines of a [conflict](#conflicts), and a [secret](#secrets) in any file.

## Sync

Every `agi` command that runs in a connected repository syncs the clone, whatever it does:

1. **Before the command** agi commits what is left in the clone, such as a body that you edited. Then it fetches, and puts your unpushed changes on top of the newest commit.
2. **After the command** agi commits what the command changed, and pushes it when there is something to push. When another machine was faster, agi fetches, merges and tries again, up to 5 times.

Nothing runs in the background, so a change reaches a teammate with their next `agi` command. A sync that fails prints a
`warning:` line on stderr. The command still runs, on the plans that this machine has, and its output and exit code stay
the same. There are two exceptions: Ctrl-C during the first half ends the command, and a plan repo that needs a newer
agi stops every command that uses its plans, see [Which agi may use it](plan-repo-reference.md#which-agi-may-use-it).

**When it does not push:**

- **Offline, or the server refuses:** your changes are committed in the clone, and a later command pushes them. You can work like this for as long as you want.
- **In a [planning session](planning-guard.md) of Claude Code:** agi commits and fetches, and never pushes. The next command after planning does. agi reads the transcript of the session as the guard does. When it cannot find the transcript, it does not push and says so. The other runtimes have no planning guard, so there agi pushes as always.
- **A file looks like it holds a secret:** see [Secrets](#secrets).
- **Something needs a person:** see [Conflicts](#conflicts).

**A slow connection.** Each half waits at most 15 seconds for the remote and for other `agi` processes. Set
`AGENT_CONFIG_SYNC_SECONDS` (1 to 600) for more. After a remote did not answer in time, agi leaves it alone for a minute, so the
next commands do not wait too.

**Commands that sync less.** `agi guide`, `agi run hook`, `agi run statusline`, `--help`, `--version`, `agi run` without a command, a
`--dry-run` and `allow-secret` do not sync. `agi run plan repo create` and `connect` only fetch into a clone that is there.
The plan screens sync when they open and when you leave them, and the [MCP server](plan-repo-agents.md#the-mcp-server) at each call.

### What it commits

The author is the `user.name` and `user.email` of your git, as for any commit. Without them agi commits nothing and says how
to set them. Commits that wait for their push become one commit.

agi shares records and events (`.json`), [bodies](plans.md#bodies), and the pages in `prds/` and `sprints/` that its own
commands made. Everything else stays on this machine, and a `warning:` line names it, except files whose name starts with a dot or ends with
`~`:

- a file that agi does not know, a page that you made without agi, and `plan-repo.json`;
- JSON or text that is damaged;
- a new body whose record is missing or not shared.

So start every page with `agi run prd new`, `agi run sprint new` or `agi run sprint roadmap`, and put your text into the file that it
names. A page that you made in the clone without them stays unshared, and the warning names a `git add` for it. You need no git: move that
one file out of the clone, then make the page with the command.

An ignore file, such as `.gitignore` or `.git/info/exclude`, does not keep records, events, bodies or the pages that agi made from
being shared. It only silences the warning about files that agi does not know.

**When a file was deleted by hand**, a `warning:` line names it, what agi did, and the command to use instead:

- A record comes back with its body, as git last had them on this machine. The one exception is the file of an event that a [compaction](#compacting-a-plan) folded.
- A body whose record stays, and a page, are deleted for everyone. The line names the git command that shows the text.

agi names a git command like that whenever a text would otherwise be lost, for example one that it had committed and that
somebody dropped with `git reset`.

### Conflicts

Records and events never conflict in normal use. Bodies merge line by line, as in git. Two cases need a person:

- both sides changed **the same lines of one body**;
- both sides changed **the same page**, also in different lines.

agi then writes both versions into the file and names it after every command:

```
<<<<<<< this machine 3f2a9c1d
your text
=======
the text in the plan repo
>>>>>>> plan repo 3f2a9c1d
```

**To settle it, edit the file:** keep the right text and remove the three marker lines. The next command shares it. No text
is lost, and until then the version in the plan repo stays as it is, the body reads as empty (`NULL`) on this machine, and everything
else is synced. Only when the same file changes in the plan repo again, agi stops taking in changes until you settle it. agi never shares a
file with these lines, also when they are inside a code block; the number tells them from an example.

When one side deleted a file and the other changed it, agi keeps the changed file and says so. With a changed body it
keeps the record too.

**When agi stops** without a change, it says why and what to do. Your changes stay committed on this machine, and
the plans stay readable, except with the last of these reasons:

- a record changed on both sides after all, see [Known limits](#known-limits);
- somebody started a rebase or merge in the clone by hand;
- the history of the plan repo was rewritten or its branch deleted, see [When a secret was pushed](#when-a-secret-was-pushed);
- the newest commit holds [a path that agi refuses](plan-repo-reference.md#files);
- its `plan-repo.json` [needs a newer `agi`](plan-repo-reference.md#which-agi-may-use-it).

agi works out a merge first and then replaces each file in one step, so a crash leaves whole files, and the next command
finishes the work.

### Start over with a fresh clone

When the clone of one machine is in a state that agi cannot leave, replace it. You need no git for this, and the
plan repo and your teammates are not touched:

1. Find the folder: it is `plan-repos/<name>/` in [agi's data folder](plan-repo-reference.md#the-clone-on-a-machine), and a warning about the clone has its path. Copy the texts that you still need out of `clone/` in it. **What was not pushed is only there**: changes, bodies and claims.
2. Move that folder out of `plan-repos`: `mv ~/.local/share/agent-config/plan-repos/<name> ~/old-plan-repo`.
3. Run `agi run plan repo connect` in a connected code repo, in a terminal. It asks about the remote again. Texts that you [allowed](#when-it-is-no-secret) are asked again too.
4. Make the missing changes again, with agi and your editor. Then delete the old folder.

## Claiming a ticket

`agi run claim <ticket>` says that your session works on a ticket. `<ticket>` is its number in the tracker or its id, in any letter case.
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

**Takeover.** A claim is stale when its session changed nothing in the plan for 24 hours. Any change counts, such as a new
status; so does running `agi run claim <ticket>` again. Nobody loses a ticket by that alone: only `--take-over` takes it. When two people take
over one claim, the first push wins. When the owner is seen again before the takeover is pushed, the owner keeps the ticket, unless they
moved the claim to another session in the meantime: then the first push wins. The owner of a claim that was taken over reads it in their
[inbox](plan-repo-agents.md#the-inbox).

**Who was first.** agi takes the order from the commits on the plan branch, never from a clock. When a sync brings in two
open claims of one ticket, it releases the one that lost, with an event that names the winner, and a `warning:` line tells the
loser. This is why the [plan branch](#set-up-the-plan-branch) must refuse force pushes.

## PRDs

A PRD is one file, `prds/<product>/<slug>.md`, in [the clone](plan-repo-reference.md#the-clone-on-a-machine). `<product>` is the `id` of a
product in [`plan-repo.json`](plan-repo-reference.md#settings-file). The [prd commands](prd.md) number, find, check, make and remove PRDs.

- **Make one** with `agi run prd new <product> <slug> [<title>]`, then edit the file. Any `agi` command [shares](#sync) it, drafts too.
- **Remove one** with `agi run prd remove <id>`. The text stays in the git history. Prefer the status `archived`: the
  number of a removed newest PRD can be given again.
- **Two people who changed the same page** get both versions in the file, see [Conflicts](#conflicts).
- **Two PRDs with one id.** Two people can take the same id at once. Each sync looks for this before it pushes. The page
  whose push came first keeps the id. The later one gets the next number everywhere in its own file, and a `warning:`
  line names the other files of the plan repo that mention the old id. agi does not search code repos or trackers. When agi cannot change
  an id, it does not push until you edit the line that it names. Two pages that were pushed with one id without agi are settled the same way; when agi cannot change the id there, it only warns.
- **Secrets.** In a PRD, agi also blocks the shapes that [`agi run prd scan`](prd-scan.md) knows, such as `DB_PASSWORD=` with a value. The rest of [Secrets](#secrets) holds for them too.
- **A repository that is not connected** keeps the PRDs that the old [`products.json`](products.md#productsjson)
  lists. agi can list, number and find them there, and changes and deletes none of them. `/prd` writes nothing there.

## Sprints

The sprint pages and the roadmap are in `sprints/`, for the whole team and all products. `agi run sprint new` makes the page
of the next sprint, `take` and `drop` put tickets in and out of it, and `tally` adds up its points from the tickets.
`sprintDays` of [`plan-repo.json`](plan-repo-reference.md#settings-file) is its length. See [The sprint commands](sprint.md).

## Secrets

A secret that is pushed once stays in the history of the plan repo, for everyone who can read it. So agi looks at the
exact text of every change before it commits it, again after it merged two versions, and once more before each push. It looks for the
[shapes of known secrets](plans.md#agi-run-plan-publish---plan-name---project-dir---to-upstreamorigin) and for the credentials that agi itself stores, in the text
and in the name of each file. **It knows only those shapes.** A password in a sentence passes, so do not write one down.

A message names the file, the line and the kind, and never shows the secret. It names up to 50 files and counts the rest.

**In a command.** `agi run query`, `agi run plan new` and the plan screens refuse a write that holds a secret, and change nothing. Write it
again without the value, and say where the value is kept instead.

**In a file**, such as a body or a page that you edited: agi commits nothing on this machine and takes nothing in
until it is settled, and every command says so. Your changes wait in the clone. Take the value out with an editor and keep the rest of the
line, also in a `.json` file. When the secret is in the *name* of a file that was never shared, rename or delete that file.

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

As with [confirming a remote](plan-repo-reference.md#confirming-a-remote), this stops mistakes and not a hostile agent that has your shell.

### When a secret was pushed

1. **Rotate it first.** Revoke the value where it was issued and make a new one. Every clone and every backup may have a copy, and
   nothing below takes those back. Then the leaked value is worth nothing, and the other steps only tidy up.
2. **Look at what it was used for** since the push, in the logs of that service.
3. **Take it out of the current files.** Search the clone for a part of the value, with your editor or `grep -r`. Edit each file
   that has it, also the `.json` ones, and keep the rest of the line. A change of a field is an event of its own, and a [snapshot](#compacting-a-plan) can
   hold the value too: edit both, not only one of them. The next `agi` command brings the edit to every machine. Search again once everyone who was offline has
   synced: their old events can still have the value.
4. **Take it out of the history only if you must**, for example because the value cannot be rotated. Everyone has to stop using the plan repo meanwhile:
   1. Every member runs an `agi` command, such as `agi status`, until nothing waits on their machine.
   2. One person makes a fresh clone somewhere else, rewrites it with [`git filter-repo --replace-text`](https://github.com/newren/git-filter-repo), allows
      force pushes on the plan branch for a moment, pushes with `--force`, and turns the [protection](#set-up-the-plan-branch) on again.
   3. Each machine now says that the history was rewritten and changes nothing. [Start over with a fresh clone](#start-over-with-a-fresh-clone) there, and delete the old folder: it still has the secret.
   4. Ask the git server to remove its cached copies. GitHub, for example, keeps the old commits reachable by their id until its support removes them.

## Compacting a plan

Every change of a plan is an event with a file of its own, so a busy plan gets thousands of small files.
`agi run plan compact` folds them into a snapshot. **Nothing else starts a compaction**, and the plan reads the same
before and after it, on every machine.

| Command | What it does |
| --- | --- |
| `agi run plan compact --plan <name>` | folds the events that no snapshot has yet, and deletes the files of the events that were folded longer ago than `eventRetentionDays` of the [settings](plan-repo-reference.md#settings-file), 30 days by default |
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
text in the value of an event, to [take out a secret](#when-a-secret-was-pushed).

**What is lost.** Once the files are deleted, the plan has the current value of a field and who set it, but not the
values before it. git still has them: `git log -p -- plans/<MM-yyyy>/<slug>/progress/events` in your own clone of the
plan repo.

**Several machines.** Two people can compact a plan at the same moment, and somebody can be offline for months. Snapshots
and events are read together, and the newest event of a field wins wherever it is, so nothing has to be merged by hand
and a change that arrives late counts as if nobody had compacted.

**What it leaves alone:**

- Events that are not pushed yet, and the files of events whose snapshot is not pushed yet.
- An event that looks like it holds a [secret](#secrets), has a time in the future, or is larger than 1 MiB.
- A plan in which a ticket has two open claims. Only a sync that reaches the remote settles those, so run the command again after one.
- Plans in `.plans` of a code repo. Every branch there has its own copy of the events, and agi v0.36.0 and older would read the plan without its snapshots.

An event file that is gone without such a snapshot comes back, as every record does. A plan with a damaged snapshot is
refused with a message that names the file, and never shown without it.

## Known limits

| What you see | What to do |
| --- | --- |
| Somebody ran git or deleted files in the clone. Then agi can lose a text, share conflict markers, give a ticket to the claim that came second, or refuse every push because of a secret in a commit | [Start over with a fresh clone](#start-over-with-a-fresh-clone). Do not repair it with more git |
| Two people moved one plan while offline, from different versions of it, and one worked in it before the push. The sync of the second stops at a record that both have, and names a `git rebase` | Start over with a fresh clone on the second machine, and make that work again. To avoid it, let one person [move the plans](plan-repo-moving.md) |
| `agi run plan move --pages` was killed. Later the sync stops at a page, or a new run says that the plan repo has another page with this name, which nobody else has | Run the command again right after it was stopped. If it is too late for that, start over with a fresh clone and move again: the old folders still have everything |
| Your editor saved a body in the same instant in which agi brought in a new version of it. The saved text can be gone without a message | Look at the file after a command that ran while you were saving, and save again |
| Two commands ran at once, and one warns that a body was deleted on this machine and names the command that you just used | Nothing. The body was removed as you wanted |
| A teammate pushed a damaged body with their own git, such as one that is not UTF-8, and agi says to repair or delete it | Repair it. Deleting the file deletes the body for everyone |
| `origin` of a code repo uses an ssh alias as its host. agi takes the alias for the host, so on this machine the tickets and decisions of the repository are not found, and new records name the alias | Use the real host name: `git remote set-url origin git@github.com:team/app.git`, and give that host its key in `~/.ssh/config` |

Tried by hand on GitHub: Linux and macOS over ssh, and Windows over https, shared one plan repo. GitLab, Gitea and other servers were not tried.

## Left for later

These are not part of this version:

- **A shared server.** agi syncs with git when a command runs, and polls nothing.
- **A reconciler**, a model that proposes how to resolve decisions that contradict each other. Both decisions stay in the plan, and a person decides, with a new one that `supersedes` them.
- **A mirror to a tracker**, such as Kaneo. A plan is tracked in one place: choose the mode [`plan-repo` or `kaneo`](#the-four-modes).
- **Reading rights for a part of the plan repo.** Everyone on the team reads all of it.
