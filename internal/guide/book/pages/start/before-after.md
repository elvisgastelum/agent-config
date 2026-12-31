---
title: Before and after
summary: The same task without agi, and then with it
order: 50
---

The task: members of a small bookings app can export their bookings as a file, without the cancelled ones. It takes two days. This is an example, not a measurement.

## Without agi

1. Monday: you describe the export. The agent reads many files, then asks or guesses.
2. You say in the chat that cancelled bookings stay out. The agent builds the export button.
3. Tuesday: a new [session](../start/glossary.md#session) builds the file. It sees the code but not the chat, and this time the cancelled bookings land in the file.
4. You notice it in review and explain it again.
5. A colleague asks how far it is. The answer is in your head.

It can also go well. A note in your instructions file, or keeping the same session, avoids part of this.

![Without agi the second session does not know the decision; with agi it reads it in the saved ticket](before-after.svg)

## With agi

You installed the items `planning`, `continue`, `model-ladder` and `commit`. In Codex you type `$planning` and `$continue`.

**Monday.** You type `/planning Let members export their bookings`. The agent reads the code and asks: does the export hold cancelled bookings? It recommends an answer and says why. You answer no. It saves the question, the answer and the reason in a [plan](../start/glossary.md#plan). Then it cuts the work into two [tickets](../start/glossary.md#ticket): the button and the file. Each has a list of what must be true when it is done. The list of the second one says: no cancelled bookings. No code changes yet.

Then you start a fresh session, type `/continue` and choose the first ticket. The agent makes a branch, writes the change with tests, reviews it, runs the checks of your project, commits and opens a pull request. You read it and merge it. `model-ladder` hands reading and simple edits to helper agents, and `commit` keeps each commit to one title line.

**Tuesday.** You type `/continue` again. The new session reads the second ticket, and your decision is in its list. The reason stays in the plan, where you can look it up. The name of the plan starts with its month:

```sh
agi run query --plan 12-2026/bookings-export "SELECT answer, why FROM decisions"
```

```output
answer  why
------  -------------------------------------
No      Members asked for the trips they made
```

When you have pushed the plan, a colleague who also has agi with the item `planning` sees the status of the tickets with `agi run plan progress`.

## What changed

| Step | Without | With |
|---|---|---|
| Before the first code | You describe the task | You also answer questions and get tickets |
| Where decisions live | In the chat | In `.plans` |
| Second session | Starts without the chat | Starts from the ticket |
| Commits | As the agent writes them | One title line |
| Your own work | Explaining again what got lost | Answering questions, reading the plan |

## The extra steps

The second way is not free. You install items first. You answer questions and read a plan before there is any code. Reviews and helper agents are more agent runs for each ticket. The plan is files in your repository, which you commit.

It pays off when work takes several sessions or several people. For a change of one line it is too much: ask your agent directly.

Next: the [quick start](../start/quick-start.md), or [zero to hero](../start/zero-to-hero.md) for the whole way with more detail.
