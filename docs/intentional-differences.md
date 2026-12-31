# Intentional differences from TypeScript 0.26

The Go `agi` follows the TypeScript 0.26.x CLI with strict parity. This page lists where it deliberately does not. The summary comes first; the full list follows, one page per differences file.

## Summary

### Hooks are agi subcommands

Hooks run as `agi run hook <name>` in exec form (`command` plus `args`, no shell). There are no `.mjs` files and no `node`. See [windows.md](windows.md#hook-shell-entry-form-and-the-fixed-shim).

### Item commands under agi run

TypeScript 0.26 has no `run`. Go's `agi run` lists the commands of the installed items and runs one, such as `agi run plan progress`. Under `agi run`, `--help` is per command: `agi run plan progress --help` shows only that command's help. Every other `--help` prints the root text. The item texts name these commands as `agi run <command>`, where 0.26 wrote `agent-config <command>`.

### Status line

The status line is `agi run statusline`. Go writes no `statusline.sh` and needs no `jq`. Inside a `.plans` folder it shows the branch of the project, and inside a bare repository no branch, so that git runs no program a planted repository names. See [agi's own git calls](planning-guard.md#agis-own-git-calls).

### The fixed hook shim

User-scope hooks call a fixed shim under `<data dir>/bin`. On Linux and macOS it is a POSIX sh script that finds `agi`, so switching install channels needs no re-apply. On Windows it is the `agi.exe` launcher from the release zip, which runs the `agi.exe` named in `agi.target`.

### Uninstall in any order

TypeScript removes a shared file or folder only with the item that created it, so uninstalling that item first leaves an empty file or folder. Go passes what an undone record proves to the records that stay, and the last one removes it (IPT-78). A shared file agi created stays when it holds the user's blank lines, a comment or another JSON layout, where TypeScript deletes it. Removing T3 or Design keeps what the user deleted, their settings and hooks, and edits to composed files it does not change, and names the copy of the ones it does. See [uninstall.md](uninstall.md#shared-files-and-folders).

### Fail-closed project hooks

Project-scope hooks call `agi` from `PATH`, and guard events carry `onFailure: "block"`. Without `agi` the hook cannot start and blocks the tool call. `agi doctor` has a `project hooks` check for it (RIG-84); TypeScript had none.

### Install channels

`install.sh`, `install.ps1`, Homebrew and Scoop install a release binary. `make install` builds from a clone. TypeScript installed from a git clone with its own installer. See [install.md](install.md).

The channel the user picked is saved as `channel` in the global `config.json`, and `agi doctor` adds a `channel` line only when it differs from the install receipt. It adds an `unsigned build` line while `agi` is built from a branch. See [settings.md](settings.md#release-channel).

### Item maturity

Every item has a maturity: `stable`, `development` or `experimental`. An item that sets none is `stable`, and every current item is, `prd` and `sprint` included. The binary's channel comes from its version: `X.Y.Z` is stable, `X.Y.Z-dev.N` development and `X.Y.Z-exp.N` experimental; a build whose version is not a release (a plain `make install` between tags, a snapshot) counts as experimental. A channel shows the items at its maturity or below, in the order stable < development < experimental, in `agi catalog`, the TUI and the install error's list of items. `agi catalog --json` adds `"maturity"` to every item (`testdata/differences/maturity.yaml`).

Installing an item above the channel exits 2 and names the command that switches channel (`agi self-update --channel <maturity>`); uninstalling it stays allowed. Installed items the channel hides stay installed, and a self-update that ends on such a channel warns about each one. TypeScript 0.26 has no maturity. See [release.md](release.md#item-maturity).

### prd and sprint are Go-only

The catalog has five Go-only items. Two are `prd` (the `/prd` action) and `sprint` (the `/sprint` action), each with a guard hook, so every catalog listing names them after `planning`. After them come `track`, which sets [where progress is tracked](settings.md#the-track-progress-item), and `mcp-server`, which registers [the MCP server](plan-repo-agents.md#the-mcp-server) `agi run mcp`. The fifth is `guide`, described below. The commands behind them are `agi run prd` and `agi run sprint`. TypeScript 0.26 has no counterpart. See [prd.md](prd.md) and [sprint.md](sprint.md).

### guide is Go-only

`agi guide` prints how to use agi: an overview, and a page for each command, item, workflow and concept. `agi guide --serve` shows the guide for people as a local website, and `agi guide --epub` writes it as an EPUB, both in English or, with `--lang=es-MX`, in Spanish. The item `guide` installs the overview as the skill `agi`, with a short always-on block, and catalog listings name it last. A user-scope install or update adds it on its own, for the runtimes of what is installed at user scope, or the detected ones when a bare `agi install` finds nothing there; `agi uninstall guide` removes it and it stays away from the runtimes it was removed from. The parity replay builds agi without it. agi remembers its removal as `guideRemovedFrom` in the global `config.json`. TypeScript 0.26 has none of these. See [guide.md](guide.md).

### products and company are Go-only

`agi run products` lists the products of the team's plan repo, or in a repository that is not connected those of the old `products.json`. `agi run company` shows the company folder in that file. agi no longer writes the file. TypeScript 0.26 has no counterpart, so no parity golden covers them: they have Go-only goldens under `testdata/golden/products`, reviewed by hand. See [products.md](products.md).

### Design source of truth rename

Go renamed the item `figma-source-of-truth` to `design-source-of-truth` and its `--figma-*` flags to `--design-*` (ACG-27). The old flags (`--figma-design-led`, `--figma-frontend`, `--figma-backend`, `--figma-other`, `--figma-human-review`) worked as deprecated aliases until v0.36.0 removed them: each is now an unknown option, exit 2, and the message names the `--design-*` flag. Saved entries under the old id load as the new one, one-way. Files the old id installed are retired as the renamed item's own (ACG-84): installing the renamed item, or a bare `install`, undoes the manifest records the old id left that the new item no longer writes, whatever version recorded them, restoring what they replaced; a file changed since install is kept, as with any removal. Both `install` and `uninstall` accept the old id as the renamed item, and `uninstall` removes both ids' records. See [handoff.md](handoff.md#one-way-alias-and-minimum-version).

The design skill's labels are tool-neutral too (ACG-76): the brief's `Design gate:` line (was `Figma gate:`), a ticket's `Design:` line (was `Figma:`), the run argument `design=required` (was `figma=required`) and the requirement origin `not_in_design` (was `not_in_figma`). Writers use the new names; the old ones stay accepted as aliases with no removal date, because `/continue` and existing briefs, tickets and plan stores use them.

The plan store's `figma_*` tables are now `design_*`; read-only views keep the old names. agi moves them when it opens a store or a plan's cache, after a backup to `<store>.before-design`, and rebuilds a `design_requirements` table whose CHECK accepts only `not_in_figma`. The design texts read and write these tables only through `agi run query`, where TypeScript's ran `sqlite3`.

### kaneo-scribe reads task activity

The Go `kaneo-scribe` agent may also call `list_task_activity`, which was added for `/sprint` to read `status_changed` events. `/sprint` no longer reads a tracker. TypeScript `KANEO_TOOLS` has 24 tools, Go 25, and the agent body gains an activity request rule (`testdata/differences/kaneo.yaml`).

### The planning guard is an allow-list

While `/planning` runs, the guard lets Bash run only a fixed list of commands (ACG-51); TypeScript's denied the writes it knew. `agi run query` and `agi run plan` are on the list, and a command that names one may hold no `cd`. The guard reads only a few [simple command forms](planning-guard.md#allowed-command-forms) that every shell reads alike and refuses the rest, with the plain way to write the command (IPT-83). `testdata/hooks/planning-guard-overrides.json` lists each recorded TypeScript case whose result changed: 17 were allowed and are now denied (`sed -n`, `chmod` and `ln` under `.plans/`, `env`, `xargs`, variables, heredocs...), and 67 were denied already and now carry another detail. See [planning-guard.md](planning-guard.md).

### Self-update

`agi self-update` updates the binary from the receipt that the installer wrote. It refuses package-managed installs and names the package manager's command. `--channel`, `--line`, `--branch`, `--checkout`, `--pre` and `--stable` are Go-only flags. `--branch` builds an unsigned `agi` from a git branch. After every update, the new binary re-applies the installed items before the command returns. `--restore`, also Go-only, brings back the version, configuration and items from before the last update. See [install.md](install.md#receipt).

### Installed version after a re-apply without changes

When a re-apply finds nothing to change, Go still writes its version on the manifest records it confirmed (IPT-86), so `agi doctor` stops warning about another version. This holds for `agi install`, the app, and the re-apply after an update or a restore. TypeScript 0.26 left the records alone, so its warning stayed until a file changed. Only the manifest in the user's state directory is written, never an installed file, so a project install committed to git does not change. The run still reports 0 changes, asks nothing, and gives no record to a file that agent-config did not install. A dry run writes nothing. The goldens record one version throughout, so none of them shows this.

### Project files pulled from a newer install

A teammate can re-apply a committed project install with a newer `agi`, and you pull the new files. Your next `agi install` then finds nothing to change, because the files already are what it would write. Go also brings the checksum or value in your manifest records up to date (IPT-87), so `agi status` and `agi doctor` report those files as ok, and `agi uninstall` removes them or puts back what was there before your install. TypeScript 0.26 kept the old checksum unless something else changed in the same run, so the files stayed `drifted` and an uninstall left them. In Go, a file that already has a record gets the same checksum or value whether or not something else changed. A pulled file without a record still gets one only when something else changes in the run. A file with any other content than this version writes is still reported as changed. When a pulled settings value differs from the recorded one, an uninstall removes the value but may leave its empty object or file: the record no longer proves that agent-config created them.

### JSON shapes

`--json` output follows the documents in [json/](json/). Where they differ from TypeScript, they say so.

### finish-upgrade

`agi finish-upgrade` takes over a TypeScript install without losing uninstall information. See [handoff.md](handoff.md#finishing-the-upgrade) and [upgrading.md](upgrading.md).

### One item per command

`agi install` and `agi uninstall` refuse a second item with exit code 2 and change nothing. TypeScript took the first item and dropped the others without a word.

### Bare `--project`

`agi --project <dir>` with no command opens the TUI on that directory. TypeScript refused `--project` without an install or uninstall item. Go still refuses it on every other command, and a value that is not a directory is a usage error.

### Unknown config entries

Go keeps catalog items, keys, component names and runtime names it does not know when it loads and saves `config.json`, and a full
install keeps the files of such an item. TypeScript dropped them on the next save. `agi status` and
`agi catalog` list these items as "not in this version", in `--json` as `unknownItems`. See
[settings.md](settings.md#unknown-items-and-keys-in-configjson).

## Listed differences

Each file of `testdata/differences` has its own generated page with all its entries. A test keeps the pages and the links below in sync with those files. Regenerate them with:

```sh
go test ./internal/golden -run TestIntentionalDifferencesDoc -update
```

A change to entries changes only the page of that file. The links change only when a file is added or removed. On a merge conflict in the list or in a page, resolve the YAML files, then run the command.

<!-- BEGIN GENERATED: testdata/differences -->

- [brief.yaml](differences/brief.md)
- [channel-doctor.yaml](differences/channel-doctor.md)
- [cli.yaml](differences/cli.md)
- [commit.yaml](differences/commit.md)
- [content-windows.yaml](differences/content-windows.md)
- [continue.yaml](differences/continue.md)
- [design-rename.yaml](differences/design-rename.md)
- [doctor.yaml](differences/doctor.md)
- [hook-command-swap.yaml](differences/hook-command-swap.md)
- [hooks-windows.yaml](differences/hooks-windows.md)
- [hooks.yaml](differences/hooks.md)
- [items-windows.yaml](differences/items-windows.md)
- [kaneo-mode.yaml](differences/kaneo-mode.md)
- [kaneo.yaml](differences/kaneo.md)
- [ladder.yaml](differences/ladder.md)
- [loop.yaml](differences/loop.md)
- [maturity.yaml](differences/maturity.md)
- [planning.yaml](differences/planning.md)
- [run-delegate.yaml](differences/run-delegate.md)
- [run-hook.yaml](differences/run-hook.md)
- [run-plan.yaml](differences/run-plan.md)
- [run-products.yaml](differences/run-products.md)
- [statusline.yaml](differences/statusline.md)
- [t3.yaml](differences/t3.md)
- [uninstall.yaml](differences/uninstall.md)
- [unknown-items.yaml](differences/unknown-items.md)
- [windows/content-sha-windows.yaml](differences/windows/content-sha-windows.md)
- [windows/doctor-windows.yaml](differences/windows/doctor-windows.md)
- [windows/paths-windows.yaml](differences/windows/paths-windows.md)
- [windows/shim-windows.yaml](differences/windows/shim-windows.md)

<!-- END GENERATED: testdata/differences -->
