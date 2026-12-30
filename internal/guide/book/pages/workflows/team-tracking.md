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
| `solo` (default) | In the plan itself. There is no owner. | Only you |
| `shared` | Plans are committed in the code repository. Status and owner come from the branches and pull requests of the git server. | A team with its plans next to the code |
| `plan-repo` | A separate git repository of the team, the [plan repo](../start/glossary.md#plan-repo), with the plans of all its code repositories. agi fetches and pushes it by itself. | A team with several repositories |
| `kaneo` | A Kaneo web board, where agents read and write tickets | A team that works on a board |

For `kaneo`, run `agi install track --tracking kaneo --url <address>`.

For `plan-repo`, everyone runs `agi install track --tracking plan-repo`. One person makes the plan repo, connects each code repository to it and commits `.plans/settings.json`. They do it in their own terminal, because agi asks them to confirm the address:

```sh
agi run plan repo create <remote> --product <id>
agi run plan repo connect <remote> --product <id>
```

In a plan repo, the agent first [claims](../start/glossary.md#claim) the ticket with `agi run claim <ticket>`. The first claim that reaches the plan repo wins, so two people cannot both have it.

## Who does what

These steps are for `shared`.

![A ticket goes from todo to in progress when the agent pushes a branch, and to done when you merge the pull request](team-tracking.svg)

1. **You** make the plan with `/planning` (in Codex, actions start with `$`, such as `$planning`).
2. **You** share it. Commit the folder of the plan, or run `agi run plan publish --plan 12-2026/bookings-export`. That commits only this folder and pushes the branch you are on. It refuses when other files have uncommitted changes.
3. **You**, and each teammate, pull the plan.
4. **You** look before you take a ticket, with `agi run plan progress --plan 12-2026/bookings-export`. It changes nothing.
5. **You** tell your team which free ticket you take, and type `/continue <ticket id>`. There are no claims in `shared`: until your branch is pushed, nobody sees that you started.
6. **The agent** makes a branch whose name starts with the ticket id, builds, and opens a pull request that names the ticket.
7. **You** review and merge. The ticket then shows as done.

The status follows from what is on the git server:

- `todo`: no branch and no pull request. A pull request closed without a merge counts as this too.
- `in_progress`: a branch `<ticket id>/...` or an open pull request.
- `done`: a merged pull request.

The owner is the author of the pull request. A branch without one shows `-`. To read pull requests, agi needs the tool of your git server, `gh` for GitHub, installed and signed in. Without it agi warns, no ticket shows as done, and none has an owner.

## An example

Your booking app gets an export, and you want to take a ticket. You run:

```sh
agi run plan progress --plan 12-2026/bookings-export
```

```output
ticket          tracker  title          status       owner  source
1mb4kck6362vsz  -        Export button  done         ana    git
1mb4kck6yc2304  -        Bookings file  in_progress  -      git
```

Ana finished the button. Somebody pushed a branch for the file without a pull request, so no owner shows. You ask your team who before you start.

## Usual mistakes

- **You keep a second list in a spreadsheet or chat.** The two soon disagree. Keep only the place you chose.
- **You rename the branch so that it no longer starts with the ticket id.** The ticket stays `todo`. Keep the id there.
- **You never commit or push the plan.** Your teammates do not see it. Share it right after planning.
- **You start without looking or telling the team.** Look at the progress first, then say what you take.

## Install it

In the root of your repository:

```sh
agi install track --tracking shared --project .
```

It writes a rules block in the instructions file of each agent, and `tracking` in `.plans/settings.json`. Commit those files. Each teammate needs agi, with one of `planning`, `continue`, `brief`, `track` or `mcp-server` installed, to run `agi run plan progress`.

[Planning](../items/planning.md) writes the tickets, and [continue](../items/continue.md) builds them. Restart sessions that are already open.
