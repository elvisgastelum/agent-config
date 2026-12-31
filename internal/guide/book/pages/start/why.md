---
title: Why agi
summary: The problem agi solves, and the cases where you do not need it
order: 10
---

agi prepares the coding agent you already use: Claude Code, Codex, OpenCode or Pi. It is a command-line program that writes text files your agent reads, such as rules and instructions for one kind of work. It is no coding agent itself. In folder names and some messages you see its longer name, agent-config.

You choose from a catalog what your agent gets. Each entry is called an [item](../start/glossary.md#item). You add one with one command and take it out with another.

![agi installs items from a catalog as files that your coding agent reads at the start](why.svg)

## What it helps with

### A new session does not know what you decided yesterday

What you said in one [session](../start/glossary.md#session) is gone in the next. With the item `planning`, the agent asks you questions first. It saves your decisions in the folder `.plans` of your repository, and writes them into the pieces of work to do, the [tickets](../start/glossary.md#ticket). With `continue`, a fresh session takes one ticket and finds there what you decided.

### A long session fills up and loses what matters

Files and logs pile up in one conversation. With `model-ladder`, helper agents do the reading and the simple edits on a cheaper model, or in Codex with less effort. They send back a short answer, and the main session keeps the decisions.

### Several agents change the same files

The command `/continue parallel 3` (in Codex `$continue parallel 3`) builds up to three tickets at once, each in its own copy of the repository and on its own branch. Tickets that change the same files are built one after the other, in separate [waves](../start/glossary.md#wave).

### Your team cannot see who does what

`track` sets where the progress of plans is kept, for example in the code repository, in a separate [repository of the team](../concepts/plan-repo.md) or on a [Kaneo](../start/glossary.md#kaneo) board. `agi run plan progress` then shows the status of each ticket. With a repository of the team, an agent claims a ticket before it starts, so two people do not build the same one.

### A rule you wrote down gets missed

Some items bring guards: small checks that refuse a step that breaks a rule. Guards run only in Claude Code. The other agents get the same rules as text, which an agent can miss.

## What it costs

- Planning asks you questions before any code is written.
- Helper agents and reviews are more agent runs. They count against your subscription or your bill.
- Rules are more text that your agent reads in each session.
- Plans are more files in your repository.

## When you do not need it

- The change is small and you can say it in one sentence.
- It is a try-out that you will throw away.
- You work alone in single, short sessions.
- You use an agent other than the four.
- Your setup already works for you.

If only one of the problems is yours, install only the item for it.

Next: the [quick start](../start/quick-start.md), [before and after](../start/before-after.md) and [choose a workflow](../start/choose.md).
