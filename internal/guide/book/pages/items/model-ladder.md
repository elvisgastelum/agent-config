---
title: Model ladder
summary: Cheap agents do the reading and simple edits, so the main session stays small
order: 10
---

## What changes for you

You type nothing new. Your main [session](../start/glossary.md#session) hands work to helper [agents](../start/glossary.md#agent) on cheaper models: long reads, logs, web searches, simple edits and reviews.

Each helper sends back a short answer, so file contents do not fill the memory of the session. The session keeps the thinking: decisions, causes of bugs, and code for security or data.

Helpers have three [rungs](../start/glossary.md#rung), or steps: fast, balanced and deep. In Claude Code these are Haiku, Sonnet and Opus.

Reading and simple edits start cheap and climb one step when an answer falls short. Reviews start higher, more so for a risky change.

## An example

In your bookings app, you ask: "Where do we decide which bookings go into the export?" The session starts the agent `ladder-read-fast`. It answers with file names and line numbers, and the session opens only those lines.

In Claude Code, a [guard](../start/glossary.md#guard) refuses it when the main session reads a long text file whole. Shortened output:

```output
agent-config: src/bookings.ts has 350+ lines; reading it whole fills the main context.
To understand it, delegate the question to the ladder-read-fast agent
```

This is no error. The session goes on by itself, with a helper or with a part of the file.

## Settings

The defaults are fine to start.

Use `--model` when your account lacks a model, or in Codex. There, all rungs use your session's model and differ only in effort (how hard it thinks). Name cheaper models with `agi install model-ladder --model codex:fast=<model id>`.

Use `--min-lines` when the guard refuses too often for your code: `agi install model-ladder --min-lines 600`.

`--component` adds parts but removes none. To drop the guard:

```sh
agi uninstall model-ladder
agi install model-ladder --component=agents --component=skill --component=instructions --component=review-models
```

## Works well with

[Planning](../items/planning.md), [Brief](../items/brief.md) and [Continue](../items/continue.md) use these agents. Without the ladder, the session does that work itself. See [saving context](../workflows/saving-context.md) and [delegation](../workflows/delegation.md).

## When it seems not to work

The session reads a file itself. That is right for short files and lines it will change.

Outside Claude Code there is no guard, only the rule as text. Remind the agent: "Use the model ladder for this."

To check that agents run, try one in your shell. It is a real run that counts against your usage:

```sh
agi run delegate read "Which file lists the bookings?"
```

It prints only the answer, or an error saying why it did not run.
