# agi guide

`agi guide` explains agi to coding agents, and to people. The catalog item `guide` installs the same
text as a skill, so agents find it by themselves.

## The command

```sh
agi guide                 # the overview
agi guide list            # every page, one line each
agi guide delegation      # a workflow page
agi guide scopes          # a concept page
agi guide run plan new    # the page of a command: here `plan`
agi guide guide           # a name that is both a command and an item: one page for both
```

The overview lists the workflows, the commands with a mark that says what each may change, and the
items with when to use them. `agi guide list` groups pages as Workflows, Concepts, Commands and Items.
A name that is a command and an item is listed under Commands, marked "(also an item)". Words that
name a command path print the page of that command; they never run it.

The command only prints texts built into agi: it changes nothing, needs no installed item, does not
re-apply the saved items at start-up and does not [sync](plan-repo.md#sync) a plan repo. It takes no option besides `--help`, so `agi guide --json` is
refused. An unknown page exits with status 2 and names every page. It passes the
guards of `/planning`, `/prd` and `/sprint` ([planning-guard.md](planning-guard.md),
[prd-guard.md](prd-guard.md), [sprint-guard.md](sprint-guard.md)), so an agent can read a page in
those modes.

## The item

```sh
agi install guide --dry-run   # show the plan, write nothing
agi install guide
agi status
```

It comes on its own with other installs, see [When it comes on its own](#when-it-comes-on-its-own),
and can be installed by name. It exists only at user scope: `--project` is refused.
`--runtime <runtime>` (repeatable) limits it to some runtimes; an install with it also removes the item
from the runtimes it does not name. Outside a terminal the install and the uninstall need `--yes`.

For each runtime it writes two things: the skill `agi`, a `SKILL.md` with the text of `agi guide`; and
an always-on block in the instructions file, two sentences that tell the agent to run `agi guide`
before an agi command that no loaded skill gives.

| Runtime | Skill | Always-on block |
| --- | --- | --- |
| Claude Code | `~/.claude/skills/agi/SKILL.md` | `~/.claude/CLAUDE.md` |
| OpenCode | `~/.config/opencode/skills/agi/SKILL.md` | `~/.config/opencode/AGENTS.md` |
| Codex | `~/.codex/skills/agi/SKILL.md` | `~/.codex/AGENTS.md` |
| Pi | `~/.pi/agent/skills/agi/SKILL.md` | `~/.pi/agent/AGENTS.md` |

The rest of the instructions file stays as it is.

### When it comes on its own

agi adds the guide by itself, except for the runtimes you [removed it](#removing-it) from:

| Command | Guide |
| --- | --- |
| `agi install <item>`, also from the TUI | For the runtimes of everything installed at user scope. |
| `agi install` | The same. With nothing at user scope, for the runtimes it detects. |
| `agi install <item> --project <dir>` | Not added. |
| `agi self-update`, and the re-apply at the first start after an upgrade | For the runtimes of everything installed at user scope. With only `--project` items, or nothing, it is not added. |

The plan shows its files like any others, `--dry-run` included, and the command says once that the guide was added
and how to remove it. An installer script or a package manager alone adds nothing: the guide comes with the first
command above. In `config.json` such an entry has `"automatic": true`. A guide you installed by name keeps the
runtimes you gave it.

Uninstalling your last other item leaves the guide, and the output names `agi uninstall guide`.

### A skill folder `agi` you already have

The backup is per file. If `skills/agi/SKILL.md` already exists, agi copies it to
`~/.local/state/agent-config/backups` before it writes its own, and uninstalling the item puts it
back. Other files in that folder are not copied, moved or changed: they stay in place while the item
is installed and after.

## Removing it

```sh
agi uninstall guide
agi uninstall guide --runtime claude   # only from Claude Code
```

It removes the block and the skill, and restores a `SKILL.md` it replaced. A `SKILL.md` you edited
after the install is kept, as for any item; see [Files you edited](uninstall.md#files-you-edited).

agi remembers the removal: `guideRemovedFrom` in `~/.config/agent-config/config.json` lists the
runtimes you removed the guide from. Nothing adds it back to those runtimes: no install, update or
re-apply. A runtime it was not installed for when you removed it still gets it, once you install something
for that runtime at user scope. Only an uninstall of the guide by name is remembered, not
`agi uninstall --runtime <runtime>` without an item, nor an install that leaves a runtime out.
`agi self-update --restore` keeps that list, so going back to an
earlier version does not bring the guide back. `agi uninstall` with no item and no `--runtime` removes
everything and clears the list.

To bring it back:

```sh
agi install guide
```

It installs the item again and takes the runtimes it installs for off the list. While the guide is
still installed for another runtime, a plain `agi install guide` keeps to that one. Name every runtime
you want it in, such as `agi install guide --runtime claude --runtime codex`.
