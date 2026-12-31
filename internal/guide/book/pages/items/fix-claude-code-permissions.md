---
title: Fix Claude Code permissions on a Mac
summary: Unblock Claude Code when macOS refuses to launch it, on this Mac or over ssh
order: 150
---

## What changes for you

Sometimes `claude` hangs or never starts on a Mac, because macOS holds the program back. The part of macOS that checks programs is stuck, or it asks something on a screen nobody sees. This item finds out and repairs it.

You can do it in two ways:

- Run `agi run fix-claude-code` in a terminal. You choose the Mac, then diagnose or fix.
- Ask an [agent](../start/glossary.md#runtime) that still runs, such as Codex. The [skill](../start/glossary.md#skill) of this item tells it what to do.

Diagnose changes nothing. Fix removes the mark that macOS puts on downloads, from this one program. Only when it still hangs, fix restarts the check of macOS, which needs the admin password. It never restarts the Mac, and it refuses a program that is not signed by Anthropic.

You type the password hidden. It is not saved, and it never belongs in the chat.

## An example

On the Mac where you build the bookings app, `claude` shows nothing. You run `agi run fix-claude-code diagnose`. Shortened output:

```output
signature
  ok   signed by Anthropic PBC (Team Q6L2SF6YDW)
quarantine
  ..   com.apple.quarantine is set
launch
  FAIL launch hung for 20s and was killed
  ..   run again with 'fix' to repair
```

The program is genuine, but it has the download mark. You run `agi run fix-claude-code fix`, which ends with:

```output
fix
  ok   removed quarantine flag
  ok   launches: 2.1.340 (Claude Code)
```

## Settings

These options of the command matter:

- `--binary <path>`, when you have more than one `claude` and the wrong one is checked.
- `--timeout <seconds>`, when a slow Mac needs more than 20 seconds to start it.

For another Mac, use `agi run fix-claude-code remote <host> diagnose`, also from Linux. That Mac needs agi, this item and an ssh login with a key.

## Works well with

A second agent, because Claude Code cannot help while it does not start. In [T3 Code](../items/t3-code-integration.md), the agent asks for the password in a private card.

## When it seems not to work

**"sudo failed".** `agi run fix-claude-code fix` does not ask for a password. Run `agi run fix-claude-code` alone and type it there.

**It still hangs after the fix.** On the Mac, open System Settings > Privacy & Security and choose Open Anyway, or restart it. Before you restart a Mac far away, make sure ssh works again afterwards: with FileVault, it first waits for a password on its own screen.

**Claude Code starts, but asks too much.** That is another matter: see [bypass permissions](../items/bypass-permissions.md).
