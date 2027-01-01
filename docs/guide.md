# agi guide

`agi guide` explains agi to coding agents, in a short text. The catalog item `guide` installs the same
text as a skill, so agents find it by themselves. People get a guide of their own, as a website or an
EPUB: see [The guide for people](#the-guide-for-people).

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
name a command path print the page of that command; they never run it. The old name of an
item, such as `kaneo`, prints the page of the item it is now, with a line above it that says so.

The command only prints texts built into agi: it changes nothing, needs no installed item, does not
re-apply the saved items at start-up and does not [sync](plan-repo.md#sync) a plan repo. Its options
are `--help` and those of the guide for people, so `agi guide --json` is refused. An unknown page exits
with status 2 and names every page. It passes the guards of `/planning`, `/prd` and `/sprint`
([planning-guard.md](planning-guard.md), [prd-guard.md](prd-guard.md),
[sprint-guard.md](sprint-guard.md)), so an agent can read a page in those modes.

## The guide for people

```sh
agi guide --serve               # open it in your browser, until you press Ctrl+C
agi guide --serve --port=8080   # the same, on exactly this port
agi guide --epub                # write agi-guide.epub in this folder, for an e-reader
agi guide --epub=my-guide.epub  # write it to this file
agi guide --epub --force        # replace the file when it is there already
agi guide --serve --lang=es-MX  # in Spanish; --lang goes with --epub too
```

It says why you would use agi, takes one idea from the first note to a merged pull request, and has a
page for every workflow, item, concept and command. The website also asks questions about most pages
and has a button that downloads the EPUB. The EPUB, "The Agent Config Guide", opens with a cover, an
introduction and the contents, and leaves the questions out. Both show the version of agi they are for.

The guide for people is in English (`en-US`) and in the Spanish of Mexico (`es-MX`). The website has both:
a button on each page leads to the same page in the other language. The guide for agents and the messages of
agi are in English only.

| Option | What it does |
| --- | --- |
| `--serve` | Shows the website on `127.0.0.1`, which only this computer can reach. It prints the address, and opens the browser when it runs in a terminal. The pages load nothing from the internet. |
| `--port=<n>` | With `--serve`: this port exactly, from 1 to 65535. When it is taken, agi stops. Without the option it is 4747, or a free one when 4747 is taken. The browser keeps your answers to the questions by address, so on another port you start again. |
| `--epub`, `--epub=<file>` | Writes the EPUB. A file name needs the `=`: in `agi guide --epub my-guide.epub` it counts as a page name, and agi refuses it. A file that is there already stays, and agi exits with status 2. |
| `--force` | With `--epub`: replaces that file. |
| `--lang=<language>` | With `--serve` or `--epub`: `en-US` or `es-MX`, in any letter case. With `--serve` it is the language of the first page. The Spanish EPUB is `agi-guide.es-MX.epub` when you name no file. Without the option it is `en-US`. |

`--serve` and `--epub` do not go together, and neither takes a page name. An agent runs them only when
you ask: one keeps a server running and the other writes a file, so the guards named above refuse both.

From v0.37.1 on, the website is also at https://elvisgastelum.github.io/agent-config/, with the
EPUB as a download. The Spanish pages are in its folder `es-MX/`, from the first release after v0.37.1 on.

### Add or update a page

This is for the source of agi. A page is one Markdown file, and no list names the pages, so work that
runs in parallel never edits the same file.

| You change | You write |
| --- | --- |
| An item of the catalog | `internal/guide/book/pages/items/<item id>.md` |
| A workflow | `internal/guide/book/pages/workflows/<name>.md`, and the text for agents in `internal/guide/workflows/<name>.md` |
| A concept | `internal/guide/book/pages/concepts/<name>.md`, and the text for agents in `internal/guide/cards/<name>.md` |
| A command | No file. Its page comes from the command table and its registration. |

The questions of a page and its diagrams are files next to it. [The README of the
package](../internal/guide/book/README.md) describes the format.

Each page has a Spanish translation in `internal/guide/book/translations/es-MX`, and the texts of the
command pages have theirs in `internal/cli/guide.es-MX.yaml`. When you change an English text, a test names the
translation to update. You need no Spanish for that: mark the translation as not up to date, and readers
see a note. The README says how, under "Translations".

```sh
go test ./internal/guide/... && go test ./internal/cli -run Guide
```

This names each file with a fault, and the file to add when an item, a workflow or a concept has no
page. It also finds a link that leads nowhere and an agi command that does not exist.

A new item needs its page in the same pull request, but the text can come later. With `draft: true` in
its first lines, a page shows a note that it is still being written, the description from the catalog and
the facts agi generates: scope, runtimes, commands, settings, and how to install and remove the item.
When you remove that line, your own text comes first and the facts after it. The catalog description
is then gone from the page: it is written for agents.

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
re-apply. For other runtimes it still [comes on its own](#when-it-comes-on-its-own). Only an
uninstall of the guide by name is remembered, not `agi uninstall --runtime <runtime>` without an
item, nor an install that leaves a runtime out. `agi self-update --restore` keeps that list, so
going back to an earlier version does not bring the guide back. `agi uninstall` with no item and no
`--runtime` removes everything and clears the list.

To bring it back:

```sh
agi install guide
```

It installs the item again and takes the runtimes it installs for off the list. While the guide is
still installed for another runtime, a plain `agi install guide` keeps to that one. Name every runtime
you want it in, such as `agi install guide --runtime claude --runtime codex`.
