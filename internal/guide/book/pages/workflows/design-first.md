---
title: Start from the design
summary: Build what the design shows and ask about what it leaves out
order: 70
---

An agent that builds a screen from a description invents what you did not say: texts, empty screens, error messages. In this workflow it reads the design first, and asks about what the design leaves out.

## When to use it

Use it when a screen has a design in Figma or FigCraft. Skip it for work without a screen, or when there is no design to follow.

## Who does what

![The design frame shows one state and you decide the missing ones, so every state in the ticket has a source; then the result is compared with the design](design-first.svg)

The item `design-source-of-truth` has no command of its own. It adds its rules to `/planning`, `/brief` and `/continue` that are installed at the same [scope](../concepts/scopes.md).

You also need the [MCP server](../start/glossary.md#mcp-server) of your design tool. You add it to your agent yourself, and for Figma you sign in to it: agi does not install it. When the agent cannot read the design, it must say so and not guess.

1. **You** type `/planning` (`$planning` in Codex) with the request and a link to the exact frame, one for each screen. Such a link has `node-id=` in it. For a link to a whole file, the agent asks for the frame.
2. **The agent** reads only those frames. It never changes a design.
3. **The agent** asks about each thing the design leaves out, such as what the screen shows when there is nothing in it, while it loads, when something fails and when all went well. Each question has a recommended answer.
4. **You** answer, or say that it does not apply.
5. **The agent** notes for each requirement which part of the design it comes from, or "not in the design" and who decided it.
6. **You** type `/continue` to build. **The agent** reads the frames again before a ticket. When one changed, it stops and asks which version counts.
7. **The agent** compares the result with the design. Each difference is fixed, asked about, or put in a later ticket.
8. **You** see each design at the end of the whole [epic](../start/glossary.md#epic), next to the built screen when the app can run. By default, only work that starts in the design has this step; `--design-human-review` changes it. You approve it or say what is wrong.

When design and code disagree, the design wins by default, but the agent asks you.

### How strict it is

It depends on the kind of work. `required` stops until the point is solved or you decide to go on without it. `suggested` asks once, notes it and goes on. `off` does nothing.

By default it is `required` for work that starts in the design, `suggested` for other screens and for the backend behind them, and `off` for the rest. A flag of the install changes it:

```sh
agi install design-source-of-truth --design-frontend required
```

## An example

```text
/planning Add the export dialog https://www.figma.com/design/<fileKey>/bookings?node-id=12-3
```

The frame shows the dialog only when all goes well, with a list of bookings and a button. The agent asks about the rest, and you decide:

| State | In the design? | Decision |
|---|---|---|
| Success | yes | as drawn |
| Empty (no bookings) | no | "You have no bookings yet", no button |
| Loading | no | the button shows "Preparing..." |
| Error | no | "The export failed. Try again." |

## Usual mistakes

- **You send the link to the whole file.** Send the link to the exact frame of each screen.
- **A screen exists in two versions.** Say which one is current.
- **You answer "just make it look good" to a question about a missing state.** Give the text, or accept the recommended answer.
- **You expect the agent to correct the design.** It lists what the design should fix. You or the designer change it.

## Install it

```sh
agi install planning
agi install continue
agi install design-source-of-truth
```

See [design source of truth](../items/design-source-of-truth.md), [planning](../items/planning.md) and [continue](../items/continue.md). Restart sessions that are already open.
