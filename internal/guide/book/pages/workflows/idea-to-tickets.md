---
title: From an idea to tickets
summary: Turn an idea into tickets that someone can build
order: 10
---

An agent that starts on a loose idea fills the holes with guesses, and you find them in the finished code. Here the agent asks first, and writes tickets before anyone writes code.

## When to use it

Use it when you know what you want to reach, but not yet every detail, or when the work is too big for one pull request.

Skip it for a change you can describe completely in one or two sentences, such as a typo or a new label. Ask your agent for that directly. When other people have to agree on a written spec first, start with [requests to sprints](../workflows/requests-to-sprints.md).

## Who does what

![You start, answer and approve; the agent looks up, asks, checks and writes](idea-to-tickets.svg)

1. **You** type `/planning` and your idea (`$planning` in Codex).
2. **The agent** looks up what the code can tell it, such as where bookings are stored.
3. **The agent** asks what only you can decide, at most four questions at a time. Each one comes with a recommended answer.
4. **You** answer. When you skip a question, the agent takes its own recommendation and notes that you did not choose it.
5. **The agent** searches the plan for gaps and risks. What it finds comes back to you as new questions.
6. **The agent** drafts the tickets, has another agent review them, and shows you the plan.
7. **You** read it, and correct what is wrong. Then you start a new session to build.

Answers and tickets are saved in the folder `.plans` of your repository, or in the [plan repo](../concepts/plan-repo.md) of your team, so the new session can read them. If you track work in Kaneo, a web board, the tickets go there. See [track progress](../items/track.md).

## An example

Your app shows members their bookings, and they ask for a copy. You type:

```text
/planning Let members export their bookings
```

The agent finds that no export exists yet, and asks:

```text
1. Which format? I recommend CSV: members can open it in a spreadsheet.
2. Who may export? I recommend only the member: bookings are personal data.
```

You agree with both. The idea is now one ticket:

| Part | Text |
|---|---|
| Title | Export bookings as CSV |
| Outcome | A member downloads their bookings |
| Done when | A test shows only the rows of that member |
| Size | `P3` |
| Touches | `src/bookings/export.ts`, `src/bookings/export.test.ts` |

*Done when* is the check that ends the work. *Size* goes from `P1`, small, to `P5`; anything bigger is split. *Touches* lists the files the ticket will change, which matters when you [build in parallel](../workflows/parallel-waves.md).

The report ends with the command for the new session. To build one ticket, type `/continue` and its id. To see all tickets and their status, run this in a terminal:

```sh
agi run plan progress
```

## Usual mistakes

- **You accept every recommendation unread.** The agent knows your code, not your members. Before you build, read the list of decisions it took on its own recommendation.
- **You ask for the code in the same session.** Planning changes no code. In Claude Code, a [guard](../concepts/guards.md) refuses edits outside `.plans` in that session. Start a new session instead.
- **You let a vague "done when" pass.** Nobody can check "the export works well". Ask for a check, such as "a test shows only the rows of that member".
- **You plan a tiny change.** The questions and reviews then cost more than the change. Ask for the change directly.

## Install it

```sh
agi install planning
agi install continue
```

[Planning](../items/planning.md) writes the tickets, and [continue](../items/continue.md) builds them. You can install the second one later. Restart sessions that are already open, so that they load the new items.
