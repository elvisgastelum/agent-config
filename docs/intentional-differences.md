# Intentional differences from TypeScript 0.26

The Go `agi` follows the TypeScript 0.26.x CLI with strict parity. This page lists where it deliberately does not. The summary comes first; the full list follows.

## Summary

### Hooks are agi subcommands

Hooks run as `agi hook <name>` in exec form (`command` plus `args`, no shell). There are no `.mjs` files and no `node`. See [windows.md](windows.md#hook-shell-entry-form-and-the-fixed-shim).

### Status line

The status line is `agi statusline`. Go writes no `statusline.sh` and needs no `jq`. Inside a `.plans` folder it shows the branch of the project, and inside a bare repository no branch, so that git runs no program a planted repository names. See [agi's own git calls](planning-guard.md#agis-own-git-calls).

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

The catalog has two more items, `prd` (the `/prd` action) and `sprint` (the `/sprint` action), each with a guard hook, so every catalog listing names them after `planning`. The commands behind them are `agi prd` and `agi sprint`. TypeScript 0.26 has no counterpart. See [prd.md](prd.md) and [sprint.md](sprint.md).

### products and company are Go-only

`agi products` and `agi company` manage `products.json`, the PRD and sprint locations that the `/prd`, `/sprint` and `/planning` actions read. TypeScript 0.26 has no counterpart, so no parity golden covers them: they have Go-only goldens under `testdata/golden/products`, reviewed by hand. See [products.md](products.md).

### Design source of truth rename

Go renamed the item `figma-source-of-truth` to `design-source-of-truth` and its `--figma-*` flags to `--design-*` (ACG-27). The old flags (`--figma-design-led`, `--figma-frontend`, `--figma-backend`, `--figma-other`, `--figma-human-review`) still work as deprecated aliases: each prints one stderr warning naming its `--design-*` replacement, and v0.36.0 removes them. Saved entries under the old id load as the new one, one-way. Files the old id installed are retired as the renamed item's own (ACG-84): installing the renamed item, or a bare `install`, undoes the manifest records the old id left that the new item no longer writes, whatever version recorded them, restoring what they replaced; a file changed since install is kept, as with any removal. Both `install` and `uninstall` accept the old id as the renamed item, and `uninstall` removes both ids' records. See [handoff.md](handoff.md#one-way-alias-and-minimum-version).

The design skill's labels are tool-neutral too (ACG-76): the brief's `Design gate:` line (was `Figma gate:`), a ticket's `Design:` line (was `Figma:`), the run argument `design=required` (was `figma=required`) and the requirement origin `not_in_design` (was `not_in_figma`). Writers use the new names; the old ones stay accepted as aliases with no removal date, because `/continue` and existing briefs, tickets and plan stores use them.

The plan store's `figma_*` tables are now `design_*`; read-only views keep the old names. agi moves them when it opens a store or a plan's cache, after a backup to `<store>.before-design`, and rebuilds a `design_requirements` table whose CHECK accepts only `not_in_figma`. The design texts read and write these tables only through `agi query`, where TypeScript's ran `sqlite3`.

### kaneo-scribe reads task activity

The Go `kaneo-scribe` agent may also call `list_task_activity`, so `/sprint` can read `status_changed` events. TypeScript `KANEO_TOOLS` has 24 tools, Go 25, and the agent body gains an activity request rule (`testdata/differences/kaneo.yaml`).

### The planning guard is an allow-list

While `/planning` runs, the guard lets Bash run only a fixed list of commands (ACG-51); TypeScript's denied the writes it knew. `agi query` and `agi plan` are on the list, and a command that names one may hold no `cd`. The guard reads only a few [simple command forms](planning-guard.md#allowed-command-forms) that every shell reads alike and refuses the rest, with the plain way to write the command (IPT-83). `testdata/hooks/planning-guard-overrides.json` lists each recorded TypeScript case whose result changed: 17 were allowed and are now denied (`sed -n`, `chmod` and `ln` under `.plans/`, `env`, `xargs`, variables, heredocs...), and 67 were denied already and now carry another detail. See [planning-guard.md](planning-guard.md).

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

### Bare `--project`

`agi --project <dir>` with no command opens the TUI on that directory. TypeScript refused `--project` without an install or uninstall item. Go still refuses it on every other command, and a value that is not a directory is a usage error.

### Unknown config entries

Go keeps catalog items, keys, component names and runtime names it does not know when it loads and saves `config.json`, and a full
install keeps the files of such an item. TypeScript dropped them on the next save. `agi status` and
`agi catalog` list these items as "not in this version", in `--json` as `unknownItems`. See
[settings.md](settings.md#unknown-items-and-keys-in-configjson).

## Listed differences

Below is every entry of `testdata/differences/*.yaml` and `testdata/differences/windows/*.yaml`. A test keeps it in sync with those files. Regenerate it with:

```sh
go test ./internal/golden -run TestIntentionalDifferencesDoc -update
```

<!-- BEGIN GENERATED: testdata/differences -->

### brief.yaml

- Go installs no guard script; the guard is the `agi hook brief-guard` subcommand. (decision: docs/windows.md hook entry form (RIG-37): hook entries run agi in exec form)
  - `brief-*-claude/0[12]-*/*/.claude/hooks/agent-config/brief-guard.mjs`
  - `unit/brief/ops/*/claude/missing/**/brief-guard.mjs`
- The guard script's folder is not created because Go installs no guard script. (decision: docs/windows.md hook entry form (RIG-37): hook entries run agi in exec form)
  - `brief-*-claude/0[12]-*/*/.claude/hooks/agent-config`
  - `brief-*-claude/0[12]-*/*/.claude/hooks`
- The PreToolUse entry under the same matcher is exec form, {"type":"command","command":<shim path at user scope, agi at project scope>,"args":["hook","brief-guard"],"onFailure":"block"}, instead of `node ".../brief-guard.mjs"`. (decision: docs/windows.md hook entry form (RIG-37): hook entries run agi in exec form)
  - `brief-*-claude/0[12]-*/*/.claude/settings.json`
- The user-scope hook entry runs the fixed shim, which agi writes under the data dir. (decision: docs/windows.md hook entry form (RIG-37): fixed user-scope shim)
  - `brief-user-claude/0[12]-*/HOME/.local/share/**`
- The manifest records the exec-form hook entry and the shim instead of the guard script. (decision: docs/windows.md hook entry form (RIG-37): hook entries run agi in exec form)
  - `brief-*-claude/0[12]-*/manifest.json`
- At user scope apply, reapply, status, status --json and uninstall output list the hook shim's line or record in place of the brief-guard hook script. At project scope no shim line appears: the brief-guard hook script line or record is simply gone, and apply prints "Applied 2 change(s)" instead of 3. In status --json the hook record runs agi (project scope) or the shim (user scope) with args ["hook", "brief-guard"] instead of node on brief-guard.mjs. (decision: docs/windows.md hook entry form (RIG-37): hook entries run agi in exec form)
  - `brief-*-claude/0[12348]-*/stdout`
- The brief skill, command and prompt (Markdown) read and write a plan through agi query --project <main checkout root> --plan <plan id> instead of sqlite3, the PRAGMA write prefix, the python3 fallback sentence and the migration paragraph; plan discovery finds .plans/*/*/plan.json and the PR line names the plan folder. (decision: RIG-155 (epic RIG-149): continue, brief and loop content use agi query)
  - `unit/brief/texts/Markdown/**`
- The brief skill, command and prompt now read and write a plan only through agi query --project <main checkout root> --plan <plan id>: no sqlite3, no PRAGMA write prefix, no python3 fallback sentence and no migration paragraph, plan discovery finds .plans/*/*/plan.json, and the store PR line names the plan folder instead of plan.sqlite. (decision: RIG-155 (epic RIG-149): continue, brief and loop content use agi query)
  - `brief-*-c*/0[12]-*/*/**/skills/brief/SKILL.md`
  - `brief-*-opencode/0[12]-*/*/**/commands/brief.md`
  - `brief-*-pi/0[12]-*/*/**/prompts/brief.md`
- The recorded sha256 of the brief skill, command or prompt follows its new text (agi query instead of sqlite3). (decision: RIG-155 (epic RIG-149): continue, brief and loop content use agi query)
  - `brief-*-codex/0[12]-*/manifest.json`
  - `brief-*-codex/0[12]-*/HOME/.local/state/agent-config/manifest.json`
  - `brief-*-codex/04-status-json/stdout`
  - `brief-*-opencode/0[12]-*/manifest.json`
  - `brief-*-opencode/0[12]-*/HOME/.local/state/agent-config/manifest.json`
  - `brief-*-opencode/04-status-json/stdout`
  - `brief-*-pi/0[12]-*/manifest.json`
  - `brief-*-pi/0[12]-*/HOME/.local/state/agent-config/manifest.json`
  - `brief-*-pi/04-status-json/stdout`
- The brief skill, command and prompt op content reads and writes a plan through agi query --project <main checkout root> --plan <plan id> instead of sqlite3, the PRAGMA write prefix, the python3 fallback sentence and the migration paragraph; plan discovery finds .plans/*/*/plan.json and the PR line names the plan folder. (decision: RIG-155 (epic RIG-149): continue, brief and loop content use agi query)
  - `unit/brief/ops/*/*/0/content`

### channel-doctor.yaml

No listed entries.

### cli.yaml

- Go prints its own build version (internal/version.Version, 0.30.0-replay in the replay) in the help banner and in --version, where TS printed 0.26.0. Go's help also lists the Go-only plan, plan new, plan import, plan export, plan progress, plan publish and query commands, which TS 0.26 did not have. (decision: parity)
  - `help/0[1-46-9]-*/stdout`
- Go prints its own build version (internal/version.Version, 0.30.0-replay in the replay) in the help banner, where TS printed 0.26.0. Go's help also lists the Go-only plan, plan new, plan import, plan export, plan progress, plan publish and query commands, which TS 0.26 did not have. (decision: parity)
  - `help/1[0-8]-*/stdout`
- The help banner printed before the no-TTY error carries Go's build version (0.30.0-replay in the replay) where TS printed 0.26.0. Go's help also lists the Go-only plan, plan new, plan import, plan export, plan progress, plan publish and query commands, which TS 0.26 did not have. (decision: parity)
  - `bad-flags/06-no-args-no-tty/stderr`

### commit.yaml

- Go writes no commit-guard.mjs, so the "commit-guard hook script" line, op or record is gone from apply, reapply, status, status --json and uninstall output, and project-scope apply prints "Applied 7 change(s)" instead of 8; at user scope the fixed hook shim's line or record takes its place. In status --json the hook record runs agi (project scope) or the shim (user scope) with args ["hook", "commit-guard"] instead of node on commit-guard.mjs, and catalog --json counts "files": 7 instead of 8 for the commit entry. catalog --json also adds a "maturity" member to every item (ACG-18, see maturity.yaml). Doctor prints no hook script line; its node and project hooks lines are listed in doctor.yaml; the item is also renamed design-source-of-truth (ACG-27). (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `commit-*-claude/0[^56]-*/stdout`

### content-windows.yaml

- The settings.json record's sha is the Windows file's: the planning-guard matcher lists PowerShell after Bash (content.WindowsShellTools, RIG-63). (decision: docs/windows.md (RIG-60): The shell splitter and PowerShell / cmd syntax)
  - `planning-*-claude/*/manifest.json`
  - `planning-*-claude/*/HOME/.local/state/agent-config/manifest.json`
  - `combo-shared-files-*/*/manifest.json`
  - `combo-shared-files-*/*/HOME/.local/state/agent-config/manifest.json`
- The briefs folder is written as the absolute Windows path (`<HOME>\.local\state\agent-config\briefs`) instead of `~/.local/state/agent-config/briefs`, because briefDirText abbreviates only a path under the home folder plus `/` (RIG-110). (decision: docs/windows.md (RIG-60): Cosmetic follow-ups (RIG-110))
  - `brief-*/*/**/skills/brief/SKILL.md`
  - `brief-*/*/**/commands/brief.md`
  - `brief-*/*/**/prompts/brief.md`
  - `continue-*/*/**/skills/continue/SKILL.md`
  - `continue-*/*/**/commands/continue.md`
  - `continue-*/*/**/prompts/continue.md`
  - `combo-figma-on-off/*/**/skills/brief/SKILL.md`
  - `combo-figma-on-off/*/**/skills/continue/SKILL.md`
  - `combo-t3-composed-user-claude/*/**/skills/brief/SKILL.md`
  - `combo-t3-composed-user-claude/*/**/skills/continue/SKILL.md`
  - `handoff-*-full/*/**/skills/brief/SKILL.md`
  - `handoff-*-full/*/**/commands/brief.md`
  - `handoff-*-full/*/**/prompts/brief.md`
  - `handoff-*-full/*/**/skills/continue/SKILL.md`
  - `handoff-*-full/*/**/commands/continue.md`
  - `handoff-*-full/*/**/prompts/continue.md`
- The file record's sha is the Windows text's (the brief and continue texts name the briefs folder as the absolute Windows path, RIG-110). (decision: docs/windows.md (RIG-60): Cosmetic follow-ups (RIG-110))
  - `brief-*/*/manifest.json`
  - `brief-*/*/HOME/.local/state/agent-config/manifest.json`
  - `continue-*/*/manifest.json`
  - `continue-*/*/HOME/.local/state/agent-config/manifest.json`
  - `combo-figma-on-off/*/manifest.json`
  - `combo-figma-on-off/*/HOME/.local/state/agent-config/manifest.json`
  - `combo-t3-composed-user-claude/*/manifest.json`
  - `combo-t3-composed-user-claude/*/HOME/.local/state/agent-config/manifest.json`
  - `handoff-*-full/*/manifest.json`
  - `handoff-*-full/*/HOME/.local/state/agent-config/manifest.json`
- The planning-guard and brief-guard hook matchers list PowerShell after Bash on Windows (content.WindowsShellTools, RIG-63), so the entry's matcher and its label "PreToolUse hook (<matcher>) ..." differ. (decision: docs/windows.md (RIG-60): The shell splitter and PowerShell / cmd syntax)
  - `planning-*-claude/*/**/.claude/settings.json`
  - `planning-*-claude/*/stdout`
  - `brief-*-claude/*/**/.claude/settings.json`
  - `brief-*-claude/*/stdout`
  - `combo-figma-on-off/*/**/.claude/settings.json`
  - `combo-figma-on-off/*/stdout`
  - `combo-t3-composed-user-claude/*/**/.claude/settings.json`
  - `combo-t3-composed-user-claude/*/stdout`
  - `combo-shared-files-*/*/**/.claude/settings.json`
  - `combo-shared-files-*/*/stdout`
  - `handoff-*-full/*/**/.claude/settings.json`
  - `handoff-*-full/*/stdout`

### continue.yaml

- The continue skill, command and prompt (continueMarkdown) read and write a plan through agi query --project <main checkout root> --plan <plan id> instead of sqlite3, the PRAGMA write prefix, the python3 fallback sentence and the migration paragraph; plan discovery finds .plans/*/*/plan.json and the PR line names the plan folder. (decision: RIG-155 (epic RIG-149): continue, brief and loop content use agi query)
  - `unit/continue/texts/continueMarkdown/**`
- The continue skill, command and prompt now read and write a plan only through agi query --project <main checkout root> --plan <plan id>: no sqlite3, no PRAGMA write prefix, no python3 fallback sentence and no migration paragraph, plan discovery finds .plans/*/*/plan.json, and the store PR line names the plan folder instead of plan.sqlite. (decision: RIG-155 (epic RIG-149): continue, brief and loop content use agi query)
  - `continue-*-c*/0[12]-*/*/**/skills/continue/SKILL.md`
  - `continue-*-opencode/0[12]-*/*/**/commands/continue.md`
  - `continue-*-pi/0[12]-*/*/**/prompts/continue.md`
- The recorded sha256 of the continue skill, command or prompt follows its new text (agi query instead of sqlite3). (decision: RIG-155 (epic RIG-149): continue, brief and loop content use agi query)
  - `continue-*/0[12]-*/manifest.json`
  - `continue-*/0[12]-*/HOME/.local/state/agent-config/manifest.json`
  - `continue-*/04-status-json/stdout`

### design-rename.yaml

- Go renamed the item figma-source-of-truth to design-source-of-truth and its --figma-* flags to --design-* (ACG-27); TypeScript 0.26 output names the old id; the golden skill folder figma-source-of-truth and its files are missing, Go writes design-source-of-truth. (decision: Go-only: design-source-of-truth rename (ACG-27))
  - `figma-source-of-truth-*/*/**/skills/figma-source-of-truth/**`
  - `handoff-*-full/*/**/skills/figma-source-of-truth/**`
  - `combo-figma-on-off/*/**/skills/figma-source-of-truth/**`
- Go renamed the item figma-source-of-truth to design-source-of-truth and its --figma-* flags to --design-* (ACG-27); TypeScript 0.26 output names the old id; the skill folder design-source-of-truth and its files are extra, the golden has figma-source-of-truth. Since ACG-29 its SKILL.md text is tool-agnostic, with Figma and FigCraft adapters and the design root in the FigCraft adapter. Since ACG-76 its labels are tool-neutral (`Design gate:`, the ticket line `Design:`, `design=required`, origin `not_in_design`), the Figma names still accepted as aliases. Its SKILL.md reads and writes the design_* tables only through agi query --project <main checkout root> --plan <plan id> (agi query --plan <plan id> during /planning, the form the planning guard allows), where TypeScript's figma skill runs sqlite3 with a PRAGMA prefix: agi creates the tables, and inserts leave the id out and end with RETURNING id, and the (D1, D2, ...), (E1, E2, ...) and (R1, R2, ...) id labels and the R# of the freshness check are gone. (decision: Go-only: design-source-of-truth rename (ACG-27); RIG-156 (epic RIG-149): the skill uses agi query; RIG-177 (epic RIG-149): its planning-time store command matches the planning guard)
  - `figma-source-of-truth-*/*/**/skills/design-source-of-truth/**`
  - `handoff-*-full/*/**/skills/design-source-of-truth/**`
  - `combo-figma-on-off/*/**/skills/design-source-of-truth/**`
- Go renamed the item figma-source-of-truth to design-source-of-truth and its --figma-* flags to --design-* (ACG-27); TypeScript 0.26 output names the old id; the item id in the catalog entry of config.json. (decision: Go-only: design-source-of-truth rename (ACG-27))
  - `figma-source-of-truth-*/*/config.json`
  - `figma-source-of-truth-*/*/HOME/.config/agent-config/config.json`
  - `handoff-*-full/*/config.json`
  - `handoff-*-full/*/HOME/.config/agent-config/config.json`
  - `combo-figma-on-off/*/config.json`
  - `combo-figma-on-off/*/HOME/.config/agent-config/config.json`
- Go renamed the item figma-source-of-truth to design-source-of-truth and its --figma-* flags to --design-* (ACG-27); TypeScript 0.26 output names the old id; the item id, label and skill paths in manifest.json. The recorded sha256 of the skill is the new text's, which uses agi query instead of sqlite3. (decision: Go-only: design-source-of-truth rename (ACG-27); RIG-156 (epic RIG-149): the skill uses agi query)
  - `figma-source-of-truth-*/*/manifest.json`
  - `figma-source-of-truth-*/*/HOME/.local/state/agent-config/manifest.json`
- Go renamed the item figma-source-of-truth to design-source-of-truth and its --figma-* flags to --design-* (ACG-27); TypeScript 0.26 output names the old id; the item id, label and skill path in the plan, status and uninstall lines. The recorded sha256 of the skill is the new text's, which uses agi query instead of sqlite3. (decision: Go-only: design-source-of-truth rename (ACG-27); RIG-156 (epic RIG-149): the skill uses agi query)
  - `figma-source-of-truth-*/0[12348]-*/stdout`
- Go renamed the item figma-source-of-truth to design-source-of-truth and its --figma-* flags to --design-* (ACG-27); TypeScript 0.26 output names the old id; the item id and the --figma-* flags the composed text mentions are now design-source-of-truth and --design-*. The text also reads and writes the plan only through agi query --project <main checkout root> --plan <plan id>: no sqlite3, no PRAGMA prefix, no python3 fallback and no migration paragraph; plan discovery finds .plans/*/*/plan.json, and the store PR line names the plan folder instead of plan.sqlite. Its design section reads and writes the design_* rows only through the same call, where TypeScript's uses sqlite3 and has the agent create figma_* tables; inserts leave the id out and end with RETURNING id. (decision: Go-only: design-source-of-truth rename (ACG-27); RIG-155 (epic RIG-149): continue, brief and loop content use agi query; RIG-176 (epic RIG-149): the design planning, brief and continue blocks use agi query)
  - `handoff-*-full/*/**/skills/brief/SKILL.md`
  - `handoff-*-full/*/**/skills/continue/SKILL.md`
  - `handoff-*-full/*/**/commands/brief.md`
  - `handoff-*-full/*/**/prompts/brief.md`
  - `handoff-*-full/*/**/commands/continue.md`
  - `handoff-*-full/*/**/prompts/continue.md`
  - `combo-figma-on-off/*/**/skills/brief/SKILL.md`
  - `combo-figma-on-off/*/**/skills/continue/SKILL.md`
- Go renamed the item figma-source-of-truth to design-source-of-truth and its --figma-* flags to --design-* (ACG-27); TypeScript 0.26 output names the old id; the item id and the --figma-* flags the composed text mentions are now design-source-of-truth and --design-*. The text also uses agi plan new and agi query instead of sqlite3 and the PRAGMA prefix. Its design section reads and writes the design_* rows only through agi query --plan <plan id>, where TypeScript's uses sqlite3 and has the agent create figma_* tables; inserts leave the id out and end with RETURNING id. (decision: Go-only: design-source-of-truth rename (ACG-27); RIG-154 (epic RIG-149): planning content uses agi query; RIG-176 (epic RIG-149): the design planning, brief and continue blocks use agi query)
  - `handoff-*-full/*/**/skills/planning/SKILL.md`
  - `handoff-*-full/*/**/commands/planning.md`
  - `handoff-*-full/*/**/prompts/planning.md`
  - `combo-figma-on-off/*/**/skills/planning/SKILL.md`
- Go renamed the item figma-source-of-truth to design-source-of-truth and its --figma-* flags to --design-* (ACG-27); TypeScript 0.26 output names the old id; the item id, label and skill path in the uninstall line. (decision: Go-only: design-source-of-truth rename (ACG-27))
  - `combo-figma-on-off/08-uninstall-figma-source-of-truth/stdout`
- Go renamed the item figma-source-of-truth to design-source-of-truth and its --figma-* flags to --design-* (ACG-27); TypeScript 0.26 output names the old id; the available-items list names design-source-of-truth. Go also lists the Go-only prd and sprint items (the /prd and /sprint actions, ACG-4 and ACG-8) after planning, which TypeScript 0.26 never had. (decision: Go-only: design-source-of-truth rename (ACG-27))
  - `bad-flags/11-install-unknown-item/stderr`
- Go renamed the item figma-source-of-truth to design-source-of-truth and its --figma-* flags to --design-* (ACG-27); TypeScript 0.26 output names the old id; the catalog block names design-source-of-truth with its install command and skill name. Go also lists the Go-only prd and sprint items (the /prd and /sprint actions, ACG-4 and ACG-8) after planning, which TypeScript 0.26 never had. (decision: Go-only: design-source-of-truth rename (ACG-27))
  - `content-empty/01-catalog/stdout`
  - `content-installed/03-catalog/stdout`

### doctor.yaml

- Missing first line `ok node <NODE_VERSION>` (agi needs no Node runtime) and extra last line `warn project hooks <PROJECT>/.claude/settings.json runs agi hooks but agi is not on PATH, ...` (agi's project hooks check; the sandbox has no agi on PATH); every other line equals the golden. (decision: parity: RIG-36 open point on the TS node line; user decision 2026-12-04 (RIG-37): exec-form hook entries, checked by agi doctor)
  - `brief-project-claude/05-doctor/stdout`
  - `commit-project-claude/05-doctor/stdout`
  - `planning-project-claude/05-doctor/stdout`
- Missing first check {name: node} (agi needs no Node runtime) and extra last check {name: project hooks, ok: false} (agi's project hooks check; the sandbox has no agi on PATH); every other check equals the golden. (decision: parity: RIG-36 open point on the TS node line; user decision 2026-12-04 (RIG-37): exec-form hook entries, checked by agi doctor)
  - `brief-project-claude/06-doctor-json/stdout`
  - `commit-project-claude/06-doctor-json/stdout`
  - `planning-project-claude/06-doctor-json/stdout`
- Missing first line `ok node <NODE_VERSION>`: agi needs no Node runtime; every other line equals the golden. (decision: parity: RIG-36 open point on the TS node line, Go prints nothing in its place)
  - `content-[ei]*/*-doctor/stdout`
  - `brief-user-*/05-doctor/stdout`
  - `brief-project-[cop][oip]*/05-doctor/stdout`
  - `commit-user-*/05-doctor/stdout`
  - `commit-project-[cop][oip]*/05-doctor/stdout`
  - `continue-*/05-doctor/stdout`
  - `kaneo-*/05-doctor/stdout`
  - `model-ladder-*/05-doctor/stdout`
  - `planning-user-*/05-doctor/stdout`
  - `planning-project-[cop][oip]*/05-doctor/stdout`
  - `t3-code-integration-*/05-doctor/stdout`
  - `figma-source-of-truth-*/05-doctor/stdout`
  - `statusline-*/05-doctor/stdout`
  - `bypass-permissions-*/05-doctor/stdout`
  - `fix-claude-code-permissions-*/05-doctor/stdout`
- Missing first check {name: node}: agi needs no Node runtime; every other check equals the golden. (decision: parity: RIG-36 open point on the TS node line, Go prints nothing in its place)
  - `content-[ei]*/*-doctor-json/stdout`
  - `brief-user-*/06-doctor-json/stdout`
  - `brief-project-[cop][oip]*/06-doctor-json/stdout`
  - `commit-user-*/06-doctor-json/stdout`
  - `commit-project-[cop][oip]*/06-doctor-json/stdout`
  - `continue-*/06-doctor-json/stdout`
  - `kaneo-*/06-doctor-json/stdout`
  - `model-ladder-*/06-doctor-json/stdout`
  - `planning-user-*/06-doctor-json/stdout`
  - `planning-project-[cop][oip]*/06-doctor-json/stdout`
  - `t3-code-integration-*/06-doctor-json/stdout`
  - `figma-source-of-truth-*/06-doctor-json/stdout`
  - `statusline-*/06-doctor-json/stdout`
  - `bypass-permissions-*/06-doctor-json/stdout`
  - `fix-claude-code-permissions-*/06-doctor-json/stdout`

### hook-command-swap.yaml

- Go adds the new hook entry before removing the old one in one write and carries hookCreated, createdFile and createdDirs, so the entry keeps its compact layout; TypeScript removes the old hook then adds it fresh in a second write. (decision: user decision 2026-12-03 (RIG-21): follow the ticket wording for hook command swaps)
  - `hook-command-swap-file-created-by-agi/2/tree/.claude/settings.json`
  - `hook-command-swap-file-created-by-agi-different-matcher/2/tree/.claude/settings.json`
  - `hook-command-swap-file-created-by-agi-with-set/2/manifest`
  - `hook-command-swap-file-created-by-agi-with-set/2/tree/.claude/settings.json`
  - `hook-command-swap-file-created-by-agi-with-set/3/tree/.claude/settings.json`
  - `hook-command-swap-file-created-by-agi-user-added-key-then-dropped/3/manifest`
  - `hook-command-swap-file-created-by-agi-user-added-key-then-dropped/3/tree/.claude/settings.json`
  - `hook-command-swap-file-created-by-agi-user-added-key-then-dropped/4/manifest`
  - `hook-command-swap-file-created-by-agi-user-added-key-then-dropped/5/tree/.claude/settings.json`
  - `hook-command-swap-old-created-*/2/tree/.claude/settings.json`
  - `hook-command-swap-new-joins-user-group*/2/manifest`
  - `hook-command-swap-reformatted-by-user/3/manifest`
  - `hook-command-swap-reformatted-by-user-sole-group/3/tree/.claude/settings.json`
  - `hook-command-swap-*-sole-entry/2/tree/.claude/settings.json`
  - `hook-command-swap-other-hook-kept/2/tree/.claude/settings.json`
  - `hook-command-swap-legacy-migration/2/tree/.claude/settings.json`
  - `hook-command-swap-ops-first-order/2/manifest`
  - `hook-command-swap-ops-first-order/3/tree/.claude/settings.json`

### hooks-windows.yaml

- Missing on Windows: agi writes no shim there; the user-scope shim is the launcher agi.exe shipped in the release zip (RIG-105), which runs the agi.exe named in agi.target beside it. (decision: docs/windows.md (RIG-60): Hook shell, entry form and the fixed shim)
  - `commit-user-claude/*/HOME/.local/share/**`
  - `brief-user-claude/*/HOME/.local/share/**`
  - `planning-user-claude/*/HOME/.local/share/**`
  - `model-ladder-user-claude/*/HOME/.local/share/**`
  - `model-ladder-user-claude-custom/*/HOME/.local/share/**`
  - `model-ladder-user-claude-existing/*/HOME/.local/share/**`
  - `model-ladder-user-all/*/HOME/.local/share/**`
  - `combo-figma-on-off/*/HOME/.local/share/**`
  - `combo-shared-files-user/*/HOME/.local/share/**`
  - `combo-t3-composed-user-claude/*/HOME/.local/share/**`
  - `content-installed/*/HOME/.local/share/**`
  - `handoff-project-full/*/HOME/.local/share/**`
  - `handoff-user-full/*/HOME/.local/share/**`
  - `seeded-broken-links/*/HOME/.local/share/**`
  - `seeded-existing-backups/*/HOME/.local/share/**`
  - `seeded-jsonc-claude-settings/*/HOME/.local/share/**`
  - `seeded-symlinked-dotfiles/*/HOME/.local/share/**`
  - `seeded-user-edited/*/HOME/.local/share/**`
  - `uninstall-edited-exit-3/*/HOME/.local/share/**`
  - `uninstall-runtime-exit-3/*/HOME/.local/share/**`
  - `statusline-user-claude/*/HOME/.local/share/**`
- User-scope hook and statusLine commands name the shim as <USERPROFILE>\.local\share\agent-config\bin\agi.exe (Windows path, .exe launcher) instead of the sh shim path. (decision: docs/windows.md (RIG-60): Hook shell, entry form and the fixed shim)
  - `commit-user-claude/*/HOME/.claude/settings.json`
  - `brief-user-claude/*/HOME/.claude/settings.json`
  - `planning-user-claude/*/HOME/.claude/settings.json`
  - `model-ladder-user-claude/*/HOME/.claude/settings.json`
  - `model-ladder-user-claude-custom/*/HOME/.claude/settings.json`
  - `model-ladder-user-claude-existing/*/HOME/.claude/settings.json`
  - `model-ladder-user-all/*/HOME/.claude/settings.json`
  - `combo-figma-on-off/*/HOME/.claude/settings.json`
  - `combo-shared-files-user/*/HOME/.claude/settings.json`
  - `combo-t3-composed-user-claude/*/HOME/.claude/settings.json`
  - `content-installed/*/HOME/.claude/settings.json`
  - `handoff-project-full/*/HOME/.claude/settings.json`
  - `handoff-user-full/*/HOME/.claude/settings.json`
  - `seeded-broken-links/*/HOME/.claude/settings.json`
  - `seeded-existing-backups/*/HOME/.claude/settings.json`
  - `seeded-jsonc-claude-settings/*/HOME/.claude/settings.json`
  - `seeded-symlinked-dotfiles/*/HOME/.claude/settings.json`
  - `seeded-user-edited/*/HOME/.claude/settings.json`
  - `uninstall-edited-exit-3/*/HOME/.claude/settings.json`
  - `uninstall-runtime-exit-3/*/HOME/.claude/settings.json`
- The json-hook records carry the agi.exe launcher path as command and the manifest lists no shim file record (agi does not write the launcher). (decision: docs/windows.md (RIG-60): Hook shell, entry form and the fixed shim)
  - `commit-user-claude/*/manifest.json`
  - `brief-user-claude/*/manifest.json`
  - `planning-user-claude/*/manifest.json`
  - `model-ladder-user-claude/*/manifest.json`
  - `model-ladder-user-claude-custom/*/manifest.json`
  - `model-ladder-user-claude-existing/*/manifest.json`
  - `model-ladder-user-all/*/manifest.json`
  - `combo-figma-on-off/*/manifest.json`
  - `combo-shared-files-user/*/manifest.json`
  - `combo-t3-composed-user-claude/*/manifest.json`
  - `content-installed/*/manifest.json`
  - `handoff-project-full/*/manifest.json`
  - `handoff-user-full/*/manifest.json`
  - `seeded-broken-links/*/manifest.json`
  - `seeded-existing-backups/*/manifest.json`
  - `seeded-jsonc-claude-settings/*/manifest.json`
  - `seeded-symlinked-dotfiles/*/manifest.json`
  - `seeded-user-edited/*/manifest.json`
  - `uninstall-edited-exit-3/*/manifest.json`
  - `uninstall-runtime-exit-3/*/manifest.json`
  - `statusline-user-claude/*/manifest.json`
- statusLine.command names the shim as <USERPROFILE>/.local/share/agent-config/bin/agi.exe with forward slashes and no quotes when the path is a plain word (runs in Git Bash and PowerShell), else single-quoted for Git Bash, instead of the double-quoted sh shim path. The hook commands name the agi.exe launcher as on the other user-scope scenarios. (decision: docs/windows.md (RIG-60): Hook shell, entry form and the fixed shim; statusLine quoting RIG-106 (hookcmd.StatusLineCommand))
  - `statusline-user-claude/*/HOME/.claude/settings.json`

### hooks.yaml

- The json-hook records carry the shim path as command and args ["hook", <name>] instead of the node command, and the manifest lists the shim file record. (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `commit-user-claude/*/manifest.json`
  - `planning-user-claude/*/manifest.json`
  - `model-ladder-user-claude/*/manifest.json`
  - `model-ladder-user-claude-custom/*/manifest.json`
  - `model-ladder-user-claude-existing/*/manifest.json`
  - `model-ladder-user-all/*/manifest.json`
- Hook entries call the fixed shim in exec form with args ["hook", <name>] and onFailure block on guard events, instead of `node "<HOME>/.claude/hooks/agent-config/<name>.mjs"`. (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `commit-user-claude/*/HOME/.claude/settings.json`
  - `planning-user-claude/*/HOME/.claude/settings.json`
  - `model-ladder-user-claude/*/HOME/.claude/settings.json`
  - `model-ladder-user-claude-custom/*/HOME/.claude/settings.json`
  - `model-ladder-user-claude-existing/*/HOME/.claude/settings.json`
  - `model-ladder-user-all/*/HOME/.claude/settings.json`
- Extra: Go writes the fixed hook shim (an executable sh script) under the data dir; TypeScript had none. (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `commit-user-claude/*/HOME/.local/share/**`
  - `planning-user-claude/*/HOME/.local/share/**`
  - `model-ladder-user-claude/*/HOME/.local/share/**`
  - `model-ladder-user-claude-custom/*/HOME/.local/share/**`
  - `model-ladder-user-claude-existing/*/HOME/.local/share/**`
  - `model-ladder-user-all/*/HOME/.local/share/**`
  - `combo-figma-on-off/*/HOME/.local/share/**`
  - `combo-shared-files-user/*/HOME/.local/share/**`
  - `combo-t3-composed-user-claude/*/HOME/.local/share/**`
  - `content-installed/*/HOME/.local/share/**`
  - `handoff-project-full/*/HOME/.local/share/**`
  - `handoff-user-full/*/HOME/.local/share/**`
  - `seeded-broken-links/*/HOME/.local/share/**`
  - `seeded-existing-backups/*/HOME/.local/share/**`
  - `seeded-jsonc-claude-settings/*/HOME/.local/share/**`
  - `seeded-symlinked-dotfiles/*/HOME/.local/share/**`
  - `seeded-user-edited/*/HOME/.local/share/**`
  - `uninstall-edited-exit-3/*/HOME/.local/share/**`
  - `uninstall-runtime-exit-3/*/HOME/.local/share/**`
- Missing: guards run inside agi, so Go writes no .mjs hook files. (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `commit-user-claude/*/HOME/.claude/hooks/**`
  - `planning-user-claude/*/HOME/.claude/hooks/**`
  - `model-ladder-user-claude/*/HOME/.claude/hooks/**`
  - `model-ladder-user-claude-custom/*/HOME/.claude/hooks/**`
  - `model-ladder-user-claude-existing/*/HOME/.claude/hooks/**`
  - `model-ladder-user-all/*/HOME/.claude/hooks/**`
  - `commit-project-claude/*/PROJECT/.claude/hooks/**`
  - `planning-project-claude/*/PROJECT/.claude/hooks/**`
  - `combo-figma-on-off/*/HOME/.claude/hooks/**`
  - `combo-shared-files-project/*/PROJECT/.claude/hooks/**`
  - `combo-shared-files-user/*/HOME/.claude/hooks/**`
  - `combo-t3-composed-user-claude/*/HOME/.claude/hooks/**`
  - `content-installed/*/HOME/.claude/hooks/**`
  - `handoff-project-full/*/HOME/.claude/hooks/**`
  - `handoff-project-full/*/PROJECT/.claude/hooks/**`
  - `handoff-user-full/*/HOME/.claude/hooks/**`
  - `seeded-broken-links/*/HOME/.claude/hooks/**`
  - `seeded-existing-backups/*/HOME/.claude/hooks/**`
  - `seeded-jsonc-claude-settings/*/HOME/.claude/hooks/**`
  - `seeded-jsonc-project-claude-settings/*/PROJECT/.claude/hooks/**`
  - `seeded-symlinked-dotfiles/*/HOME/.claude/hooks/**`
  - `seeded-user-edited/*/HOME/.claude/hooks/**`
  - `uninstall-edited-exit-3/*/HOME/.claude/hooks/**`
  - `uninstall-runtime-exit-3/*/HOME/.claude/hooks/**`
- The json-hook records use command "agi" with args ["hook", <name>] instead of the node command. (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `commit-project-claude/*/manifest.json`
  - `planning-project-claude/*/manifest.json`
- Hook entries use command "agi" in exec form; a missing agi fails to start, which onFailure block turns into a block, so the hook fails closed. TypeScript ran node $CLAUDE_PROJECT_DIR/... and its install-line block is replaced: the install command and link live in agi doctor and the README, not the hook output. (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `commit-project-claude/*/PROJECT/.claude/settings.json`
  - `planning-project-claude/*/PROJECT/.claude/settings.json`
- The refused plan printed on stderr has the hook shim line in place of the "read-guard hook script" line (Go writes no .mjs). (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `bad-flags/01-install-no-yes/stderr`
- Hook entries call agi in exec form (user scope: the fixed shim; project scope: agi on PATH) with args ["hook", <name>] and onFailure block on guard events, instead of `node "<...>/.claude/hooks/agent-config/<name>.mjs"`. (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `combo-figma-on-off/*/HOME/.claude/settings.json`
  - `combo-shared-files-project/*/PROJECT/.claude/settings.json`
  - `combo-shared-files-user/*/HOME/.claude/settings.json`
  - `combo-t3-composed-user-claude/*/HOME/.claude/settings.json`
  - `content-installed/*/HOME/.claude/settings.json`
  - `handoff-project-full/*/HOME/.claude/settings.json`
  - `handoff-project-full/*/PROJECT/.claude/settings.json`
  - `handoff-user-full/*/HOME/.claude/settings.json`
  - `seeded-broken-links/*/HOME/.claude/settings.json`
  - `seeded-existing-backups/*/HOME/.claude/settings.json`
  - `seeded-jsonc-claude-settings/*/HOME/.claude/settings.json`
  - `seeded-jsonc-project-claude-settings/*/PROJECT/.claude/settings.json`
  - `seeded-symlinked-dotfiles/*/HOME/dotfiles/claude/settings.json`
  - `seeded-user-edited/*/HOME/.claude/settings.json`
  - `uninstall-edited-exit-3/*/HOME/.claude/settings.json`
  - `uninstall-runtime-exit-3/*/HOME/.claude/settings.json`
- The manifest file differs as listed for manifest.json (shim record and exec-form json-hook records); this is its tree entry; the item is also renamed design-source-of-truth (ACG-27). (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `combo-figma-on-off/*/HOME/.local/state/agent-config/manifest.json`
  - `handoff-project-full/*/HOME/.local/state/agent-config/manifest.json`
  - `handoff-user-full/*/HOME/.local/state/agent-config/manifest.json`
- The json-hook records carry the shim path or agi as command and args ["hook", <name>] instead of the node command, and the manifest lists the shim file record; the item is also renamed design-source-of-truth (ACG-27). (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `combo-figma-on-off/*/manifest.json`
  - `handoff-project-full/*/manifest.json`
  - `handoff-user-full/*/manifest.json`
- Install and uninstall print no "<name>-guard hook script" / "status line script" lines (Go writes no .mjs or statusline.sh), print the hook shim line in their place at user scope, and their change counts drop accordingly. (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `combo-figma-on-off/02-install-brief/stdout`
  - `combo-figma-on-off/03-install-planning/stdout`
  - `combo-figma-on-off/10-uninstall-brief/stdout`
  - `combo-figma-on-off/11-uninstall-planning/stdout`
  - `combo-shared-files-project/02-install-commit/stdout`
  - `combo-shared-files-project/03-install-planning/stdout`
  - `combo-shared-files-project/04-install-t3-code-integration/stdout`
  - `combo-shared-files-project/05-reapply-commit/stdout`
  - `combo-shared-files-project/06-uninstall-commit/stdout`
  - `combo-shared-files-project/09-uninstall-planning/stdout`
  - `combo-shared-files-user/01-install-model-ladder/stdout`
  - `combo-shared-files-user/03-install-commit/stdout`
  - `combo-shared-files-user/04-install-planning/stdout`
  - `combo-shared-files-user/05-install-t3-code-integration/stdout`
  - `combo-shared-files-user/08-uninstall-commit/stdout`
  - `combo-shared-files-user/10-uninstall-planning/stdout`
  - `combo-shared-files-user/12-uninstall-model-ladder/stdout`
  - `combo-t3-composed-user-claude/02-install-brief/stdout`
  - `combo-t3-composed-user-claude/03-install-planning/stdout`
  - `combo-t3-composed-user-claude/05-install-t3-code-integration/stdout`
  - `combo-t3-composed-user-claude/06-reapply-t3-code-integration/stdout`
  - `combo-t3-composed-user-claude/11-uninstall-brief/stdout`
  - `combo-t3-composed-user-claude/12-uninstall-planning/stdout`
  - `content-installed/01-install-model-ladder/stdout`
  - `handoff-project-full/01-install-model-ladder/stdout`
  - `handoff-project-full/03-install-commit/stdout`
  - `handoff-project-full/05-install-brief/stdout`
  - `handoff-project-full/06-install-planning/stdout`
  - `handoff-project-full/07-install-t3-code-integration/stdout`
  - `handoff-project-full/09-reapply-commit/stdout`
  - `handoff-user-full/01-install-model-ladder/stdout`
  - `handoff-user-full/03-install-commit/stdout`
  - `handoff-user-full/05-install-brief/stdout`
  - `handoff-user-full/06-install-planning/stdout`
  - `handoff-user-full/07-install-t3-code-integration/stdout`
  - `handoff-user-full/09-install-statusline/stdout`
  - `handoff-user-full/12-reapply-model-ladder/stdout`
  - `seeded-broken-links/01-install-commit/stdout`
  - `seeded-broken-links/03-uninstall-commit/stdout`
  - `seeded-existing-backups/01-install-commit/stdout`
  - `seeded-existing-backups/02-reapply-commit/stdout`
  - `seeded-existing-backups/03-uninstall-commit/stdout`
  - `seeded-existing-backups/04-install-commit-again/stdout`
  - `seeded-existing-backups/05-uninstall-commit-again/stdout`
  - `seeded-jsonc-claude-settings/01-install-model-ladder/stdout`
  - `seeded-jsonc-claude-settings/02-install-commit/stdout`
  - `seeded-jsonc-claude-settings/03-reapply-commit/stdout`
  - `seeded-jsonc-claude-settings/05-uninstall-commit/stdout`
  - `seeded-jsonc-claude-settings/06-uninstall-model-ladder/stdout`
  - `seeded-jsonc-project-claude-settings/01-install-commit/stdout`
  - `seeded-jsonc-project-claude-settings/02-reapply-commit/stdout`
  - `seeded-jsonc-project-claude-settings/03-uninstall-commit/stdout`
  - `seeded-symlinked-dotfiles/01-install-model-ladder/stdout`
  - `seeded-symlinked-dotfiles/02-install-commit/stdout`
  - `seeded-symlinked-dotfiles/03-reapply-commit/stdout`
  - `seeded-symlinked-dotfiles/04-uninstall-commit/stdout`
  - `seeded-symlinked-dotfiles/05-uninstall-model-ladder/stdout`
  - `seeded-user-edited/01-install-commit/stdout`
  - `seeded-user-edited/05-reinstall-commit/stdout`
  - `seeded-user-edited/07-uninstall-commit/stdout`
  - `uninstall-edited-exit-3/01-install/stdout`
  - `uninstall-edited-exit-3/03-uninstall/stdout`
  - `uninstall-runtime-exit-3/01-install/stdout`
- Install and uninstall print no "<name>-guard hook script" / "status line script" lines (Go writes no .mjs or statusline.sh), print the hook shim line in their place at user scope, and their change counts drop accordingly; the item is also renamed design-source-of-truth (ACG-27). (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `combo-figma-on-off/04-install-figma-defaults/stdout`
  - `combo-figma-on-off/05-install-figma-all-off/stdout`
  - `combo-figma-on-off/06-install-figma-frontend-required/stdout`
  - `combo-figma-on-off/07-reapply-figma-frontend-required/stdout`
  - `handoff-project-full/08-install-figma-source-of-truth/stdout`
  - `handoff-user-full/08-install-figma-source-of-truth/stdout`
- The manifest file differs as listed for manifest.json (shim record and exec-form json-hook records); this is its tree entry. (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `combo-shared-files-project/*/HOME/.local/state/agent-config/manifest.json`
  - `combo-shared-files-user/*/HOME/.local/state/agent-config/manifest.json`
  - `combo-t3-composed-user-claude/*/HOME/.local/state/agent-config/manifest.json`
  - `content-installed/*/HOME/.local/state/agent-config/manifest.json`
  - `seeded-broken-links/*/HOME/.local/state/agent-config/manifest.json`
  - `seeded-existing-backups/*/HOME/.local/state/agent-config/manifest.json`
  - `seeded-jsonc-claude-settings/*/HOME/.local/state/agent-config/manifest.json`
  - `seeded-jsonc-project-claude-settings/*/HOME/.local/state/agent-config/manifest.json`
  - `seeded-symlinked-dotfiles/*/HOME/.local/state/agent-config/manifest.json`
  - `seeded-user-edited/*/HOME/.local/state/agent-config/manifest.json`
  - `uninstall-edited-exit-3/*/HOME/.local/state/agent-config/manifest.json`
  - `uninstall-runtime-exit-3/*/HOME/.local/state/agent-config/manifest.json`
  - `brief-project-claude/*/HOME/.local/state/agent-config/manifest.json`
  - `brief-user-claude/*/HOME/.local/state/agent-config/manifest.json`
  - `commit-project-claude/*/HOME/.local/state/agent-config/manifest.json`
  - `commit-user-claude/*/HOME/.local/state/agent-config/manifest.json`
  - `planning-project-claude/*/HOME/.local/state/agent-config/manifest.json`
  - `planning-user-claude/*/HOME/.local/state/agent-config/manifest.json`
- The json-hook records carry the shim path or agi as command and args ["hook", <name>] instead of the node command, and the manifest lists the shim file record. (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `combo-shared-files-project/*/manifest.json`
  - `combo-shared-files-user/*/manifest.json`
  - `combo-t3-composed-user-claude/*/manifest.json`
  - `content-installed/*/manifest.json`
  - `seeded-broken-links/*/manifest.json`
  - `seeded-existing-backups/*/manifest.json`
  - `seeded-jsonc-claude-settings/*/manifest.json`
  - `seeded-jsonc-project-claude-settings/*/manifest.json`
  - `seeded-symlinked-dotfiles/*/manifest.json`
  - `seeded-user-edited/*/manifest.json`
  - `uninstall-edited-exit-3/*/manifest.json`
  - `uninstall-runtime-exit-3/*/manifest.json`
- "files" counts one file less: Go writes no <name>-guard hook script (or statusline.sh) for this entry; the hook shim record belongs to no catalog entry. Every item also carries a "maturity" member (ACG-18, see maturity.yaml); the item is also renamed design-source-of-truth (ACG-27). (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `brief-project-claude/07-catalog-json/stdout`
  - `brief-user-claude/07-catalog-json/stdout`
  - `content-installed/04-catalog-json/stdout`
  - `handoff-project-full/11-catalog-json/stdout`
  - `handoff-user-full/14-catalog-json/stdout`
  - `model-ladder-user-all/07-catalog-json/stdout`
  - `model-ladder-user-claude/07-catalog-json/stdout`
  - `model-ladder-user-claude-custom/07-catalog-json/stdout`
  - `model-ladder-user-claude-existing/07-catalog-json/stdout`
  - `planning-project-claude/07-catalog-json/stdout`
  - `planning-user-claude/07-catalog-json/stdout`
  - `statusline-user-claude/07-catalog-json/stdout`
- The records list the hook shim file and exec-form json-hook records (command: the shim or agi, args ["hook", <name>]) in place of the <name>-guard hook script (or status line script) record and the node command. (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `combo-shared-files-user/09-status-json/stdout`
  - `combo-t3-composed-user-claude/07-status-json/stdout`
  - `content-installed/06-status-json/stdout`
  - `model-ladder-user-all/04-status-json/stdout`
  - `model-ladder-user-claude/04-status-json/stdout`
  - `model-ladder-user-claude-custom/04-status-json/stdout`
  - `model-ladder-user-claude-existing/04-status-json/stdout`
  - `seeded-broken-links/02-status-json/stdout`
  - `seeded-jsonc-claude-settings/04-status-json/stdout`
  - `seeded-user-edited/04-status-json/stdout`
- Status lists the hook shim line in place of the <name>-guard hook script line (Go writes no .mjs). (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `content-installed/05-status/stdout`
  - `model-ladder-user-all/03-status/stdout`
  - `model-ladder-user-claude/03-status/stdout`
  - `model-ladder-user-claude-custom/03-status/stdout`
  - `model-ladder-user-claude-existing/03-status/stdout`
  - `seeded-user-edited/03-status/stdout`
- The records list the hook shim file and exec-form json-hook records (command: the shim or agi, args ["hook", <name>]) in place of the <name>-guard hook script (or status line script) record and the node command; the item is also renamed design-source-of-truth (ACG-27). (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `handoff-project-full/10-status-json/stdout`
  - `handoff-user-full/13-status-json/stdout`
- The planning guard reads only the forms of its grammar (docs/planning-guard.md) and refuses this recorded command, which TypeScript allowed or denied with another detail; testdata/hooks/planning-guard-overrides.json gives each case its detail and reason. (decision: user decision 2026-12-24 (IPT-83, epic IPT-1): the guards allow a small set of simple command forms and refuse the rest)
  - `hooks-e2e/planning-guard/141-decide/*/stdout`
  - `hooks-e2e/planning-guard/144-decide/*/stdout`
  - `hooks-e2e/planning-guard/207-decide/*/stdout`
  - `hooks-e2e/planning-guard/215-decide/*/stdout`
  - `hooks-e2e/planning-guard/216-decide/*/stdout`
  - `hooks-e2e/planning-guard/218-decide/*/stdout`
  - `hooks-e2e/planning-guard/251-decide/*/stdout`
  - `hooks-e2e/planning-guard/259-decide/*/stdout`
  - `hooks-e2e/planning-guard/262-decide/*/stdout`
  - `hooks-e2e/planning-guard/263-decide/*/stdout`
  - `hooks-e2e/planning-guard/267-decide/*/stdout`
  - `hooks-e2e/planning-guard/275-decide/*/stdout`
  - `hooks-e2e/planning-guard/276-decide/*/stdout`
  - `hooks-e2e/planning-guard/277-decide/*/stdout`
  - `hooks-e2e/planning-guard/278-decide/*/stdout`
  - `hooks-e2e/planning-guard/280-decide/*/stdout`
  - `hooks-e2e/planning-guard/281-decide/*/stdout`
  - `hooks-e2e/planning-guard/284-decide/*/stdout`
  - `hooks-e2e/planning-guard/286-decide/*/stdout`
  - `hooks-e2e/planning-guard/287-decide/*/stdout`
  - `hooks-e2e/planning-guard/288-decide/*/stdout`
  - `hooks-e2e/planning-guard/289-decide/*/stdout`
  - `hooks-e2e/planning-guard/290-decide/*/stdout`
  - `hooks-e2e/planning-guard/291-decide/*/stdout`
  - `hooks-e2e/planning-guard/292-decide/*/stdout`
  - `hooks-e2e/planning-guard/310-decide/*/stdout`
  - `hooks-e2e/planning-guard/311-decide/*/stdout`
- The planning allow-list (ACG-51) denies this recorded case, or denies it with a new detail; testdata/hooks/planning-guard-overrides.json gives each case its detail and reason. (decision: user decision 2026-12-16 (ACG-51): planning-guard uses an allow-list like prd-guard)
  - `hooks-e2e/planning-guard/145-decide/*/stdout`
  - `hooks-e2e/planning-guard/146-decide/*/stdout`
  - `hooks-e2e/planning-guard/147-decide/*/stdout`
  - `hooks-e2e/planning-guard/148-decide/*/stdout`
  - `hooks-e2e/planning-guard/149-decide/*/stdout`
  - `hooks-e2e/planning-guard/156-decide/*/stdout`
  - `hooks-e2e/planning-guard/157-decide/*/stdout`
  - `hooks-e2e/planning-guard/158-decide/*/stdout`
  - `hooks-e2e/planning-guard/159-decide/*/stdout`
  - `hooks-e2e/planning-guard/160-decide/*/stdout`
  - `hooks-e2e/planning-guard/161-decide/*/stdout`
  - `hooks-e2e/planning-guard/162-decide/*/stdout`
  - `hooks-e2e/planning-guard/163-decide/*/stdout`
  - `hooks-e2e/planning-guard/166-decide/*/stdout`
  - `hooks-e2e/planning-guard/167-decide/*/stdout`
  - `hooks-e2e/planning-guard/168-decide/*/stdout`
  - `hooks-e2e/planning-guard/172-decide/*/stdout`
  - `hooks-e2e/planning-guard/175-decide/*/stdout`
  - `hooks-e2e/planning-guard/176-decide/*/stdout`
  - `hooks-e2e/planning-guard/213-decide/*/stdout`
  - `hooks-e2e/planning-guard/214-decide/*/stdout`
  - `hooks-e2e/planning-guard/217-decide/*/stdout`
  - `hooks-e2e/planning-guard/225-decide/*/stdout`
  - `hooks-e2e/planning-guard/239-decide/*/stdout`
  - `hooks-e2e/planning-guard/241-decide/*/stdout`
  - `hooks-e2e/planning-guard/253-decide/*/stdout`
  - `hooks-e2e/planning-guard/256-decide/*/stdout`
  - `hooks-e2e/planning-guard/257-decide/*/stdout`
  - `hooks-e2e/planning-guard/258-decide/*/stdout`
  - `hooks-e2e/planning-guard/260-decide/*/stdout`
  - `hooks-e2e/planning-guard/261-decide/*/stdout`
  - `hooks-e2e/planning-guard/264-decide/*/stdout`
  - `hooks-e2e/planning-guard/265-decide/*/stdout`
  - `hooks-e2e/planning-guard/279-decide/*/stdout`
  - `hooks-e2e/planning-guard/282-decide/*/stdout`
  - `hooks-e2e/planning-guard/283-decide/*/stdout`
  - `hooks-e2e/planning-guard/293-decide/*/stdout`
  - `hooks-e2e/planning-guard/294-decide/*/stdout`
  - `hooks-e2e/planning-guard/295-decide/*/stdout`
  - `hooks-e2e/planning-guard/296-decide/*/stdout`
  - `hooks-e2e/planning-guard/297-decide/*/stdout`
  - `hooks-e2e/planning-guard/298-decide/*/stdout`
  - `hooks-e2e/planning-guard/299-decide/*/stdout`
  - `hooks-e2e/planning-guard/300-decide/*/stdout`
  - `hooks-e2e/planning-guard/301-decide/*/stdout`
  - `hooks-e2e/planning-guard/302-decide/*/stdout`
  - `hooks-e2e/planning-guard/303-decide/*/stdout`
  - `hooks-e2e/planning-guard/304-decide/*/stdout`
  - `hooks-e2e/planning-guard/305-decide/*/stdout`
  - `hooks-e2e/planning-guard/306-decide/*/stdout`
  - `hooks-e2e/planning-guard/307-decide/*/stdout`
  - `hooks-e2e/planning-guard/308-decide/*/stdout`
  - `hooks-e2e/planning-guard/309-decide/*/stdout`
  - `hooks-e2e/planning-guard/312-decide/*/stdout`
  - `hooks-e2e/planning-guard/313-decide/*/stdout`
  - `hooks-e2e/planning-guard/314-decide/*/stdout`
  - `hooks-e2e/planning-guard/285-decide/*/stdout`

### items-windows.yaml

- The hook matcher gains PowerShell on Windows (intended Windows difference from the TypeScript golden). (decision: docs/windows.md (RIG-60): The shell splitter and PowerShell / cmd syntax)
  - `unit/brief/constants/BRIEF_GUARD_MATCHER`
  - `unit/planning/constants/PLANNING_GUARD_MATCHER`
  - `unit/brief/ops/*/claude/*/matcher`
  - `unit/planning/ops/claude/**/matcher`
- The hook op's label names its matcher, which gains PowerShell on Windows (intended Windows difference from the TypeScript golden). (decision: docs/windows.md (RIG-60): The shell splitter and PowerShell / cmd syntax)
  - `unit/brief/ops/*/claude/*/label`
  - `unit/planning/ops/claude/**/label`
- Op paths are built with filepath.Join (backslashes) against forward-slash golden paths. (decision: docs/windows.md (RIG-60): Quoting and backslashes)
  - `unit/planning/ops/**/path`

### kaneo.yaml

- Go's kaneo-scribe agent may also call list_task_activity (the /sprint action reads status_changed events, ACG-8) and its body has the activity request rule; TypeScript KANEO_TOOLS lacks it. Every other line equals the golden. (decision: ACG-8: kaneo-scribe gains list_task_activity)
  - `kaneo-*-claude/0[12]-*/**/kaneo-scribe.md`
  - `kaneo-*-codex/0[12]-*/**/kaneo-scribe.toml`
  - `kaneo-*-opencode/0[12]-*/**/kaneo-scribe.md`
  - `kaneo-*-pi/0[12]-*/**/kaneo-scribe.md`
  - `seeded-jsonc-opencode/0[23]-*/**/kaneo-scribe.md`
  - `content-installed/02-install-kaneo/HOME/.claude/agents/kaneo-scribe.md`
  - `handoff-project-full/0[89]-*/**/kaneo-scribe.*`
  - `handoff-user-full/1[12]-*/**/kaneo-scribe.*`
  - `combo-shared-files-project/0[1-7]-*/**/kaneo-scribe.*`
  - `combo-shared-files-user/0[2-6]-*/**/kaneo-scribe.*`
  - `combo-t3-composed-user-claude/0[4-689]-*/**/kaneo-scribe.md`
  - `combo-t3-composed-user-claude/1[0-2]-*/**/kaneo-scribe.md`
  - `combo-t3-first-project-codex/0[5-7]-*/**/kaneo-scribe.toml`
- The sha of the kaneo-scribe agent file in the manifest is the Go file's: it may also call list_task_activity (the /sprint action reads status_changed events, ACG-8) and its body has the activity request rule; TypeScript KANEO_TOOLS lacks it. Every other line equals the golden. (decision: ACG-8: kaneo-scribe gains list_task_activity)
  - `kaneo-*-claude/0[12]-*/**/manifest.json`
  - `kaneo-*-codex/0[12]-*/**/manifest.json`
  - `kaneo-*-opencode/0[12]-*/**/manifest.json`
  - `kaneo-*-pi/0[12]-*/**/manifest.json`
  - `seeded-jsonc-opencode/0[23]-*/**/manifest.json`
- The sha of the kaneo-scribe agent file in status --json is the Go file's: it may also call list_task_activity (the /sprint action reads status_changed events, ACG-8) and its body has the activity request rule; TypeScript KANEO_TOOLS lacks it. Every other line equals the golden. (decision: ACG-8: kaneo-scribe gains list_task_activity)
  - `kaneo-*-claude/04-status-json/stdout`
  - `kaneo-*-codex/04-status-json/stdout`
  - `kaneo-*-opencode/04-status-json/stdout`
  - `kaneo-*-pi/04-status-json/stdout`
- The sha of the kaneo-scribe agent file in the manifest is the Go file's: it may also call list_task_activity (the /sprint action reads status_changed events, ACG-8) and its body has the activity request rule; TypeScript KANEO_TOOLS lacks it. The planning skill and planner agents have new shas too: they use agi plan new and agi query instead of sqlite3. Every other line equals the golden. (decision: ACG-8: kaneo-scribe gains list_task_activity; RIG-154 (epic RIG-149): planning content uses agi query)
  - `combo-t3-first-project-codex/0[5-7]-*/**/manifest.json`
- The sha of the kaneo-scribe agent file in status --json is the Go file's: it may also call list_task_activity (the /sprint action reads status_changed events, ACG-8) and its body has the activity request rule; TypeScript KANEO_TOOLS lacks it. The planning skill and planner agents have new shas too: they use agi plan new and agi query instead of sqlite3. Every other line equals the golden. (decision: ACG-8: kaneo-scribe gains list_task_activity; RIG-154 (epic RIG-149): planning content uses agi query)
  - `combo-t3-first-project-codex/08-status-json/stdout`

### ladder.yaml

- The manifest file differs as listed for manifest.json (shim record and exec-form json-hook records); this is its tree entry. (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `model-ladder-user-all/*/HOME/.local/state/agent-config/manifest.json`
  - `model-ladder-user-claude/*/HOME/.local/state/agent-config/manifest.json`
  - `model-ladder-user-claude-custom/*/HOME/.local/state/agent-config/manifest.json`
  - `model-ladder-user-claude-existing/*/HOME/.local/state/agent-config/manifest.json`
- Install and uninstall print no "<name>-guard hook script" / "status line script" lines (Go writes no .mjs or statusline.sh), print the hook shim line in their place at user scope, and their change counts drop accordingly. (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `model-ladder-user-all/01-apply/stdout`
  - `model-ladder-user-all/02-reapply/stdout`
  - `model-ladder-user-all/08-uninstall/stdout`
  - `model-ladder-user-claude/01-apply/stdout`
  - `model-ladder-user-claude/02-reapply/stdout`
  - `model-ladder-user-claude/08-uninstall/stdout`
  - `model-ladder-user-claude-custom/01-apply/stdout`
  - `model-ladder-user-claude-custom/02-reapply/stdout`
  - `model-ladder-user-claude-custom/08-uninstall/stdout`
  - `model-ladder-user-claude-existing/01-apply/stdout`
  - `model-ladder-user-claude-existing/02-reapply/stdout`
  - `model-ladder-user-claude-existing/08-uninstall/stdout`

### loop.yaml

- StorePRLine names the plan folder (.plans/<MM-yyyy>/<slug>) instead of plan.sqlite. (decision: RIG-155 (epic RIG-149): continue, brief and loop content use agi query)
  - `unit/loop/texts/storePrLine`
- SetStatus is a plain UPDATE run through agi query: no PRAGMA busy_timeout and foreign_keys write prefix. (decision: RIG-155 (epic RIG-149): continue, brief and loop content use agi query)
  - `unit/loop/texts/setStatus`
- SetEpicMerged is a plain UPDATE run through agi query: no PRAGMA busy_timeout and foreign_keys write prefix. (decision: RIG-155 (epic RIG-149): continue, brief and loop content use agi query)
  - `unit/loop/texts/setEpicMerged`
- PRDelivery names the plan folder in the store PR line and writes tickets.pr_url and the session end with agi query --project <main checkout root> --plan <plan id>. (decision: RIG-155 (epic RIG-149): continue, brief and loop content use agi query)
  - `unit/loop/texts/prDelivery`
- EpicClosingStep writes epics.pr_url and epics.merged_at with agi query instead of sqlite3 and the PRAGMA write prefix. (decision: RIG-155 (epic RIG-149): continue, brief and loop content use agi query)
  - `unit/loop/texts/epicClosingStep`
- The model routing table says store reads and writes go through agi query with the main checkout root and plan id, not the absolute store path and the PRAGMA write prefix. (decision: RIG-155 (epic RIG-149): continue, brief and loop content use agi query)
  - `unit/loop/texts/modelRouting/**`
- StoreAccess describes plan discovery in .plans/*/*/plan.json and reads and writes through agi query --project <main checkout root> --plan <plan id>: no sqlite3, no PRAGMA write prefix, no python3 fallback sentence and no migration paragraph. (decision: RIG-155 (epic RIG-149): continue, brief and loop content use agi query)
  - `unit/loop/texts/storeAccess`

### maturity.yaml

- Every item carries a "maturity" member (stable, development or experimental; every current item is stable), and the list holds only the items the binary's channel shows (ACG-18). TypeScript 0.26 has no maturity; the item is also renamed design-source-of-truth (ACG-27). Go also lists the Go-only prd and sprint items (the /prd and /sprint actions, ACG-4 and ACG-8) after planning, which TypeScript 0.26 never had. (decision: Go-only: item maturity filtered by the binary channel (ACG-43, ACG-18))
  - `brief-project-codex/07-catalog-json/stdout`
  - `brief-project-opencode/07-catalog-json/stdout`
  - `brief-project-pi/07-catalog-json/stdout`
  - `brief-user-codex/07-catalog-json/stdout`
  - `brief-user-opencode/07-catalog-json/stdout`
  - `brief-user-pi/07-catalog-json/stdout`
  - `bypass-permissions-user-claude/07-catalog-json/stdout`
  - `bypass-permissions-user-codex/07-catalog-json/stdout`
  - `commit-project-codex/07-catalog-json/stdout`
  - `commit-project-opencode/07-catalog-json/stdout`
  - `commit-project-pi/07-catalog-json/stdout`
  - `commit-user-codex/07-catalog-json/stdout`
  - `commit-user-opencode/07-catalog-json/stdout`
  - `commit-user-pi/07-catalog-json/stdout`
  - `content-empty/02-catalog-json/stdout`
  - `continue-project-claude/07-catalog-json/stdout`
  - `continue-project-codex/07-catalog-json/stdout`
  - `continue-project-opencode/07-catalog-json/stdout`
  - `continue-project-pi/07-catalog-json/stdout`
  - `continue-user-claude/07-catalog-json/stdout`
  - `continue-user-codex/07-catalog-json/stdout`
  - `continue-user-opencode/07-catalog-json/stdout`
  - `continue-user-pi/07-catalog-json/stdout`
  - `figma-source-of-truth-project-claude-custom/07-catalog-json/stdout`
  - `figma-source-of-truth-project-claude/07-catalog-json/stdout`
  - `figma-source-of-truth-project-codex/07-catalog-json/stdout`
  - `figma-source-of-truth-project-opencode/07-catalog-json/stdout`
  - `figma-source-of-truth-project-pi/07-catalog-json/stdout`
  - `figma-source-of-truth-user-claude-custom/07-catalog-json/stdout`
  - `figma-source-of-truth-user-claude/07-catalog-json/stdout`
  - `figma-source-of-truth-user-codex/07-catalog-json/stdout`
  - `figma-source-of-truth-user-opencode/07-catalog-json/stdout`
  - `figma-source-of-truth-user-pi/07-catalog-json/stdout`
  - `fix-claude-code-permissions-user-claude/07-catalog-json/stdout`
  - `fix-claude-code-permissions-user-codex/07-catalog-json/stdout`
  - `fix-claude-code-permissions-user-opencode/07-catalog-json/stdout`
  - `fix-claude-code-permissions-user-pi/07-catalog-json/stdout`
  - `kaneo-project-claude/07-catalog-json/stdout`
  - `kaneo-project-codex/07-catalog-json/stdout`
  - `kaneo-project-opencode/07-catalog-json/stdout`
  - `kaneo-project-pi/07-catalog-json/stdout`
  - `kaneo-user-claude-no-url/07-catalog-json/stdout`
  - `kaneo-user-claude/07-catalog-json/stdout`
  - `kaneo-user-codex/07-catalog-json/stdout`
  - `kaneo-user-opencode/07-catalog-json/stdout`
  - `kaneo-user-pi/07-catalog-json/stdout`
  - `model-ladder-project-claude/07-catalog-json/stdout`
  - `model-ladder-user-claude-components/07-catalog-json/stdout`
  - `model-ladder-user-codex-components/07-catalog-json/stdout`
  - `model-ladder-user-codex-custom/07-catalog-json/stdout`
  - `model-ladder-user-codex/07-catalog-json/stdout`
  - `model-ladder-user-opencode-components/07-catalog-json/stdout`
  - `model-ladder-user-opencode-custom/07-catalog-json/stdout`
  - `model-ladder-user-opencode/07-catalog-json/stdout`
  - `model-ladder-user-pi-components/07-catalog-json/stdout`
  - `model-ladder-user-pi-custom/07-catalog-json/stdout`
  - `model-ladder-user-pi/07-catalog-json/stdout`
  - `planning-project-codex/07-catalog-json/stdout`
  - `planning-project-opencode/07-catalog-json/stdout`
  - `planning-project-pi/07-catalog-json/stdout`
  - `planning-user-codex/07-catalog-json/stdout`
  - `planning-user-opencode/07-catalog-json/stdout`
  - `planning-user-pi/07-catalog-json/stdout`
  - `statusline-user-codex/07-catalog-json/stdout`
  - `t3-code-integration-project-claude/07-catalog-json/stdout`
  - `t3-code-integration-project-codex/07-catalog-json/stdout`
  - `t3-code-integration-project-opencode/07-catalog-json/stdout`
  - `t3-code-integration-project-pi/07-catalog-json/stdout`
  - `t3-code-integration-user-claude/07-catalog-json/stdout`
  - `t3-code-integration-user-codex/07-catalog-json/stdout`
  - `t3-code-integration-user-opencode/07-catalog-json/stdout`
  - `t3-code-integration-user-pi/07-catalog-json/stdout`

### planning.yaml

- No "planning-guard hook script" line, op or record for planning-guard.mjs in apply, reapply, status and status --json (Go writes no hook script), so project-scope apply prints "Applied 6 change(s)" instead of 7; at user scope the fixed hook shim's line or record appears instead. In status --json the hook record runs agi (project scope) or the shim (user scope) with args ["hook", "planning-guard"] instead of node on planning-guard.mjs. (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `planning-*-claude/0[1-4]-*/stdout`
- No "removed planning-guard hook script" line for planning-guard.mjs (Go writes no hook script); at user scope the removed hook shim is reported instead. (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `planning-*-claude/08-uninstall/stdout`
- PLAN_SCHEMA no longer starts with the `PRAGMA busy_timeout = 5000; PRAGMA foreign_keys = ON;` line: agi plan new and agi query open the store with those settings. (decision: RIG-154 (epic RIG-149): planning content uses agi query)
  - `unit/planning/constants/PLAN_SCHEMA`
- The store path rule tells agents to use agi plan new and agi query --plan <plan id> instead of sqlite3. (decision: RIG-154 (epic RIG-149): planning content uses agi query)
  - `unit/planning/constants/STORE_PATH_RULE`
- The planning skill, command and prompt (planningMarkdown) and the planner agents (plannerBody) use agi plan new and agi query instead of sqlite3 and the PRAGMA write prefix. (decision: RIG-154 (epic RIG-149): planning content uses agi query)
  - `unit/planning/texts/**`
- The planning skill, command and prompt now use agi plan new and agi query instead of sqlite3 and the PRAGMA write prefix. (decision: RIG-154 (epic RIG-149): planning content uses agi query)
  - `planning-*-c*/*/**/skills/planning/SKILL.md`
  - `combo-t3-composed-user-claude/*/**/skills/planning/SKILL.md`
  - `combo-t3-first-project-codex/*/**/skills/planning/SKILL.md`
  - `combo-shared-files-*/*/**/skills/planning/SKILL.md`
  - `planning-*-opencode/*/**/commands/planning.md`
  - `combo-shared-files-project/*/**/commands/planning.md`
  - `planning-*-pi/*/**/prompts/planning.md`
  - `combo-shared-files-project/*/**/prompts/planning.md`
- The planner agents now use agi plan new and agi query instead of sqlite3 and the PRAGMA write prefix. (decision: RIG-154 (epic RIG-149): planning content uses agi query)
  - `planning-*-[cop][lpi]*/*/**/planner-*.md`
  - `combo-figma-on-off/*/**/planner-*.md`
  - `combo-t3-composed-user-claude/*/**/planner-*.md`
  - `combo-shared-files-*/*/**/planner-*.md`
  - `handoff-*-full/*/**/planner-*.md`
  - `planning-*-codex/*/**/planner-*.toml`
  - `combo-t3-first-project-codex/*/**/planner-*.toml`
  - `combo-shared-files-*/*/**/planner-*.toml`
  - `handoff-*-full/*/**/planner-*.toml`
- The file record's sha is the new text's (the planning skill and planner agents use agi plan new and agi query instead of sqlite3). (decision: RIG-154 (epic RIG-149): planning content uses agi query)
  - `planning-*-[cop][oip]*/*/manifest.json`
  - `combo-t3-first-project-codex/*/manifest.json`
  - `planning-*-[cop][oip]*/*/HOME/.local/state/agent-config/manifest.json`
  - `combo-t3-first-project-codex/*/HOME/.local/state/agent-config/manifest.json`
- In status --json the planning file records' sha is the new text's (the planning skill and planner agents use agi plan new and agi query instead of sqlite3). (decision: RIG-154 (epic RIG-149): planning content uses agi query)
  - `planning-*-[cop][oip]*/04-status-json/stdout`
- The planning skill, command and prompt text use agi plan new and agi query instead of sqlite3 and the PRAGMA write prefix. (decision: RIG-154 (epic RIG-149): planning content uses agi query)
  - `unit/planning/ops/*/*/*/0/content`

### statusline.yaml

- statusLine.command is `"<shim>" statusline` (the fixed shim at <data dir>/bin/agi) instead of `bash "<HOME>/.claude/statusline.sh"`. (decision: plan decision statusline: agi statusline subcommand, no jq (RIG-34))
  - `statusline-user-claude/*/HOME/.claude/settings.json`
- Missing: the status line is rendered by agi statusline, so Go writes no statusline.sh script. (decision: plan decision statusline: agi statusline subcommand, no jq (RIG-34))
  - `statusline-user-claude/*/HOME/.claude/statusline.sh`
- Extra: Go writes the fixed agi shim (an executable sh script) under the data dir for the statusLine command; TypeScript had none. (decision: plan decision statusline: agi statusline subcommand, no jq (RIG-34))
  - `statusline-user-claude/*/HOME/.local/share/**`
- The manifest lists the shim file record (item agi-hook-shim, createdDirs under <HOME>/.local) instead of the statusline.sh file record, and the statusLine json-set record carries the shim command and createdDirs ["<HOME>/.claude"] instead of []: with no script file there, the json-set record owns ~/.claude, so uninstall of that record may remove ~/.claude once it is empty. (decision: plan decision statusline: agi statusline subcommand, no jq (RIG-34))
  - `statusline-user-claude/*/manifest.json`
- Apply, reapply, status and status --json list the hook shim op or record (label hook shim, <data dir>/bin/agi) instead of the status line script at ~/.claude/statusline.sh. In status --json the statusLine json-set record carries the shim command and createdDirs ["<HOME>/.claude"] instead of [], as in the manifest, so uninstall of that record may remove ~/.claude once it is empty. (decision: plan decision statusline: agi statusline subcommand, no jq (RIG-34))
  - `statusline-user-claude/0[1-4]-*/stdout`
- Uninstall removes the hook shim instead of ~/.claude/statusline.sh. (decision: plan decision statusline: agi statusline subcommand, no jq (RIG-34))
  - `statusline-user-claude/08-uninstall/stdout`
- The manifest file differs as listed for manifest.json (shim record and exec-form json-hook records); this is its tree entry. (decision: user decision 2026-12-04 (RIG-37): follow docs/windows.md, exec-form hook entries)
  - `statusline-user-claude/*/HOME/.local/state/agent-config/manifest.json`
- Missing: Go writes no statusline.sh; the status line runs `agi statusline` through the fixed shim. (decision: plan decision statusline (RIG-34))
  - `handoff-user-full/1[12]-*/HOME/.claude/statusline.sh`

### t3.yaml

- The brief and continue skill, command and prompt now read and write a plan only through agi query --project <main checkout root> --plan <plan id>: no sqlite3, no PRAGMA write prefix, no python3 fallback sentence and no migration paragraph, plan discovery finds .plans/*/*/plan.json, and the store PR line names the plan folder instead of plan.sqlite. (decision: RIG-155 (epic RIG-149): continue, brief and loop content use agi query)
  - `combo-t3-composed-user-claude/*/**/skills/brief/SKILL.md`
  - `combo-t3-composed-user-claude/*/**/skills/continue/SKILL.md`
  - `combo-t3-first-project-codex/*/**/skills/brief/SKILL.md`
  - `combo-t3-first-project-codex/*/**/skills/continue/SKILL.md`

### uninstall.yaml

- Uninstalling the item that created a shared file or folder before the others no longer leaves it empty: what the undone record proves agent-config created passes to the records that stay, and the last one removes it. (decision: IPT-78: uninstall in any order leaves no empty shared file or folder)
  - `combo-figma-on-off/11-uninstall-planning/HOME/.claude`
  - `combo-figma-on-off/11-uninstall-planning/HOME/.claude/skills`
  - `combo-shared-files-project/09-uninstall-planning/PROJECT/**`
  - `combo-t3-composed-user-claude/13-uninstall-kaneo/HOME/.claude`
  - `combo-t3-composed-user-claude/13-uninstall-kaneo/HOME/.claude/CLAUDE.md`
  - `combo-t3-composed-user-claude/13-uninstall-kaneo/HOME/.claude/agents`
  - `combo-t3-composed-user-claude/13-uninstall-kaneo/HOME/.claude/skills`
  - `removal-of-everything/2/tree/.claude/agents`

### unknown-items.yaml

No listed entries.

### windows/content-sha-windows.yaml

- The sha of the brief skill, command or prompt is the Windows text's (the briefs folder is the absolute Windows path, RIG-110). (decision: docs/windows.md (RIG-60): Cosmetic follow-ups (RIG-110))
  - `brief-*/*-status-json/stdout`
- The sha of the continue skill, command or prompt is the Windows text's (the briefs folder is the absolute Windows path, RIG-110). (decision: docs/windows.md (RIG-60): Cosmetic follow-ups (RIG-110))
  - `continue-*/*-status-json/stdout`
- The settings.json record's sha is the Windows file's: the planning-guard matcher lists PowerShell after Bash (content.WindowsShellTools, RIG-63). (decision: docs/windows.md (RIG-60): The shell splitter and PowerShell / cmd syntax)
  - `planning-*-claude/*-status-json/stdout`
  - `combo-shared-files-user/*-status-json/stdout`
- The sha of the brief and continue texts at user scope (briefs folder path, RIG-110) and of settings.json (the planning-guard and brief-guard matchers add PowerShell, RIG-63). (decision: docs/windows.md (RIG-60): Cosmetic follow-ups (RIG-110); The shell splitter and PowerShell / cmd syntax)
  - `combo-t3-composed-user-claude/*-status-json/stdout`
  - `handoff-*-full/*-status-json/stdout`

### windows/doctor-windows.yaml

- One Windows-only line between `gentle-ai` and `managed files`: `git bash` (found, <GIT_BASH_PATH>, or the Git for Windows warning). (decision: docs/windows.md (RIG-60): The shell splitter and PowerShell / cmd syntax)
  - `*/*-doctor/stdout`
- One Windows-only check record between `gentle-ai` and `managed files`: `git bash`, as in the text doctor. (decision: docs/windows.md (RIG-60): The shell splitter and PowerShell / cmd syntax)
  - `*/*-doctor-json/stdout`

### windows/paths-windows.yaml

- Backups mirror the original's absolute path as <stamp>\<volume>\<rest> (C\Users\...\home\...), which normalises to <STAMP>/<HOME>/...; Linux and macOS append the absolute path to the stamp (<STAMP><HOME>/...). (decision: docs/windows.md (RIG-60): Backup paths for drive letters)
  - `*/*/HOME/.local/state/agent-config/backups/**`
- The seeded symlinks read back with backslash targets (..\nowhere): Go's os.Symlink writes Windows separators. (decision: docs/windows.md (RIG-60): Symlink privileges and the restore fallback)
  - `seeded-broken-links/*/HOME/.claude/**`
- The seeded symlinks read back with backslash targets (..\dotfiles\claude\skills, <HOME>\dotfiles\claude\CLAUDE.md): Go's os.Symlink writes Windows separators. (decision: docs/windows.md (RIG-60): Symlink privileges and the restore fallback)
  - `seeded-symlinked-dotfiles/*/HOME/.claude/*`
- The settings.json written through the ~/.claude/settings.json symlink: its user-scope hook commands name the agi.exe launcher, as in hooks-windows.yaml. (decision: docs/windows.md (RIG-60): Hook shell, entry form and the fixed shim)
  - `seeded-symlinked-dotfiles/*/HOME/dotfiles/claude/settings.json`

### windows/shim-windows.yaml

- The plan printed before the --yes error has no hook-shim line: agi writes no shim on Windows. (decision: docs/windows.md (RIG-60): Hook shell, entry form and the fixed shim)
  - `bad-flags/*/stderr`
- The manifest has no hook-shim file record: agi writes no shim on Windows. (decision: docs/windows.md (RIG-60): Hook shell, entry form and the fixed shim)
  - `commit-user-claude/*/HOME/.local/state/agent-config/manifest.json`
  - `content-installed/*/HOME/.local/state/agent-config/manifest.json`
  - `model-ladder-user-all/*/HOME/.local/state/agent-config/manifest.json`
  - `model-ladder-user-claude/*/HOME/.local/state/agent-config/manifest.json`
  - `model-ladder-user-claude-custom/*/HOME/.local/state/agent-config/manifest.json`
  - `model-ladder-user-claude-existing/*/HOME/.local/state/agent-config/manifest.json`
  - `seeded-broken-links/*/HOME/.local/state/agent-config/manifest.json`
  - `seeded-existing-backups/*/HOME/.local/state/agent-config/manifest.json`
  - `seeded-jsonc-claude-settings/*/HOME/.local/state/agent-config/manifest.json`
  - `seeded-symlinked-dotfiles/*/HOME/.local/state/agent-config/manifest.json`
  - `seeded-user-edited/*/HOME/.local/state/agent-config/manifest.json`
  - `statusline-user-claude/*/HOME/.local/state/agent-config/manifest.json`
  - `uninstall-edited-exit-3/*/HOME/.local/state/agent-config/manifest.json`
  - `uninstall-runtime-exit-3/*/HOME/.local/state/agent-config/manifest.json`
- The hook-shim plan or status line (or its --json record) is absent, `Applied N change(s)` counts one change fewer, and the `status --json` hook records name the `agi.exe` launcher as their `command`: agi writes no shim on Windows. (decision: docs/windows.md (RIG-60): Hook shell, entry form and the fixed shim)
  - `commit-user-claude/*/stdout`
  - `content-installed/*/stdout`
  - `model-ladder-user-all/*/stdout`
  - `model-ladder-user-claude/*/stdout`
  - `model-ladder-user-claude-custom/*/stdout`
  - `model-ladder-user-claude-existing/*/stdout`
  - `seeded-broken-links/*/stdout`
  - `seeded-jsonc-claude-settings/*/stdout`
  - `seeded-user-edited/*/stdout`
  - `statusline-user-claude/*/stdout`
  - `brief-user-claude/*/stdout`
  - `combo-shared-files-user/*/stdout`
  - `combo-t3-composed-user-claude/*/stdout`
  - `handoff-project-full/*/stdout`
  - `planning-user-claude/*/stdout`
- The hook-shim plan or status line (or its --json record) is absent, and `Applied N change(s)` counts one change fewer: agi writes no shim on Windows. (decision: docs/windows.md (RIG-60): Hook shell, entry form and the fixed shim)
  - `seeded-existing-backups/*/stdout`
  - `seeded-symlinked-dotfiles/*/stdout`
  - `uninstall-edited-exit-3/*/stdout`
  - `uninstall-runtime-exit-3/*/stdout`
  - `combo-figma-on-off/*/stdout`
- The hook-shim plan or status line (or its --json record) is absent, `Applied N change(s)` counts one change fewer, and the `status --json` hook and statusLine records name the `agi.exe` launcher as their `command`: agi writes no shim on Windows. (decision: docs/windows.md (RIG-60): Hook shell, entry form and the fixed shim)
  - `handoff-user-full/*/stdout`

<!-- END GENERATED: testdata/differences -->
