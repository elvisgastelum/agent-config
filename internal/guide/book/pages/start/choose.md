---
title: Choose a workflow
summary: Find the workflow that fits the task you have in front of you
order: 40
---

Answer the first question and follow the link. After two questions at most you have a workflow,
which is a way to work with your agent, and the item to install for it.

## Question 1: What do you have in front of you?

- [A small change that is clear already](#no-workflow)
- [Something new to build](#question-2-where-does-the-work-come-from)
- [Work that runs already, but not well](#question-3-what-gets-in-the-way)

## Question 2: Where does the work come from?

- [An idea of mine, or a bigger change](#from-an-idea-to-tickets)
- [A design in Figma](#start-from-the-design)
- [Requests from customers or partners, more than fit at once](#from-requests-to-sprints)

## Question 3: What gets in the way?

- [Tickets wait for each other although they could run at the same time](#build-in-parallel-waves)
- [An agent comes back with something else than I asked for](#delegate-work-to-agents)
- [Long sessions get slow, expensive, or forget what we decided](#save-context)
- [We are several people and nobody sees who does what](#track-work-as-a-team)

## No workflow

You do not need one. Open your agent and tell it the change in one message: a typo, a new label, one
more test. There is no plan and nothing to install.

A change is small when you can say in one sentence when it is done, and you can check it yourself in
a few minutes. A question about the code needs no workflow either.

If you find decisions to make while you work, stop and go back to
[question 2](#question-2-where-does-the-work-come-from).

## From an idea to tickets

The agent interviews you and you decide. You get tickets with a check for each. No code changes
while you plan. Later, in a fresh session, `/continue` builds them (in Codex `$continue`).

Install:

- `agi install planning`
- `agi install continue`, to build the tickets

How it works: [From an idea to tickets](../workflows/idea-to-tickets.md)

## Start from the design

You give the agent the link of a frame in Figma. It asks for the states the design does not show,
such as empty, loading and error. At the end it compares the result with the design. It only reads
Figma and never changes it.

Install:

- `agi install planning`
- `agi install continue`, to build the tickets
- `agi install design-source-of-truth`, which adds the rules for designs to both

How it works: [Start from the design](../workflows/design-first.md)

## From requests to sprints

A request becomes a PRD (product requirements document): a page with the problem and the rules. The
PRD becomes tickets, and the tickets go into a sprint: a fixed time, such as two weeks, with the
work that fits.

You need a [plan repo](../concepts/plan-repo.md). This is a git repository of your team where agi keeps
the PRDs.

Install:

- `agi install prd`
- `agi install planning`, for the tickets
- `agi install sprint`, for the sprints

How it works: [From requests to sprints](../workflows/requests-to-sprints.md)

## Build in parallel waves

A wave is a group of tickets that can be built at the same time. Planning stores the tickets and
their order. Then `/continue parallel-wave` builds the next wave, its tickets side by side (in Codex
`$continue parallel-wave`). Each ticket gets its own folder and its own pull request.

Install:

- `agi install planning`
- `agi install continue`

How it works: [Build in parallel waves](../workflows/parallel-waves.md)

## Delegate work to agents

You learn to write a brief: the goal, the files, a check, and what to report. The agents start on a
cheap model and climb to a stronger one only when needed.

Install: `agi install model-ladder`

How it works: [Delegate work to agents](../workflows/delegation.md)

## Save context

A session remembers everything it reads, and gets slower. Cheaper agents read the long files and
logs and send back only the answer.

Install: `agi install model-ladder`

How it works: [Save context](../workflows/saving-context.md)

## Track work as a team

Your plans keep the tickets, and you choose where the team sees the progress. Without a choice the
mode is `solo`, for one person. So a team names a mode, in the folder of the repository.

Install:

- `agi install planning`
- `agi install continue`, to build the tickets
- `agi install track --tracking shared --project .`

The option `--project .` saves the choice in a file of the repository. Your team has it too once
that file is committed. `shared` is one of three modes for a team:

- `shared` commits the plans in this repository.
- `plan-repo` keeps them in a repository of the team. Choose it when you have several code
  repositories. It needs [a few more steps](../concepts/plan-repo.md#set-it-up).
- `kaneo` keeps the tickets in the work tracker Kaneo.

How it works: [Track work as a team](../workflows/team-tracking.md)

## More than one fits

Start with the one that comes first in time. A design and an idea go together: with both items
installed, planning reads the design too. Waves come after tickets. Saving context helps in every
one.

To follow one idea through planning, waves and merge, read [From zero to
hero](../start/zero-to-hero.md).

## All seven at a glance

| Your situation | Workflow | Install |
|---|---|---|
| An idea or a bigger change | [From an idea to tickets](../workflows/idea-to-tickets.md) | [`planning`](../items/planning.md) and [`continue`](../items/continue.md) |
| A design in Figma | [Start from the design](../workflows/design-first.md) | [`planning`](../items/planning.md), [`continue`](../items/continue.md) and [`design-source-of-truth`](../items/design-source-of-truth.md) |
| More requests than fit at once | [From requests to sprints](../workflows/requests-to-sprints.md) | [`prd`](../items/prd.md), [`planning`](../items/planning.md) and [`sprint`](../items/sprint.md) |
| Tickets wait for each other | [Build in parallel waves](../workflows/parallel-waves.md) | [`planning`](../items/planning.md) and [`continue`](../items/continue.md) |
| The agent brings back something else | [Delegate work to agents](../workflows/delegation.md) | [`model-ladder`](../items/model-ladder.md) |
| Long sessions get slow or forget | [Save context](../workflows/saving-context.md) | [`model-ladder`](../items/model-ladder.md) |
| Nobody sees who does what | [Track work as a team](../workflows/team-tracking.md) | [`planning`](../items/planning.md), [`continue`](../items/continue.md) and [`track`](../items/track.md) |
