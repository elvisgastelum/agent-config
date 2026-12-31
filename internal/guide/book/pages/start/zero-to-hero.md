---
title: From zero to hero
summary: Follow one idea from the first note to a merged pull request
order: 30
---

You follow one idea, "Let members export their bookings", from that sentence to a merged pull
request. A pull request is a proposed change that others can review. Merged means that it is now part
of the project.

The app is small: members book things. You work in three sessions. A session is one conversation with
your agent. The first one plans, the other two build.

![The path from an idea to a merged pull request, in three sessions](zero-to-hero.svg)

The sessions share nothing but the plan, a folder in your repository.

## What you need

You need a git repository on GitHub, and GitHub's command `gh`, signed in. The agent uses it to open
pull requests and to see if one is merged.

You also need four items:

| Item | What it does here |
|---|---|
| [model-ladder](../items/model-ladder.md) | Agents that read, write and review, the simple work on cheaper models |
| [planning](../items/planning.md) | The interview and the tickets. A ticket is one piece of work |
| [continue](../items/continue.md) | Builds the tickets |
| [commit](../items/commit.md) | One-line commit titles. A commit is a saved step in git |

One line installs them:

```sh
agi install model-ladder && agi install planning && agi install continue && agi install commit
```

`agi install` takes one item at a time and asks before it changes files. If your shell does not know
`&&`, run the four commands one by one. Then restart your agent, so it loads the items.

In Codex the agents of `model-ladder` keep your model. They think less for simple work and more for
hard work.

### How to start an action

`planning` and `continue` are actions: only you start them, by typing their name in the agent.

| Agent | Type |
|---|---|
| Claude Code, OpenCode and Pi | `/planning`, `/continue` |
| Codex | `$planning`, `$continue` |

This page writes `/`.

## Plan it

### 1. Say the idea

**You type** `/planning feat Let members export their bookings`. `feat` is the kind of plan: one new
behavior. The others are fix, ticket, epic and project. You can leave it out: the agent finds it.

**What happens**: the agent runs
`agi run plan new feat bookings-export "Let members export their bookings"`. agi makes the folder for
the plan and answers.

**You see** this, with the path shortened:

```output
created 12-2026/bookings-export in ~/shop/.plans/12-2026/bookings-export (tracker store, ids BOE-...)
```

`12-2026/bookings-export` is the plan id: month and name. You use it below. Yours has your month. The
id of each ticket starts with `BOE`, three letters from the name.

**Why**: the plan is on disk from the first minute, so nothing depends on the agent's memory.
Planning changes no code. In Claude Code a guard refuses every file change outside `.plans`. In the
other agents the instructions say so, and nothing stops the agent if it does not follow them.

### 2. Answer the questions

**You type** or pick an answer to each question. You can skip one: the agent takes its
recommendation and records that.

**What happens**: the agent looks up facts itself, such as what exists in the code. It asks you only
for decisions, in rounds. Each question has a recommended answer and the reason. An example: "CSV or
PDF? I recommend CSV, because members can open it in a spreadsheet."

**You see** the questions. You can also look at the decisions at any time, in a second terminal in
the same repository:

```sh
agi run query --plan 12-2026/bookings-export "SELECT topic, answer, why, decided_by FROM decisions"
```

```output
topic    answer                why                        decided_by
-------  --------------------  -------------------------  --------------
format   CSV                   Opens in a spreadsheet     user
address  /bookings/export.csv  Next to the bookings page  recommendation
```

In this example you chose the first answer and skipped the second question. `agi run query` works on
the plan with SQL, the language of databases. You do not need to know it: the agent does.

**Why**: every open question gets an answer before there is code. An agent that has to guess builds
the wrong thing quickly. The reason is stored too, so in half a year you still know it.

### 3. Close the gaps

**You type** answers, and nothing else.

**What happens**: the agent sends the plan to a reviewer, another agent with the strongest model. It
looks for what is missing: gaps, risks and contradictions. A gap becomes a question for you. The
round repeats until a review finds nothing new.

**You see** more questions. An example: "Who may export? Bookings hold personal data. I recommend
only the member, and only their own."

