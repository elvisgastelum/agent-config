# Plan progress

`agi run plan progress [--plan <name>] [--project <dir>]` resolves the plan like `agi run query` and prints a table: ticket, tracker, title, status, owner, source.

Each call is one snapshot. It does not poll and starts no background process. It is display only: it never writes plan records or progress events (like `agi run query`, it may refresh the plan's local, gitignored cache), so progress appears once a teammate pushes or Kaneo is updated.

## Which source

- The plan's tracker is `kaneo` (set by `agi run plan new` when the plan settings tracking is `kaneo`): read Kaneo.
- Otherwise, when the plan settings tracking is `git`: read git.
- Otherwise: read the local plan.

## Kaneo

Reads the tasks of `kaneo.project` (the Kaneo project ID) on `kaneo.url` or `kaneo.instance`, with the token saved in the Configuration screen's Kaneo tab.

Each ticket's `tracker_id` is joined to a task. The planning skill stores the Kaneo identifier such as `RIG-12`, matched case-insensitively against the task identifier. A raw Kaneo task ID is also accepted. When Kaneo returns a task without its project slug, so it has no identifier, the number after the last `-` of the tracker id is matched against the task number (task numbers are unique within the project).

- Status is the task's column, normalized to `todo`, `in_progress` or `done`. Other columns are shown as is.
- Owner is the assignee name.
- A ticket with no `tracker_id` shows `not tracked` (source `local`).
- A `tracker_id` with no matching task shows `unknown`.

Note: the task-list route `GET /tasks/{projectId}` was read from Kaneo's source and is not yet confirmed against a live instance.

## Git

Runs `git ls-remote --heads origin` and `gh pr list --state all --limit 1000` in the checkout, never in a folder [inside `.plans/`](planning-guard.md#agis-own-git-calls).

- Ticket branches are named `<ID>/...`, where ID is the tracker id or else the store id.
- PRs match by head branch. For untracked tickets, a PR matches by its body's `Plan:` line.

Status rule:

- a merged PR: `done`;
- an open PR, or a branch on origin: `in_progress`;
- otherwise `todo`. A closed, unmerged PR alone is `todo`.

Owner is the author of the open PR, else the merged one, else any other PR's author. Within a rank, the highest PR number wins.

## Local

Shows the store's status as it is. Owner is always `-`.

## When a source is unreachable

The command exits 1 and says what to do:

- git mode needs an `origin` remote, and `gh` installed and signed in (`gh auth login`);
- Kaneo needs `kaneo.url` or `kaneo.instance`, and `kaneo.project`, in `.plans/settings.json`, and a token saved in the Configuration screen's Kaneo tab. A rejected token asks for a new one.

Tokens are never printed.

## Exit codes

- 0: ok.
- 1: a source is unreachable or another error.
- 2: usage error (a bad `--plan`, or several plans without `--plan`).
