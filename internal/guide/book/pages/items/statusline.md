---
title: Status line
summary: Show the folder, git branch, model, context and rate-limit use in Claude Code
order: 130
---

## What changes for you

You get one line at the bottom of Claude Code. You type nothing for it. In your bookings app it looks like this:

```output
⚡➜ bookings (* export-bookings) | Sonnet | ctx 42% | 5h:19% 7d:31%
```

| Part | What it tells you |
|---|---|
| `bookings` | The folder you work in |
| `export-bookings` | The git branch |
| `*` | Something is not committed yet, maybe a new file |
| `Sonnet` | The model |
| `ctx 42%` | How full the memory of this [session](../start/glossary.md#session) is |
| `5h:19%` | How much of your five-hour limit is used |
| `7d:31%` | How much of your weekly limit is used |

Your computer makes the line, not the model, so it uses nothing of your limits.

## An example

You build the export, and the line says `ctx 85%`. Soon Claude Code would shorten the conversation, and details would get lost. You finish the [ticket](../start/glossary.md#ticket) and start the next one in a fresh session.

You commit, but the `*` stays. A new test file is not in the commit yet.

Then you see `5h:90%`. You leave the big run with several agents for later.

## Settings

There is nothing to set, and you cannot choose the parts. The line takes the place of your own status line, if you have one. Uninstalling brings yours back.

## Works well with

[Model ladder](../items/model-ladder.md) sends long reading to helpers, so `ctx` grows more slowly. [Planning](../items/planning.md) and [continue](../items/continue.md) keep the work in tickets, so you lose little when you start a fresh session.

## When it seems not to work

**The line is empty.** Claude Code asks whether you trust the folder. It shows no line before you accept.

**`ctx`, `5h` or `7d` is missing.** A part without a value is left out. The values come with the first answer. The two limits show only with a Claude subscription, such as Pro or Max.

**There is a short code in place of the branch.** You are not on a branch, so you see the commit.

**The line is gone.** The setting `disableAllHooks` of Claude Code turns it off too.