**Why**: a gap costs one question now. Later it costs a ticket, or a leak.

### 4. Read the tickets

**You type** nothing at first. You read, and you say what is wrong.

**What happens**: a planner agent cuts the work into tickets, and a reviewer checks them. Each ticket
becomes one pull request. Each has a done-when: a check that a test or a person can do. Sizes are P1,
P2, P3 and P5. Anything larger is split.

**You see** the tickets:

| Ticket | Done when | Files it changes |
|---|---|---|
| Read the bookings of one member | A test with two members shows only the rows of the one who asks | `list.ts` and its test |
| Download the bookings as CSV | A test downloads `/bookings/export.csv` and finds one row per booking; without a login it gets an error | `export.ts`, its test and `routes.ts` |
| Add the export button | A test finds a button that opens `/bookings/export.csv`; a member without bookings sees no button | `bookings.tsx` and its test |

**Why**: "the export works well" cannot be checked, "one row per booking" can. The agent that builds
the ticket has seen none of your conversation. These lines are what it knows.

### 5. Read the waves

**You type** nothing.

**What happens**: the plan says which ticket waits for which. agi works out the waves from that. A
wave is a group of tickets that can start together.

**You see** the waves. This command shows them:

```sh
agi run query --plan 12-2026/bookings-export "SELECT wave, id, title FROM waves JOIN tickets ON id = ticket_id ORDER BY wave, tickets.rowid"
```

```output
wave  id         title
----  ---------  -------------------------------
1     BOE-7RB4N  Read the bookings of one member
2     BOE-K2X9T  Download the bookings as CSV
2     BOE-7K2MX  Add the export button
```

The first ticket is alone: the other two need its result. The two of wave 2 change different files,
and both know the address from the decisions, so they can be built side by side.

The report ends with this line, and the agent stops:

```output
Planning done. Start the work in a fresh session: /continue.
```

**Why** it stops: a plan is not a permission to build. You read it first.

## Build the first ticket

### 6. Start a fresh session

**You type** `/clear` in Claude Code, or you close the session and open a new one. In the new one you
type `/continue`.

**What happens**: the agent finds the plan in `.plans` and shows the tickets that can start. You pick
the first. With its id you skip that: `/continue BOE-7RB4N`. The agent marks the ticket as in
progress, makes a branch named after the ticket, and writes the code with its tests. A branch is a
separate line of work in git.

**You see** the ticket move. In a second terminal, run this:

```sh
agi run plan progress --plan 12-2026/bookings-export
```

```output
plan 12-2026/bookings-export: progress from local
ticket     tracker  title                            status       owner  source
---------  -------  -------------------------------  -----------  -----  ------
BOE-7RB4N  -        Read the bookings of one member  in_progress  -      local
BOE-K2X9T  -        Download the bookings as CSV     todo         -      local
BOE-7K2MX  -        Add the export button            todo         -      local
```

**Why** a fresh session: the interview filled the old one. A new one reads only the ticket, so it
stays sharp. In Claude Code it is also a must: the planning guard stays on until the session ends.

### 7. Let another agent review it

**You type** nothing.

**What happens**: a second agent, that did not write the code, reads the change and looks for faults.
The builder fixes them and runs the project's checks. The risk of the change picks the reviewer. A
change of texts or tests gets a middle model. A change of behavior that other code uses gets the
strongest, and so does one that touches personal data, logins or money.

**You see** an agent at work in the session. The final report lists the checks and their results.

**Why**: the one who wrote the code overlooks the same thing twice.

### 8. Merge the pull request

**You type** nothing. You read the pull request on GitHub and merge it. That is your click, the agent
does not do it here.

**What happens**: before you read it, the agent commits, sends the branch to GitHub, opens the pull
request and stops. The pull request names the ticket and the plan in its first line.

**You see** the address of the pull request, which the agent gives you. The ticket stays
`in_progress` until the next `/continue` sees that the pull request is merged. Then it becomes
`done`.

**Why**: the first ticket is the base for the others. It is the best moment to look closely.

## Build two tickets at once

