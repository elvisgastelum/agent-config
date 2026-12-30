---
title: Before and after
summary: The same task without agi, and then with it
order: 50
---

The task: members of a small booking app can export their bookings as a file, without the cancelled ones. It takes two days. This is an example, not a measurement.

## Without agi

1. Monday: you describe the export. The agent reads many files, then asks or guesses.
2. You say in the chat that cancelled bookings stay out. It builds the first part.
3. Tuesday: a new [session](../start/glossary.md#session) sees the code but not the chat. This time the cancelled bookings land in the file.
4. You notice it in review and explain it again.
5. A colleague asks how far it is. The answer is in your head.

It can also go well. A note in your instructions file, or keeping the same session, avoids part of this.

![Without agi the second session does not know the decision; with agi it reads it from the saved plan](before-after.svg)

## With agi

You installed the items `planning`, `continue`, `model-ladder` and `commit`. In Codex you type `$planning` and `$continue`.

**Monday.** You type `/planning Let members export their bookings`. The agent reads the code and asks: does the export hold cancelled bookings? It recommends an answer and says why. You answer no. It saves the question, the answer and the reason in a [plan](../start/glossary.md#plan), and cuts the work into two [tickets](../start/glossary.md#ticket). It changes no code.

Then you start a fresh session, type `/continue` and choose the first ticket. The agent makes a branch, writes the change with tests, reviews it, runs the checks of your project, commits and opens a pull request. You read it and merge it. `model-ladder` hands reading and simple edits to helper agents, and `commit` keeps each commit to one title line.

**Tuesday.** You type `/continue` again. The new session reads the second ticket and the decision from the plan. You can look at the decision yourself. The plan's name starts with its month:

```sh
agi run query --plan 12-2026/bookings-export "SELECT question, answer FROM decisions"
```

```output
question                                  answer
----------------------------------------  ------
Does the export hold cancelled bookings?  No
```

Your colleague can run `agi run plan progress` once the plan is committed or shared.

## What changed

| Step | Without | With |
|---|---|---|
| Before the first code | You describe the task | You also answer questions and get tickets |
| Where decisions live | In the chat | In `.plans` |
| Second session | Starts without the chat | Reads the ticket and the decision |
| Commits | As the agent writes them | One title line |
| Your own work | Explaining again what got lost | Answering questions, reading the plan |

## The extra steps

The second way is not free. You install items first. You answer questions and read a plan before there is any code. Reviews and helper agents are more agent runs for each ticket. The plan is files in your repository, which you commit.

It pays off when work takes several sessions or several people. For a change of one line it is too much: ask your agent directly.

Next: the [quick start](../start/quick-start.md), or [zero to hero](../start/zero-to-hero.md) for the whole way with more detail.
