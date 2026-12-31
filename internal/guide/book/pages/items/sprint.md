---
title: Sprints
summary: Plan a sprint from ready specs, report on it, and close it out
order: 70
---

## What changes for you

You get `/sprint`; in Codex you type `$sprint`. It plans and follows a [sprint](../start/glossary.md#sprint) in three ways:

| You type | What happens |
|---|---|
| `/sprint plan` | You choose ready [PRDs](../start/glossary.md#prd). agi makes the sprint page and adds the tickets. |
| `/sprint status` | You see the points done and in progress. Nothing is written. |
| `/sprint close` | The page gets the result, and finished PRDs become shipped. |

agi counts the points from the [tickets](../start/glossary.md#ticket): a ticket of size P3 has 3 points. The agent never adds them up by itself.

You need a [plan repo](../concepts/plan-repo.md), as for [PRDs](../items/prd.md). The sprint page and the roadmap live there, both in Spanish, and agi pushes each change so your team can read it.

## An example

The bookings export PRD is ready, with two open tickets: the button (P2) and the file (P3).

You type `/sprint plan`. It asks how many points your team can do, and you say 10. The export takes 5.

A week later, `/sprint status` tells you that 2 points are done and 3 are in progress, next to the 10 your team can do.

`/sprint close` writes the points done as the velocity: what your team really finished.

Until three sprints are closed, you say yourself how many points fit. After that, agi takes the mean velocity of the last three.

## By hand

The agent uses commands that you can run yourself:

| Command | What it does |
|---|---|
| `agi run sprint backlog` | Lists the open tickets, and the sprint each one is in |
| `agi run sprint take sprint-2026-01 <ticket>` | Puts a ticket into the sprint |
| `agi run sprint drop <ticket>` | Takes it out again |
| `agi run sprint tally` | Adds up the points of the open sprint |

`/sprint` asks and explains, so use it to plan. The commands are quicker for one small change.

## Settings

The item has none. A sprint lasts 14 days. To change that for the whole team, set `sprintDays` in the file `plan-repo.json`, [in a copy that you clone yourself](../concepts/plan-repo.md#settings-of-the-team).

## Works well with

[PRD](../items/prd.md) writes what a sprint picks from, [planning](../items/planning.md) cuts it into tickets, and [continue](../items/continue.md) builds them. See [from requests to sprints](../workflows/requests-to-sprints.md).

## When it seems not to work

**"is not connected to a plan repo".** Connect the repository first. [Set it up](../concepts/plan-repo.md#set-it-up) shows how. Sprint pages from an older agi stay where they are until you copy them with `agi run plan move --pages`.

**A ticket does not count.** It may be only on another board, such as Kaneo, or in a plan outside the plan repo. Or nobody put it into the sprint, which `/sprint plan` does.

**A finished ticket counts as in progress.** It was done after the last day of the sprint. The report calls it late.

**The session will not change other files.** In Claude Code, a [guard](../start/glossary.md#guard) lets a `/sprint` session change only sprint pages, the roadmap and PRDs. Start a fresh session for other work.
