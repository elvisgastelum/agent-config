# Plans: decisions and tickets kept in the repository

A plan holds a request, its facts and decisions, and its tickets. Agents read it with small
queries, so the work survives a new session. It comes with the `planning`, `continue`, `brief`,
`track` or `mcp-server` item.

## When to start one

Start a plan when work needs several tickets, several sessions or decisions by the user. For a
small, clear change skip it. The user starts one with `/planning`; the command behind it is
`agi run plan new feat export-csv "Export invoices as CSV"`.

The kind is fix, ticket, feat, epic or project. The plan's id is `<MM-yyyy>/<name>`, such as
`12-2026/export-csv`.

## Read and write

Ask for the few rows you need, never the whole plan, one statement a call:

```
agi run query --plan 12-2026/export-csv "SELECT id, title, status FROM tickets"
agi run query --plan 12-2026/export-csv "UPDATE tickets SET status = 'done' WHERE id = '<id>'"
```

agi makes each id (`EXC-7K2MX`): leave it out of an insert and end with `RETURNING id`.
`agi run find <id>` shows what an id is and its plan.

Never edit the JSON files or open the database yourself.

## What git holds

- In git: `.plans/<MM-yyyy>/<name>/`, one JSON file per record and the progress as events. A change
  is on this machine only until it is committed and pushed.
- In a repository connected to a team's plan repo, new plans go there and agi commands commit and
  push them. Run no git there; read each `warning:` line.
- Only local: `plan.sqlite`, a cache that `agi run query` builds. Never commit it.

## Progress and sharing

- `agi run plan progress --plan 12-2026/export-csv` shows the status and owner of each ticket and
  changes nothing. Look before you take a ticket.
- `agi run plan publish --plan 12-2026/export-csv` commits only the folder of a plan in `.plans` and
  pushes the branch, with earlier commits not pushed yet. It refuses when other files have changes.
  Run it only when the user asks to share the plan.
- More: `agi guide plan-repo` and `agi guide team-tracking`.
