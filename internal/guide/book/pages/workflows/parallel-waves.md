---
title: Build in parallel waves
summary: Cut the work into waves of tickets that agents build side by side
order: 30
---

Agents that build tickets at the same time get in each other's way when one needs another's result, or two change the same file. A wave is a group of tickets where neither is true.

## When to use it

Use it for several tickets of one [epic](../start/glossary.md#epic) that change different files, when your tests can tell whether a change is good.

Skip it for a single ticket, or when most tickets change the same files. Skip it too when you want to approve each pull request, because a wave merges its own. `/continue` alone builds one ticket and stops at an open pull request.

## Who does what

![Three waves of tickets, each in main before the next one starts](parallel-waves.svg)

1. **You** plan the work with `/planning` (see [from an idea to tickets](../workflows/idea-to-tickets.md)). The tickets say what they wait for and which files they touch.
2. **You** type `/continue parallel-wave` in a new session (`$continue parallel-wave` in Codex).
3. **The agent** finds the next wave: every ticket that waits for no unfinished one. If two touch the same file, the later one moves on. It shows you the waves and merge order before it creates anything, so you can stop it.
4. **The agent** claims the tickets when your team has a [plan repo](../concepts/plan-repo.md), so nobody else starts them. It gives each ticket its own worktree, a second checked-out copy of your repository, and a helper agent that builds it and opens a pull request.
5. **The agent** merges one pull request at a time. Before each merge it updates the branch and runs the checks again. A wave of one ticket stops at the open pull request: you merge it and, if you use Kaneo, move the ticket to Done.
6. **The agent** explains the changes and names the next wave. One run builds one wave, of the repository you are in. A ticket that waits for one in another repository comes when that one is done.
7. **You** try the result, then type the command again.

## What it merges, and when it stops

The pull requests of a wave go into the branch `dev` if your repository has one, else into the default branch, such as `main`. The pull request of a one-ticket wave can point to the default branch even then, so check its target before you merge it.

To approve the work before it gets there, first run `/brief` with the epic's id ([brief](../items/brief.md#an-example) shows how to find it) and choose the epic branch. The waves merge there, and the agent asks for your approval before the epic goes into `dev` or `main`.

The agent stops and reports when it cannot resolve a conflict with confidence, checks keep failing, or a person must review a pull request. Those stay open.

## An example

The bookings export now has four tickets:

| Ticket | Waits for | Touches |
|---|---|---|
| A: read the bookings of one member | nothing | `src/bookings/export.ts` |
| B: download as CSV | A | `src/bookings/csv.ts`, `src/api/routes.ts` |
| C: export button | A | `web/ExportButton.tsx` |
| D: list of past exports | A | `src/bookings/history.ts`, `src/api/routes.ts` |

The others use A, so it is wave 1. B, C and D wait only for A, but B and D both change `src/api/routes.ts`. So wave 2 is B and C, and wave 3 is D.

You type this once per wave, and merge the pull requests of A and D yourself:

```text
/continue parallel-wave
```

## Usual mistakes

- **Every ticket waits for the one before.** A chain such as database, server, page cannot run in parallel. Put the shared part in one small first ticket, and make each other ticket work on its own.
- **The list of touched files is incomplete.** Two agents then change one file, and the merge can conflict. Check for tests and generated files, such as lockfiles.
- **You start more tickets than you can follow.** A wave builds all its tickets at once, each with its own lead agent, which uses many tokens. Use `/continue parallel 2` instead: it builds at most two tickets at once, and they may be of different epics.
- **Your project has no tests.** Checks decide each merge, so a broken change goes unnoticed. Build one ticket at a time and check it yourself.

## Install it

```sh
agi install planning
agi install continue
```

[Planning](../items/planning.md) writes tickets, [continue](../items/continue.md) builds them. For `/brief`, add `agi install brief`. The agent needs access to pull requests, for example through GitHub's `gh`. In Codex and Pi, `agi doctor` says when something needed to start helper agents is missing. Restart open sessions.
