---
title: Delegate work to agents
summary: Brief an agent well enough that it finishes the task alone
order: 20
---

Your session can start a helper, a second agent, for one task. It sees nothing of your conversation, so give it a complete task.

## When to use it

Use it for bulky work that needs little judgment: questions over many files, tests copied from an existing one, or one change in many files.

Skip it when describing a change takes longer than making it. Keep these in your session: design choices, the search for the cause of a bug, and changes to sign-in, data, money or code that runs in parallel. A helper may still gather the evidence.

## Who does what

![Your session sends a brief to a helper agent and gets a short report back](delegation.svg)

1. **You** say what must be true at the end, which files count, and how to check it. You can also leave it to the agent: with the [model ladder](../items/model-ladder.md) installed, it decides by itself when to use a helper.
2. **The agent** writes a brief for the helper: goal, files, example, check and report length.
3. **The agent** starts the helper on the cheapest of three steps that can do the task: fast, balanced or deep.
4. **The agent** gets a few lines of report from the helper, which works alone. What the helper read stays out of your session.
5. **The agent** looks at the changed files, runs the check itself and has another agent review the change. If the result falls short, it tries one step higher. After the top step it does the work itself.
6. **You** read the change before merging.

## Which model does what

| Step | Used for |
|---|---|
| fast | searching, reading, changes that copy a pattern |
| balanced | new logic in one part of the code, reviews of changes with little risk |
| deep | reviews of risky changes, and edits that balanced could not do |

By default, the steps in Claude Code, OpenCode and Pi are three models of Anthropic: Haiku, Sonnet and Opus. In Codex, all three use the model of your session, with low, medium or high effort. To give the fast step a cheaper model there, run:

```sh
agi install model-ladder --model codex:fast=<model id>
```

## What you see and what it costs

Your runtime (the program your agent runs in) shows the call with the name of the helper, such as `ladder-read-fast`, then its report.

The helper uses tokens too, and must read the files itself, so a small task costs more with it. You gain on bulky work: a cheaper model does the reading, and [your session stays small](../workflows/saving-context.md). agi does not measure what you save.

## An example

The bookings export needs tests. You type:

```text
Have a helper write the tests for src/bookings/export.ts.
Copy the style of src/bookings/list.test.ts.
Done when `npm test -- export` passes and one test shows that
members get only their own bookings.
```

The agent turns it into this brief:

```text
Goal: test that an export holds only the bookings of one member.
Files: change only src/bookings/export.test.ts; read src/bookings/export.ts.
Reference: src/bookings/list.test.ts
Done when: cases for own, foreign and no bookings pass with `npm test -- export`.
Report: status, changed files, result of the tests.
Budget: 150 words.
```

When the helper reports done, your agent reruns the tests: a report is a claim, not proof.

## Usual mistakes

- **You write "add the tests we talked about".** The helper was not there. Name file, rule and check.
- **You take "done" as proof.** Ask for the check's result and the changed files.
- **You hand over the decision.** For "why do members see foreign bookings?", let a helper collect the code, and decide the cause yourself.
- **You ask for the strongest model to be safe.** Most reading and copying works on the fast step, and the agent climbs when needed.

## Install it

```sh
agi install model-ladder
```

The [model ladder](../items/model-ladder.md) brings the helper agents and their rules. In Codex and Pi, then run `agi doctor`: it says if they cannot start helpers yet. Restart open sessions.
