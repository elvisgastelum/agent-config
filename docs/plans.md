# Plans

A plan is JSON: `plan.json` plus one file per record, in `.plans/<MM-yyyy>/<slug>/` of a checkout,
so it can be committed. Progress is committed too, as events (see [Progress](#progress)).

`plan.sqlite` in the main checkout is the plan's engine. It is gitignored (`.plans/.gitignore`
holds `settings.local.json` and `*.sqlite*`), `agi query` builds it from the JSON, and every
worktree shares it. Deleting it loses nothing committed. See
[Querying a plan](plan-query.md#json-plans).

`plan.json` holds `state`: `active`, `cancelled` or `archived`. The default is `active`, and a
migration adds it to older stores. A cancelled plan stays listed and agents skip it. An archived
plan is hidden from the hub and the pickers.

## Layout

```
.plans/<MM-yyyy>/<slug>/plan.json          the plan row, without its id
.plans/<MM-yyyy>/<slug>/decisions/<id>.json
.plans/<MM-yyyy>/<slug>/facts/<id>.json
.plans/<MM-yyyy>/<slug>/findings/<id>.json
.plans/<MM-yyyy>/<slug>/epics/<id>.json
.plans/<MM-yyyy>/<slug>/tickets/<id>.json
.plans/<MM-yyyy>/<slug>/blocks/<blocker>--<blocked>.json
.plans/<MM-yyyy>/<slug>/progress/events/<id>.json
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
- Writing unchanged records rewrites no file.
- Records removed from the store are removed from the directory.

## Progress

`tickets.status`, `tickets.pr_url`, `epics.pr_url`, `epics.merged_at` and the `ticket_sessions` rows
are a committed event log. Decision 56 (progress only in plan.sqlite) is replaced: progress is now
committed as events.

Each progress change made through `agi query` writes one new file, `progress/events/<id>.json`, and
rewrites nothing in `progress/`:

```json
{
  "field": "status",
  "key": {
    "id": "T1"
  },
  "table": "tickets",
  "time": "2026-12-17T10:00:00.000Z",
  "value": "done"
}
```

- Ids come from the same generator as new record ids (time plus randomness), so they sort in the
  order they were made: 14 digits and lowercase letters (no `i`, `l`, `o` or `u`). Other `.json`
  names under `progress/events/` are refused. A new event's id sorts after every event already
  known, even one pulled from a machine whose clock is ahead.
- A field's current value is its newest event in id order. A field without events has its column
  default.
- `ticket_sessions` rows: field `*` with an object of the other columns creates a row, `*` with
  `null` deletes it, and a column name changes one column.
- Deleting a ticket writes no session events, because another branch that still has the ticket keeps
  them.
- Git never conflicts on events: two branches add different file names. After a merge the newest
  event wins.
- The engine keeps every event it has seen, from any worktree. So all worktrees see a change at
  once, and a rebuild from one checkout's records keeps the events of the others.
- Compaction is not done.

## `agi plan`

In a terminal, `agi plan` opens the hub: the checkout's plans, each with a `[JSON]`, `[SQLite]` or
`[JSON + SQLite]` badge, its state, a progress bar with a percentage, and when it was updated.

- `s` sorts, `r` reverses, `/` filters and `f` filters by state. Archived plans are hidden by
  default.
- `enter` opens the plan page: overall progress, the epics, the waves worked out from the
  dependencies, and the to-do list.
- `a` opens the actions: edit the plan, set a ticket's status, export, cancel, archive or
  reactivate, and delete. Delete asks you to type the slug; committed files come back from git. On
  a `[SQLite]` plan, "Import as JSON" comes first.

Without a terminal, bare `agi plan` is a usage error (exit 2).

## `agi plan new <kind> <name> "<request>" [--project <dir>]`

Starts a JSON plan in `.plans/<MM-yyyy>/<name>/` of the checkout (`MM-yyyy` is the current month).
It writes only `plan.json`: the title is `<name>`, the kind, the request, status `interview` and
state `active`.

- `kind` is `fix`, `ticket`, `feat`, `epic` or `project`.
- `name` is a short kebab-case slug. A name that any existing plan already uses, in any month, is
  refused.
- `tracker` is `kaneo` when the tracking resolves to kaneo in the plan settings (global, then repo,
  then personal; see [settings](settings.md)), otherwise `store`.
- It adds the lines `settings.local.json` and `*.sqlite*` to `.plans/.gitignore` when they are
  missing. It creates no `plan.sqlite`: the first `agi query` builds the engine.
- An invalid kind, name or empty request is a usage error (exit 2). A duplicate name exits 1.
- Put a request that starts with `-` after `--`.

```
$ agi plan new feat import-csv "Import CSV exports from the billing page"
created 12-2026/import-csv in /work/app/.plans/12-2026/import-csv (tracker kaneo)
```

## `agi plan import [--plan <name>] [--project <dir>]`

One step from a legacy SQLite plan to a JSON plan in the current checkout: it writes the records,
writes every progress value as events, and marks the SQLite file as the engine.

Run again on a JSON plan whose engine was changed outside `agi query` (for example by an agent with
`sqlite3`), it brings those changes into the JSON plan: record files are rewritten, and progress
becomes new events, newer than the existing ones.

It refuses, and writes nothing, in two cases:

- the JSON records also changed since the engine was synced;
- a `plan.json` is already there that the engine never synced with and that differs.

It also refuses a repeated id (naming both files), unknown keys, and records that reference missing
rows. Record files whose names do not match their ids are renamed. If a table it does not know holds
rows, it refuses and names those tables. It also refuses two ids of one table that differ only in
letter case (their files would collide on Windows and macOS). Names such as `CON`, `NUL` or `COM1`
and a trailing `.` are percent-escaped in the file name.

An engine made before progress events, by an earlier build, may hold progress the JSON plan has
never seen. If the JSON records changed since that engine last synced (a pull, for example), the
engine's progress becomes events first and the newer JSON records replace the engine's. Those
events are newer than the event files already in the checkout, which stay in the log.

A checkout that does not have the plan's `plan.json` while its SQLite file is already a JSON plan's
engine (the plan was imported in another checkout whose branch is not here) is refused: run agi
from a checkout whose branch has the `plan.json`, or merge that branch.

Output:

```
imported <plan>: <n> records and <n> new progress events to <dir> (<n> written, <n> removed); <plan.sqlite> is its engine
imported <plan>: nothing to import, the JSON plan in <dir> is in sync
```

In a terminal with no flags it opens the import picker. A plan's status there is `not imported`,
`imported · in sync`, `imported · SQLite has newer changes` or `imported · JSON and SQLite both
changed`.

## `agi plan export [--plan <name>] [--project <dir>] [--out <file>]`

Writes a JSON plan as a standalone SQLite file, by default
`.plans/<MM-yyyy>/<slug>/export.sqlite` (gitignored). It holds the records and the progress its
events fold to.

The file is marked as an export: its own application id, the time, and the hash of the JSON plan it
was made from. The hub and the picker show `exported <date> · up to date` or `outdated`. An export
is never listed as a plan and never used as an engine.

It refuses:

- a plan stored only as SQLite (import it first);
- the engine's path, and any file named `plan.sqlite`;
- an existing file that is not an export;
- an `--out` that is a directory.

Output:

```
exported <plan>: <n> records and <n> progress events to <file>
```

In a terminal with no flags it opens the export picker.

`--plan` takes `<slug>` or `<MM-yyyy>/<slug>`. It may be left out when there is only one plan.

Any flag, or no terminal, gives the scripted behavior. Agents never get a TUI.

## Writes and `agi query`

`agi query` on a JSON plan writes the record files and the progress events itself. The `/planning`,
`/brief` and `/continue` actions and the agents may still write the engine directly. That change is
divergence: `agi query` then stops until `agi plan import` brings it into the JSON plan, or the
engine is deleted. After pulling someone else's records or events, `agi query` rebuilds the engine
by itself.

## Exit codes

- `0`: ok
- `1`: failure
- `2`: usage error
