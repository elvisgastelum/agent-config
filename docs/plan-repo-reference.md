# Plan repo reference

The files, limits and checks behind a [plan repo](plan-repo.md). You need none of this to use one.

## Settings file

`plan-repo.json` at the root of the plan repo, committed:

```json
{
  "format": 1,
  "minAgiVersion": "0.38.0",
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
| `eventRetentionDays` | no | 30 | How long the files of folded events are kept after a [compaction](plan-repo.md#compacting-a-plan), from 1 to 3650 days |

The file is refused when it holds an unknown key, a key that is set twice or a value of the wrong
type, when it is larger than 256 KiB, and when it is not a regular file.

A code repo names its plan repo and its product with [`planRepo`](settings.md#plan-repo).

## Which agi may use it

`agi` checks `format` and `minAgiVersion` before anything else in the file. When it is older than the minimum, it says which version is needed, which one
is running, and the channel to switch to with the command. It also refuses a newer `format`: the
message names both format numbers and `agi self-update`. In both cases `agi` neither reads nor writes the plan repo, and pushes
nothing.

A machine learns of a raised minimum with the first command that reaches the remote after it, and refuses from then on, offline too. Nothing is lost:
what that machine had not pushed waits in its clone, and the first command after the update shares it.

`agi run plan repo create` writes `0.38.0` as the first minimum: the first release that can read plans with
[readable ids](plans.md#record-ids). A build with an older version writes its own. A later release does not raise it by itself. In a
plan repo that still lets in 0.37, `agi run plan new` prints a hint to raise it: 0.37 shares such a plan, but cannot read it.

Raise `minAgiVersion`, in [a clone of your own](plan-repo.md#add-a-product-or-a-git-server), when the team starts to use something that older versions do not know, and
update every machine first.

An untagged build, such as one from a plain `go build`, or a snapshot has no release version to
compare. It may use a plan repo whose `format` it knows, and says each time that it was not checked
against the minimum. A `make install` build from a clone with tags counts as the release it starts
from, and is checked.

## Layout

These paths are a contract between all versions of agi that read format 1:

| Path | Holds |
| --- | --- |
| `plan-repo.json` | the [settings](#settings-file) |
| `plans/<MM-yyyy>/<slug>/` | one plan, with the files that a [JSON plan](plans.md) has in a code repo |
| `prds/<product>/` | the [PRDs](plan-repo.md#prds) of one product, named by its `id` |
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
| `newer-settings` | the `plan-repo.json` of the plan repo while it needs a [newer `agi`](#which-agi-may-use-it) |
| `sync-*` | temporary files of a running [sync](plan-repo.md#sync) |
| `claims-read` | which events and snapshots are not about a [claim](plan-repo.md#claiming-a-ticket), so agi reads those once. It may be deleted |
| `claims-pushed` | takeovers of claims that agi saw in the remote. It may be deleted |
| `moved` | which plans this machine [moved](plan-repo-moving.md#moving-existing-plans), with a hash of their files. It may be deleted |
| `move/` | temporary files of a running move |
| `confirmed.json` | the remotes that you [confirmed](#confirming-a-remote) on this machine |
| `allowed-secrets.json` | hashes of the texts that you said are [no secrets](plan-repo.md#when-it-is-no-secret) |

`<name>` is the end of `host/path` of the remote, then a hash of all of it. Nothing in
`.plans/settings.json` can lead agi to another folder. Two spellings of a path that differ in case
count as two plan repos. The engines are outside the clone, so git never sees them.

**Nobody deletes, moves or renames shared files in the clone, or runs git in it.** agi does that: see
[Removing things](plan-repo.md#removing-things). When a clone is damaged, [start over with a fresh one](plan-repo.md#start-over-with-a-fresh-clone).
Do not delete `plan-repos`: changes that were not pushed yet are only there.

**The lock.** One lock covers the whole clone. Every agi command that reads or writes a plan there
holds it, so commands take turns, also in different terminals. A command waits up to 30 seconds, then
stops with a message and changes nothing. The system releases the lock when a command ends or
crashes, so a leftover `lock` file blocks nobody. agi does not hold it while it waits for the remote.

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
