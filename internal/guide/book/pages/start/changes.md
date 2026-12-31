---
title: What agi changes on your computer
summary: Every kind of file agi writes, and how to undo each one
order: 60
---

agi writes files in three places: the config folder of your coding agent, a repository when you ask for it, and folders of its own. It does not run in the background: you start it, or your agent does, for example for a [guard](../start/glossary.md#guard).

![agi writes to your user folders, to one repository when you ask, and to folders of its own](changes.svg)

## For your user

`agi install <item>` writes here:

| What | Claude Code | Codex | OpenCode | Pi |
|---|---|---|---|---|
| Folder | `~/.claude` | `~/.codex` | `~/.config/opencode` | `~/.pi/agent` |
| Rules (a block in this file) | `CLAUDE.md` | `AGENTS.md` | `AGENTS.md` | `AGENTS.md` |
| Skills | `skills/` | `skills/` | `skills/` | `skills/` |
| Actions such as `/planning` | `skills/` | `skills/` | `commands/` | `prompts/` |
| Helper agents | `agents/` | `agents/` | `agents/` | `agents/` |
| Guards and settings | `settings.json` | none | none | none |
| MCP server | `~/.claude.json` | `config.toml` | `opencode.json` | `mcp.json` |

`settings.json` also holds the status line (`statusline`), the permission mode (`bypass-permissions`) and, with `track` for a [plan repo](../concepts/plan-repo.md), the hooks that show what your team changed. An [MCP server](../start/glossary.md#mcp-server) comes with `mcp-server`, with `track` for a plan repo, and when you set up Kaneo. When you have the review agents of [Gentle AI](../start/glossary.md#gentle-ai), `model-ladder` sets their models too: in `agents/`, in `opencode.json`, and for Pi also in `subagents.json` and `~/.pi/gentle-ai/models.json`.

agi follows `CLAUDE_CONFIG_DIR`, `CODEX_HOME` and the like.

## For one repository

`agi install <item> --project <folder>` writes in that folder:

| What | Claude Code | Codex | OpenCode | Pi |
|---|---|---|---|---|
| Rules | `CLAUDE.md` | `AGENTS.md` | `AGENTS.md` | `AGENTS.md` |
| Skills | `.claude/skills/` | `.agents/skills/` | `.opencode/skills/` | `.pi/skills/` |
| Actions | `.claude/skills/` | `.agents/skills/` | `.opencode/commands/` | `.pi/prompts/` |
| Helper agents | `.claude/agents/` | `.codex/agents/` | `.opencode/agents/` | `.pi/agents/` |
| Guards and settings | `.claude/settings.json` | none | none | none |
| MCP server | `.mcp.json` | `.codex/config.toml` | `opencode.json` | `.pi/mcp.json` |

Commit these files to share the item; each teammate needs agi too. `track` also sets one value in `.plans/settings.json`. Plans in `.plans` come from `/planning`.

`guide`, `model-ladder`, `statusline`, `bypass-permissions` and `fix-claude-code-permissions` install only for your user.

## Folders of agi

- `~/.config/agent-config`: your choices and settings, and your Kaneo token if you saved one.
- `~/.local/state/agent-config`: the list of everything agi wrote (`manifest.json`), `backups/`, the briefs of `/brief` and, after an update of agi, the version before it.
- `~/.local/share/agent-config`: the small launcher that guards and the status line use, the copy of your team's plan repo, what each session has seen of the [inbox](../start/glossary.md#inbox) and, when you built agi from a branch, its source.
- `~/.local/bin`: the program `agi`, its older names `agent-config` and `model-ladder`, and a small file about the install.

On Windows they are under your user folder too.

## What agi sends

agi sends plans to other people in two cases only: when somebody runs `agi run plan publish`, and in a repository that you connected to a [plan repo](../concepts/plan-repo.md). There most agi commands push your changed plans, PRDs and sprint pages. With them go your git name and email, your short name, the name of the code repository and the id of the agent [session](../start/glossary.md#session).

`publish` pushes your branch, so commits on it that you had not pushed yet go too. agi never commits your code by itself.

## Files you had before

**Shared files**, such as `CLAUDE.md` or `settings.json`: agi changes only its own part. A setting it replaced comes back with the uninstall. Its part of `CLAUDE.md` or `AGENTS.md` stands between two marker lines. Write nothing between them: agi overwrites or removes it without a copy, and `agi status` does not show it.

**Whole files** at a path agi needs, such as your own skill `commit`: agi first copies yours to `~/.local/state/agent-config/backups/<time>/<old path>`. The uninstall puts it back.

When you edit such a file later, the next install or update saves your copy in `backups` and writes agi's text again.

## Look, preview, undo

| You want to | Command |
|---|---|
| See what is installed and whether it changed | `agi status` |
| See what would change | `agi install <item> --dry-run` or `agi uninstall <item> --dry-run` |
| Remove one item for your user | `agi uninstall <item>` |
| Remove it from a repository | `agi uninstall <item> --project <folder>` |
| Remove everything, repositories included | `agi uninstall` |

In the status, `ok` is as installed, `drifted` is changed since and `missing` is gone.

## What stays

After an uninstall these stay:

- whole files of agi and settings that you edited; agi names them, and `--force` removes them too
- your plans in `.plans`
- the folders of agi, with the backups, and the program itself: [take it back out](../start/quick-start.md#take-it-back-out) removes these
- `~/.local/share/agent-config`, if it is still there. With a plan repo, look first: changes that were not pushed yet are only in its folder `plan-repos`. Before you remove agi, run `agi status` in a connected repository of each plan repo you use, and check that no line starts with `warning:`. Then you can delete the folder.
