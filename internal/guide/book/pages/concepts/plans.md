---
title: Plans
summary: Decisions and tickets kept inside the repository itself
order: 20
---

A conversation ends and is forgotten. A [plan](../start/glossary.md#plan) is the memory outside it. It holds your request, facts found in the code, decisions and [tickets](../start/glossary.md#ticket).

A decision keeps the question, the answer and the reason. A ticket keeps its "done when" list, its status and its pull request. A fresh [session](../start/glossary.md#session) reads only the few rows it needs.

![One session writes the plan, a later one reads it, and the chat stays behind](plans.svg)

## When to use one

Use a plan for several tickets, several sessions or choices that are still open. Skip it for a small, clear change.

## Where it is

You start a plan with `/planning` (in Codex `$planning`). Its name is the month and a short name, such as `12-2026/bookings-export`. It lives in the folder `.plans/12-2026/bookings-export` of your repository.

Each decision, each ticket and each change of a status is its own small JSON file. So two people who work on different tickets do not change the same file, and git can merge their work.

The plan folder also has `plan.sqlite`, a copy for fast questions. git ignores it, and agi builds it again.

Do not edit the JSON files by hand. Ask your agent to change the plan, so that agi checks the change.

## Sharing it

A change stays on your computer until it is committed and pushed. If your repository is connected to a [plan repo](../start/glossary.md#plan-repo) of the team, new plans live there and agi shares them by itself. See [team tracking](../workflows/team-tracking.md).

## Commands

Run these in a terminal. They need `planning` or another item that works with plans.

| Command | What it does |
|---|---|
| `agi run plan` | Lists the plans of this repository |
| `agi run plan progress --plan 12-2026/bookings-export` | Shows the status of each ticket |
| `agi run query --plan 12-2026/bookings-export "SELECT question, answer, why FROM decisions"` | Shows the decisions |
| `agi run plan publish --plan 12-2026/bookings-export` | Commits and pushes only this plan |

`publish` refuses when other files have uncommitted changes.

Removing the item `planning` leaves your plans where they are.
