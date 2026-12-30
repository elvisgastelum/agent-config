---
title: Scopes
summary: Install for you on this computer, or for a single project
order: 10
---

The [scope](../start/glossary.md#scope) of an [item](../start/glossary.md#item) is where it counts.

- **Your user:** the item counts in every repository on this computer, only for you. Your repositories do not change.
- **One repository (project):** it counts only there, for everyone who has the repository, because the files are committed with it.

## How to choose

Your own habits belong to your user. A rule the team agreed on belongs to the project. When you are unsure, choose your user, since that changes no repository.

An item can be in both places. The two copies are separate: you install and remove each one by itself.

Items that work together must be at the same scope. For example, `/planning` (in Codex `$planning`) accepts a PRD, a written spec, only when `planning` and `prd` are installed at the same one.

## In a project

Give agi the root of the repository. Then commit the files it writes. Each teammate needs agi too: without it, Claude Code refuses the steps that a [guard](../concepts/guards.md) of the item checks.

Some items are only for your user, such as `model-ladder` and `statusline`. With `--project`, agi refuses them. [What agi changes on your computer](../start/changes.md) lists those items and every file agi writes.

## Commands

For your user:

```sh
agi install commit
agi uninstall commit
```

For one repository, run these in its root:

```sh
agi install commit --project .
agi uninstall commit --project .
```

Each `uninstall` removes only its own copy. To look before anything changes, add `--dry-run`.

To see where each item is installed, run `agi catalog`. It has a line like this for each one:

```output
installed: user (claude, codex); project /home/jane/bookings (claude, codex)
```
