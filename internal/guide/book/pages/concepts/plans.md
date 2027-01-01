---
title: Plans
summary: Decisions and tickets kept inside the repository itself
order: 20
---

A conversation ends and is forgotten. A [plan](../start/glossary.md#plan) is the memory outside it. It holds your request, facts found in the code, decisions and [tickets](../start/glossary.md#ticket).

A decision keeps the question, the answer and the reason. A ticket keeps its "done when" list, its status and its pull request. When you need them, it also has points, a due date, a person, a sprint and the code repository it belongs to. A fresh [session](../start/glossary.md#session) reads only the few rows it needs.

![One session writes the plan, a later one reads it, and the chat stays behind](plans.svg)

## When to use one

Use a plan for several tickets, several sessions or choices that are still open. Skip it for a small, clear change.

## Where it is

You start a plan with `/planning` (in Codex `$planning`). Its name is the month and a short name, such as `12-2026/bookings-export`. It lives in the folder `.plans/12-2026/bookings-export` of your repository.

Each decision, each ticket and each change of a status is its own small JSON file. So two people who work on different tickets do not change the same file, and git can merge their work.

The plan folder also has `plan.sqlite`, a copy for fast questions. git ignores it, and agi builds it again.

Do not edit the JSON files by hand. Ask your agent to change the plan, so that agi checks the change.

A longer description of the plan, an epic or a ticket is a Markdown file beside its JSON file. That one you may edit yourself, with any editor.

## Every record has an id

Each ticket, epic, decision, fact and finding has a short id, such as `BOE-7K2MX`. The three letters belong to the plan and come from its name. You can say the id aloud, or write it in a chat or a pull request, and find the record again later:

```sh
agi run find BOE-7K2MX
```

```output
BOE-7K2MX  ticket  todo  Export button
  plan   12-2026/bookings-export (active), .plans
  file   .plans/12-2026/bookings-export/tickets/BOE-7K2MX.json
```

It looks in every plan of the repository and of the team's plan repo. Small letters work too.

agi makes the ids and does not use one twice. A plan that you made with agi 0.37 or older keeps its long ids, and `find` knows those too. To open a plan with short ids, your teammates need agi 0.38.0 or newer.

## Sharing it

A change stays on your computer until it is committed and pushed. If your repository is connected to a [plan repo](../concepts/plan-repo.md) of the team, new plans live there and agi shares them by itself. See [team tracking](../workflows/team-tracking.md).

## Commands

Run these in a terminal. They need `planning` or another item that works with plans.

| Command | What it does |
|---|---|
| `agi run plan` | Opens the list of plans, with their progress |
| `agi run plan progress --plan 12-2026/bookings-export` | Shows the status of each ticket |
| `agi run find BOE-7K2MX` | Shows what an id is, and which plan has it |
| `agi run query --plan 12-2026/bookings-export "SELECT question, answer, why FROM decisions"` | Shows the decisions |
| `agi run plan publish --plan 12-2026/bookings-export` | Commits only this plan, and pushes your branch |

`publish` refuses when other files have uncommitted changes, or when the plan holds what looks like a password or a key. In a plan repo you do not need it.

## When agi warns about a plan

Two branches can change one plan, and git joins them. Two things may be left over, and a line with `warning:` names them:

- A record points to one that another branch deleted. agi leaves out only that link, and the rest of the plan works.
- Both branches changed the same lines of a description. Open the Markdown file, keep the right text, delete the marker lines, run `git add` on it and finish the merge.

Removing the item `planning` leaves your plans where they are.
