---
title: Guards
summary: The checks that refuse a tool call, and what to do then
order: 30
---

A [guard](../start/glossary.md#guard) is a small check that runs before a step of your agent: writing a file, running a command or starting a helper agent. It refuses the step when it breaks a rule. A rule written as text can be missed in a long session. A check cannot be forgotten.

![A guard checks a step before it runs: allowed steps run, and refused ones do not](guards.svg)

Guards run only in Claude Code. Codex, OpenCode and Pi get the same rules as text, so look at their work more often yourself.

A guard is a help, not a lock: it catches mistakes. It does not replace the permission questions of Claude Code or your own review.

## Which guards there are

Guards come with [items](../start/glossary.md#item):

| Item | When | Refuses |
|---|---|---|
| `planning` | in a [session](../start/glossary.md#session) where you typed `/planning` | changes to files outside `.plans`, and commands not on its list |
| `prd` | during `/prd` | changes to anything but the PRDs of the [plan repo](../concepts/plan-repo.md) |
| `sprint` | during `/sprint` | changes to anything but sprint pages, the roadmap and PRDs |
| `commit` | always | commits with more than one title line, or with lines that name the agent |
| `brief` | always | an incomplete brief, or a helper agent for a plan or a review on the wrong step of the [ladder](../start/glossary.md#ladder) |
| `model-ladder` | always | reading a whole long text file (350 lines or more) in the main session |

## What a refusal looks like

With line breaks added:

```output
This session is in planning mode: file writes are allowed
only under .plans/ at the repository root. Planning only
writes the plan in .plans/. To do this work, start a fresh
session (/clear or a new session) and run /brief or
/continue there.
```

## What you do

Mostly nothing. The agent reads the refusal, which says what to do instead, and goes on. After a refused commit, for example, it writes the message again as one title line. A refusal is not an error in your project, and the refused step wrote nothing.

If you asked for that step yourself, finish the plan first. Then start a fresh session for the other work. The guards of `planning`, `prd` and `sprint` stay on, also after `/compact`. They also refuse the [tools of agi](../items/mcp-server.md) that write for your team, such as claiming a ticket.

If the agent stops and says no allowed way fits, read the message and decide. If it tries again and again in other ways, stop it.

When steps are refused with `agi: not found`, the guard could not start. See [troubleshooting](../concepts/troubleshooting.md).
