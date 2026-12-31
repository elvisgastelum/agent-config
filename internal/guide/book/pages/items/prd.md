---
title: PRDs
summary: Interview you about a request from a partner and write it up as a spec
order: 60
---

## What changes for you

You get `/prd`; in Codex you type `$prd`. It turns a request into a [PRD](../start/glossary.md#prd), a page that says what must change and why, before anybody plans how. Start with the words of the person who asked.

The agent asks about the problem, users, rules, odd cases and what is left out, at most four questions at a time, each with a recommended answer.

The rules get numbers, such as R1 and R2, each with an example. A rule keeps its number, so [tickets](../start/glossary.md#ticket) can point to it.

You need a [plan repo](../concepts/plan-repo.md): one git repository for your team's plans and PRDs. agi keeps a local copy, and commits and pushes each PRD, even a draft, so your team can read it at once. If two people take the same number, the later PRD gets the next one.

You may edit a PRD yourself: `agi run prd find PRD-BOOKINGS-001` prints where the file is. To remove one for everyone, run `agi run prd remove PRD-BOOKINGS-001`.

## An example

You type `/prd bookings` (the product) and paste: "Members keep asking us for a list of their trips."

After the questions, `PRD-BOOKINGS-001` holds this rule. The headings and the word `Ejemplo` are Spanish, like the template:

```md
### R1
**Without cancelled bookings**

The file holds only bookings that were not cancelled.
Ejemplo: Una reservación cancelada no aparece en el archivo.
```

Before the PRD is ready, `agi run prd check <file>` must pass. Shortened output:

```output
PRD-BOOKINGS-001-export.md:43: R2 (#r2): no Ejemplo line
PRD-BOOKINGS-001-export.md:50: out of scope: section is empty
```

After repairs and a review, the status becomes ready. Then `/planning PRD-BOOKINGS-001` cuts it into tickets that name their rule, such as `(R1)`.

## Settings

There is nothing to set. The products come from the plan repo; `agi run products list` shows them.

## Works well with

[Planning](../items/planning.md), installed at the same [scope](../start/glossary.md#scope), takes a ready PRD. [Sprint](../items/sprint.md) picks from the ready ones. See [from requests to sprints](../workflows/requests-to-sprints.md).

## When it seems not to work

**"is not connected to a plan repo".** The message names the command, `agi run plan repo connect`. Run it in a terminal of your own: the first time, agi asks you to confirm the address.

**Your PRDs from an older agi are missing.** They were kept in a repository for each product. agi still finds and lists them where no plan repo is connected. `agi run plan move --pages --dry-run` shows what it would copy into the plan repo, and without `--dry-run` it copies. The old files stay.

**`/planning` stops at a draft.** The PRD is not ready yet. Go on with `/prd PRD-BOOKINGS-001`.

**It refuses to change code.** In Claude Code, a [guard](../start/glossary.md#guard) lets a `/prd` session change only PRDs. Start a fresh session for other work.

**agi does not share the PRD and names a line of it.** That line looks like a password or a key. Take it out.
