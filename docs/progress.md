# Plan progress

`agi run plan progress [--plan <name>] [--project <dir>]` resolves the plan like `agi run query` and prints a table: ticket, tracker, title, status, owner, source.

Each call is one snapshot. It does not poll and starts no background process. It is display only: it never writes plan records or progress events (like `agi run query`, it may refresh the plan's local, gitignored cache), so progress appears once a teammate pushes or Kaneo is updated.

## Which source

- The plan's tracker is `kaneo` (set by `agi run plan new` when the plan settings tracking is `kaneo`): read Kaneo.
- Otherwise, when the plan settings tracking is `git`: read git. With `plan-repo` the status is in the records of the plan, as with `local`.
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

Runs `git ls-remote --heads origin` and the command-line tool of the git server in the checkout, never in a folder [inside `.plans/`](planning-guard.md#agis-own-git-calls).

- Ticket branches are named `<ID>/...`, where ID is the tracker id or else the store id.
- PRs match by head branch. For untracked tickets, a PR matches by its body's `Plan:` line.

Status rule:

- a merged PR: `done`;
- an open PR, or a branch on origin: `in_progress`;
- otherwise `todo`. A closed, unmerged PR alone is `todo`.

Owner is the author of the open PR, else the merged one, else any other PR's author. Within a rank, the highest PR number wins.

### Which provider

The pull requests are read with the tool of the server that `origin` is on:

| Kind | Tool | What runs |
| --- | --- | --- |
| `github` | `gh` | `gh pr list --state all --limit 1000`, so at most the newest 1000 pull requests |
| `gitea` | `tea` 0.12.0 or newer | `tea logins list`, then `tea api` for the pull requests in every state, at most the newest 1000. When the server refuses, `tea api user` tells whether you are signed in |
| `gitlab` | `glab` | `glab mr list --all` in pages of 100, so at most the newest 1000 merge requests |
| `git` | none | nothing: plain git has no pull requests |

- The kind comes from the `hosts` map of the [plan repo](plan-repo.md) that the repository is connected to. Without a plan repo every host counts as not listed.
- A host that is not listed is read with `gh`, which refuses a host it has no account for. So github.com, a GitHub Enterprise host you signed in to and an ssh alias of either need no entry. As before, `gh` picks the repository from all remotes of the checkout.
- For `gitea`, `agi` names the `tea` login to use: the one whose URL or SSH host is the host of `origin`, and the default one when you have several accounts there. For an ssh alias, set `ssh_host` of the login to the alias (`tea login edit`). When logins for different servers match, such as two ports of one host, `agi` uses none of them. With only one login on a host, `agi` uses it even when `origin` has another port: set such a host to `git`. A login that `tea` takes only from the environment (`GITEA_INSTANCE_URL`) is not used, and the login needs a token, because `tea api` does not sign in with an ssh key.
- The host is compared without user, password and port, so an http, https and ssh remote of one repository are the same.
- A GitLab host needs an entry in the `hosts` map. gitlab.com needs one too.
- `glab` reads the project of `origin`. Merge requests that a fork opened in its parent project are not read.
- A merge request that is being merged (`locked`) counts as open.
- GitLab answers "404 Not Found" for a private project that the account cannot see. `agi` then falls back to the branches with the warning, as when you are signed out.

When the tool is not installed, not signed in or does not know the host, and for the kind `git`, the status comes from the branches alone. `agi` says so in a `warning:` line on stderr and exits 0. A ticket is then `in_progress` while its branch is on origin and `todo` otherwise, never `done`, and it has no owner. Any other failure of the tool, such as no network, is an error: see below.

## Local

Shows the store's status as it is. Owner is always `-`.

## When a source is unreachable

The command exits 1 and says what to do:

- git mode needs `git` and an `origin` remote that answers, and a provider tool that does not fail while it reads. A tool that is missing or signed out is [no error](#which-provider);
- Kaneo needs `kaneo.url` or `kaneo.instance`, and `kaneo.project`, in `.plans/settings.json`, and a token saved in the Configuration screen's Kaneo tab. A rejected token asks for a new one.

Tokens are never printed, and neither are the credentials in a remote URL.

## Exit codes

- 0: ok.
- 1: a source is unreachable or another error.
- 2: usage error (a bad `--plan`, or several plans without `--plan`).
