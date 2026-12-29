# Plans: decisions and tickets kept in the repository

A plan holds a request, its facts and decisions, and its tickets. Agents read it with small
queries, so the work survives a new session. It comes with the `planning`, `continue` or `brief` item.

## When to start one

Start a plan when work needs several tickets, several sessions or decisions by the user. For a
small, clear change skip it. The user starts one with `/planning`; the command behind it is
`agi run plan new feat export-csv "Export invoices as CSV"`.

The kind is fix, ticket, feat, epic or project. The plan's id is `<MM-yyyy>/<name>`, such as
`12-2026/export-csv`.

## Read and write

Ask for the few rows you need, never the whole plan, one statement per call:

```
agi run query --plan 12-2026/export-csv "SELECT id, title, status FROM tickets"
agi run query --plan 12-2026/export-csv "SELECT done_when FROM tickets WHERE id = '<id>'"
agi run query --plan 12-2026/export-csv "UPDATE tickets SET status = 'done' WHERE id = '<id>'"
```

Write only this way: never edit the JSON files or open the database yourself.

## What git holds

- In git: `.plans/<MM-yyyy>/<name>/`, with `plan.json`, one JSON file per record and the progress
  as events.
- Only local: `plan.sqlite`, a cache that git ignores and `agi run query` builds from the JSON.
  Never commit it.

A change is on this machine only until it is committed and pushed.

## Progress and sharing

- `agi run plan progress --plan 12-2026/export-csv` shows the status and owner of each ticket and
  changes nothing. Look before you take a ticket.
- `agi run plan publish --plan 12-2026/export-csv` checks the plan, commits only its folder and
  pushes the branch, with any earlier commits not pushed yet. It refuses when other files have
  changes. Run it only when the user asks to share the plan.
