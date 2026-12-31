---
title: Planning
summary: Interview you about the work, then write reviewed tickets before any code
order: 20
---

## What changes for you

You get `/planning` (in Codex, `$planning`). Only you start it, never the agent.

It does not build. It reads your code and asks only what you alone can decide: at most four questions at a time, each with a recommended answer and why. Skip one and it takes that answer and notes it.

It asks about gaps and risks, then cuts the work into [tickets](../start/glossary.md#ticket), each with a size and a list of what must be true when it is done. You see the whole plan before the run ends.

The [plan](../start/glossary.md#plan) is saved in `.plans`, or in your team's [plan repo](../concepts/plan-repo.md), for later sessions. When the work touches several repositories, each ticket says which one it belongs to.

## An example

In your bookings app, you type:

```text
/planning Let members export their bookings
```

It asks, among other things: "Does the export hold cancelled bookings? I recommend no: members asked for the trips they made." You answer no.

It writes two tickets, the button and the file. The list of the file ticket says: no cancelled bookings. Later, `agi run plan progress` shows both:

```output
plan 12-2026/bookings-export: progress from local
ticket          tracker  title          status  owner  source
--------------  -------  -------------  ------  -----  ------
1mb4kn7gbeycb6  -        Export button  todo    -      local
1mb4kn7h389jra  -        Export file    todo    -      local
```

With `brief` and `continue` installed, the report ends:

```output
Planning done. Start the work in a fresh session: /brief <EPIC-ID> or /continue.
```

For these two tickets, type `/continue`. `/brief` is for a whole [epic](../start/glossary.md#epic).

## Settings

There is nothing to set. A request may start with its kind: `fix`, `ticket`, `feat`, `epic` or `project`, as in `/planning fix The export misses the last day`.

The item [track](../items/track.md) sets where tickets are tracked, such as a Kaneo board.

## Works well with

[Continue](../items/continue.md) builds one or several tickets, and [Brief](../items/brief.md) prepares a whole epic. [Model ladder](../items/model-ladder.md) brings agents for the reading. With [PRD](../items/prd.md), `/planning PRD-BOOKINGS-001` plans from a finished spec. See [from idea to tickets](../workflows/idea-to-tickets.md).

## When it seems not to work

**It refuses to change code.** In Claude Code, a guard holds the session to the plan, even after `/compact`. Start a fresh session, for example with `/clear`, and type `/continue`. Elsewhere the rule is only text.

**It asks too much.** Say "Take your recommendations for the rest."

For a change of one line, skip planning and ask your agent directly.

**Your team does not see the new plan.** In Claude Code a planning session shares nothing with the plan repo. The next agi command after it does, for example `agi run plan progress` in your terminal. Without a plan repo, you commit and push `.plans`.

**A decision gets lost later.** `/continue` reads the ticket, not every decision of the plan. Before the session ends, check that yours are in the list of a ticket.
