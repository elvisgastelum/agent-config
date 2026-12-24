# Uninstalling items

`agi uninstall` removes what `agi install` wrote and restores what it replaced. This page is about
catalog items. To remove the `agi` program itself, run `agi uninstall` first and then follow
[Install](install.md#uninstall).

## One item

- **Command**: `agi uninstall <item> [--project <dir>] [--runtime <runtime>]`. Without `--project` it
  removes the item at user scope.
- **Catalog screen**: open `agi`, choose an installed item, then Uninstall. It asks which scope when
  the item is installed at more than one, asks for confirmation, and removes only that item there.
  An installed item that your channel does not list still shows there, marked with its maturity, and
  can only be uninstalled.
- **Uninstall screen**: choose Items and check the ones to remove. The same item at user scope and in
  a project is listed twice. Unchecked items stay installed. Choose Agents to remove everything from
  the agents you pick instead.

`agi uninstall` with no item removes everything.

## Files you edited

An uninstall keeps files you changed since they were installed, and names them. The screens then ask
whether to remove those too; No and Esc keep them. The command exits with status 3, and
`agi uninstall <item> [--project <dir>] --force` removes them.

After an uninstall of a whole item kept files, the Catalog offers Remove kept files for it. agi does not record that an uninstall
ran: it recognizes such an item because every file it still has was changed or is gone. An installed
item whose every file you edited is offered it too. The confirmation lists the files first. After an uninstall from only some agents,
only the model ladder is sure to offer it; for other items use `--force`.

## Items not in this version

An item another agent-config version installed is listed as "not in this version" by `agi status`,
`agi catalog` and both screens. It can be uninstalled from its saved records. A re-apply leaves it
alone when `config.json` names it or a newer version installed it. See [Unknown items and keys](settings.md#unknown-items-and-keys-in-configjson).

The Uninstall screen removes such an item only from every agent at once. The command accepts
`--runtime`, but then a file its other agents share cannot be put back.

## When an uninstall stops partway

If an error stops an uninstall, what was already undone is reported and forgotten, and the rest stays
recorded. Fix the error and run the same uninstall again. If the item is no longer listed, it is
uninstalled, but files other items share may be out of date: run `agi install`, or choose Re-apply
installed items.

## Known limits

- Removing the item that created a shared file (such as `CLAUDE.md` or `AGENTS.md`) before the others
  that use it can leave an empty file or folder behind.
- Removing T3 or Design re-applies the items they include, which replaces files of those items you
  edited. A backup is saved, but it is not named in the output.
