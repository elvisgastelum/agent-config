---
title: Track work as a team
summary: Show the team who is doing what and what is finished
order: 50
---

In a team, two people can start the same work, and nobody is sure what is finished. Keep the progress of your plans in one place that everyone reads.

## When to use it

Use it when several people build the [tickets](../start/glossary.md#ticket) of a [plan](../start/glossary.md#plan). Skip it when you work alone, or for one small change.

## Choose one place

The item [track](../items/track.md) sets where progress is kept. Pick one place with `--tracking <mode>`.

| Mode | Where progress is kept | For |
|---|---|---|
| `solo` (default) | In the plan itself, without owners | Only you |
| `shared` | Plans in the code repository, status and owner from the branches and pull requests on the git server | A team with one repository |
| `plan-repo` | A separate git repository of the team, the [plan repo](../start/glossary.md#plan-repo), which agi fetches and pushes by itself | A team with several repositories |
| `kaneo` | A Kaneo web board, where agents read and write tickets | A team that works on a board |

For `kaneo`, run `agi install track --tracking kaneo --url <address>`.

For `plan-repo`, one person makes the plan repo and connects each code repository to it. [Plan repo](../concepts/plan-repo.md#set-it-up) shows the steps, and what is different day by day:

- You see who has which ticket with `agi run claim`. The table of `agi run plan progress` shows the status, but no owner.
- The agent [claims](../start/glossary.md#claim) a ticket before it starts. The first claim that reaches the plan repo wins, so two people cannot both have it.
- `/continue` claims by itself, and offers only the tickets of the repository you are in.
- Nobody commits or pushes a plan by hand.

## Who does what

These steps are for `shared`.

![A ticket goes from todo to in progress when the agent pushes a branch, and to done when you merge the pull request](team-tracking.svg)

1. **You** make the plan with `/planning` (in Codex, actions start with `$`, such as `$planning`).
2. **You** share it. Commit the folder of the plan, or run `agi run plan publish --plan 12-2026/bookings-export`. That commits only this folder and pushes your branch. It refuses when other files have uncommitted changes. Your teammates pull.
3. **You** look before you take a ticket, with `agi run plan progress --plan 12-2026/bookings-export`. It changes nothing.
4. **You** tell your team which free ticket you take, and type `/continue <ticket id>`. There are no claims in `shared`: until your branch is pushed, nobody sees that you started.
5. **The agent** makes a branch whose name starts with the ticket id, builds, and opens a pull request. Its text has a line `Plan:` with the ticket id and the plan. Keep that line: agi finds the pull request by it.
6. **You** review and merge. The ticket then shows as done.

The status follows from what is on the git server:

- `todo`: no branch, and no pull request but one that was closed without a merge.
- `in_progress`: a branch `<ticket id>/...` or an open pull request of the ticket.
- `done`: a merged pull request of the ticket.

The owner is the author of the pull request. A branch without one shows `-`. To read pull requests, agi needs the tool of your git server, installed and signed in: `gh` for GitHub, `glab` for GitLab or `tea` for Gitea. For the last two, a [plan repo](../concepts/plan-repo.md#settings-of-the-team) has to say which kind of server it is. Without it agi warns, no ticket shows as done, and none has an owner.

## An example

You want to take a ticket of the bookings export. You run:

```sh
agi run plan progress --plan 12-2026/bookings-export
```

```output
plan 12-2026/bookings-export: progress from git
ticket          tracker  title          status       owner  source
--------------  -------  -------------  -----------  -----  ------
1mb4kck6362vsz  -        Export button  done         ana    git
1mb4kck6yc2304  -        Bookings file  in_progress  -      git
```

Ana finished the button. Somebody pushed a branch for the file without a pull request, so no owner shows. You ask your team who before you start.

## Usual mistakes

- **You keep a second list in a spreadsheet or chat.** The two soon disagree. Keep only the place you chose.
- **You rename the branch so that it no longer starts with the ticket id.** The ticket stays `todo` until there is a pull request. Keep the id there.
- **You never commit or push the plan.** Your teammates do not see it. Share it right after planning.
- **You start without looking or telling the team.** Look at the progress first, then say what you take.

## Install it

In the root of your repository:

```sh
agi install track --tracking shared --project .
```

It writes a rules block in the instructions file of each agent, and `tracking` in `.plans/settings.json`. Commit those files.

Each teammate, you too, also needs [planning](../items/planning.md), which writes the tickets, and [continue](../items/continue.md), which builds them:

```sh
agi install planning
agi install continue
```

Restart sessions that are already open.
