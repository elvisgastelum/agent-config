---
title: T3 Code integration
summary: Let agents delegate, ask and show work inside the T3 Code app
order: 120
---

## What changes for you

[T3 Code](https://t3.codes) is an app that runs your coding [agents](../start/glossary.md#runtime). It calls a [session](../start/glossary.md#session) a thread, and gives the agent tools of its own. This item tells the agent when to use them. You type nothing new, but you see more:

- Questions come as options you click, the recommended one first.
- Plans and the order of merges come as a diagram or a table.
- Helpers that work in the background, or in their own copy of the code, get a thread you can open.
- Pull requests are linked to the thread.
- A password is asked for in a private card, not in the chat.

Outside T3 Code nothing changes. The agent only reads a few more lines in each session.

## An example

In T3 Code, you build two [tickets](../start/glossary.md#ticket) of your bookings app at once, the export button and the bookings file:

```text
/continue parallel 2
```

The agent shows both tickets and the order of the merges as a diagram. Then it starts one helper for each, in a separate copy of the code that T3 Code makes. The threads have the names of the tickets, so you can open one and watch. The report at the end links to both.

## Settings

There is nothing to set, but the place matters. The item adds lines to `/continue`, `/brief`, `/planning` and [track](../items/track.md) only where they have the same [scope](../start/glossary.md#scope): all for your user, or all in the same repository.

## Works well with

- [Continue](../items/continue.md) builds tickets at once, as in the example.
- [Brief](../items/brief.md) offers to start the finished brief in a new thread.
- [Planning](../items/planning.md) shows the plan as a diagram. It still changes no code and starts no threads.
- [Model ladder](../items/model-ladder.md) says which model a helper gets.

## When it seems not to work

**The agent asks in plain text.** The item brings rules as text, and no [guard](../start/glossary.md#guard). Say "Ask with the question tool". Pi has no such tool, so there you get a numbered list.

**Nothing is different.** The session was open before the install, or it has no T3 Code tools. Start a new one, and ask "Which t3-code tools do you have?"

**The copies of the helpers are still there.** The agent leaves them on purpose, because T3 Code manages them.
