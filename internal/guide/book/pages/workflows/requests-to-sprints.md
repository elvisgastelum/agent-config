---
title: From requests to sprints
summary: Take a request through a written spec and a sprint to tickets
order: 60
---

Work is often done weeks after someone asked for it. On the way, what was asked and why can get lost.

## When to use it

Use it in teams where someone asks for things, someone decides, and work goes in sprints: fixed stretches of days. For work you can describe yourself, [planning alone](../workflows/idea-to-tickets.md) is enough. If your team has no sprints, skip the sprint part.

## Who does what

![A request becomes a PRD, then tickets, then part of a sprint, and rule R1 stays visible in each step](requests-to-sprints.svg)

A PRD is a page that says what a change must do and why, before anybody plans how. It holds the words of the person who asked, the problem and why now, numbered rules (R1, R2 ...) with an example each, what is out of scope, and open questions.

PRDs, sprint pages and plans live in a [plan repo](../start/glossary.md#plan-repo), which a person connects first: see [team tracking](../workflows/team-tracking.md). Without it `/prd` and `/sprint` stop and name the command `agi run plan repo connect`. The form of a PRD and of a sprint page is in Spanish.

1. **You** type `/prd web` and paste the request. In Codex, actions start with `$`, such as `$prd web`. `web` is the product id.
2. **The agent** asks about what is missing, at most four questions at a time, each with a recommended answer. It writes the PRD, numbered like `PRD-WEB-001`. agi shares it with the team, drafts too.
3. **The agent** sets the PRD to ready only after `agi run prd check` passes and another agent has looked for gaps and contradictions. The check wants, among other things, an example for each rule and no open question that blocks one.
4. **You** read the rules. A check cannot tell if a rule is right.
5. **You** type `/planning PRD-WEB-001`. It refuses a draft.
6. **The agent** gives every rule at least one ticket, whose "done when" list names the rule, such as `(R1)`. Planning never changes the PRD. A gap comes back to you as a question. This works when `prd` and `planning` are installed at the same [scope](../concepts/scopes.md).
7. **You** type `/sprint plan`.
8. **The agent** asks for the capacity in points until three sprints are closed. After that it takes the mean of the last three. Points come from the size of the tickets: `P3` is 3 points. It recommends ready PRDs that fit.
9. **You** pick. **The agent** makes the sprint page and puts the tickets in. Only tickets in a plan of the plan repo count, not one that is only on a [Kaneo](../start/glossary.md#kaneo) board.

`/sprint status` reports at any time and changes nothing. `/sprint close` records how many points were done, marks PRDs whose rules are all live as shipped, and writes a summary for the people who asked. Unfinished tickets wait until the next sprint takes them.

To change a PRD later, type `/prd PRD-WEB-001`. Rules keep their numbers.

## An example

Support says: "Members ask us every month for a list of their bookings." You type `/prd web`. One rule of the result:

```text
### R1
**No cancelled bookings**

The file holds the bookings of the member, without the cancelled ones.
Ejemplo: Ana has 3 bookings, 1 of them cancelled. Her file has 2 rows.
```

`Ejemplo:` marks the example of a rule. `agi run prd check` passes. `/planning PRD-WEB-001` makes, among others, the ticket "Bookings file", size `P3`, with "a test exports 2 rows for a member with 3 bookings, 1 cancelled (R1)".

You type `/sprint plan` and give a capacity of 10 points. The PRD's tickets, "Export button" (`P2`) and "Bookings file" (`P3`), are 5 points, so it fits.

## Usual mistakes

- **You write how to build it.** Write what must be true. How to build it is decided in planning.
- **A rule has no example that anyone can check.** Give a case with concrete values and the result you expect.
- **You change the scope in a ticket.** Change the PRD instead, with `/prd` and its number.
- **You fill the sprint to the last point while your estimate is new.** Leave room. The form of the sprint page keeps 25% free for unplanned work.

## Install it

```sh
agi install planning
agi install prd
agi install sprint
```

Install only the ones you need. See [PRD](../items/prd.md), [sprint](../items/sprint.md) and [planning](../items/planning.md). Restart sessions that are already open.