### 9. Start both

**You type** `/continue parallel 2` in a fresh session. That means up to two tickets at once. Without
a number it is up to four.

**What happens**: the agent first marks the merged ticket as done, then takes the next wave. Each
ticket gets a worktree next to your repository, in `shop-worktrees`. A worktree is a second folder
with its own copy of the files. Each ticket also gets its own agent, its own review and its own pull
request.

**You see** the tickets, and the order in which the agent will merge them.

**Why**: each agent works in its own folder, so they cannot overwrite each other. The plan lists the
files each ticket changes for the same reason: two tickets that change the same file are not built at
the same time.

### 10. One merge after the other

**You type** nothing.

**What happens**: this differs from step 8. Here the agent merges, one pull request at a time. For
each one it takes in the newest main, the branch everybody starts from. It runs the checks again,
waits for the checks on GitHub, merges, marks the ticket done and deletes the worktree. The download
goes first and the button second, because a button without a download would be broken.

**You see** a table at the end: ticket, pull request, status.

**Why** the checks run again: the first merge changed main. Two changes that work alone can break
together, also without a conflict.

Do you want to press merge yourself? Protect the main branch on GitHub so that it requires a review.
Then the agent stops there and leaves the pull requests open. Or use `/continue`, one ticket at a
time.

## Look at what is left

### 11. Read the plan again

**You type** this in a terminal:

```sh
agi run plan progress --plan 12-2026/bookings-export
```

**What happens**: your main branch has the export, and `.plans/12-2026/bookings-export` still has the
plan. agi reads the plan and lists its tickets.

**You see** every ticket done:

```output
plan 12-2026/bookings-export: progress from local
ticket     tracker  title                            status  owner  source
---------  -------  -------------------------------  ------  -----  ------
BOE-7RB4N  -        Read the bookings of one member  done    -      local
BOE-K2X9T  -        Download the bookings as CSV     done    -      local
BOE-7K2MX  -        Add the export button            done    -      local
```

Everything is in the plan folder as small text files: facts, decisions with their reason, gaps and
tickets. One file, `plan.sqlite`, is a working copy that git ignores.

agi does not delete a plan when the work is done. To keep it with the code, publish it. This makes a
commit with only the plan, on the branch you are on, and sends it to GitHub. Commit your other changes
first, or agi refuses:

```sh
agi run plan publish --plan 12-2026/bookings-export
```

```output
published plan 12-2026/bookings-export: commit 052e444 with 16 changed files, pushed to origin main
```

If your main branch is protected, publish from another branch and open a pull request for it.

**Why**: next year someone asks why the export is a CSV file. The answer is in the plan.

## When it does not go like this

- An agent cannot finish its ticket: the ticket is left out, and the others are merged. Read the
  report, decide, and start `/continue <ID>` with the ticket's id again.
- During the merges two branches conflict and the agent is not sure, or the checks keep failing: it
  stops and leaves the rest open.
- You work without `gh`: the agent cannot see that a pull request is merged. It prints the command
  that marks the ticket as done, and you run it.
- Your team uses Kaneo, a work tracker: with the item [track](../items/track.md) in the mode `kaneo`
  the tickets go there instead. The path is the same.
- Your team has several repositories: with a [plan repo](../concepts/plan-repo.md), the plan is in a
  repository of its own. agi shares it, so you do not publish it, and the agent claims each ticket
  before it builds.

## When the idea is bigger

An epic is one result that needs many tickets. Add one item:

```sh
agi install brief
```

In a fresh session, `/brief <epic>` checks what is missing, asks how to run the epic and writes a
brief. That is a text that you paste into another fresh session. That one works wave after wave. See
[brief](../items/brief.md).

You can also do it wave by wave, without a brief: `/continue parallel-wave` builds the next wave of an
epic and explains the result.

## Where to go next

- [Planning in detail](../workflows/idea-to-tickets.md)
- [Cutting tickets that run together](../workflows/parallel-waves.md)
- [Handing one task to an agent](../workflows/delegation.md)

A small change needs none of this. For any other task, [choose a workflow](../start/choose.md).
