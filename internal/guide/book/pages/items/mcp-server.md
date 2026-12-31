---
title: Team updates over MCP
summary: Read the news of your team and claim free tickets from inside an agent
order: 110
---

## What changes for you

You ask your agent "What can I start on?", and it knows. This item gives it tools for the [plan repo](../concepts/plan-repo.md) of your team. An agent uses such a tool directly, where it would otherwise have to find and run a command. The tools come from an [MCP server](../start/glossary.md#mcp-server), a small part of agi that your agent starts by itself.

| Tool | What it does |
|---|---|
| `inbox` | Shows what your team changed and this [session](../start/glossary.md#session) has not seen |
| `next` | Lists tickets of this repository that are free and wait for nothing |
| `claim` | Takes a [ticket](../start/glossary.md#ticket) for you, or gives it up |
| `progress` | Sets a ticket to `todo`, `in_progress` or `done` |
| `decide` | Writes down a decision |
| `block` | Notes that one ticket waits for another |

The first two only read. The other four write for your whole team at once.

You need a repository that is connected to a plan repo. In any other, the tools say that there is nothing to work on.

## Do you need it?

Often not: [track](../items/track.md) in the mode `plan-repo` brings the same tools, more rules, and in Claude Code the news of your team without asking.

Install this item alone when you want only the tools.

## An example

Your team works on the bookings export. You open an agent in the repository `web` and ask what is free. It calls `next`. Shortened output, with line breaks added:

```output
Tickets to start next: 1 of 1

- ticket 1mb4kck7ab1234 in plan 12-2026/bookings-export,
  of this repository, assigned to nobody
  title of 1mb4kck7ab1234, by the author of its commit,
  "ana": "Download page"

Not offered here: 1 not started that somebody has claimed,
  0 that wait for a blocker.
```

You say "Take it." It calls `claim`:

```output
claimed 1mb4kck7ab1234 in plan 12-2026/bookings-export.
  It is yours now.
```

If Ben had been faster, the answer would name him, and your agent would stop.

## Settings

There is nothing to set. With `--project .` you install it for everyone who works in this repository. Commit the files it writes.

The server runs on your computer and opens no port. It ends together with your agent.

## Works well with

[Continue](../items/continue.md) reads the news, takes a ticket of this repository and claims it. [Planning](../items/planning.md) writes the tickets. Both get the rules of the plan repo when they have the same [scope](../start/glossary.md#scope) as this item.

## When it seems not to work

**The agent does not know the tools.** Restart the session.

**It asks you before each claim.** This item allows no tool in advance. Claude Code and Codex ask before a tool that writes, unless you allowed it there. That is a good moment to look at what your team will see. OpenCode asks only if you set that up there, and Pi never asks. So there your agent can write for the team without a question.

**It refuses to claim while planning.** That is right: a planning session decides, it does not start work. In Claude Code a [guard](../start/glossary.md#guard) refuses the four tools that write.

**The answer says `pending`.** The change is still only on your computer, for example because you are offline. A claim does not count until it reaches the plan repo. The next agi command that can reach it sends it.

**`next` does not list a ticket that you expect.** Somebody claimed it, it waits for another ticket, or it belongs to another repository. `agi run claim` shows who has what.
