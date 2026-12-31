---
title: Track progress
summary: Pick where progress lives, from solo notes to a team repo or Kaneo
order: 100
---

## What changes for you

You choose once where the status of your [tickets](../start/glossary.md#ticket) is kept, and your agents stick to that place. Without the item, an agent may look for tickets on a board that you do not use, or keep a second list.

| Mode | Where the status is | For |
|---|---|---|
| `solo` | In the [plan](../start/glossary.md#plan) in `.plans`. This is the default. | You alone |
| `shared` | Plans are committed with the code. The status comes from branches and pull requests. | A team with one repository |
| `plan-repo` | In the [plan repo](../concepts/plan-repo.md), one git repository for the plans of the team | A team with several repositories |
| `kaneo` | On a [Kaneo](../start/glossary.md#kaneo) board | A team that works on such a board |

Every mode adds rules to the instructions file of your agent. Two modes bring more:

- `plan-repo` adds the [MCP server](../items/mcp-server.md) of agi, and in Claude Code hooks that show your agent the [inbox](../start/glossary.md#inbox): what your team changed.
- `kaneo` adds a [skill](../start/glossary.md#skill) for the work with tickets, a cheap helper agent that saves them, and the MCP server of Kaneo. You sign in to that one in your agent, not in agi.

## An example

Your bookings app has two repositories, `web` and `api`. You choose the plan repo for all your work:

```sh
agi install track --tracking plan-repo
```

If the repository you are in is not connected yet, agi names the next step. Shortened output, with line breaks added:

```output
Applied 5 change(s). Restart running agent sessions to load them.
agent-config: next: ~/bookings/web has no plan repo yet,
  so its plans stay in .plans. Connect it to the one of your
  team: agi run plan repo connect <remote> --product <id>
```

Later you start a [session](../start/glossary.md#session) of Claude Code in `web`. Your agent has the news already, because a hook gave it this text. Shortened, with line breaks added:

```output
Team inbox: 1 blocker, 1 decision

Blockers
- ticket 1mb4kck6362vsz in plan 12-2026/bookings-export
  is blocked by ticket 1mb4kck6yc2304
  of git.example.com/team/api, which is not started,
  claimed by ben. 1mb4kck6362vsz is yours.

Decisions
- decision 943057361448603172 by ben
  in plan 12-2026/bookings-export, for the whole plan
  question: "Does the file hold cancelled bookings?"
  answer: "No"
```

It tells you that your export button waits for Ben's file.

## Settings

**The mode.** Change it with the same command and another mode. agi takes out what the new mode does not need. `kaneo` also wants the address of your board:

```sh
agi install track --tracking kaneo --url https://kaneo.example.com
```

The mode can stand in three places, and the lower one in this list wins:

1. For you, everywhere: `agi install track --tracking <mode>`.
2. For everybody in one repository: the same command with `--project .`, which writes `.plans/settings.json`. Commit that file.
3. For you, in one repository: the file `.plans/settings.local.json`, which git ignores.

**The inbox.** You choose when Claude Code sees it: with each prompt (`deltas`, the default), only at the start (`session-start`), at a few moments such as after a claim, a commit or a new pull request (`checkpoints`), or never (`off`).

There is also a menu: run `agi` alone in a terminal and open Configuration. The tab Global has the mode and the inbox, and the tab Repository has the places 2 and 3.

## Works well with

[Planning](../items/planning.md) writes the tickets, and [continue](../items/continue.md) builds them. In a plan repo both follow its rules when they have the same [scope](../start/glossary.md#scope) as this item. See [track work as a team](../workflows/team-tracking.md).

## When it seems not to work

**You chose `plan-repo`, but new plans still go to `.plans`.** The mode says how your agents work. Which plan repo it is, a second setting says. [Connect the repository](../concepts/plan-repo.md#set-it-up).

**One repository does something else.** It has a mode of its own in `.plans/settings.json`, and that one wins.

**Claude Code does not show the inbox.** Restart the session. An item with `--project` does not bring the hooks: install `track` for your user too.

**You had the item `kaneo`.** It is the mode `kaneo` now, and an update moves it by itself. If you had never chosen a mode, new plans now use Kaneo too. To go back, run `agi install track --tracking solo`, which also takes the Kaneo parts out. If agi names two commands to choose from, another mode was saved too. Run the one you want.

**`agi run plan progress` stops in the mode `kaneo`.** It reads the board itself, so it needs the address and the project in `.plans/settings.json`, and a token that you save under Configuration in the tab Kaneo.
