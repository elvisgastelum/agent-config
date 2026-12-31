# Upgrading

- From an older `agi`: [Update through v0.35.0](#update-through-v0350), [Commands under agi run](#commands-under-agi-run) and [Later updates](#later-updates).
- From the TypeScript CLI: [the one command](#the-one-command).

## Update through v0.35.0

Every machine on the main line must run v0.35.0 before it gets v0.36.0 or later. v0.36.0 renames commands that installed hooks call, so the hook entries must be rewritten in the same step as the update. v0.35.0 is the first version whose `agi self-update` has the new binary do that before it returns. v0.34.0 and older only replace the binary: the hooks keep the old command names until the next `agi` command you run yourself, because a hook never starts the re-apply. Until then guard hooks can block the agent's tool calls.

`agi --version` prints the version you have. A version with `-gueyp` belongs to the gueyp line: do not run the install script commands of this section there. They move the install to the main line. v0.36.0 and later switch back with `agi self-update --line gueyp --channel experimental`; with v0.35.0 only the install scripts of the `gueyp` branch do. See [The gueyp line](install.md#the-gueyp-line).

The install scripts put `agi` in `~/.local/bin`. If yours is in another folder, add that folder to every script command below, `--bin-dir <folder>` or `-BinDir <folder>` on Windows. Otherwise you get a second copy and keep running the old one.

**From v0.35.0**, run `agi self-update`, then restart the running agent sessions. That is all.

**From v0.34.0 or older**, install v0.35.0 by number first. Linux and macOS:

```sh
curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.sh | sh -s -- --version 0.35.0
agi install
agi self-update
```

Windows (PowerShell):

```powershell
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.ps1))) -Version 0.35.0
agi install
agi self-update
```

The install now follows the stable channel. If you followed another one, end with `agi self-update --channel <name>` instead.

**Homebrew and Scoop** install only their newest version and never re-apply the items, so v0.35.0 changes nothing there. Run `agi install` right after every upgrade:

```sh
brew upgrade --cask elvisgastelum/tap/agent-config
agi install
```

```powershell
scoop update agent-config
agi install
```

**A machine that already jumped over v0.35.0** is repaired by `agi install`. Then restart the running agent sessions.

### Going back from v0.35.0

v0.34.0 and older have no `agi self-update --restore`, and they save no restore point. So right after the update there is nothing to restore, and `--restore` says so. To go back, install the earlier version by number and re-apply its items:

```sh
curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.sh | sh -s -- --version 0.34.0
agi install
```

```powershell
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.ps1))) -Version 0.34.0
agi install
```

This does not bring back an earlier `config.json`. v0.33.0 and v0.34.0 keep the settings they do not know; an older version drops them. Every later `agi self-update` saves a [restore point](install.md#restore-point) first.

## Commands under agi run

v0.36.0 moves the commands of catalog items under `agi run`, with no aliases. An old name exits 2 and prints the new command and the item to install. `agi run` lists the commands of your installed items. A command other than `hook` and `statusline`, which your agent's settings run, also needs one of its items installed.

| Old command | New command | Comes with the item |
| --- | --- | --- |
| `agi products` | `agi run products` | `prd`, `sprint` |
| `agi company` | `agi run company` | `sprint` |
| `agi prd` | `agi run prd` | `prd`, `sprint` |
| `agi sprint` | `agi run sprint` | `sprint` |
| `agi fix-claude-code` | `agi run fix-claude-code` | `fix-claude-code-permissions` |
| `agi delegate` | `agi run delegate` | `model-ladder`, `continue`, `brief`, `t3-code-integration` |
| `agi hook` | `agi run hook` | `model-ladder`, `commit`, `brief`, `planning`, `prd`, `sprint`, `track` |
| `agi statusline` | `agi run statusline` | `statusline` |
| `agi plan` | `agi run plan` | `planning`, `continue`, `brief`, `track`, `mcp-server` |
| `agi query` | `agi run query` | `planning`, `continue`, `brief`, `design-source-of-truth`, `track`, `mcp-server` |

Update your own scripts. Installed skills, hooks and the status line are rewritten by the re-apply.

**Homebrew and Scoop** never re-apply, so run `agi install` right after `brew upgrade` or `scoop update` (the commands are [above](#update-through-v0350)). Until then the hooks still call the old name and guarded tool calls are blocked.

Project hooks are committed, so the whole team updates together (see [Teammates](#teammates)). `agi doctor` names the entries left.

## From the kaneo item

After v0.36.0 the item `kaneo` is the mode `kaneo` of the item [`track`](settings.md#the-track-progress-item). You need not do anything: the update, or `agi install` with Homebrew and Scoop, moves an installed `kaneo` item over. It asks nothing.

- The skill, the agent and the MCP server stay as they are, in the same files. The rules of your user get one more sentence, about repositories with another `tracking`. The files in a repository do not change at all.
- `agi status` and `agi catalog` list `track` instead of `kaneo`.
- When you had saved no tracking, Kaneo is now the tracking of your user, so new plans of `agi run plan new` get the tracker `kaneo`. Existing plans keep theirs. `agi run plan progress` reads the state of such a plan from Kaneo, so it needs the address (`kaneo.url`) and the project ID (`kaneo.project`) in `.plans/settings.json`, and a [token](kaneo.md#tokens), which the item itself does not; it stops and names what is missing. To go back: `agi install track --tracking solo`, which also takes the Kaneo parts out.
- `agi` writes no `tracking` into the `.plans/settings.json` of a repository. To save it for the team there, run `agi install track --tracking kaneo --project <dir>`.
- When `track` was installed too, in its `kaneo` mode, the two become one item for the runtimes of both.
- When another tracking than `kaneo` is saved for your user or for the repository, `agi` cannot know which one you want. It leaves everything there as it is, and each `agi install`, and the re-apply after the update, prints the two commands to choose from. Until then `agi` does not update the files of `track` in that scope.
- A repository whose folder is gone, or whose `.plans/settings.json` `agi` cannot read, is left alone and named.

**Teammates** on v0.36.0 or older are not affected: a repository keeps the same files, and their `agi` goes on with its own `kaneo` item.

**Going back.** `agi self-update --restore` brings back the `config.json` and the records from before the update, with the `kaneo` item. Without a restore point, an older `agi` does not know `track`: from v0.33.0 on it lists the item as `not in this version` and leaves its files alone, and an even older one drops it from `config.json`. Install the `kaneo` item there again to manage the files.

v0.37.0 leaves files of `track` behind when you go back after you changed its mode. The inbox hooks of `plan-repo` then block every prompt in Claude Code, because the older `agi` does not know them. Run `agi uninstall track` in v0.37.0 before you go back, and `agi uninstall track --project <dir>` for each repository where you changed the mode. If you went back already, run `agi self-update --restore` to return to v0.37.0, uninstall `track` in the same way, then run `agi self-update --restore` again. v0.37.1 and later remove these files themselves. Updating from v0.37.0 to one of them replaces the restore point, so `--restore` then goes back to v0.37.0 and no longer to the version before it.

| Old command | New command |
| --- | --- |
| `agi install kaneo --url <url>` | `agi install track --tracking kaneo --url <url>` |
| `agi uninstall kaneo` | `agi uninstall track`, or `agi install track --tracking <mode>` for another mode |

`agi install kaneo` keeps doing what it did, so scripts go on working. It makes a `track` entry, says so on stderr, saves no `tracking` in a repository, and refuses in a scope that is in another mode. `agi uninstall kaneo` takes the `kaneo` mode out, and refuses when `track` is in another one.

## From the TypeScript CLI

These sections, up to [Teammates](#teammates), are for a machine that has the TypeScript agent-config 0.26 installed. Run one command per machine, not per repo.

## The one command

Linux and macOS:

```sh
curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.sh | sh
```

Windows (PowerShell):

```powershell
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.ps1)))
```

The script installs `agi`. When it finds a TypeScript 0.26 install, it runs `agi finish-upgrade --yes` itself. That command rewrites the TypeScript manifest and hook records in the Go format, swaps the node hooks and the status line for `agi` entries, removes the `.mjs` hooks and `statusline.sh`, re-applies every scope, then removes the TypeScript checkout and wrappers. A failure puts every file back and the TypeScript install keeps working. See [handoff.md](handoff.md#finishing-the-upgrade) for the steps, and [install.md](install.md#taking-over-a-typescript-install) for the take-over in `install.sh` and `install.ps1`.

## Layout older than 0.26

`agi` refuses a layout older than 0.26 (pre-rename `model-ladder` folders, `MODEL_LADDER_*` variables) and exits 1 before it touches the disk. See [handoff.md](handoff.md#layout-older-than-026). Update TypeScript to v0.26.0 first, then run the Go installer:

```sh
curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/v0.26.0/install.sh | AGENT_CONFIG_REF=v0.26.0 bash
curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.sh | sh
```

These are the two lines `agi` prints. A test in `internal/handoff/detect` compares them with what `agi` prints.

## Breaking change

Every machine runs the upgrade once. The TypeScript manifest and hook records are rewritten, so 0.26 cannot read them back. Do not run the TypeScript CLI after the upgrade.

## Teammates

Project-scope hooks that `agi` writes call `agi` in exec form (`{"command":"agi","args":["run","hook","<name>"]}`, see [windows.md](windows.md#hook-shell-entry-form-and-the-fixed-shim)). Guard events carry `onFailure: "block"`, so on a machine without `agi` on `PATH` the hook fails to start and blocks the tool call (fail closed). `agi doctor` there warns `project hooks`.

Every teammate must upgrade `agi` before re-applying a shared repo. Upgrade first, then run `agi apply` (or re-apply from the TUI).

## Later updates

From v0.35.0 on, `agi self-update` replaces the binary and has the new one re-apply the installed items, in your user settings and in every saved project, before it returns. There is no second command to run; restart running agent sessions to load the result. If the re-apply fails, the update stays and the warning names the command to run. See [install.md](install.md#receipt).

After `brew upgrade` or `scoop update`, run `agi install`. Until then the first `agi` command, other than `agi catalog` or a plan command (`agi run plan`, `agi run query`), re-applies the items, but hooks and the status line do not.

## Package channels

Homebrew cask and Scoop get main-line stable releases only. Pre-releases come from `next` on two channels: `development` (`vX.Y.Z-dev.N`) and `experimental` (`vX.Y.Z-exp.N`); see [release.md](release.md#channels-and-lines). To test one, opt in with `--channel development` or `--channel experimental` (`-Channel` for `install.ps1`); `--pre` and `-Pre` mean `development`:

```sh
curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.sh | sh -s -- --pre
```

```powershell
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.ps1))) -Pre
```

A `v0.30.0` to `v0.33.0` install that followed pre-releases with `--pre` cannot update itself onto `-dev` or `-exp` releases, which are signed on `next`; run the `--pre` one-liner above once to move it to `development` ([release.md](release.md#old-030x-binaries-on-the-pre-channel)).

To undo the last update or switch of an `install.sh` or `install.ps1` install, run `agi self-update --restore`: it brings back the previous version with its configuration and items, without a download ([install.md](install.md#restore-point)).

To roll back after a bad release, pin an earlier version with `--version <v>` (`-Version <v>`); see [release.md](release.md#rollback).

### Package-channel installs with a TypeScript install

A package-channel install does not run `finish-upgrade`. If the machine has a TypeScript install, the post-install message says:

```text
If this machine has a TypeScript agent-config install, finish the upgrade once with:
  <absolute path>/agi finish-upgrade
```

It names the absolute path because TypeScript wrappers earlier on `PATH` can shadow a bare `agi`.

| Channel | Command in the message |
| --- | --- |
| Homebrew cask | `$(brew --prefix)/bin/agi finish-upgrade` (the caveats print it expanded: `/opt/homebrew/bin/agi` on Apple silicon, `/usr/local/bin/agi` on Intel) |
| Scoop | `<scoop dir>\apps\agent-config\current\agi.exe finish-upgrade` (printed with the real path) |

Or run the `install.sh` one-liner above (`install.ps1` on Windows), which runs `finish-upgrade` itself. Until it is done, `agi doctor` prints `warn typescript install` and exits 1, and the start-up notice points at `agi finish-upgrade`.

## Known limit

Windows take-over gaps (RIG-113): see [windows.md](windows.md#known-limits).

## See also

- [Intentional differences](intentional-differences.md) from TypeScript 0.26.
