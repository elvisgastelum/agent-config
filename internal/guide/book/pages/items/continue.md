---
title: Continue
summary: Build the next ticket, or several at once, up to a pull request
order: 40
---

## What changes for you

You get `/continue` (in Codex, `$continue`), and it builds. For one ticket it makes a branch, writes the change with tests, has it reviewed, runs your project's checks, commits, pushes and opens a pull request.

| You type | It builds | Who merges |
|---|---|---|
| `/continue` | The next ticket | You |
| `/continue <ID>` | That ticket | You |
| `/continue parallel 3` | Up to 3 tickets at once (4 if you name no number) | The agent |
| `/continue parallel-wave` | Every ticket of one [epic](../start/glossary.md#epic) that can start now | The agent |

In the last two, each ticket gets its own [worktree](../start/glossary.md#worktree), a separate working copy. The agent merges the pull requests one by one, each when its checks pass. Use these two only when you are fine with that. When only one ticket can start, both work like `/continue`, and you merge.

## An example

Planning your bookings export left two tickets: the button and the file. In a fresh session you type:

```text
/continue
```

It shows the open tickets of the [plan](../start/glossary.md#plan), and you choose the button. With a Kaneo board, it takes the first unblocked ticket without asking. In a [plan repo](../concepts/plan-repo.md), it first reads what your team changed, and [claims](../start/glossary.md#claim) the ticket, so that nobody else starts it.

It reports the ticket, branch, pull request link and checks. You review and merge.

The next day you type `/continue` again. It sees the merge, marks that ticket done and offers the file.

## Settings

There is nothing to set. Put rules, such as how to run your tests, in the instructions file of your repository (`CLAUDE.md` or `AGENTS.md`).

## Works well with

[Planning](../items/planning.md) writes the tickets. [Model ladder](../items/model-ladder.md) brings the agents that read, edit and review. [Commit](../items/commit.md) writes the commit titles. For a whole epic, use [Brief](../items/brief.md). See [parallel waves](../workflows/parallel-waves.md).

## When it seems not to work

**It finds no ticket.** `agi run plan progress` shows what a plan holds. A plan from an unfinished `/planning` run does not count, and neither does a ticket of another repository. On a Kaneo board, every open ticket may wait for another one.

**It misses a decision.** It reads the ticket, not the whole plan. Add the decision to the list of what must be true when the ticket is done.

**A ticket stays "in progress" after you merged.** With a plan, the next `/continue` marks it done. It asks GitHub with the program `gh`, or prints the command when you do not have it. On a Kaneo board, move the ticket yourself.

**A parallel run stops merging.** A pull request may need the review of a person. It stays open, and the report says what is left.
