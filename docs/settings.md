# Plan settings

Plans are always JSON. The settings only choose how plan work is tracked: the tracking mode, and
the Kaneo instance and project. There is no storage-mode setting.

## Files and precedence

A later layer wins field by field. A field a layer leaves out falls through to the layer below it.
Tracking defaults to `local` when no layer sets it.

| Layer | Level | File | Committed |
| --- | --- | --- | --- |
| 1 | global (lowest) | `plans` and `kaneoInstances` members of `config.json` in `$XDG_CONFIG_HOME/agent-config/` (default `~/.config/agent-config/config.json`) | no |
| 2 | repo / team | `.plans/settings.json` in the current checkout | yes |
| 3 | personal (highest) | `.plans/settings.local.json` in the main checkout | no, gitignored (`.plans/.gitignore` lists it) |

The personal file lives in the main checkout, so every linked worktree of the repo shares it (a bare repository's worktrees each keep their own).

## Fields

- `tracking`: `local`, `git`, `plan-repo` or `kaneo`. `agi` v0.36.0 and older refuse a file with `plan-repo`, so update every machine and CI first.
- `kaneo.url`: http or https URL of the Kaneo instance.
- `kaneo.instance`: name of an entry in the global `kaneoInstances` list. Set `url` or `instance`,
  not both. Either one sets the instance URL.
- `kaneo.project`: the Kaneo project.
- `minAgiVersion`: the oldest `agi` that may work in the repository, in the committed
  `.plans/settings.json` only. See [Minimum agi version](#minimum-agi-version).
- `planRepo.remote` and `planRepo.product`: the team's plan repo and this repository's product in
  it, in the committed `.plans/settings.json` only. See [Plan repo](#plan-repo).
- `hosts`: the kind of git server behind a host, in the committed `.plans/settings.json` only. See
  [Git server of a host](#git-server-of-a-host).

Example repo file:

```json
{
  "tracking": "kaneo",
  "kaneo": { "instance": "work", "project": "RIG" }
}
```

Example global `config.json` excerpt:

```json
{
  "plans": { "tracking": "local" },
  "kaneoInstances": [{ "name": "work", "url": "https://kaneo.example.com" }]
}
```

## Configuration screen

The TUI main menu has a "Configuration" entry, after "Doctor", that opens the Configuration screen.
The screen has four tabs: Global, Repository, [Kaneo](kaneo.md#configuration-screen) and Channel.

The Global tab has two lists. Enter on a row saves it to `config.json`, and to nothing else.

**Track progress** is where the progress of plans is tracked, in every repository that does not set its own. It is
`plans.tracking`, the same setting as that of the [Track progress item](#the-track-progress-item):

| Mode | Saved as `tracking` | Meaning |
| --- | --- | --- |
| `solo` (default) | `local` | Plans stay on this machine |
| `shared` | `git` | Plans are committed in this repository |
| `plan-repo` | `plan-repo` | The plans of all repositories of a team are in one git repository, their [plan repo](plan-repo.md) |
| `kaneo` | `kaneo` | Tracked in [Kaneo](kaneo.md) |

**Updates of your team in Claude Code** is the [`inboxMode`](#inbox-mode).

- When the Track progress item is installed for your user, saving also updates its files, and the tab says how many changed. What you edited inside the block or the values of `agi` is written again. A part that the new mode does not need is taken out, but not when you edited it.
- After saving `plan-repo` a page names the next steps when the repository of `agi` has no plan repo yet, or this machine has no clone of it.
- The Kaneo instance, URL and project are left as they are. The file is rewritten in the normal format; members this version does not recognize are kept, after the ones it knows.
- When `config.json` is not valid JSON or not a JSON object, or when its `plans` or
  `kaneoInstances` member does not parse, the tab shows the error and refuses to save, so a bad
  file is never overwritten. Fix the file and open the screen again. An `inboxMode` that this version does not know is shown and kept. The modes can still be saved, except `plan-repo` while the Track progress item is installed, since its hooks go by the `inboxMode`.

### Repository tab

The Repository tab covers the same scope that `--project <dir>` selects: the repository containing
that directory, or the current directory when none is given. It has two sections:

- Team (committed): `.plans/settings.json` in the checkout you are in.
- Personal (this machine): `.plans/settings.local.json` in the repository's main checkout. In a
  linked worktree that is the main checkout, not the worktree; a linked worktree of a bare
  repository has no main checkout, so it uses its own `.plans`. The file is git-ignored, and
  `.plans/.gitignore` is created to list it.

Each section lists `inherit` and the four modes of the Global tab. Enter on a row saves it to that section's file
and changes only `tracking`. `inherit` clears `tracking`, so the layer below decides: Team inherits
the global setting and Personal inherits the Team setting. Kaneo fields, a `minAgiVersion`, a `planRepo` and `hosts` already in the file are kept.

- When the Track progress item is installed for this repository, saving the Team section also updates its files.
- Saving `plan-repo` in a repository without a [plan repo](plan-repo.md) offers to create one or to connect to the one of your team. The command runs in your terminal, where it [asks you to confirm the remote](plan-repo-reference.md#confirming-a-remote). The commands come with an item, so without one a page says to install Track progress first. You can also do it later: the mode is saved already, and plans stay in `.plans` until then.

Precedence is unchanged: global < team < personal.

Outside a repository, or when no project directory is known, the tab is disabled and says to run
`agi` from a checkout or pass `--project <dir>`. The Global tab still works.

An unusable layer file (invalid JSON, not a JSON object, a bad value, an unknown member, or a key
whose name contains `token`) is shown as an error for that section and is never rewritten, so
nothing in it is silently dropped. The other section keeps working.

Keys: left or right (or tab) switch tabs, up and down move the cursor, enter saves, and esc goes back.

There is no storage-mode control. Plans are always JSON.

### Channel tab

The Channel tab lists `stable`, `development` and `experimental` of the installed release line, the same three of each other line, and a build of a branch. The followed one is marked (current).

Opening the tab looks up the published releases and changes nothing.

A choice that is not available says so. Under the list, the tab gives the reason and the next command. The reasons are:

- a Homebrew, Scoop or `go install` copy, which has only stable main-line releases
- no install receipt, or one that cannot be read
- a development build that no release replaces
- git or Go missing, or Go older than 1.21, for a branch build
- no published release yet
- no connection
- a release that could lose saved settings: older than v0.33.0 on the main line, or than v0.35.0-gueyp.exp.1 on the gueyp line

Enter on such a row checks again.

Enter on an available row does what `agi self-update --channel`, `--line` or `--branch` does. It checks again. When there is another version to install, it asks, saves a restore point, replaces the binary and re-applies the installed items; then the app closes, or offers to try again when the re-apply failed. When only the followed channel changes, it saves that without asking, and the app stays open.

The branch row asks for the branch name and an optional path of a local checkout. The build is unsigned, so the question shows the commit and starts on No.

Esc cancels a check, a download or a build. Once the new version is being put in place, it runs to its end, also when you quit.

The choice is saved as `channel` only after the switch succeeded. "Restore the previous version" in the main menu undoes it.

See [Branch builds](install.md#branch-builds), [Restore point](install.md#restore-point) and the [Release channel](#release-channel) section.

## Minimum agi version

A repository can say which `agi` it needs:

```json
{
  "minAgiVersion": "0.36.0",
  "tracking": "git"
}
```

The value is a release version without a leading `v`, such as `0.36.0` or `0.36.0-exp.1`. Only the
committed `.plans/settings.json` may set it: it is an error in `.plans/settings.local.json` and an
unknown field in `config.json`.

`agi doctor` checks the current repository and the saved projects. For each one whose minimum the
running `agi` does not meet, it prints a `repo agi version` warning with the command that updates
it. For a pre-release minimum outside the channel you follow, it also names the way to that channel.
It only warns and blocks nothing. The Configuration screen keeps the key when it saves.

| Running build | How it compares |
| --- | --- |
| A release `X.Y.Z` | As `X.Y.Z` |
| A `-dev.N` or `-exp.N` release | Before its `X.Y.Z` |
| A gueyp release `X.Y.Z-gueyp.*` | Against a main minimum, as main `X.Y.Z`: its number says which main release it follows. Against a gueyp minimum, in gueyp release order |
| A branch build or a `make install` build | As the release it starts from |
| An untagged `0.30.0-dev` build or a snapshot | It cannot be compared, so doctor warns |

A gueyp minimum counts as its main `X.Y.Z` for a build of the main line. A gueyp release takes the
number of the newest main release, so the comparison holds only when `main` was merged into `gueyp`
before that release.

Binaries released before this key, such as v0.35.0 and v0.35.0-gueyp.exp.1, do not know it. They name
no version: `agi run plan new`, `agi run plan progress` and the Repository tab fail with
`minAgiVersion: unknown field`, and `agi doctor` says nothing. Update every machine before you commit
the key.

## Plan repo

A code repository can name the [plan repo](plan-repo.md) of its team and its own product there.
[`agi run plan repo connect`](plan-repo.md#start) writes it:

```json
{
  "planRepo": { "remote": "git@github.com:team/plans.git", "product": "yoomi" }
}
```

Set both keys. `remote` is an `https://host/path`, `ssh://user@host/path` or `user@host:path` URL
without credentials, and `product` is the `id` of a product in the plan repo. Only the committed
`.plans/settings.json` may set them: they are an error in `.plans/settings.local.json` and an
unknown field in `config.json`.

`agi run plan` and `agi run query` then use agi's clone of the plan repo, and stop when this machine
has none; see [How agi finds the plans](plan-repo-reference.md#how-agi-finds-the-plans). Binaries released before this key, up to v0.36.0, fail with
`planRepo: unknown field`, so update every machine before you commit it.

## Git server of a host

A code repository can say which kind of git server is behind a host:

```json
{
  "hosts": { "git.example.com": "gitlab" }
}
```

The value is `github`, `gitlab`, `gitea` or `git`. Write the host in lower case and without a port.
Only the committed `.plans/settings.json` may set it: it is an error in `.plans/settings.local.json`
and an unknown field in `config.json`.

`agi` uses it to pick the tool that opens the pull request of a plan: `gh`, `glab` or `tea`. With
`git` it opens none. You need it when several of these tools have a login for one host. It does not
change `agi run plan progress`, which reads the `hosts` of the plan repo.

Binaries released before this key, up to v0.40.0, fail with `hosts: unknown field`, so update every
machine before you commit it.

## Validation

These fail with a message that names the file and the field:

- unknown fields
- unknown values
- empty strings
- non-http URLs
- an unknown instance name

For example: `/path/to/repo/.plans/settings.json: tracking: unknown value "svn" (want local, git, plan-repo or kaneo)`.

Any field whose name contains `token` is rejected. Kaneo tokens never go in these files.

An invalid `plans` or `kaneoInstances` in `config.json` does not stop the config from loading for
everything else. The error appears when plan settings are resolved. Saving the config keeps the
recognized values and unknown fields, and drops token fields, values of the wrong type (for example
a number for `tracking`), and `kaneoInstances` entries missing a string `name` or `url`. An unknown
field in `plans` or `kaneoInstances` is still reported as an error until it is removed. A
`config.json` with no plan settings and no Kaneo instances saves exactly as before.

## Release channel

`channel` in the global `config.json` is the channel you want. The install receipt beside the binary
keeps recording what is installed. Without `channel`, nothing is compared.

| Choice | Saved as |
| --- | --- |
| A release channel | `{"name": "stable"}`, `"development"` or `"experimental"`, on the installed line |
| A release channel of a named line | `{"name": "experimental", "line": "gueyp"}` (`main` or `gueyp`) |
| A build from a branch | `{"name": "branch", "branch": "feat/x", "checkout": "/path/to/clone"}`; without `checkout`, a clone agent-config manages |

- `agi self-update --channel <name>` (or `--pre`, `--stable`), `--line <line>` or `--branch <name>`, or the Channel tab of the Configuration screen, saves the
  channel, with the line in the receipt, once the receipt follows it. A dry run, a declined or failed update, and a run without one
  of those flags save nothing. The rest of `config.json` is left as it is.
- `agi doctor` prints a `channel` warning when the saved channel and the receipt differ, with the
  command that follows the saved one and the command that keeps the installed one. For a
  line that `agi self-update --line` refuses it gives the reason instead. It prints nothing
  when they match or when there is no receipt, as with Homebrew, Scoop or a source build; a receipt that cannot be read is reported. When a
  source build replaced an installed binary and its receipt is still there, `agi self-update` refuses
  to run, so doctor says to reinstall a release or to remove `channel` instead.
- `install.sh` and `install.ps1` write only the receipt. After reinstalling with another channel, run
  the command `agi doctor` shows.
- Saving the channel does not change what a plain `agi self-update` installs: that follows the
  receipt. So a saved branch is never built on its own: `agi doctor` names the
  `agi self-update --branch` command that does it ([Branch builds](install.md#branch-builds)).
- A branch name may have letters, digits and `-_./+#@=,`, and must not start with `-`.
- A `channel` this version cannot read is always reported by `agi doctor`, also without a receipt,
  and kept as it is.
- `agi doctor` also prints an `unsigned build` warning while the installed `agi` is built from a branch,
  with its commit and the command that goes back to a release.
- Only this file can choose a channel. In `.plans/settings.json` or `.plans/settings.local.json`,
  `channel` is an unknown field and an error.

## Inbox mode

`inboxMode` in the global `config.json` says when hooks show a Claude Code session [what its team changed](plan-repo-agents.md#the-inbox-in-claude-code):

```json
{
  "inboxMode": "deltas"
}
```

It is `deltas` (the default), `session-start`, `checkpoints` or `off`. The settings of a repository cannot set it.
Choose it on the Global tab of the [Configuration screen](#configuration-screen), which also updates the installed hooks.
After editing the file by hand, run `agi install`.

`agi` cannot use any other value. It keeps such a value in the file when it saves, the hooks show nothing, and Claude Code tells you so when a session starts.

## The Track progress item

`agi install track --tracking <mode>` saves the tracking mode and installs what agents need for it. The modes are those of the
[Global tab](#configuration-screen), and both show the same value, since there is only one setting.

| Scope | Setting | Installs |
| --- | --- | --- |
| Your user | `plans.tracking` in `config.json` | A block of rules in the instructions file of each runtime. With `plan-repo` also the [inbox hooks](plan-repo-agents.md#the-inbox-in-claude-code) of Claude Code and the [MCP server](plan-repo-agents.md#the-mcp-server). With `kaneo` also the parts of [the Kaneo mode](kaneo.md#the-kaneo-mode) |
| `--project <dir>` | `tracking` in the committed `.plans/settings.json` | The block, with `plan-repo` the MCP server, and with `kaneo` the parts of the Kaneo mode. The hooks belong to your user, so install them there |

- Without `--tracking` the saved mode is kept, or `solo` is used when there is none.
- After the install `agi` prints what is left to do, for example to create or connect a plan repo.
- With `plan-repo`, `/continue`, `/brief` and `/planning` of the same scope get the [rules of a plan repo](plan-repo-agents.md#what-the-actions-do-in-a-plan-repo). Another mode takes them out again.
- `kaneo` needs the address of your server: `agi install track --tracking kaneo --url <url>`. `--url` belongs to that mode only. The address stays saved when you choose another mode, so you can go back without it.
- The `kaneo` item of v0.36.0 and older is now this mode. See [From the kaneo item](upgrading.md#from-the-kaneo-item).
- `agi uninstall track` takes out the block, the hooks, the servers and the Kaneo parts. The `agi` server stays when the `mcp-server` item is installed too. `tracking` of a project gets its earlier value back. `plans.tracking` of your user stays, since `agi run plan` uses it also without the item.
- While `agi` cannot read `.plans/settings.json`, for example because a newer version wrote it, `agi install` leaves what the item installed there as it is, and `agi uninstall` refuses `--runtime` for only some of its runtimes.

## Unknown items and keys in config.json

A different agent-config version may have saved catalog items or keys in `config.json` that this
version does not have, or names of components and runtimes. Loading and saving keeps them unchanged, so switching versions loses nothing.
Kept items are written after the known ones.

An unknown item is not installed or updated. `agi install` and the re-apply after an upgrade leave
its files and records alone. A full `agi uninstall` removes its files and its saved entry. Files
installed by an item this version does not have, and that no saved entry names, are still removed
by a full install, unless a newer version installed them.

`agi status`, `agi catalog` and the Catalog and Uninstall screens list such an item as "not in this
version" and offer to uninstall it. `agi status` shows a file of a kind only a newer version supports
as `unknown`.

To remove one unknown item, run `agi uninstall <item> [--project <dir>] [--runtime <runtime>]`. It
works from the saved records. With `--runtime`, a file the item's other runtimes share (such as a
project's `AGENTS.md` block) cannot be put back, so reinstall the item with a version that has it.

The committed `.plans/settings.json` and the personal `.plans/settings.local.json` are different:
they still reject unknown fields.
