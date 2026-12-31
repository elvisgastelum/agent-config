---
title: Figma source of truth
summary: Make Figma the source of truth for planning and building the work
order: 80
---

## What changes for you

You type nothing new. `/planning`, `/brief` and `/continue` ask for each screen's Figma link and decide from it.

They ask you about what the design does not show, such as a screen with no bookings or an error.

Each requirement points to its place in Figma, or is marked as not in the design, with who decided it. After building, the result is compared with the design. Figma itself is only read.

Your agent needs the [MCP server](../start/glossary.md#mcp-server) of Figma. This item does not install it: set it up and sign in yourself.

## An example

You type:

```text
/planning Let members export their bookings https://www.figma.com/design/<fileKey>/bookings?node-id=12-3
```

Copy the link of the frame, which holds `node-id=`. A link to the whole file is not enough.

The agent asks: "The design has no screen for a member without bookings. I recommend a grey button and the text You have no bookings yet." Your yes goes into the [ticket](../start/glossary.md#ticket).

After building, `/continue` finds row spacing of 12 where Figma has 16, and repairs it. When it cannot tell which one is right, it asks you.

## Settings

Each kind of work has a mode.

| Mode | What it means |
|---|---|
| `required` | Stops until there is a design, or you say why not. |
| `suggested` | Asks once, then goes on. |
| `off` | Does not ask. |

The defaults are fine to start.

When all your screens have a design, run `agi install design-source-of-truth --design-frontend required`. When your backend work has nothing to do with screens, use `--design-backend off`. For one plan only, write `design=required` in your `/planning` request.

For work that begins in Figma, the agent shows you each screen next to its design when an epic ends, and waits for your yes. `--design-human-review` sets which work needs that.

## Works well with

The questions and checks are steps of [planning](../items/planning.md), [brief](../items/brief.md) and [continue](../items/continue.md), so install at least one of them. [Model ladder](../items/model-ladder.md) brings the agents that read Figma. See [design first](../workflows/design-first.md).

## When it seems not to work

**It never asks for a link.** This item and the one you run, such as `planning`, need the same [scope](../concepts/scopes.md): both for your user, or both in the same repository. `agi catalog` shows it.

**It says it cannot read the design.** Sign in to the Figma MCP server, and check that you may open the file.

**It stops because a design changed.** It asks whether to take the change or keep what the ticket was planned with.
