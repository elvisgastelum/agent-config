---
title: Bypass permissions by default
summary: Start every Claude Code session with bypass on, so it runs tools without asking
order: 140
---

## The risk

Claude Code no longer asks before most steps. It runs commands, deletes files and uses the network at once. A mistake happens before you can say no.

A web page, an issue or a file can hold text written to trick the agent. This is called prompt injection. Nobody checks the step that follows.

The makers of Claude Code say to use this mode [only in a container or virtual machine without internet access](https://code.claude.com/docs/en/permission-modes). Claude Code normally warns you the first time. This item turns that warning off, so take this page as the warning.

The item counts for every new [session](../start/glossary.md#session) in a terminal, also in a repository you do not know, unless that repository or your organization sets another mode. Even plan mode may then change files without asking.

If you only want fewer questions, look at the mode `auto` first. There, a second model checks steps in your place.

## What changes for you

You start `claude` as always. It does not ask before it runs your tests, so long work goes on without you. The line at the bottom shows `bypass permissions on`.

A few things still hold:

- your own `deny` and `ask` rules in the settings of Claude Code
- the [guards](../start/glossary.md#guard) of agi
- a question before it deletes your home folder, when Claude Code recognizes the command

Uninstalling brings back the mode you had. It does not undo what a session did.

## An example

Claude Code, agi and this item are installed in a container, with a copy of your bookings app. There you type "Add the export button and run the tests until they pass", and leave. Later you read the change with `git diff`.

For the repository of a stranger, start one session with questions:

```sh
claude --permission-mode default
```

## Settings

There is nothing to set in agi. In Claude Code, write a `deny` rule for what must not happen, such as `Bash(git push *)`. It is no wall: the same command written another way can pass.

## Works well with

A container for Claude Code itself, and committed work, so that you can go back. The guards of [commit](../items/commit.md) and [planning](../items/planning.md) keep working.

## When it seems not to work

**It still asks.** The session was open before the install, or the repository or your organization sets another mode. The VS Code extension needs its own switch for bypass.

**It does not start as root.** On Linux and macOS, Claude Code refuses this mode for root and with `sudo`.
