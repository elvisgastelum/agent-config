# Plans as JSON records

A plan lives in the main checkout's `plan.sqlite`, which is gitignored. `agi plan export` writes
its records as JSON files into the plan directory of the current checkout so they can be
committed, and `agi plan import` rebuilds `plan.sqlite` from those files.

`agi query` also runs on a plan stored as JSON records; its `plan.sqlite` is then a marked cache
built from the records. See [Querying a plan](plan-query.md#json-plans).

## Layout

```
.plans/<MM-yyyy>/<slug>/plan.json          the plan row, without its id
.plans/<MM-yyyy>/<slug>/decisions/<id>.json
.plans/<MM-yyyy>/<slug>/facts/<id>.json
.plans/<MM-yyyy>/<slug>/findings/<id>.json
.plans/<MM-yyyy>/<slug>/epics/<id>.json
.plans/<MM-yyyy>/<slug>/tickets/<id>.json
.plans/<MM-yyyy>/<slug>/blocks/<blocker>--<blocked>.json
```

The figma source-of-truth tables follow the same pattern, one directory per table, one file per
record: `figma_tracks/<scope>`, `figma_designs/<id>`, `figma_elements/<id>`,
`figma_states/<screen_id>--<state>`, `figma_requirements/<id>`,
`figma_trace/<requirement_id>--<element_id>`, `figma_gates/<id>` and `figma_gaps/<id>`.

Characters outside `A-Z a-z 0-9 . _ -` in an id are written as `%XX` in the file name. Empty ids,
`.` and `..` are refused.

## Format

- Keys are sorted, indent is two spaces, the file ends with a newline, and integers are written
  exactly.
- Re-exporting unchanged records rewrites no file.
- Records removed from the store are removed from the directory.

## What is not exported

Decision 56: `tickets.status`, `tickets.pr_url`, `epics.pr_url`, `epics.merged_at` and the
`ticket_sessions` table stay in the gitignored `plan.sqlite` of the main checkout. Importing into an
existing `plan.sqlite` keeps them.

## `agi plan export [--plan <name>] [--project <dir>] [--out <dir>]`

Reads `<main checkout>/.plans/<id>/plan.sqlite` and writes the records into the current checkout's
plan directory, or into the checkout given by `--out`. On the first run it writes
`.plans/.gitignore` with the lines `settings.local.json` and `*.sqlite*`, never duplicating a line.
If a table it does not know holds rows, it refuses and names those tables. It also refuses two ids of one table that differ only
in letter case (their files would collide on Windows and macOS) and writes nothing then; names such
as `CON`, `NUL` or `COM1` and a trailing `.` are percent-escaped in the file name.

The first export of a plan that is still a `plan.sqlite` leaves the store unmarked, so the first
`agi query` after it stops and asks for a second `agi plan export` (or an `agi plan import`).
`agi query` also refuses to change an id only in letter case, because the old and new files would collide on Windows and macOS.

`--plan` takes `<slug>` or `<MM-yyyy>/<slug>`. It may be left out when there is only one plan.

## `agi plan import [--plan <name>] [--project <dir>]`

Reads `plan.json` and the record files of the current checkout and rebuilds the main checkout's
`plan.sqlite` in one transaction. It refuses a repeated id, naming both files (decision 59), unknown
keys, and records that reference missing rows.

## Writes and `agi query`

`agi query` on a JSON plan writes the record files itself. The `/planning`, `/brief` and
`/continue` actions and the agents may still write `plan.sqlite` directly. A write made straight to
`plan.sqlite` stays out of the records until `agi plan export` runs, so run it after such a change
to keep the committed JSON current. After pulling someone else's records, `agi query` rebuilds the
cache by itself; `agi plan import` rebuilds it at once.

## Exit codes

- `0`: ok
- `1`: failure
- `2`: usage error
