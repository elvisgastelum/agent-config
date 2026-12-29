# Show the team who does what and what is done

Items: `planning` keeps plans and tickets, `kaneo` tracks tickets on the team board.

## One source of truth

- One place says who does what: Kaneo when the `kaneo` item is installed and the tickets live there, else the plan in git (`.plans/<MM-yyyy>/<name>/`).
- Never keep a second list in chat or a file.
- Work a plan whose tracker is Kaneo in Kaneo.

## Take a ticket

- In a worktree, add `--project <main checkout>` to every plan command on this page, so all agents on this machine read and write one copy of the plan.
- Pull in the checkout that holds the plan (the main checkout when you work in a worktree), then run `agi run plan progress --plan <id>`. It only reads.
- It shows each ticket's status and owner. Its first line names the source: kaneo, git (branches and pull requests on origin) or local (the plan in this checkout, no owner).
- Do not take a ticket someone else has in progress. Ask the user when unsure.
- Take one ticket and move it to in progress before the first edit. In Kaneo, do it through the `kaneo-scribe` agent. Plan statuses are todo, in_progress and done. In a plan, run `agi run query --plan <id> "UPDATE tickets SET status = 'in_progress' WHERE id = '<ID>'"`.
- Branch `<ID>/<short-description>` from the up-to-date default branch. Keep the ID exact: progress from git finds the ticket by it.

## Finish it

- Link both ways. In Kaneo, start the PR body with `Kaneo: [<ID> — <title>](<ticket URL>)` and comment the PR URL on the ticket.
- In a plan, start the PR body with `Plan: <ID> — <title> (.plans/<MM-yyyy>/<name>)` and save the PR URL in `pr_url` of the ticket with `agi run query`.
- A ticket is done only when its PR is merged. Open, approved or green is not done.
- Check that `gh pr view <url> --json state` says MERGED, then set done.

## Share the plan

- A plan write stays on this machine until pushed, so the team does not see your status before that.
- `agi run plan publish --plan <id>` checks the plan, commits only its folder and pushes the branch checked out there. With `--project <main checkout>` that is the branch of the main checkout.
- It refuses when other files have changes. Run it only when the user asks to share.

## Coming later

These commands print that they are not available and change nothing. Use the step given for today.

- `agi run claim` (not available yet): run progress, set the ticket in progress and tell the team.
- `agi run inbox` (not available yet): pull and run progress again.
- `agi run mcp` (not available yet): use `agi run query`.
- `agi run plan move` (not available yet): keep plans in the `.plans` folder of the code repository.
- `agi run plan compact` (not available yet): leave the event files alone, never delete them.
- `agi run plan repo` (not available yet): publish the plan in the code repository.

## Example

You work in the main checkout. Plan `12-2026/booking-export` lives in git and has one ticket, `1mb1ejq2v5m89c`.

1. Pull there, then run `agi run plan progress --plan 12-2026/booking-export`. The ticket is todo with no owner.
2. Take it:

```sh
agi run query --plan 12-2026/booking-export "UPDATE tickets SET status = 'in_progress' WHERE id = '1mb1ejq2v5m89c'"
```

3. Create the branch `1mb1ejq2v5m89c/csv-export`, build and open the PR. Its body starts `Plan: 1mb1ejq2v5m89c — Export bookings as CSV (.plans/12-2026/booking-export)`.
4. Save the link:

```sh
agi run query --plan 12-2026/booking-export "UPDATE tickets SET pr_url = '<url>' WHERE id = '1mb1ejq2v5m89c'"
```

5. After `gh pr view <url> --json state` says MERGED, set it done:

```sh
agi run query --plan 12-2026/booking-export "UPDATE tickets SET status = 'done' WHERE id = '1mb1ejq2v5m89c'"
```
