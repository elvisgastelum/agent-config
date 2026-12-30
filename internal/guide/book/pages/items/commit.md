---
title: Commit titles
summary: Get a one-line commit title without any AI credit
order: 50
---

## What changes for you

Each commit your agent makes has one title line. There is no text below it, and no `Co-Authored-By` or "Generated with" line. The texts of pull requests get no such lines either.

A small helper [agent](../start/glossary.md#agent) named `commit-writer` writes the title. It reads the change, so your [session](../start/glossary.md#session) does not have to. It runs on a cheap model, or in Codex on the model of your session with little thinking.

The title follows the style of your last commits. If there is none to follow, it looks like `fix(export): keep the last day`.

Commits you type yourself in your own terminal do not change. This is a rule for the agent, not for git.

## An example

Your app gets an export of bookings. For each step you tell your agent "Commit this change." Later, `git log -3 --oneline` shows something like this:

```output
4f1c2ab feat(export): leave out cancelled bookings
91d07e3 feat(export): add the export button
c02b8d5 fix(bookings): show the last day
```

In Claude Code, a [guard](../start/glossary.md#guard) refuses a commit with more than the title:

```output
commit-guard: multiple -m flags create a commit body.
Use a single title line: git commit -m "type(scope): summary" (see the commit skill).
```

You do not have to do anything. The agent tries again with one line.

## Settings

There is nothing to set. In Claude Code, the item also empties the setting that adds the credit line. Removing the item puts your old value back.

## Works well with

[Continue](../items/continue.md) and [brief](../items/brief.md) make many commits, and they use this item for each one. Put the reason for a change in the pull request, where a reviewer looks for it.

To give the rule to your whole team, install the item in the repository and commit the files. [Scopes](../concepts/scopes.md) explains how.

## When it seems not to work

**A commit still has a text below the title.** Codex, OpenCode and Pi have no guard, only the rule as text. Say "Make this commit one title line" before you push. Commits from before the install stay as they are.

**Your team wants a text in each commit.** Then this item is not for you. There is no setting for it.
