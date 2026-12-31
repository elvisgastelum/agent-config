---
title: Guide to agi
summary: A skill that teaches agents the commands, items and workflows
order: 160
---

## What changes for you

You ask in your own words, and your [agent](../start/glossary.md#runtime) finds the right agi command. You need not know the commands yourself.

The item adds two things. The [skill](../start/glossary.md#skill) `agi` gives the agent an overview of the workflows, commands and [items](../start/glossary.md#item). Two sentences in its instructions file (`CLAUDE.md` or `AGENTS.md`) tell it to look up a command before it uses one it does not know.

The text also says what the agent may do:

- Commands that only read, it may run freely.
- Commands that change something, it runs only when you asked, or when an action you started says so.
- `agi uninstall` and `agi self-update` it never runs on its own.

The agent does not read the pages you are reading now. Its text is shorter: `agi guide` prints it.

Your pages come with agi too, also without this item. `agi guide --serve` opens them in your browser, and `agi guide --epub` writes them as a file for an e-reader. With `--lang=es-MX`, both are in Spanish.

## An example

You planned the export of your bookings app with [planning](../items/planning.md). Days later you ask:

```text
What is left of the export?
```

The agent looks up how agi shows this, runs `agi run plan progress` and tells you which [tickets](../start/glossary.md#ticket) are open.

## Settings

There is nothing to set, but you decide whether you keep it. agi adds the guide by itself when you install the first item for your user, and says so. With line breaks added:

```output
note guide was added too: agent-config installs it
with everything at user scope. To remove it,
run `agi uninstall guide`.
```

A plain `agi install` adds it too, and so does an update of agi when you have items installed for your user. An item you install for one repository does not bring it.

`agi uninstall guide` takes it out, and agi remembers from which agents. No later install or update adds it to those again, but an agent you set up later still gets it. `agi install guide` brings it back.

To take it out of one agent only, add `--runtime codex`, for example. To put it back there, name every agent that should have it, such as `agi install guide --runtime claude --runtime codex`.

## Works well with

Every item. Items such as [planning](../items/planning.md) bring instructions for their own work, and the guide helps with the rest. To find a way of working yourself, see [choose a workflow](../start/choose.md).

## When it seems not to work

**The agent does not know agi.** The session was open before the install. Start a new one.

**The agent guesses a command.** Say "Look it up with `agi guide`".

**You removed your last item, but the guide is still there.** It stays until you run `agi uninstall guide`.
