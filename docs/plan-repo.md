# Plan repo

A plan repo is one git repository in which a team keeps the plans, PRDs and sprint pages of all its
code repos. A code repo is connected to it by [`planRepo`](settings.md#plan-repo) in its settings, and each
machine has one clone of it, which agi manages. The command that connects a repository and makes the
clone, and the sync with the remote, are not available yet.

## Layout

These paths are a contract between all versions of agi that read format 1:

| Path | Holds |
| --- | --- |
| `plan-repo.json` | the [settings](#settings-file) |
| `plans/<MM-yyyy>/<slug>/` | one plan, with the files that a [JSON plan](plans.md) has in a code repo |
| `prds/<product>/` | the PRDs of one product, named by its `id`. Reserved, not used yet |
| `sprints/` | the sprint pages and the roadmap. Reserved, not used yet |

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
| `lock` | the lock of the clone |

`<name>` is the end of `host/path` of the remote, then a hash of all of it. Nothing in
`.plans/settings.json` can lead agi to another folder. Two spellings of a path that differ in case
count as two plan repos. The engines are outside the clone, so git never sees them.

Do not delete `plan-repos`: plans that were not pushed yet are only there. Do not edit the clone yourself, except the [bodies](plans.md#bodies) of its records.

**The lock.** One lock covers the whole clone. Every agi command that reads or writes a plan there
holds it, so commands take turns, also in different terminals. A command waits up to 30 seconds, then
stops with a message and changes nothing. The system releases the lock when a command ends or
crashes, so a leftover `lock` file blocks nobody.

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
  and says why, also for a plan in `.plans`, because the list of plans would not be complete.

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
| `eventRetentionDays` | no | 30 | How long folded events are kept after a compaction, from 1 to 3650 days |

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
