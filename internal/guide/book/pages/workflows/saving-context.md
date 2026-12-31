---
title: Save context
summary: Keep the session small so the reasoning stays sharp
order: 40
---

Context is everything your session holds: your messages, the files the agent read, the output of commands. This workflow keeps it small, so that the agent keeps sight of what you decided.

## When to use it

Use it in any session with long files, logs or test output, and in work that takes more than one ticket.

Skip it for a short question or a small change in files that you could read on a few screens. There, sending work out costs more than it saves.

## Who does what

![Reading in one session fills it, sending bulky reading out leaves free space](saving-context.svg)

1. **You** give the agent a path or a question. Do not paste whole logs.
2. **The agent** sends bulky reading to a helper agent, which answers in a few lines. See [delegation](../workflows/delegation.md).
3. **The agent** itself reads only the lines it is about to change.
4. **You** make the decisions. When a later session needs one, ask the agent to save it in the ticket or the plan.
5. **You** start a new session for the next ticket, and name the ticket. The new session reads the ticket, not the old conversation.

## Why a long session gets worse

A model remembers nothing between two steps. Your runtime, the program that runs your agent, sends it the whole session again each time. So everything the agent read once is processed again in every later step.

The one decision that matters also stands between thousands of lines that do not, and is overlooked more easily.

When the session is full, the runtime replaces its older part with a summary. That summary can lose details you agreed on.

## What you see and what it costs

You see calls to helpers such as `ladder-read-fast` and their short answers.

In Claude Code you may also see a refused read. A [guard](../concepts/guards.md) stops your session from reading a file of 350 lines or more in one go. That is no error: the agent then sends a helper or reads only a part. You can change the limit, for example with `agi install model-ladder --min-lines 500`.

The other runtimes have the rules but no guard, so remind the agent when it reads long files whole.

Helpers use tokens too, usually on a cheaper model, and a new session has to read a few things again. agi does not measure what you save.

## An example

The tests of the bookings export fail with 2000 lines of output. You save the output in a file:

```sh
npm test > test.log 2>&1
```

Then you type:

```text
The export tests fail. The output is in test.log.
Have a helper name each failed test and its first error.
```

The helper answers in one line:

```text
export.test.ts "only own bookings": expected 2 rows, got 5 (src/bookings/export.ts:42)
```

The agent reads the lines around 42, finds that the filter for the member is missing, corrects it and runs that one test again. The 2000 lines never entered your session.

For the next ticket you open a new session and type `/continue` with its id (`$continue` in Codex).

## Usual mistakes

- **You paste a whole log.** Save it to a file and give the path.
- **You keep one session for days because it "knows everything".** It also carries every old log and every wrong attempt. Start a new session for each ticket.
- **You start a new session before anything is saved.** It knows nothing of the old one. First ask the agent to write what you decided into the ticket or the plan.
- **You let the agent change code based on a helper's summary alone.** A summary can be wrong. Ask the agent to read the exact lines first.

## Install it

```sh
agi install model-ladder
```

[Model ladder](../items/model-ladder.md) brings the helper agents, the rules and, in Claude Code, the guard. Restart sessions that are already open.

To keep decisions between sessions, add [planning](../items/planning.md) with `agi install planning`. The command `/continue` comes with `agi install continue`. For a whole epic, a group of tickets, [brief](../items/brief.md) prepares the text a new session starts from.
