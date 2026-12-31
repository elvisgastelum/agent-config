---
title: Brief
summary: Write a checked brief so an epic gets built in a fresh session
order: 30
---

## What changes for you

You get `/brief <ID>` (in Codex, `$brief`). It prepares a whole [epic](../start/glossary.md#epic), a group of tickets with one outcome, for building. The ID is an epic's or ticket's, from a plan or a Kaneo board (where a link works too).

It first shows you missing tickets, vague criteria and tickets that block each other. Then it asks four questions, writes the [brief](../start/glossary.md#brief) and copies it to your clipboard. It builds nothing.

A fresh session then builds all the tickets. When a plan covers several repositories, the brief holds only the tickets of the one you are in.

## An example

Your bookings export is now an epic with five tickets. You type `/brief <ID>`. To find epic IDs in a plan:

```sh
agi run query --plan 12-2026/bookings-export "SELECT id, title FROM epics"
```

It asks these questions. When you are unsure, take the option it recommends.

| Question | Choices |
|---|---|
| Missing tickets | Create them now, list them in the brief, or leave them out |
| How many tickets at once | In waves, or one at a time |
| Where finished tickets go | The epic's own branch, or another |
| How strict reviews are | Stronger for more risk, always the strongest, or a fast one for changes without risk |

The brief starts with its command, such as `/continue parallel 2`. Paste all of it into a fresh session in the same repository.

With an epic branch, the agent merges each ticket into it when checks pass. Then it opens one pull request for the epic and merges it only after you say yes in the chat. With another branch, such as `main`, tickets merge straight into it.

## Settings

There is nothing to set. You answer the four questions each time.

## Works well with

The fresh session builds with [Continue](../items/continue.md), so you need that item too. [Planning](../items/planning.md) writes the epic, [Model ladder](../items/model-ladder.md) brings helper agents, and [Commit](../items/commit.md) writes the commit titles. For one ticket or [wave](../start/glossary.md#wave), use `/continue`. See [parallel waves](../workflows/parallel-waves.md).

## When it seems not to work

**Nothing is on your clipboard.** The report names a file in `~/.local/state/agent-config/briefs`. Copy its text.

**"brief-guard" refuses something** in Claude Code. The brief lacks a section, or a helper would run on the wrong [rung](../start/glossary.md#rung). The agent repairs it by itself.

**The run stops and asks you.** It does so for a blocked ticket, faults left after three reviews, checks that keep failing, or a merge conflict it is not sure about.
