# Cut work into waves that run in parallel

Items: `planning` stores tickets, blockers and waves; `continue` builds them in parallel.

## Cut the tickets

- Foundations first: schemas, contracts and scaffolding get tickets of their own.
- List in touches every path a ticket will change, tests and generated files included.
- No two tickets of one wave share a file. Move the later one to the next wave.
- Add a blocker only where one ticket needs the result of another. A shared file alone adds no `blocks` row.
- Store a blocker: `agi run query --plan <id> "INSERT INTO blocks (blocker, blocked) VALUES ('<id A>', '<id B>')"`.

Why foundations go first: tickets that share a schema or a contract can only run side by side once it is merged. Settle names, shapes and folders there.

Generated files clash too. Lockfiles, snapshots and route lists count as shared files.

## Read the waves

- Run `agi run query --plan <id> "SELECT w.* FROM waves w JOIN tickets t ON t.id = w.ticket_id ORDER BY w.wave, t.rowid"`.
- Wave 1 is every open ticket, in progress too, without an unfinished blocker. Higher waves follow.
- An open ticket missing from the list sits in a cycle or behind one. Fix its blockers.
- The view ignores touches. Compare them yourself and move clashes to a later wave.

## Work apart

- Give each ticket one worktree, one branch and one PR. Name the branch `<ID>/<short-description>`.
- No worker touches another worktree or the main checkout.
- Every PR leaves main working on its own. When the run names another integration branch, such as an epic branch, read it for main on this page.
- The user starts the build: `/continue parallel <n>` for up to n tickets, or `/continue parallel-wave` for the next wave of an epic (on Codex `$continue`). Never start it yourself.

A worker that finds it must change a path outside its touches stops and says so. Add the path to the ticket and check the wave again before it goes on.

## Merge one at a time

Set the merge order before the start. For each PR, in that order:

1. Fetch, then merge the up-to-date main into the branch.
2. On a conflict, keep the intent of both sides. Stop and ask when unsure.
3. Re-run the checks.
4. Push, wait for CI, merge, then take the next.

`/continue` stops at the open PR of a wave with one ticket: the user merges that one, unless a brief says otherwise.

A blocked or failing ticket stays out of the merge. Report it and leave its PR open.

Each merge changes main. That is why the next branch takes it in and runs the checks again, even when it merged without a conflict.

## Example

A recipe app gets ratings. Plan id `12-2026/recipe-ratings`.

| Ticket | Blocker | Touches |
| --- | --- | --- |
| A: ratings table | none | `db/ratings.sql` |
| B: rating endpoint | A | `api/ratings.py`, `api/ratings_test.py`, `api/routes.py` |
| C: stars widget | A | `web/Stars.tsx`, `web/Stars.test.tsx` |
| D: top recipes endpoint | A | `api/top.py`, `api/top_test.py`, `api/routes.py` |

The view shows A in wave 1 and B, C and D in wave 2. B and D both change `api/routes.py`, so move D to wave 3, with no new blocker.

1. Wave 1: A, alone, because it is the foundation. The user merges its PR.
2. Wave 2: B and C, each in its own worktree. Merge B first. Then C takes in main, re-runs the checks and merges.
3. Wave 3: D, started from the main that already holds B's route.
