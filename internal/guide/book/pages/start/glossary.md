---
title: Glossary
summary: The words used in this guide, one line each
order: 70
---

## Action

Something you start yourself by typing its name, such as `/planning` (`$planning` in Codex).

## Agent

Also helper agent: a second worker that your session starts for one task, and that reports back to it. The program you talk to yourself is the coding agent, or [runtime](#runtime).

## agi

The program this guide is about. Its longer name, agent-config, shows in folder names and in some messages.

## Brief

A text that tells a fresh session which tickets to build, and how. See [brief](../items/brief.md).

## Catalog

The list of all items, which `agi catalog` shows.

## Channel

Which releases of agi you get: stable, development or experimental.

## Claim

The note in a plan repo that says a ticket is yours, so nobody else starts it. The first one that reaches the plan repo wins.

## Epic

A group of tickets that together reach one outcome.

## Gentle AI

A separate project with review agents of its own. When you have them, [model ladder](../items/model-ladder.md) can choose their models.

## Guard

A hook of agi that refuses a step that breaks a rule. [Guards](../concepts/guards.md) run only in Claude Code.

## Hook

A command that a coding agent runs by itself at a certain moment, such as before each tool call.

## Inbox

What your team changed in the plan repo since your agent last looked, such as new blockers and decisions. `agi run inbox` prints it.

## Instructions block

The rules an item adds to `CLAUDE.md` or `AGENTS.md`, which the agent reads in every session. They stand between two marker lines.

## Item

One thing you can install from the catalog, such as [commit](../items/commit.md). It brings its skills, agents, rules and guards together.

## Kaneo

A web board for tickets that agi can use to track progress. It is one of the modes of the item [track](../items/track.md).

## Ladder

Three steps, fast, balanced and deep, each with a stronger model or more effort. Work starts on the cheapest step that can do it and climbs when the result falls short. See [model ladder](../items/model-ladder.md).

## MCP server

A program that gives a coding agent more tools. [The one of agi](../items/mcp-server.md) shows what your team changed in the plan repo, and lets the agent claim a ticket.

## Plan

The request, the decisions and the tickets of one piece of work, saved as files in `.plans`. See [plans](../concepts/plans.md).

## Plan repo

A git repository in which a team keeps the plans, PRDs and sprint pages of all its code repositories. agi fetches and pushes it. See [plan repo](../concepts/plan-repo.md).

## PRD

A product requirements document: a page that says what a product change must do and why, before anybody plans how. See [PRDs](../items/prd.md).

## Product

A short id for what you build, such as `web`. The plan repo lists the products, and each code repository belongs to one.

## Runtime

The coding agent that agi sets up: Claude Code, Codex, OpenCode or Pi.

## Rung

One step of the [ladder](#ladder). Some options call it a tier.

## Scope

Where an item is installed: for your user, so in every repository, or in one repository only. See [scopes](../concepts/scopes.md).

## Session

One conversation with your coding agent. A new one starts without the memory of the old one.

## Skill

A text with steps for one kind of work, which the agent loads when that work comes up.

## Sprint

A fixed stretch of days for which a team picks its work.

## Ticket

One piece of work with a clear end, small enough for one pull request.

## Wave

Tickets that can be built at the same time, because none waits for another and none changes the same files. See [parallel waves](../workflows/parallel-waves.md).

## Worktree

A second checked-out copy of a repository, with its own branch, so agents do not get in each other's way.
