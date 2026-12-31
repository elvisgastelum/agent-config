# Uninstalling items

`agi uninstall` removes what `agi install` wrote and restores what it replaced. This page is about
catalog items. To remove the `agi` program itself, run `agi uninstall` first and then follow
[Install](install.md#uninstall). Neither removes two folders that `agi self-update` may have made; delete
them by hand:

- `restore` in the state folder (`~/.local/state/agent-config/restore`), the
  [restore point](install.md#restore-point), which holds a copy of your configuration
- `source.git` in the data folder (`~/.local/share/agent-config/source.git`), the clone for
  [branch builds](install.md#branch-builds)

The folder `plan-repos` in the data folder stays too, when this machine has used a [plan repo](plan-repo.md).
It can hold changes that were never pushed. So before you remove `agi`, run a command such as `agi status` in
a connected repository of each plan repo until it prints no `warning:` about it. Then you can delete the
folder.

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

## Shared files and folders

Items share files such as `CLAUDE.md`, `AGENTS.md` and `settings.json`, and folders such as `skills`.
Items can be uninstalled in any order. agi removes a shared file or folder with the last item that
uses it, and only when its records say agi created it and nothing else is in it. A file or folder you
made stays, even an empty one. So does one agi created that holds anything of yours, blank lines and
comments included. A JSON file whose layout you changed, for example its indent, counts as yours too.

## Removing T3 or Design

Removing T3 or Design writes the items they include again, without their lines. What you changed there:

- A file you edited stays when it is the same with and without T3 or Design. When it is not, agi saves a
  copy of your file first and names it, in the command's output (`notes` with `--json`) and on both
  screens.
- A setting or a hook you changed stays as you set it.
- A file, block, setting or hook you deleted stays deleted.
- Edits inside a managed block of a shared file are overwritten, as the block's first line says.

The next `agi install` or Re-apply writes the items as agi has them again.

## Removing the guide

`agi uninstall guide` restores a `skills/agi/SKILL.md` it replaced and leaves other files in that
folder alone. agi remembers the runtimes it was removed from. `agi install guide` brings it back;
to bring it back to one runtime while others still have it, name them all. See
[Removing it](guide.md#removing-it).

## Known limits

- Version 0.34.0 and older forgot who created a shared file or folder when the item that created it was
  uninstalled first. agi does not guess: what such an uninstall left behind, and what only its
  record could prove, stays. Delete it by hand if it is empty.
- If you delete or edit by hand every file an item has in a folder, or every part it has in a shared
  file, and at least one of them was deleted, agi cannot tell that the folder or the shared file is
  still the one it created, even after a re-apply. An empty one may stay then, and so may a folder in
  the place of a broken link that agi replaced. The same goes for a JSON file in which you changed
  every setting of an item before a re-apply.
- If you delete a file that belongs to one item, make another one at the same path and then re-apply,
  agi takes yours for an edit of its own. It saves a copy, and uninstalling the item removes the file,
  and its folder when agi had created that.
