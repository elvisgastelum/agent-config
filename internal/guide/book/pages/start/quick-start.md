---
title: Quick start
summary: Install agi, try one item, then remove it again
order: 20
---

Here you install agi, add one [item](../start/glossary.md#item), see it work and take it back out. You need git and one of the four agents: Claude Code, Codex, OpenCode or Pi.

The item is `commit`. It needs no account and works with all four. With it, your agent writes commits with one title line and nothing else.

## Install agi

On Linux and macOS:

```sh
curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.sh | sh
```

On Windows, in PowerShell:

```powershell
& ([scriptblock]::Create((irm https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.ps1)))
```

The program goes to `~/.local/bin`. If that folder is not on your PATH, the installer prints the line to add; on Windows it adds the folder itself.

Then run `agi doctor`, which looks for your agents. Shortened output:

```output
ok   claude             cli on PATH, ~/.claude
warn codex              not installed
```

A `warn` for an agent you do not use is fine.

## Look first

`agi install commit --dry-run` prints what it would write and changes nothing. Shortened output:

```output
Claude Code
  create    commit skill commit ~/.claude/skills/commit/SKILL.md
  create    commit instructions block ~/.claude/CLAUDE.md
  create    PreToolUse hook (Bash) commit guard ~/.claude/settings.json
  ...
  create    guide skill agi ~/.claude/skills/agi/SKILL.md
  create    guide instructions block ~/.claude/CLAUDE.md

10 change(s) (dry run).
```

The last two lines are the item `guide`: a [skill](../start/glossary.md#skill) named `agi`, and a short [block](../start/glossary.md#instructions-block) in the instructions file of your agent. They tell your agent which agi commands there are. An install for your user adds them by itself.

## Install the item

Run `agi install commit`. It shows the same list and asks. Type `y`.

```output
Apply 10 change(s)? (y/N) y
...
Applied 10 change(s). Restart running agent sessions to load them.
```

## See it work

Start a new session of your agent in a repository that has a change to commit. Ask "Commit this change." Then run `git log -1`. The message is one title line, without lines that name the agent.

In Claude Code there is also a [guard](../start/glossary.md#guard). When the agent tries a commit with a second paragraph, the guard refuses it:

```output
commit-guard: multiple -m flags create a commit body.
Use a single title line: git commit -m "type(scope): summary" (see the commit skill).
```

The other agents have the rule as text only.

`agi status` lists each thing agi wrote. `ok` means it is as installed. Shortened output:

```output
ok       claude    commit skill commit  ~/.claude/skills/commit/SKILL.md
ok       claude    commit instructions block  ~/.claude/CLAUDE.md
```

## The menu

You do not have to know the commands. Run `agi` alone in a terminal, and a menu opens. Move with the arrow keys, open with Enter and go back with Esc.

| Entry | What you do there |
|---|---|
| Catalog | Install and remove items |
| Status and Doctor | See what is installed, and what is missing |
| Configuration | Choose where progress is [tracked](../items/track.md), and which versions you get |
| Update and Uninstall | Get a new version, or take everything out |

## Take it back out

Run `agi uninstall commit` and type `y`. Shortened output:

```output
Undo 7 change(s)? (y/N) y
removed       commit instructions block  ~/.claude/CLAUDE.md
removed       commit skill commit  ~/.claude/skills/commit/SKILL.md
...
note guide stays installed. To remove it too, run `agi uninstall guide`.
```

Then run `agi uninstall guide`. agi remembers this and does not add the guide by itself again; `agi install guide` brings it back.

`agi status` now prints `Nothing installed.` Your agent is as it was before.

To remove agi itself on Linux or macOS:

```sh
curl -fsSL https://raw.githubusercontent.com/elvisgastelum/agent-config/main/install.sh | sh -s -- --uninstall
```

On Windows, run the install line again with ` -Uninstall` at its end.

Two folders are left, with the settings of agi and the backups of files it replaced. Delete them only when `agi status` said that nothing is installed. agi then also forgets that you removed the guide:

```sh
rm -r ~/.config/agent-config ~/.local/state/agent-config
```

If you added the PATH line, take it out too. [What agi changes on your computer](../start/changes.md) has the whole list.

## Next

[Choose a workflow](../start/choose.md) or go [from zero to hero](../start/zero-to-hero.md).

If you kept agi, you have this whole guide too: `agi guide --serve` opens it in your browser, also without internet.
